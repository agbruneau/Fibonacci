package oracle

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/big"
	"slices"
)

const (
	// ChallengePrimeCount is the number of 64-bit challenge primes drawn per session.
	ChallengePrimeCount = 8
	// MinChallengePrime is the inclusive lower bound 2^62 of challenge primes.
	MinChallengePrime uint64 = 1 << 62
	// MaxChallengePrimeExclusive is the exclusive upper bound 2^63 of challenge primes.
	MaxChallengePrimeExclusive uint64 = 1 << 63
	// InternalCheckPrime is 2^61 - 1, used by worker doubling self-checks.
	InternalCheckPrime uint64 = (1 << 61) - 1
)

// ForbiddenPrimes lists the exact 36 primes excluded from CHALLENGE draws (PRD 4.3):
// 2 CUDA NTT 64-bit primes, 1 internal doubling check prime (2^61-1), and
// 33 FLINT fft_small primes < 2^50.
var ForbiddenPrimes = [36]uint64{
	18446744069414584321, // p1 = 2^64 - 2^32 + 1
	18446744056529682433, // p2 = 2^64 - 2^34 + 1
	2305843009213693951,  // p_int = 2^61 - 1
	6597069766657,
	39582418599937,
	46179488366593,
	50577534877697,
	79164837199873,
	96757023244289,
	171523813933057,
	215504279044097,
	217703302299649,
	255086697644033,
	263882790666241,
	310062279032833,
	321057395310593,
	340848604610561,
	409018325532673,
	420013441810433,
	435406604599297,
	448600744132609,
	474989023199233,
	505775348776961,
	560750930165761,
	600333348765697,
	659706976665601,
	699289395265537,
	815837627809793,
	837827860365313,
	864216139431937,
	868614185943041,
	910395627798529,
	1013749720809473,
	1022545813831681,
	1086317488242689,
	1108307720798209,
}

// IsForbiddenPrime reports whether p is in ForbiddenPrimes.
func IsForbiddenPrime(p uint64) bool {
	return slices.Contains(ForbiddenPrimes[:], p)
}

// smallOddPrimes is used as a fast zero-allocation pre-filter before big.Int.ProbablyPrime(0).
// Every candidate in [2^62, 2^63) is strictly greater than 53, so rejecting multiples preserves
// exact uniform rejection sampling over primes in [2^62, 2^63).
var smallOddPrimes = [...]uint64{3, 5, 7, 11, 13, 17, 19, 23, 29, 31, 37, 41, 43, 47, 53}

func hasSmallPrimeFactor(p uint64) bool {
	for _, sp := range smallOddPrimes {
		if p%sp == 0 {
			return true
		}
	}
	return false
}

// ValidateChallengePrime checks that p lies in [2^62, 2^63), is outside ForbiddenPrimes,
// and is deterministically prime (ProbablyPrime(0) is exact below 2^64).
func ValidateChallengePrime(p uint64) bool {
	if p < MinChallengePrime || p >= MaxChallengePrimeExclusive || p&1 == 0 || hasSmallPrimeFactor(p) || IsForbiddenPrime(p) {
		return false
	}
	return new(big.Int).SetUint64(p).ProbablyPrime(0)
}

// DrawChallengePrimes samples 8 distinct primes uniformly from [2^62, 2^63) outside
// ForbiddenPrimes via rejection sampling over rng (defaults to crypto/rand.Reader).
func DrawChallengePrimes(rng io.Reader) ([ChallengePrimeCount]uint64, error) {
	var out [ChallengePrimeCount]uint64
	useBatchedRand := false
	switch rng {
	case nil:
		rng = rand.Reader
		useBatchedRand = true
	case rand.Reader:
		useBatchedRand = true
	}

	var (
		batch    [512]byte
		batchPos = len(batch)
		single   [8]byte
		cand     = new(big.Int)
		count    = 0
	)
	const maxAttempts = 100_000

	for attempts := 0; count < ChallengePrimeCount && attempts < maxAttempts; attempts++ {
		raw, err := nextRandomUint64(rng, useBatchedRand, &batch, &batchPos, &single)
		if err != nil {
			return out, fmt.Errorf("read random bytes for challenge prime: %w", err)
		}
		// Map uniformly onto odd integers in [2^62, 2^63).
		p := MinChallengePrime | (raw & (MinChallengePrime - 1)) | 1
		if hasSmallPrimeFactor(p) || IsForbiddenPrime(p) || containsPrime(out[:count], p) {
			continue
		}
		cand.SetUint64(p)
		if !cand.ProbablyPrime(0) {
			continue
		}
		out[count] = p
		count++
	}
	if count < ChallengePrimeCount {
		return out, errors.New("exhausted rejection sampling attempts drawing challenge primes")
	}
	return out, nil
}

func nextRandomUint64(rng io.Reader, batched bool, batch *[512]byte, batchPos *int, single *[8]byte) (uint64, error) {
	if !batched {
		if _, err := io.ReadFull(rng, single[:]); err != nil {
			return 0, err
		}
		return binary.BigEndian.Uint64(single[:]), nil
	}
	if *batchPos+8 > len(batch) {
		if _, err := io.ReadFull(rng, batch[:]); err != nil {
			return 0, err
		}
		*batchPos = 0
	}
	v := binary.BigEndian.Uint64(batch[*batchPos : *batchPos+8])
	*batchPos += 8
	return v, nil
}

func containsPrime(slice []uint64, p uint64) bool {
	return slices.Contains(slice, p)
}
