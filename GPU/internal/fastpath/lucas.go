package fastpath

import (
	"context"
	"fmt"
	"io"
	"math/big"
	"time"

	"github.com/agbruneau/Fib/GPU/internal/fibc"
	"github.com/agbruneau/Fib/GPU/internal/oracle"
)

type frameArtifacts struct {
	bitlen   uint64
	limbs    uint64
	frameSHA string
	boundSHA string
	lowLimbs []uint64
	topLimbs []uint64
	sci      string
}

func computeLucasOrPairSingle(
	ctx context.Context,
	n, estRAM uint64,
	start time.Time,
	opts Options,
) (*Result, error) {
	if n <= r0LucasMaxIndex {
		return computeR0LucasOrPair(n, estRAM, start, opts)
	}
	return computeR1LucasOrPair(ctx, n, estRAM, start, opts)
}

func computeR0LucasOrPair(n, estRAM uint64, start time.Time, opts Options) (*Result, error) {
	k := n / 2
	fk, fk1 := fibPairUint64(k)
	cassiniOK := checkCassiniModM1Uint64(k, fk, fk1)

	ln := lucasUint64(n)
	lucasLimbs := []uint64{ln}
	lucasBitlen := oracle.ExactBitlenLucas(n)
	if opts.Sequence == "lucas" {
		return buildSealedLucasResult(n, "R0", lucasBitlen, lucasLimbs, cassiniOK, estRAM, start, opts)
	}

	var fibLimbs []uint64
	var fibBitlen uint64
	if n > 0 {
		fibLimbs = []uint64{fibUint64(n)}
		fibBitlen = oracle.ExactBitlen(n)
	} else {
		fibLimbs = []uint64{}
	}
	return buildSealedPairResult(n, "R0", fibBitlen, fibLimbs, lucasBitlen, lucasLimbs, cassiniOK, estRAM, start, opts)
}

func computeR1LucasOrPair(
	ctx context.Context,
	n, estRAM uint64,
	start time.Time,
	opts Options,
) (*Result, error) {
	k := n / 2
	fk, fk1, err := computePairTakahashiV3(ctx, k, start, opts.OnProgress)
	if err != nil {
		return nil, err
	}
	cassiniOK := verifyPairCassiniModM1(k, fk, fk1)

	if opts.Sequence == "lucas" {
		ln := computeLucasFinalFromPair(n, k, fk, fk1)
		return buildSealedLucasResult(n, "R1", oracle.ExactBitlenLucas(n), bigIntToLimbs(ln), cassiniOK, estRAM, start, opts)
	}

	fn, ln := computePairFinalFromPair(n, k, fk, fk1)
	return buildSealedPairResult(n, "R1", oracle.ExactBitlen(n), bigIntToLimbs(fn),
		oracle.ExactBitlenLucas(n), bigIntToLimbs(ln), cassiniOK, estRAM, start, opts)
}

func computeLucasFinalFromPair(n, k uint64, fk, fk1 *big.Int) *big.Int {
	lk := new(big.Int).Lsh(fk1, 1)
	lk.Sub(lk, fk)
	if n&1 == 0 {
		ln := new(big.Int).Mul(lk, lk)
		adjustSmallSigned(ln, k, 2)
		return ln
	}
	lk1 := new(big.Int).Lsh(fk, 1)
	lk1.Add(lk1, fk1)
	ln := new(big.Int).Mul(lk, lk1)
	adjustSmallSigned(ln, k, 1)
	return ln
}

func computePairFinalFromPair(n, k uint64, fk, fk1 *big.Int) (fn, ln *big.Int) {
	lk := new(big.Int).Lsh(fk1, 1)
	lk.Sub(lk, fk)
	if n&1 == 0 {
		fn = new(big.Int).Mul(fk, lk)
		ln = new(big.Int).Mul(lk, lk)
		adjustSmallSigned(ln, k, 2)
		return fn, ln
	}
	lk1 := new(big.Int).Lsh(fk, 1)
	lk1.Add(lk1, fk1)
	fn = new(big.Int).Mul(fk1, lk)
	ln = new(big.Int).Mul(lk, lk1)
	adjustSmallSigned(fn, k, 1)
	adjustSmallSigned(ln, k, 1)
	return fn, ln
}

