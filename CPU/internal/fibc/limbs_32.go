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

func appendLimbsAsWords(words []big.Word, raw []byte, batch uint64) (out []big.Word, topLimb uint64) {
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
