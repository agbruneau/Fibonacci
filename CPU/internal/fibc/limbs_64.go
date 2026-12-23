//go:build !386 && !arm && !mips && !mipsle

package fibc

import (
	"encoding/binary"
	"io"
	"math/big"
	"math/bits"
	"slices"
	"sync"
)

const (
	streamWriteBufSize  = 256 * 1024
	streamWriteBufWords = streamWriteBufSize / 8
	stackWriteBufSize   = 4 * 1024
	stackWriteBufWords  = stackWriteBufSize / 8
	maxPreallocLimbs    = 65536
)

var (
	smallWriteBufPool = sync.Pool{
		New: func() any {
			b := make([]byte, stackWriteBufSize)
			return &b
		},
	}
	streamWriteBufPool = sync.Pool{
		New: func() any {
			b := make([]byte, streamWriteBufSize)
			return &b
		},
	}
)

func encodeWordsLE64(dst []byte, words []big.Word) int {
	n := len(words)
	if n == 0 {
		return 0
	}
	_ = dst[n*8-1]
	i := 0
	pos := 0
	for ; i+3 < n; i += 4 {
		binary.LittleEndian.PutUint64(dst[pos:pos+8], uint64(words[i]))
		binary.LittleEndian.PutUint64(dst[pos+8:pos+16], uint64(words[i+1]))
		binary.LittleEndian.PutUint64(dst[pos+16:pos+24], uint64(words[i+2]))
		binary.LittleEndian.PutUint64(dst[pos+24:pos+32], uint64(words[i+3]))
		pos += 32
	}
	for ; i < n; i++ {
		binary.LittleEndian.PutUint64(dst[pos:pos+8], uint64(words[i]))
		pos += 8
	}
	return pos
}

func streamBigIntLimbs(w io.Writer, words []big.Word) error {
	if len(words) == 0 {
		return nil
	}
	if len(words) <= stackWriteBufWords {
		bp := smallWriteBufPool.Get().(*[]byte)
		buf := *bp
		defer smallWriteBufPool.Put(bp)
		written := encodeWordsLE64(buf, words)
		_, err := w.Write(buf[:written])
		return err
	}
	bp := streamWriteBufPool.Get().(*[]byte)
	buf := *bp
	defer streamWriteBufPool.Put(bp)
	for offset := 0; offset < len(words); offset += streamWriteBufWords {
		end := min(offset+streamWriteBufWords, len(words))
		written := encodeWordsLE64(buf, words[offset:end])
		if _, err := w.Write(buf[:written]); err != nil {
			return err
		}
	}
	return nil
}

func (sw *StreamWriter) writeWordsBuffered(words []big.Word) error {
	for offset := 0; offset < len(words); offset += streamBatchWords {
		end := min(offset+streamBatchWords, len(words))
		written := encodeWordsLE64(sw.buf[:], words[offset:end])
		if _, err := sw.bw.Write(sw.buf[:written]); err != nil {
			return err
		}
	}
	return nil
}

func makeWordsBuffer(count uint64) []big.Word {
	if count == 0 {
		return nil
	}
	return make([]big.Word, 0, min(count, maxPreallocLimbs))
}

func appendLimbsAsWords(words []big.Word, raw []byte, batch int) (out []big.Word, topLimb uint64) {
	if batch <= 0 {
		return words, 0
	}
	oldLen := len(words)
	out = slices.Grow(words, batch)[:oldLen+batch]
	dst := out[oldLen:]
	_ = raw[batch*8-1]
	_ = dst[batch-1]
	i := 0
	pos := 0
	for ; i+3 < batch; i += 4 {
		dst[i] = big.Word(binary.LittleEndian.Uint64(raw[pos : pos+8]))
		dst[i+1] = big.Word(binary.LittleEndian.Uint64(raw[pos+8 : pos+16]))
		dst[i+2] = big.Word(binary.LittleEndian.Uint64(raw[pos+16 : pos+24]))
		dst[i+3] = big.Word(binary.LittleEndian.Uint64(raw[pos+24 : pos+32]))
		pos += 32
	}
	for ; i < batch; i++ {
		dst[i] = big.Word(binary.LittleEndian.Uint64(raw[pos : pos+8]))
		pos += 8
	}
	return out, uint64(dst[batch-1])
}

func finalizeBigIntWords(words []big.Word) *big.Int {
	if len(words) == 0 {
		return new(big.Int)
	}
	return new(big.Int).SetBits(words)
}

func wordsLimbCount(words []big.Word) int {
	return len(words)
}

func wordLimbAt(words []big.Word, limbIdx int) uint64 {
	return uint64(words[limbIdx])
}

func reduceWordsSinglePrime(words []big.Word, st *primeModState) uint64 {
	if st.fastMont63 {
		return reduceWords64Mont63(words, st)
	}
	var acc uint64
	for i := len(words) - 1; i >= 0; i-- {
		_, acc = bits.Div64(acc, uint64(words[i]), st.p)
	}
	return acc
}
