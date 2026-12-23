//go:build 386 || arm || mips || mipsle

package fibc

import (
	"encoding/binary"
	"io"
	"math/big"
	"math/bits"
)

const (
	streamWriteBufSize = 32 * 1024
	maxPreallocLimbs   = 65536
)

func streamBigIntLimbs(w io.Writer, words []big.Word) error {
	if len(words) == 0 {
		return nil
	}
	var buf [streamWriteBufSize]byte
	pos := 0
	for i := 0; i < len(words); i += 2 {
		v := uint64(words[i])
		if i+1 < len(words) {
			v |= uint64(words[i+1]) << 32
		}
		binary.LittleEndian.PutUint64(buf[pos:pos+8], v)
		pos += 8
		if pos == len(buf) {
			if _, err := w.Write(buf[:pos]); err != nil {
				return err
			}
			pos = 0
		}
	}
	if pos > 0 {
		_, err := w.Write(buf[:pos])
		return err
	}
	return nil
}

func (sw *StreamWriter) writeWordsBuffered(words []big.Word) error {
	for i := 0; i < len(words); i += 2 {
		v := uint64(words[i])
		if i+1 < len(words) {
			v |= uint64(words[i+1]) << 32
		}
		binary.LittleEndian.PutUint64(sw.buf[:8], v)
		if _, err := sw.bw.Write(sw.buf[:8]); err != nil {
			return err
		}
	}
	return nil
}

func makeWordsBuffer(count uint64) []big.Word {
	if count == 0 {
		return nil
	}
	return make([]big.Word, 0, min(count, maxPreallocLimbs)*2)
}

func appendLimbsAsWords(words []big.Word, raw []byte, batch int) (out []big.Word, topLimb uint64) {
	out = words
	for i := range batch {
		limb := binary.LittleEndian.Uint64(raw[i*8 : (i+1)*8])
		out = append(out, big.Word(limb), big.Word(limb>>32))
		topLimb = limb
	}
	return out, topLimb
}

func finalizeBigIntWords(words []big.Word) *big.Int {
	for len(words) > 0 && words[len(words)-1] == 0 {
		words = words[:len(words)-1]
	}
	if len(words) == 0 {
		return new(big.Int)
	}
	return new(big.Int).SetBits(words)
}

func wordsLimbCount(words []big.Word) int {
	if len(words) == 0 {
		return 0
	}
	return (len(words) + 1) / 2
}

func wordLimbAt(words []big.Word, limbIdx int) uint64 {
	lo := uint64(words[2*limbIdx]) & 0xffffffff
	var hi uint64
	if 2*limbIdx+1 < len(words) {
		hi = uint64(words[2*limbIdx+1]) & 0xffffffff
	}
	return lo | (hi << 32)
}

func reduceWordsSinglePrime(words []big.Word, st *primeModState) uint64 {
	numLimbs := wordsLimbCount(words)
	if st.fastMont63 {
		return reduceLimbsFuncMont63(numLimbs, words, st)
	}
	var acc uint64
	for i := numLimbs - 1; i >= 0; i-- {
		_, acc = bits.Div64(acc, wordLimbAt(words, i), st.p)
	}
	return acc
}

func reduceLimbsFuncMont63(numLimbs int, words []big.Word, st *primeModState) uint64 {
	p := st.p
	p2 := st.p2
	nInv := st.nInv
	r2 := st.r2
	r3 := st.r3

	var acc0, acc1 uint64
	i := numLimbs
	for i >= 2 {
		w0 := reduceWordMod63(wordLimbAt(words, i-1), p, p2)
		w1 := reduceWordMod63(wordLimbAt(words, i-2), p, p2)
		acc0 = montMul63(acc0, r3, p, nInv) + w0
		if acc0 >= p {
			acc0 -= p
		}
		acc1 = montMul63(acc1, r3, p, nInv) + w1
		if acc1 >= p {
			acc1 -= p
		}
		i -= 2
	}
	acc := montMul63(acc0, r2, p, nInv) + acc1
	if acc >= p {
		acc -= p
	}
	if i == 1 {
		acc = montMul63(acc, r2, p, nInv) + reduceWordMod63(wordLimbAt(words, 0), p, p2)
		if acc >= p {
			acc -= p
		}
	}
	return acc
}