func adjustSmallSigned(dst *big.Int, k uint64, imm int64) {
	delta := big.NewInt(imm)
	if k&1 == 0 {
		dst.Sub(dst, delta)
	} else {
		dst.Add(dst, delta)
	}
}

func encodeFrameArtifacts(
	writer io.Writer,
	n, bitlen uint64,
	limbs []uint64,
	isLucas bool,
	sciPrecision int,
) (frameArtifacts, error) {
	if writer == nil {
		writer = io.Discard
	}
	var (
		frameSHA string
		err      error
	)
	if isLucas {
		frameSHA, err = fibc.WriteLucasFrame(writer, n, bitlen, limbs)
	} else {
		frameSHA, err = fibc.WriteFrame(writer, n, bitlen, limbs)
	}
	if err != nil {
		return frameArtifacts{}, err
	}
	lowLimbs, topLimbs := extractBoundaryLimbs(limbs)
	limbCount := uint64(len(limbs))
	var boundSHA string
	if isLucas {
		boundSHA = fibc.LucasBoundarySHA256(n, bitlen, limbCount, lowLimbs, topLimbs)
	} else {
		boundSHA = fibc.BoundarySHA256(n, bitlen, limbCount, lowLimbs, topLimbs)
	}
	sci, err := fibc.FormatScientificFromLimbs(bitlen, limbs, sciPrecision)
	if err != nil {
		return frameArtifacts{}, err
	}
	return frameArtifacts{
		bitlen:   bitlen,
		limbs:    limbCount,
		frameSHA: frameSHA,
		boundSHA: boundSHA,
		lowLimbs: lowLimbs,
		topLimbs: topLimbs,
		sci:      sci,
	}, nil
}

func buildSealedLucasResult(
	n uint64,
	regime string,
	bitlen uint64,
	limbs []uint64,
	cassiniOK bool,
	estRAM uint64,
	start time.Time,
	opts Options,
) (*Result, error) {
	art, err := encodeFrameArtifacts(opts.WriteFIBC, n, bitlen, limbs, true, opts.SciPrecision)
	if err != nil {
		return nil, err
	}
	stepModOK := checkLucasStepWitnesses(n, limbs)
	primes, err := oracle.DrawChallengePrimes(opts.ChallengePrimes)
	if err != nil {
		return nil, err
	}
	residues, err := computeAndVerifyLucasResidues(n, limbs, primes)
	if err != nil {
		return nil, err
	}
	elapsedMS := durationToUint64MS(time.Since(start))
	cert := makeLucasV12Cert(n, regime, art, cassiniOK, stepModOK, primes, residues, opts, estRAM, elapsedMS)
	if err := oracle.SealCert(&cert); err != nil {
		return nil, err
	}
	emitInprocCertProgress(opts.OnProgress, start)
	return &Result{
		N:                   n,
		Sequence:            "lucas",
		Regime:              regime,
		LucasBitlen:         art.bitlen,
		LucasLimbs:          art.limbs,
		LUCCSHA256:          art.frameSHA,
		LucasBoundarySHA256: art.boundSHA,
		LucasSci:            art.sci,
		ElapsedMS:           elapsedMS,
		RAMPeakBytes:        estRAM,
		Certificate:         cert,
	}, nil
}

