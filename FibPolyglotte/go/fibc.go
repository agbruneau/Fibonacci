// Encodage et décodage du format binaire canonique « FIBC » v1 (little-endian, streaming sans allocation par terme).
package fib

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"math/bits"
)

const (
	// FIBCVersion est la version courante du format binaire canonique « FIBC ».
	FIBCVersion uint32 = 1
	// FIBCHeaderSize est la taille fixe de l'en-tête « FIBC » v1 en octets (4 magic + 4 version + 8 n + 8 bitlen).
	FIBCHeaderSize = 24
	// FIBCMaxBitLen borne bitlen à 2^61 bits pour empêcher tout débordement uint64 sur 24 + 8*L (ARC-03).
	FIBCMaxBitLen uint64 = 1 << 61
	// fibcStackCap permet d'encoder sans allocation sur la pile les termes jusqu'à 509 limbes (32 576 bits, ~F(46 900)).
	fibcStackCap = 4096
	// fibcStreamChunk est la taille de bloc utilisée pour streamer un très grand terme isolé directement vers io.Writer.
	fibcStreamChunk = 64 << 10
	// fibcReadChunkLimbs borne chaque bloc de lecture incrémentale (8 192 limbes = 64 Kio) pour empêcher toute pré-allocation OOM sur en-tête non fiable.
	fibcReadChunkLimbs = 8192
)

// FIBCFrame représente une trame « FIBC » v1 décodée (limbes uint64 normalisés, poids faible d'abord).
type FIBCFrame struct {
	N      uint64
	BitLen uint64
	Limbs  []uint64
}

// BigInt convertit la trame binaire en *big.Int en O(N) via SetBits (portable 32 et 64 bits).
func (f FIBCFrame) BigInt() *big.Int {
	if f.BitLen == 0 || len(f.Limbs) == 0 {
		return new(big.Int)
	}
	if bits.UintSize == 64 {
		words := make([]big.Word, len(f.Limbs))
		for i, v := range f.Limbs {
			words[i] = big.Word(v)
		}
		return new(big.Int).SetBits(words)
	}
	words := make([]big.Word, 0, len(f.Limbs)*2)
	for _, v := range f.Limbs {
		words = append(words, big.Word(v&0xFFFFFFFF), big.Word(v>>32))
	}
	for len(words) > 0 && words[len(words)-1] == 0 {
		words = words[:len(words)-1]
	}
	return new(big.Int).SetBits(words)
}

// BitLenWords rend la longueur en bits exacte d'un entier représenté en limbes uint64 (poids faible d'abord).
func BitLenWords(words []uint64) uint64 {
	n := len(words)
	for n > 0 && words[n-1] == 0 {
		n--
	}
	if n == 0 {
		return 0
	}
	return uint64(n-1)*64 + uint64(bits.Len64(words[n-1]))
}

func putFIBCHeader(dst []byte, n, bitLen uint64) {
	dst[0] = 'F'
	dst[1] = 'I'
	dst[2] = 'B'
	dst[3] = 'C'
	binary.LittleEndian.PutUint32(dst[4:8], FIBCVersion)
	binary.LittleEndian.PutUint64(dst[8:16], n)
	binary.LittleEndian.PutUint64(dst[16:24], bitLen)
}

