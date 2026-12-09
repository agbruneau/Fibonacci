//go:build 386 || arm || mips || mipsle

package fibc

import (
	"encoding/binary"
	"io"
	"math/big"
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

func makeWordsBuffer(count uint64) []big.Word {
	if count == 0 {
		return nil
	}
	return make([]big.Word, 0, min(count, maxPreallocLimbs)*2)
}

func appendLimbsAsWords(words []big.Word, raw []byte, batch uint64) (out []big.Word, topLimb uint64) {
	out = words
	for i := uint64(0); i < batch; i++ {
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

func extractTopLimbsFromWords(words []big.Word, maxKeep int) []uint64 {
	if len(words) == 0 {
		return nil
	}
	totalLimbs := (len(words) + 1) / 2
	keep := min(totalLimbs, maxKeep)
	start := totalLimbs - keep
	out := make([]uint64, keep)
	for i := 0; i < keep; i++ {
		wIdx := (start + i) * 2
		lo := uint64(words[wIdx])
		var hi uint64
		if wIdx+1 < len(words) {
			hi = uint64(words[wIdx+1])
		}
		out[i] = lo | (hi << 32)
	}
	return out
}
