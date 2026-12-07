//go:build !386 && !arm && !mips && !mipsle

package fibc

import (
	"encoding/binary"
	"io"
	"math/big"
)

func streamBigIntLimbs(w io.Writer, words []big.Word) error {
	if len(words) == 0 {
		return nil
	}
	var buf [4096]byte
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

func bigIntFromUint64Limbs(limbs []uint64) *big.Int {
	if len(limbs) == 0 {
		return new(big.Int)
	}
	words := make([]big.Word, len(limbs))
	for i, v := range limbs {
		words[i] = big.Word(v)
	}
	return new(big.Int).SetBits(words)
}
