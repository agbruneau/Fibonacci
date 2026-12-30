import { describe, expect, it, vi } from 'vitest';
import {
  FIBC_HEADER_BYTES,
  INDEX_PRESETS,
  MAX_FIB_INDEX,
  estimateFibonacciMetrics,
  formatBigIntGrouped,
  formatBytes,
  formatCompactIndex,
  formatDurationMs,
  formatUint64Grouped,
  parseIndexBigInt,
  parseUint64,
} from './bigint';
import { copyToClipboard, jobsToCsv, triggerTextDownload } from './export';
import {
  COLAB_PROFILES,
  RATE_VERSION,
  formatJobInputSpec,
  getEngineAvailability,
  isColabTarget,
  isCompactNTTMemoryLimit,
  isStreamingProgressTarget,
  parseMemoryLimitBytes,
  validateCPUThreshold,
  validateColabBudget,
  validateIndexList,
  validateIndexRange,
  validateMemoryLimit,
  validateMerkleChunk,
  validateSSHBudget,
} from './validators';
import { mockComputeJob } from '../test/fixtures';

describe('lib/bigint', () => {
  it('parses exact BigInt indices up to 2.5e18 without precision loss', () => {
    expect(parseIndexBigInt('0')).toEqual({ ok: true, value: 0n, canonical: '0' });
    expect(parseIndexBigInt('2_500_000_000_000_000_000')).toEqual({
      ok: true,
      value: MAX_FIB_INDEX,
      canonical: '2500000000000000000',
    });
    expect(parseIndexBigInt('100M')).toEqual({
      ok: true,
      value: 100_000_000n,
      canonical: '100000000',
    });
    expect(parseIndexBigInt('1T')).toEqual({
      ok: true,
      value: 1_000_000_000_000n,
      canonical: '1000000000000',
    });
    expect(parseIndexBigInt('5g')).toEqual({
      ok: true,
      value: 5_000_000_000n,
      canonical: '5000000000',
    });
    expect(parseIndexBigInt('12k')).toEqual({
      ok: true,
      value: 12_000n,
      canonical: '12000',
    });
  });

  it('rejects invalid, negative, empty, and overflow indices', () => {
    expect(parseIndexBigInt('').ok).toBe(false);
    expect(parseIndexBigInt('-5').ok).toBe(false);
    expect(parseIndexBigInt('1.5M').ok).toBe(false);
    expect(parseIndexBigInt('2500000000000000001').ok).toBe(false);
    expect(parseIndexBigInt('abc').ok).toBe(false);
  });

  it('computes O(1) Fibonacci metrics accurately across small and huge N', () => {
    expect(estimateFibonacciMetrics(0n)).toEqual({
      bitlen: 0n,
      limbs: 0n,
      fibcBytes: 24n,
      decimalDigitsApprox: 1n,
    });
    expect(estimateFibonacciMetrics(1n).limbs).toBe(1n);
    expect(estimateFibonacciMetrics(2n).bitlen).toBe(1n);

    const billion = estimateFibonacciMetrics(1_000_000_000n);
    expect(billion.bitlen).toBe(694_241_913n);
    expect(billion.limbs).toBe(10_847_530n);
    expect(billion.decimalDigitsApprox).toBe(208_987_641n);
    expect(billion.fibcBytes).toBe(FIBC_HEADER_BYTES + billion.limbs * 8n);
    expect(billion.fibcBytes).toBe(86_780_264n);

    const huge = estimateFibonacciMetrics(MAX_FIB_INDEX);
    expect(huge.bitlen).toBeGreaterThan(1_700_000_000_000_000_000n);
  });

  it('formats uint64 strings, bytes, compact indices, and durations', () => {
    expect(INDEX_PRESETS.map((p) => p.label)).toEqual(['1M', '100M', '1B', '10B', '100B', '500B', '1T']);
    expect(parseUint64('18446744073709551615')).toBe(18_446_744_073_709_551_615n);
    expect(parseUint64(-5n)).toBe(0n);
    expect(parseUint64('bad')).toBe(0n);
    expect(parseUint64(undefined)).toBe(0n);
    expect(formatBigIntGrouped(-1234567n)).toBe('-1\u202f234\u202f567');
    expect(formatUint64Grouped(undefined)).toBe('—');
    expect(formatUint64Grouped('1000')).toBe('1\u202f000');

    expect(formatCompactIndex(2_000_000_000_000n)).toBe('2T');
    expect(formatCompactIndex(5_000_000_000n)).toBe('5B');
    expect(formatCompactIndex(7_000_000n)).toBe('7M');
    expect(formatCompactIndex(3_000n)).toBe('3K');
    expect(formatCompactIndex(42n)).toBe('42');

    expect(formatBytes(undefined)).toBe('—');
    expect(formatBytes('512')).toBe('512 o');
    expect(formatBytes('2048')).toContain('Kio');
    expect(formatBytes('5242880')).toContain('Mio');
    expect(formatBytes('2147483648')).toContain('Gio');
    expect(formatBytes('2199023255552')).toContain('Tio');

    expect(formatDurationMs(undefined)).toBe('—');
    expect(formatDurationMs('412')).toBe('412 ms');
    expect(formatDurationMs('2350')).toBe('2,35 s');
    expect(formatDurationMs('125000')).toBe('2 min 05 s');
    expect(formatDurationMs('7320000')).toBe('2 h 02 min');
  });
});

