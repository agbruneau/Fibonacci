import { describe, expect, it, vi } from 'vitest';
import {
  FIBC_HEADER_BYTES,
  MAX_FIB_INDEX,
  estimateBitlenExact,
  estimateDecimalDigits,
  estimateFibonacciMetrics,
  formatBigIntGrouped,
  formatBytes,
  formatDurationMs,
  parseIndexBigInt,
} from './bigint';

interface CrossVectorCase {
  readonly label: string;
  readonly n: bigint;
  readonly bitlen: bigint;
  readonly limbs: bigint;
  readonly fibcBytes: bigint;
  readonly decimalDigitsApprox: bigint;
}

// Reference values generated directly from Cockpit/internal/domain/index.go
// (EstimateBitlenExact, LimbsCount, EstimateFIBCBytes, EstimateDecimalDigits).
const GO_INDEX_CROSS_VECTORS: readonly CrossVectorCase[] = [
  { label: '0', n: 0n, bitlen: 0n, limbs: 0n, fibcBytes: 24n, decimalDigitsApprox: 1n },
  { label: '1', n: 1n, bitlen: 1n, limbs: 1n, fibcBytes: 32n, decimalDigitsApprox: 1n },
  { label: '2', n: 2n, bitlen: 1n, limbs: 1n, fibcBytes: 32n, decimalDigitsApprox: 1n },
  { label: '3', n: 3n, bitlen: 2n, limbs: 1n, fibcBytes: 32n, decimalDigitsApprox: 1n },
  { label: '4', n: 4n, bitlen: 2n, limbs: 1n, fibcBytes: 32n, decimalDigitsApprox: 1n },
  { label: '93', n: 93n, bitlen: 64n, limbs: 1n, fibcBytes: 32n, decimalDigitsApprox: 20n },
  { label: '94', n: 94n, bitlen: 65n, limbs: 2n, fibcBytes: 40n, decimalDigitsApprox: 20n },
  { label: '1M', n: 1_000_000n, bitlen: 694_241n, limbs: 10_848n, fibcBytes: 86_808n, decimalDigitsApprox: 208_988n },
  {
    label: '1B',
    n: 1_000_000_000n,
    bitlen: 694_241_913n,
    limbs: 10_847_530n,
    fibcBytes: 86_780_264n,
    decimalDigitsApprox: 208_987_641n,
  },
  {
    label: '10B',
    n: 10_000_000_000n,
    bitlen: 6_942_419_136n,
    limbs: 108_475_299n,
    fibcBytes: 867_802_416n,
    decimalDigitsApprox: 2_089_876_403n,
  },
  {
    label: '100B',
    n: 100_000_000_000n,
    bitlen: 69_424_191_362n,
    limbs: 1_084_752_991n,
    fibcBytes: 8_678_023_952n,
    decimalDigitsApprox: 20_898_764_025n,
  },
  {
    label: '500B',
    n: 500_000_000_000n,
    bitlen: 347_120_956_815n,
    limbs: 5_423_764_951n,
    fibcBytes: 43_390_119_632n,
    decimalDigitsApprox: 104_493_820_125n,
  },
  {
    label: '1T',
    n: 1_000_000_000_000n,
    bitlen: 694_241_913_630n,
    limbs: 10_847_529_901n,
    fibcBytes: 86_780_239_232n,
    decimalDigitsApprox: 208_987_640_250n,
  },
  {
    label: '2T',
    n: 2_000_000_000_000n,
    bitlen: 1_388_483_827_261n,
    limbs: 21_695_059_801n,
    fibcBytes: 173_560_478_432n,
    decimalDigitsApprox: 417_975_280_500n,
  },
  {
    label: '2.5e18',
    n: MAX_FIB_INDEX,
    bitlen: 1_735_604_784_076_543_254n,
    limbs: 27_118_824_751_195_989n,
    fibcBytes: 216_950_598_009_567_936n,
    decimalDigitsApprox: 522_469_100_624_946_835n,
  },
];

describe('lib/bigint Q128 cross-parity with Cockpit/internal/domain/index.go', () => {
  it('uses canonical FIBC v1 header size of 24 bytes', () => {
    expect(FIBC_HEADER_BYTES).toBe(24n);
    expect(estimateFibonacciMetrics(0n).fibcBytes).toBe(24n);
    expect(estimateFibonacciMetrics(1_000_000_000n).fibcBytes).toBe(86_780_264n);
  });

  it.each(GO_INDEX_CROSS_VECTORS)(
    'matches Go EstimateBitlenExact / EstimateFIBCBytes / EstimateDecimalDigits at N=$label',
    (vec) => {
      const metrics = estimateFibonacciMetrics(vec.n);
      expect(estimateBitlenExact(vec.n)).toBe(vec.bitlen);
      expect(estimateDecimalDigits(vec.bitlen)).toBe(vec.decimalDigitsApprox);
      expect(metrics).toEqual({
        bitlen: vec.bitlen,
        limbs: vec.limbs,
        fibcBytes: vec.fibcBytes,
        decimalDigitsApprox: vec.decimalDigitsApprox,
      });
      expect(metrics.fibcBytes).toBe(24n + metrics.limbs * 8n);
    },
  );

  it('handles negative inputs defensively without throwing', () => {
    expect(estimateBitlenExact(-1n)).toBe(0n);
    expect(estimateDecimalDigits(-1n)).toBe(1n);
    expect(estimateFibonacciMetrics(-1n)).toEqual({
      bitlen: 0n,
      limbs: 0n,
      fibcBytes: 24n,
      decimalDigitsApprox: 1n,
    });
  });

  it('rejects indices strictly above 2.5e18 and never invokes Number() on uint64 paths', () => {
    const numberSpy = vi.spyOn(globalThis, 'Number');
    try {
      expect(parseIndexBigInt('2500000000000000001').ok).toBe(false);
      expect(parseIndexBigInt('2_500_000_000_000_000_001').ok).toBe(false);
      expect(parseIndexBigInt('2500001T').ok).toBe(false);

      const aboveSafeIntA = parseIndexBigInt('9007199254740992');
      const aboveSafeIntB = parseIndexBigInt('9007199254740993');
      expect(aboveSafeIntA).toEqual({
        ok: true,
        value: 9_007_199_254_740_992n,
        canonical: '9007199254740992',
      });
      expect(aboveSafeIntB).toEqual({
        ok: true,
        value: 9_007_199_254_740_993n,
        canonical: '9007199254740993',
      });

      const maxMetrics = estimateFibonacciMetrics(MAX_FIB_INDEX);
      expect(formatBigIntGrouped(maxMetrics.bitlen)).toContain('1\u202f735\u202f604\u202f784');
      expect(formatBytes(maxMetrics.fibcBytes)).toContain('Tio');
      expect(formatDurationMs('3661000')).toBe('1 h 01 min');

      expect(numberSpy).not.toHaveBeenCalled();
    } finally {
      numberSpy.mockRestore();
    }
  });
});