func buildSealedPairResult(
	n uint64,
	regime string,
	fibBitlen uint64,
	fibLimbs []uint64,
	lucasBitlen uint64,
	lucasLimbs []uint64,
	cassiniOK bool,
	estRAM uint64,
	start time.Time,
	opts Options,
) (*Result, error) {
	fibArt, err := encodeFrameArtifacts(opts.WriteFIBC, n, fibBitlen, fibLimbs, false, opts.SciPrecision)
	if err != nil {
		return nil, err
	}
	lucasArt, err := encodeFrameArtifacts(opts.WriteFIBC, n, lucasBitlen, lucasLimbs, true, opts.SciPrecision)
	if err != nil {
		return nil, err
	}
	fibModOK := checkStepWitnesses(n, fibLimbs)
	lucasModOK := checkLucasStepWitnesses(n, lucasLimbs)
	primes, err := oracle.DrawChallengePrimes(opts.ChallengePrimes)
	if err != nil {
		return nil, err
	}
	fibRes, lucasRes, err := computeAndVerifyPairResidues(n, fibLimbs, lucasLimbs, primes)
	if err != nil {
		return nil, err
	}
	elapsedMS := durationToUint64MS(time.Since(start))
	cert := makePairV12Cert(n, regime, fibArt, lucasArt, cassiniOK, fibModOK, lucasModOK, primes, fibRes, lucasRes, opts, estRAM, elapsedMS)
	if err := oracle.SealCert(&cert); err != nil {
		return nil, err
	}
	emitInprocCertProgress(opts.OnProgress, start)
	return &Result{
		N:                   n,
		Sequence:            "pair",
		Regime:              regime,
		Bitlen:              fibArt.bitlen,
		Limbs:               fibArt.limbs,
		FIBCSHA256:          fibArt.frameSHA,
		BoundarySHA256:      fibArt.boundSHA,
		Sci:                 fibArt.sci,
		LucasBitlen:         lucasArt.bitlen,
		LucasLimbs:          lucasArt.limbs,
		LUCCSHA256:          lucasArt.frameSHA,
		LucasBoundarySHA256: lucasArt.boundSHA,
		LucasSci:            lucasArt.sci,
		ElapsedMS:           elapsedMS,
		RAMPeakBytes:        estRAM,
		Certificate:         cert,
	}, nil
}

func makeLucasV12Cert(
	n uint64,
	regime string,
	art frameArtifacts,
	cassiniOK, stepModOK bool,
	primes, residues []uint64,
	opts Options,
	estRAM, elapsedMS uint64,
) oracle.TitanCertificate {
	lucasIDOK := stepModOK
	cert := oracle.TitanCertificate{
		CertVersion:         oracle.CertVersionV12,
		ProtocolVersion:     oracle.ProtocolVersion,
		Engine:              "inproc",
		Regime:              regime,
		Sequence:            "lucas",
		N:                   n,
		SciPrecision:        opts.SciPrecision,
		ParentCassiniOK:     cassiniOK,
		StepModOK:           stepModOK,
		ChallengePrimes:     primes,
		LucasBitlen:         art.bitlen,
		LucasLimbs:          art.limbs,
		LUCCSHA256:          art.frameSHA,
		LucasBoundarySHA256: art.boundSHA,
		LucasLowLimbs:       art.lowLimbs,
		LucasTopLimbs:       art.topLimbs,
		LucasSci:            art.sci,
		LucasResidues:       residues,
		LucasIdentityOK:     &lucasIDOK,
	}
	attachV11Telemetry(&cert, opts.EmitV11Stats, estRAM, elapsedMS)
	return cert
}

func makePairV12Cert(
	n uint64,
	regime string,
	fibArt, lucasArt frameArtifacts,
	cassiniOK, fibModOK, lucasModOK bool,
	primes, fibRes, lucasRes []uint64,
	opts Options,
	estRAM, elapsedMS uint64,
) oracle.TitanCertificate {
	lucasIDOK := lucasModOK
	cert := oracle.TitanCertificate{
		CertVersion:         oracle.CertVersionV12,
		ProtocolVersion:     oracle.ProtocolVersion,
		Engine:              "inproc",
		Regime:              regime,
		Sequence:            "pair",
		N:                   n,
		Bitlen:              fibArt.bitlen,
		Limbs:               fibArt.limbs,
		FIBCSHA256:          fibArt.frameSHA,
		BoundarySHA256:      fibArt.boundSHA,
		LowLimbs:            fibArt.lowLimbs,
		TopLimbs:            fibArt.topLimbs,
		Sci:                 fibArt.sci,
		SciPrecision:        opts.SciPrecision,
		ParentCassiniOK:     cassiniOK,
		StepModOK:           fibModOK && lucasModOK,
		ChallengePrimes:     primes,
		Residues:            fibRes,
		LucasBitlen:         lucasArt.bitlen,
		LucasLimbs:          lucasArt.limbs,
		LUCCSHA256:          lucasArt.frameSHA,
		LucasBoundarySHA256: lucasArt.boundSHA,
		LucasLowLimbs:       lucasArt.lowLimbs,
		LucasTopLimbs:       lucasArt.topLimbs,
		LucasSci:            lucasArt.sci,
		LucasResidues:       lucasRes,
		LucasIdentityOK:     &lucasIDOK,
	}
	attachV11Telemetry(&cert, opts.EmitV11Stats, estRAM, elapsedMS)
	return cert
}