// WriteFIBCWords écrit une trame « FIBC » v1 directement depuis une tranche de limbes uint64 (0 allocation par terme sur flux tamponné ou <= 32 576 bits).
func WriteFIBCWords(w io.Writer, n uint64, words []uint64, bitLen uint64) error {
	if (n == 0) != (bitLen == 0) {
		return fmt.Errorf("fibc: invariant bitlen==0 ssi n==0 viole (n=%d, bitlen=%d)", n, bitLen)
	}
	if bitLen > FIBCMaxBitLen {
		return fmt.Errorf("fibc: bitLen hors limite : %d", bitLen)
	}
	var limbCount int
	if bitLen > 0 {
		limbCountU := (bitLen-1)/64 + 1
		if limbCountU > uint64(len(words)) {
			return fmt.Errorf("fibc: bitLen %d depasse les limbes fournis (%d)", bitLen, len(words))
		}
		limbCount = int(limbCountU)
		words = words[:limbCount]
		top := words[limbCount-1]
		if top == 0 || uint64(limbCount-1)*64+uint64(bits.Len64(top)) != bitLen {
			return fmt.Errorf("fibc: bitLen %d incoherent avec le limbe de tete pour n=%d", bitLen, n)
		}
	} else {
		words = nil
	}

	if FIBCHeaderSize+limbCount*8 <= fibcStackCap {
		var stack [fibcStackCap]byte
		putFIBCHeader(stack[:FIBCHeaderSize], n, bitLen)
		pos := FIBCHeaderSize
		for _, limb := range words {
			binary.LittleEndian.PutUint64(stack[pos:pos+8], limb)
			pos += 8
		}
		_, err := w.Write(stack[:pos])
		return err
	}

	var buf []byte
	var stack [fibcStackCap]byte
	if _, isBuffered := w.(*bufio.Writer); isBuffered {
		buf = stack[:]
	} else {
		buf = make([]byte, fibcStreamChunk)
	}
	putFIBCHeader(buf[:FIBCHeaderSize], n, bitLen)
	pos := FIBCHeaderSize
	for _, limb := range words {
		if pos+8 > len(buf) {
			if _, err := w.Write(buf[:pos]); err != nil {
				return err
			}
			pos = 0
		}
		binary.LittleEndian.PutUint64(buf[pos:pos+8], limb)
		pos += 8
	}
	if pos > 0 {
		if _, err := w.Write(buf[:pos]); err != nil {
			return err
		}
	}
	return nil
}

// WriteFIBCBig écrit une trame « FIBC » v1 directement depuis *big.Int via x.Bits() sans copie intermédiaire du grand entier.
func WriteFIBCBig(w io.Writer, n uint64, x *big.Int) error {
	if x != nil && x.Sign() < 0 {
		return errors.New("fibc: valeur negative non supportee")
	}
	if x == nil || x.Sign() == 0 {
		if n != 0 {
			return fmt.Errorf("fibc: invariant bitlen==0 ssi n==0 viole (n=%d, bitlen=0)", n)
		}
		var hdr [FIBCHeaderSize]byte
		putFIBCHeader(hdr[:], 0, 0)
		_, err := w.Write(hdr[:])
		return err
	}
	bitLen := uint64(x.BitLen())
	if n == 0 {
		return fmt.Errorf("fibc: invariant bitlen==0 ssi n==0 viole (n=0, bitlen=%d)", bitLen)
	}
	if bitLen > FIBCMaxBitLen {
		return fmt.Errorf("fibc: bitLen hors limite : %d", bitLen)
	}
	raw := x.Bits()
	limbCount := int((bitLen-1)/64 + 1)

	writeLimb := func(dst []byte, i int) {
		var limb uint64
		if bits.UintSize == 64 {
			limb = uint64(raw[i])
		} else {
			lo := uint64(raw[2*i])
			var hi uint64
			if 2*i+1 < len(raw) {
				hi = uint64(raw[2*i+1])
			}
			limb = lo | (hi << 32)
		}
		binary.LittleEndian.PutUint64(dst, limb)
	}

	if FIBCHeaderSize+limbCount*8 <= fibcStackCap {
		var stack [fibcStackCap]byte
		putFIBCHeader(stack[:FIBCHeaderSize], n, bitLen)
		pos := FIBCHeaderSize
		for i := range limbCount {
			writeLimb(stack[pos:pos+8], i)
			pos += 8
		}
		_, err := w.Write(stack[:pos])
		return err
	}

	var buf []byte
	var stack [fibcStackCap]byte
	if _, isBuffered := w.(*bufio.Writer); isBuffered {
		buf = stack[:]
	} else {
		buf = make([]byte, fibcStreamChunk)
	}
	putFIBCHeader(buf[:FIBCHeaderSize], n, bitLen)
	pos := FIBCHeaderSize
	for i := range limbCount {
		if pos+8 > len(buf) {
			if _, err := w.Write(buf[:pos]); err != nil {
				return err
			}
			pos = 0
		}
		writeLimb(buf[pos:pos+8], i)
		pos += 8
	}
	if pos > 0 {
		if _, err := w.Write(buf[:pos]); err != nil {
			return err
		}
	}
	return nil
}