describe('lib/validators', () => {
  it('validates memory-limit, merkle-chunk, lists, ranges, and Colab budgets', () => {
    expect(COLAB_PROFILES).toHaveLength(7);
    expect(RATE_VERSION).toBe('2026-12-23');
    const byId = new Map(COLAB_PROFILES.map((p) => [p.id, p]));
    expect(byId.get('L4')?.suggestedBurnRate).toBe(3.09);
    expect(byId.get('L4')?.measured).toBe(true);
    expect(byId.get('A100-40')?.suggestedBurnRate).toBe(13.10);
    expect(byId.get('A100-40')?.measured).toBe(true);
    expect(byId.get('A100-80')?.suggestedBurnRate).toBe(13.10);
    expect(byId.get('A100-80')?.measured).toBe(true);
    expect(isColabTarget('colab:probe')).toBe(true);
    expect(isColabTarget('cpu:fibcalc')).toBe(false);
    expect(isStreamingProgressTarget('gpu:cuda')).toBe(true);
    expect(isStreamingProgressTarget('gpu:inproc')).toBe(true);
    expect(isStreamingProgressTarget('cpu:fibcalc')).toBe(true);
    expect(isStreamingProgressTarget('colab:gpu')).toBe(true);
    expect(isStreamingProgressTarget('unknown:target')).toBe(false);

    expect(validateMemoryLimit('')).toBeNull();
    expect(validateMemoryLimit('8G')).toBeNull();
    expect(validateMemoryLimit('8g')).toBeNull();
    expect(validateMemoryLimit('512M')).toBeNull();
    expect(validateMemoryLimit('1024K')).toBeNull();
    expect(validateMemoryLimit('1T')).toBeNull();
    expect(validateMemoryLimit('1073741824')).toBeNull();
    expect(validateMemoryLimit('8GiB')).not.toBeNull();
    expect(validateMemoryLimit('1.5G')).not.toBeNull();
    expect(validateMemoryLimit('0G')).not.toBeNull();

    expect(parseMemoryLimitBytes('1K')).toBe(1024n);
    expect(parseMemoryLimitBytes('2M')).toBe(2n * 1024n * 1024n);
    expect(parseMemoryLimitBytes('1T')).toBe(1024n ** 4n);
    expect(parseMemoryLimitBytes('4096')).toBe(4096n);
    expect(parseMemoryLimitBytes('bad')).toBeNull();

    expect(isCompactNTTMemoryLimit('8G')).toBe(true);
    expect(isCompactNTTMemoryLimit('47G')).toBe(true);
    expect(isCompactNTTMemoryLimit('48G')).toBe(false);
    expect(isCompactNTTMemoryLimit('64G')).toBe(false);
    expect(isCompactNTTMemoryLimit('')).toBe(false);

    expect(validateCPUThreshold('', -1, '-threshold')).toBeNull();
    expect(validateCPUThreshold('-1', -1, '-threshold')).toBeNull();
    expect(validateCPUThreshold('0', -1, '-threshold')).toBeNull();
    expect(validateCPUThreshold('-2', -1, '-threshold')).not.toBeNull();
    expect(validateCPUThreshold('1.5', -1, '-threshold')).not.toBeNull();
    expect(validateCPUThreshold('0', 0, '-strassen-threshold')).toBeNull();
    expect(validateCPUThreshold('2048', 0, '-strassen-threshold')).toBeNull();
    expect(validateCPUThreshold('-1', 0, '-strassen-threshold')).not.toBeNull();

    expect(validateMerkleChunk('0')).toBeNull();
    expect(validateMerkleChunk('16M')).toBeNull();
    expect(validateMerkleChunk('64M')).toBeNull();
    expect(validateMerkleChunk('3M')).not.toBeNull();
    expect(validateMerkleChunk('128M')).not.toBeNull();
    expect(validateMerkleChunk('invalid')).not.toBeNull();

    expect(validateIndexList('10, 1M')).toEqual({ ok: true, items: ['10', '1000000'] });
    expect(validateIndexList(' , ').ok).toBe(false);
    expect(validateIndexList('10,,20').ok).toBe(false);
    expect(validateIndexList(',10').ok).toBe(false);
    expect(validateIndexList('10,').ok).toBe(false);
    expect(validateIndexList('10, 10').ok).toBe(false);
    expect(validateIndexList('1000, 1K').ok).toBe(false);
    expect(validateIndexList('10, bad').ok).toBe(false);

    expect(getEngineAvailability(null)).toBe('loading');
    expect(getEngineAvailability({ name: 'Colab', present: false, binaries: [] })).toBe('missing');
    expect(
      getEngineAvailability({
        name: 'Colab',
        present: true,
        ready: false,
        binaries: [{ id: 'fibcolab-win', platform: 'windows', path: '', exists: false, size_bytes: '0', mod_time: '' }],
      }),
    ).toBe('unbuilt');
    expect(
      getEngineAvailability({
        name: 'CPU',
        present: true,
        ready: true,
        binaries: [{ id: 'fibcalc-win', platform: 'windows', path: '', exists: true, size_bytes: '10', mod_time: '' }],
      }),
    ).toBe('ready');

    expect(formatJobInputSpec({ n: '0', list: '10,100' }, 'plain')).toBe('10,100');
    expect(formatJobInputSpec({ n: '0', list: '10,100' }, 'label')).toBe('Liste : 10,100');
    expect(formatJobInputSpec({ n: '0', list: '10,100' }, 'short')).toBe('list:10,100');
    expect(formatJobInputSpec({ n: '0', range: '0..10' }, 'plain')).toBe('0..10');
    expect(formatJobInputSpec({ n: '0', range: '0..10' }, 'label')).toBe('Plage : 0..10');
    expect(formatJobInputSpec({ n: '0', range: '0..10' }, 'short')).toBe('range:0..10');
    expect(formatJobInputSpec({ n: '1000' }, 'label')).toBe('N = 1\u202f000');
    expect(formatJobInputSpec({ n: '1000' }, 'short')).toBe('N=1000');

    expect(validateIndexRange('90..100')).toEqual({
      ok: true,
      start: 90n,
      end: 100n,
      count: 11n,
      canonical: '90..100',
    });
    expect(validateIndexRange('100..90').ok).toBe(false);
    expect(validateIndexRange('100').ok).toBe(false);
    expect(validateIndexRange('bad..10').ok).toBe(false);
    expect(validateIndexRange('10..bad').ok).toBe(false);

    expect(
      validateColabBudget({ gpuTier: 'L4', maxCu: 10, burnRate: undefined, allowUnmeasured: false }).valid,
    ).toBe(true);
    expect(
      validateColabBudget({ gpuTier: 'best', maxCu: 10, burnRate: undefined, allowUnmeasured: false }).valid,
    ).toBe(true);
    expect(
      validateColabBudget({ gpuTier: 'L4', maxCu: 0, burnRate: undefined, allowUnmeasured: false }).valid,
    ).toBe(false);
    expect(
      validateColabBudget({ gpuTier: 'L4', maxCu: 55, burnRate: undefined, allowUnmeasured: false }).valid,
    ).toBe(false);
    expect(
      validateColabBudget({ gpuTier: 'T4', maxCu: 10, burnRate: undefined, allowUnmeasured: false }).valid,
    ).toBe(false);
    expect(
      validateColabBudget({ gpuTier: 'T4', maxCu: 10, burnRate: 2.0, allowUnmeasured: false }).valid,
    ).toBe(true);
    expect(
      validateColabBudget({ gpuTier: 'T4', maxCu: 10, burnRate: undefined, allowUnmeasured: true }).valid,
    ).toBe(true);

    // SSH USD/h budget validation (EF-P2-06, SEC-P2-02)
    const validSsh = validateSSHBudget({
      sshHost: 'gpu-nvme-01.example.com',
      sshPort: 2222,
      sshUser: 'ubuntu',
      sshKey: '/home/ubuntu/.ssh/id_ed25519',
      sshKnownHosts: '/home/ubuntu/.ssh/known_hosts',
      remoteWorkDir: '/var/tmp/fibcolab',
      hourlyRateUsd: 2.0,
      maxUsd: 25.0,
      timeoutSec: 3600,
    });
    expect(validSsh.valid).toBe(true);
    expect(validSsh.estimatedWorstCaseUsd).toBeGreaterThan(2.0);

    const baseSsh = {
      sshHost: '10.0.0.42',
      sshPort: 22,
      sshUser: 'ubuntu',
      sshKey: '/id',
      hourlyRateUsd: 1.5,
      maxUsd: 10.0,
      timeoutSec: 3600,
    };
    expect(validateSSHBudget({ ...baseSsh, sshHost: '-oProxyCommand=id' }).valid).toBe(false);
    expect(validateSSHBudget({ ...baseSsh, sshHost: '10.0.0.1%eth0' }).valid).toBe(false);
    expect(validateSSHBudget({ ...baseSsh, sshPort: 70000 }).valid).toBe(false);
    expect(validateSSHBudget({ ...baseSsh, sshUser: 'Root' }).valid).toBe(false);
    expect(validateSSHBudget({ ...baseSsh, sshKey: 'relative/key' }).valid).toBe(false);
    expect(validateSSHBudget({ ...baseSsh, sshKnownHosts: '-bad' }).valid).toBe(false);
    expect(validateSSHBudget({ ...baseSsh, remoteWorkDir: '/tmp' }).valid).toBe(false);
    expect(validateSSHBudget({ ...baseSsh, remoteWorkDir: '/mnt/g/fib' }).valid).toBe(false);
    expect(validateSSHBudget({ ...baseSsh, hourlyRateUsd: 0 }).valid).toBe(false);
    expect(validateSSHBudget({ ...baseSsh, maxUsd: 100.01 }).valid).toBe(false);
    expect(validateSSHBudget({ ...baseSsh, timeoutSec: 43201 }).valid).toBe(false);
    expect(validateSSHBudget({ ...baseSsh, hourlyRateUsd: 20, maxUsd: 5, timeoutSec: 3600 }).valid).toBe(false);
  });
});