func emitInprocCertProgress(onProgress func(phase string, step, total, elapsedMS uint64), start time.Time) {
	if onProgress != nil {
		onProgress("inproc_cert", 1, 1, durationToUint64MS(time.Since(start)))
	}
}

func attachV11Telemetry(cert *oracle.TitanCertificate, _ bool, estRAM, elapsedMS uint64) {
	var zeroDisk uint64
	var zeroCU uint64
	ramPeak := estRAM
	el := elapsedMS
	cert.PeakDiskBytes = &zeroDisk
	cert.RAMPeakBytes = &ramPeak
	cert.ElapsedMS = &el
	cert.LocalCUCost = &zeroCU
}

func lucasUint64(n uint64) uint64 {
	if n == 0 {
		return 2
	}
	if n == 1 {
		return 1
	}
	var a, b uint64 = 2, 1
	for i := uint64(2); i <= n; i++ {
		a, b = b, a+b
	}
	return b
}

func checkLucasStepWitnesses(n uint64, limbs []uint64) bool {
	m1 := oracle.StepWitnessPrimeM1
	m2 := oracle.StepWitnessPrimeM2
	gotM1 := reduceLimbsMod64(limbs, m1)
	gotM2 := reduceLimbsMod64(limbs, m2)
	wantL1 := oracle.FastDoublingLucasModUint64(n, m1)
	wantL2 := oracle.FastDoublingLucasModUint64(n, m2)
	wantF1, _ := oracle.FastDoublingModUint64(n, m1)
	wantF2, _ := oracle.FastDoublingModUint64(n, m2)
	return gotM1 == wantL1 && gotM2 == wantL2 &&
		oracle.CheckPellIdentityMod(n, wantF1, gotM1, m1) &&
		oracle.CheckPellIdentityMod(n, wantF2, gotM2, m2)
}

func computeAndVerifyLucasResidues(n uint64, limbs, primes []uint64) ([]uint64, error) {
	residues := make([]uint64, len(primes))
	for i, p := range primes {
		got := reduceLimbsMod64(limbs, p)
		want := oracle.FastDoublingLucasModUint64(n, p)
		wantF, _ := oracle.FastDoublingModUint64(n, p)
		if got != want || !oracle.CheckPellIdentityMod(n, wantF, got, p) {
			return nil, fmt.Errorf("fastpath: internal Lucas modular verification mismatch at prime index %d", i)
		}
		residues[i] = got
	}
	return residues, nil
}

func computeAndVerifyPairResidues(n uint64, fibLimbs, lucasLimbs, primes []uint64) (fibRes, lucasRes []uint64, err error) {
	fibRes = make([]uint64, len(primes))
	lucasRes = make([]uint64, len(primes))
	for i, p := range primes {
		gotF := reduceLimbsMod64(fibLimbs, p)
		gotL := reduceLimbsMod64(lucasLimbs, p)
		wantF, _ := oracle.FastDoublingModUint64(n, p)
		wantL := oracle.FastDoublingLucasModUint64(n, p)
		if gotF != wantF || gotL != wantL || !oracle.CheckPellIdentityMod(n, gotF, gotL, p) {
			return nil, nil, fmt.Errorf("fastpath: internal pair modular verification mismatch at prime index %d", i)
		}
		fibRes[i] = gotF
		lucasRes[i] = gotL
	}
	return fibRes, lucasRes, nil
}
