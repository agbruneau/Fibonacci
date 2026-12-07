//go:build 386 || arm || mips || mipsle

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

func bigIntFromUint64Limbs(limbs []uint64) *big.Int {
	if len(limbs) == 0 {
		return new(big.Int)
	}
	words := make([]big.Word, 0, len(limbs)*2)
	for _, v := range limbs {
		words = append(words, big.Word(v), big.Word(v>>32))
	}
	for len(words) > 0 && words[len(words)-1] == 0 {
		words = words[:len(words)-1]
	}
	return new(big.Int).SetBits(words)
}