describe('lib/export', () => {
  it('exports jobs to RFC 4180 CSV with pair Lucas columns, CWE-1236 sanitization, and downloads/clipboard', async () => {
    const csv = jobsToCsv([
      {
        ...mockComputeJob,
        job_id: 'job,"quoted"',
        sequence: 'pair',
        list: '10,20',
        error: '=HYPERLINK("http://evil")',
        targets: [
          {
            ...mockComputeJob.targets[0]!,
            lucas_sci: '2.728039e+19',
            lucc_sha256: 'e'.repeat(64),
            lucas_identity_ok: true,
          },
        ],
      },
      {
        ...mockComputeJob,
        job_id: ' +formula',
        error: '',
      },
    ]);
    expect(csv).toContain(
      'job_id,status,sequence,n,list,range,targets,sci,fibc_sha256,lucas_sci,lucc_sha256,lucas_identity_ok,proof_status,elapsed_ms,created_at,finished_at,error',
    );
    expect(csv).toContain('"job,""quoted"""');
    expect(csv).toContain('2.728039e+19');
    expect(csv).toContain('e'.repeat(64));
    expect(csv).toContain(',true,');
    expect(csv).toContain('"\'=HYPERLINK(""http://evil"")"');
    expect(csv).toContain("' +formula");
    expect(csv).toContain('1000000000');

    const createUrl = vi.fn().mockReturnValue('blob:mock');
    const revokeUrl = vi.fn();
    vi.stubGlobal('URL', { ...URL, createObjectURL: createUrl, revokeObjectURL: revokeUrl });
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
    triggerTextDownload('test.csv', csv, 'text/csv');
    expect(createUrl).toHaveBeenCalledTimes(1);
    expect(clickSpy).toHaveBeenCalledTimes(1);
    expect(revokeUrl).toHaveBeenCalledWith('blob:mock');
    clickSpy.mockRestore();
    vi.unstubAllGlobals();

    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
    expect(await copyToClipboard('hello')).toBe(true);
    expect(writeText).toHaveBeenCalledWith('hello');

    writeText.mockRejectedValueOnce(new Error('denied'));
    expect(await copyToClipboard('fail')).toBe(false);
  });
});