// ReadFIBCFrame lit une seule trame « FIBC » v1 depuis r en flux O(1) (lecture incrémentale par blocs bornés
// sans pré-allocation sur en-tête non fiable) et valide tous les invariants canoniques. Rend io.EOF sur fin propre avant en-tête.
func ReadFIBCFrame(r io.Reader) (FIBCFrame, error) {
	var hdr [FIBCHeaderSize]byte
	_, err := io.ReadFull(r, hdr[:])
	if err == io.EOF {
		return FIBCFrame{}, io.EOF
	}
	if err != nil {
		return FIBCFrame{}, fmt.Errorf("fibc: en-tete tronque : %w", err)
	}
	if hdr[0] != 'F' || hdr[1] != 'I' || hdr[2] != 'B' || hdr[3] != 'C' {
		return FIBCFrame{}, fmt.Errorf("fibc: magic invalide : %q", hdr[:4])
	}
	if ver := binary.LittleEndian.Uint32(hdr[4:8]); ver != FIBCVersion {
		return FIBCFrame{}, fmt.Errorf("fibc: version inconnue : %d", ver)
	}
	n := binary.LittleEndian.Uint64(hdr[8:16])
	bitLen := binary.LittleEndian.Uint64(hdr[16:24])
	if (n == 0) != (bitLen == 0) {
		return FIBCFrame{}, fmt.Errorf("fibc: invariant bitlen==0 ssi n==0 viole (n=%d, bitlen=%d)", n, bitLen)
	}
	if bitLen > FIBCMaxBitLen {
		return FIBCFrame{}, fmt.Errorf("fibc: bitLen hors limite : %d", bitLen)
	}
	if bitLen == 0 {
		return FIBCFrame{N: 0, BitLen: 0}, nil
	}
	limbCountU := (bitLen-1)/64 + 1
	if limbCountU > uint64(math.MaxInt/8) {
		return FIBCFrame{}, fmt.Errorf("fibc: bitLen hors capacite : %d", bitLen)
	}
	limbCount := int(limbCountU)
	limbs := make([]uint64, 0, min(limbCount, fibcReadChunkLimbs))
	var chunk [fibcReadChunkLimbs * 8]byte
	for len(limbs) < limbCount {
		take := min(limbCount-len(limbs), fibcReadChunkLimbs)
		if _, err := io.ReadFull(r, chunk[:take*8]); err != nil {
			if errors.Is(err, io.EOF) {
				err = io.ErrUnexpectedEOF
			}
			return FIBCFrame{}, fmt.Errorf("fibc: payload tronque pour n=%d : %w", n, err)
		}
		for i := range take {
			limbs = append(limbs, binary.LittleEndian.Uint64(chunk[i*8:i*8+8]))
		}
	}
	top := limbs[limbCount-1]
	if top == 0 || uint64(limbCount-1)*64+uint64(bits.Len64(top)) != bitLen {
		return FIBCFrame{}, fmt.Errorf("fibc: bitLen %d incoherent avec le limbe de tete pour n=%d", bitLen, n)
	}
	return FIBCFrame{N: n, BitLen: bitLen, Limbs: limbs}, nil
}

// DecodeFIBCStream lit toutes les trames « FIBC » v1 concaténées depuis r jusqu'à io.EOF et valide chaque en-tête et normalisation.
func DecodeFIBCStream(r io.Reader) ([]FIBCFrame, error) {
	var frames []FIBCFrame
	for {
		frame, err := ReadFIBCFrame(r)
		if errors.Is(err, io.EOF) {
			return frames, nil
		}
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
}
