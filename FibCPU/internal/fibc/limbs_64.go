//go:build !386 && !arm && !mips && !mipsle

package fibc

import (
	"encoding/binary"
	"io"
	"math/big"
)

const (
	streamWriteBufSize  = 256 * 1024
	streamWriteBufWords = streamWriteBufSize / 8
	maxPreallocLimbs    = 65536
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
	buf := make([]byte, streamWriteBufSize)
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

func appendLimbsAsWords(words []big.Word, raw []byte, batch uint64) (out []big.Word, topLimb uint64) {
	out = words
	for i := range batch {
		limb := binary.LittleEndian.Uint64(raw[i*8 : (i+1)*8])
		out = append(out, big.Word(limb))
		topLimb = limb
	}
	return out, topLimb
}

func finalizeBigIntWords(words []big.Word) *big.Int {
	if len(words) == 0 {
		return new(big.Int)
	}
	return new(big.Int).SetBits(words)
}
