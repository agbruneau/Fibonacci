//go:build !386 && !arm && !mips && !mipsle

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
	for _, wd := range words {
		binary.LittleEndian.PutUint64(buf[pos:pos+8], uint64(wd))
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
	return make([]big.Word, 0, min(count, maxPreallocLimbs))
}

func appendLimbsAsWords(words []big.Word, raw []byte, batch uint64) (out []big.Word, topLimb uint64) {
	out = words
	for i := uint64(0); i < batch; i++ {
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

func extractTopLimbsFromWords(words []big.Word, maxKeep int) []uint64 {
	if len(words) == 0 {
		return nil
	}
	keep := min(len(words), maxKeep)
	start := len(words) - keep
	out := make([]uint64, keep)
	for i := 0; i < keep; i++ {
		out[i] = uint64(words[start+i])
	}
	return out
}
