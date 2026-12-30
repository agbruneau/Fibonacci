import { spawn, spawnSync, type ChildProcess } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import process from 'node:process';
import { fileURLToPath } from 'node:url';

export interface CockpitHarness {
  readonly baseUrl: string;
  readonly tmpRoot: string;
  readonly dataDir: string;
  readonly repoRoot: string;
  readonly stop: () => Promise<void>;
}

const FAKE_FIBCOLAB_GO_SOURCE = `package main

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
)

func argAfter(args []string, flag string, fallback string) string {
	idx := slices.Index(args, flag)
	if idx >= 0 && idx+1 < len(args) {
		return args[idx+1]
	}
	return fallback
}

func emit(v any) {
	enc := json.NewEncoder(os.Stdout)
	_ = enc.Encode(v)
}

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "fake fibcolab: missing subcommand")
		os.Exit(2)
	}
	switch args[0] {
	case "auth-check":
		emit(map[string]any{
			"colab_bin":          "colab",
			"colab_version":      "0.2.1-e2e-0cu",
			"auth_mode":          "adc",
			"email":              "e2e-0cu@fibcockpit.local",
			"missing_scopes":     []string{},
			"usage_balance_cu":   42.50,
			"usage_rate_cu_hour": 0.00,
			"active_assignments": 0,
			"sessions":           []any{},
			"orphan_sessions":    []any{},
			"ok":                 true,
			"remediation_hint":   "",
		})
	case "plan":
		nStr := "0"
		if len(args) > 1 && !strings.HasPrefix(args[1], "-") {
			nStr = args[1]
		}
		profile := argAfter(args, "--gpu-profile", "L4")
		mode := argAfter(args, "--mode", "gpu")
		provider := argAfter(args, "--provider", "colab")
		tier := "L4"
		measured := true
		burn := 3.09
		maxCU := 1.25
		timeout := "600"
		regime := "R2"
		switch strings.ToUpper(profile) {
		case "L4":
			tier, measured, burn, maxCU, timeout = "L4", true, 3.09, 1.25, "600"
		case "A100-40":
			tier, measured, burn, maxCU, timeout = "A100", true, 13.10, 2.10, "420"
		case "A100-80":
			tier, measured, burn, maxCU, timeout = "A100", true, 13.10, 2.60, "360"
		case "T4":
			tier, measured, burn, maxCU, timeout = "T4", false, 1.96, 1.80, "1800"
		case "H100-80":
			tier, measured, burn, maxCU, timeout = "H100", false, 25.00, 3.50, "300"
		case "G4-96":
			tier, measured, burn, maxCU, timeout = "G4", false, 18.00, 3.00, "360"
		case "CPU":
			tier, measured, burn, maxCU, timeout, regime = "none", false, 0.10, 0.05, "900", "CPU"
		}
		emit(map[string]any{
			"n":                   nStr,
			"provider":            provider,
			"mode":                mode,
			"gpu_profile":         profile,
			"gpu_tier":            tier,
			"regime":              regime,
			"derived_timeout_sec": timeout,
			"burn_rate_cu_hour":   burn,
			"burn_rate_measured":  measured,
			"estimated_max_cu":    maxCU,
			"feasible":            true,
			"reason":              "",
			"warnings":            []string{},
		})
	case "stop":
		stopped := []string{}
		if slices.Contains(args, "--orphans") {
			stopped = []string{"fc-e2e-orphan-0"}
		} else if s := argAfter(args, "-s", ""); s != "" {
			stopped = []string{s}
		}
		emit(map[string]any{
			"action":           "stop",
			"stopped_sessions": stopped,
			"sessions":         []any{},
			"ok":               true,
			"reason":           "",
		})
	case "session":
		sub := ""
		if len(args) > 1 {
			sub = args[1]
		}
		sess := argAfter(args, "-s", "fc-ckp-e2e-0")
		switch sub {
		case "url":
			emit(map[string]any{
				"action":  "url",
				"session": sess,
				"url":     "http://127.0.0.1/stub-session/" + sess,
				"ok":      true,
			})
		case "status":
			emit(map[string]any{
				"action":   "status",
				"sessions": []any{},
				"ok":       true,
			})
		default:
			fmt.Fprintln(os.Stderr, "0 CU E2E stub refuses paid session allocation")
			os.Exit(2)
		}
	default:
		fmt.Fprintf(os.Stderr, "0 CU / 0 USD E2E stub refuses paid command %q\\n", args[0])
		os.Exit(2)
	}
}
`;

function seedSampleCheckpoint(dataDir: string): void {
  const ckptDir = path.join(dataDir, 'checkpoints', 'ckpt_e2e_seed');
  fs.mkdirSync(ckptDir, { recursive: true });
  const manifest = {
    checkpoint_version: 'fibtitan-ckpt-v1',
    target_n: 1000000,
    step_m: 500000,
    bit_index: 1,
    state_repr: 'fibc-v1',
    state_a_sha256: 'a'.repeat(64),
    state_b_sha256: 'b'.repeat(64),
    parent_cassini_ok: true,
    state_a_mod_m1: 12345,
    state_a_mod_m2: 67890,
    state_b_mod_m1: 23456,
    state_b_mod_m2: 78901,
    manifest_sha256: 'c'.repeat(64),
    ed25519_pubkey: 'd'.repeat(64),
    ed25519_sig: 'e'.repeat(128),
  };
  fs.writeFileSync(path.join(ckptDir, 'checkpoint.json'), `${JSON.stringify(manifest, null, 2)}\n`, 'utf8');
  fs.writeFileSync(path.join(ckptDir, 'state_a.fibc'), Buffer.alloc(64, 1));
  fs.writeFileSync(path.join(ckptDir, 'state_b.fibc'), Buffer.alloc(64, 2));
}

function runChecked(cmd: string, args: string[], cwd: string, extraEnv?: NodeJS.ProcessEnv): void {
  const res = spawnSync(cmd, args, {
    cwd,
    env: { ...process.env, GOTOOLCHAIN: 'local', ...extraEnv },
    encoding: 'utf8',
    stdio: 'pipe',
  });
  if (res.error) {
    throw new Error(`Command failed to start (${cmd} ${args.join(' ')}): ${res.error.message}`);
  }
  if (res.status !== 0) {
    throw new Error(
      `Command exited ${res.status} (${cmd} ${args.join(' ')}):\nSTDOUT:\n${res.stdout}\nSTDERR:\n${res.stderr}`,
    );
  }
}

function copyIfExists(src: string, dst: string): boolean {
  if (!fs.existsSync(src)) {
    return false;
  }
  fs.mkdirSync(path.dirname(dst), { recursive: true });
  fs.copyFileSync(src, dst);
  return true;
}

function prepareSandboxRepo(monorepoRoot: string, tmpRoot: string): string {
  const isWin = process.platform === 'win32';
  const ext = isWin ? '.exe' : '';
  const sandboxRepo = path.join(tmpRoot, 'repo');

  const cpuBuildDir = path.join(sandboxRepo, 'CPU', 'build');
  const gpuBuildDir = path.join(sandboxRepo, 'GPU', 'build');
  const gpuContractsDir = path.join(sandboxRepo, 'GPU', 'contracts');
  const colabBuildDir = path.join(sandboxRepo, 'Colab', 'build');

  fs.mkdirSync(cpuBuildDir, { recursive: true });
  fs.mkdirSync(gpuBuildDir, { recursive: true });
  fs.mkdirSync(gpuContractsDir, { recursive: true });
  fs.mkdirSync(colabBuildDir, { recursive: true });

  // 1. REAL local CPU/ fibcalc binary (copy if built, otherwise compile to temp sandbox).
  const realFibCalcSrc = path.join(monorepoRoot, 'CPU', 'build', `fibcalc${ext}`);
  const realFibCalcFallback = path.join(monorepoRoot, 'CPU', `fibcalc${ext}`);
  const sandboxFibCalc = path.join(cpuBuildDir, `fibcalc${ext}`);
  if (!copyIfExists(realFibCalcSrc, sandboxFibCalc) && !copyIfExists(realFibCalcFallback, sandboxFibCalc)) {
    runChecked('go', ['build', '-pgo=auto', '-trimpath', '-o', sandboxFibCalc, './cmd/fibcalc'], path.join(monorepoRoot, 'CPU'));
  }
  if (isWin) {
    copyIfExists(path.join(monorepoRoot, 'CPU', 'build', 'fibcalc'), path.join(cpuBuildDir, 'fibcalc'));
  }

  // 2. REAL local GPU/ fibtitan binary + contracts/fib_*.fibc (+ Linux workers on Windows if present).
  const realFibTitanSrc = path.join(monorepoRoot, 'GPU', 'build', `fibtitan${ext}`);
  const sandboxFibTitan = path.join(gpuBuildDir, `fibtitan${ext}`);
  if (!copyIfExists(realFibTitanSrc, sandboxFibTitan)) {
    runChecked('go', ['build', '-trimpath', '-o', sandboxFibTitan, './cmd/fibtitan'], path.join(monorepoRoot, 'GPU'));
  }
  for (const extra of ['fibtitan', 'fibtitan-cpu', 'fibtitan-cuda']) {
    if (extra !== `fibtitan${ext}`) {
      copyIfExists(path.join(monorepoRoot, 'GPU', 'build', extra), path.join(gpuBuildDir, extra));
    }
  }

  const realContractsDir = path.join(monorepoRoot, 'GPU', 'contracts');
  if (fs.existsSync(realContractsDir)) {
    for (const entry of fs.readdirSync(realContractsDir)) {
      if (entry.endsWith('.fibc') || entry.endsWith('.lucc')) {
        fs.copyFileSync(path.join(realContractsDir, entry), path.join(gpuContractsDir, entry));
      }
    }
  }

  // 3. Safe 0-CU fake fibcolab stub compiled directly into temp sandbox.
  const stubSrcDir = path.join(tmpRoot, 'fake-fibcolab');
  fs.mkdirSync(stubSrcDir, { recursive: true });
  fs.writeFileSync(path.join(stubSrcDir, 'go.mod'), 'module fakefibcolab\n\ngo 1.26.1\n', 'utf8');
  fs.writeFileSync(path.join(stubSrcDir, 'main.go'), FAKE_FIBCOLAB_GO_SOURCE, 'utf8');
  const sandboxFibColab = path.join(colabBuildDir, `fibcolab${ext}`);
  runChecked('go', ['build', '-trimpath', '-o', sandboxFibColab, '.'], stubSrcDir);

  return sandboxRepo;
}

function resolveCockpitBinary(cockpitRoot: string, tmpRoot: string): string {
  const envBin = process.env['COCKPIT_E2E_BIN'];
  if (envBin && fs.existsSync(envBin)) {
    return envBin;
  }

  const distIndex = path.join(cockpitRoot, 'internal', 'webui', 'dist', 'index.html');
  if (!fs.existsSync(distIndex)) {
    const pnpmCmd = process.platform === 'win32' ? 'pnpm.cmd' : 'pnpm';
    runChecked(pnpmCmd, ['--dir', 'web', 'build'], cockpitRoot);
  }

  const isWin = process.platform === 'win32';
  const outBin = path.join(tmpRoot, 'bin', isWin ? 'cockpit.exe' : 'cockpit');
  fs.mkdirSync(path.dirname(outBin), { recursive: true });
  runChecked('go', ['build', '-tags', 'embed_web', '-trimpath', '-o', outBin, './cmd/cockpit'], cockpitRoot);
  return outBin;
}

function waitForListeningUrl(child: ChildProcess, timeoutMs = 15_000): Promise<string> {
  return new Promise<string>((resolve, reject) => {
    let stdoutBuf = '';
    let stderrBuf = '';
    let settled = false;

    const timer = setTimeout(() => {
      if (!settled) {
        settled = true;
        reject(new Error(`Timed out waiting for cockpit startup.\nSTDOUT:\n${stdoutBuf}\nSTDERR:\n${stderrBuf}`));
      }
    }, timeoutMs);

    const finish = (err: Error | null, url?: string): void => {
      if (settled) {
        return;
      }
      settled = true;
      clearTimeout(timer);
      if (err) {
        reject(err);
      } else if (url) {
        resolve(url);
      }
    };

    child.stdout?.setEncoding('utf8');
    child.stdout?.on('data', (chunk: string) => {
      stdoutBuf += chunk;
      const match = /listening on (http:\/\/127\.0\.0\.1:\d+)\//i.exec(stdoutBuf);
      if (match?.[1]) {
        finish(null, match[1]);
      }
    });

    child.stderr?.setEncoding('utf8');
    child.stderr?.on('data', (chunk: string) => {
      stderrBuf += chunk;
    });

    child.on('error', (err) => finish(err));
    child.on('exit', (code) => {
      finish(new Error(`cockpit exited early (code=${String(code)}).\nSTDOUT:\n${stdoutBuf}\nSTDERR:\n${stderrBuf}`));
    });
  });
}

async function stopChildProcess(child: ChildProcess): Promise<void> {
  if (child.exitCode !== null || child.killed) {
    return;
  }
  const exited = new Promise<void>((resolve) => {
    child.once('exit', () => resolve());
  });
  child.kill('SIGTERM');
  await Promise.race([exited, new Promise<void>((resolve) => setTimeout(resolve, 4_000))]);
  if (child.exitCode === null) {
    child.kill('SIGKILL');
    await Promise.race([exited, new Promise<void>((resolve) => setTimeout(resolve, 2_000))]);
  }
}

function removeDirWithRetry(targetDir: string): void {
  for (let attempt = 0; attempt < 5; attempt += 1) {
    try {
      fs.rmSync(targetDir, { recursive: true, force: true });
      return;
    } catch {
      const until = Date.now() + 120;
      while (Date.now() < until) {
        // Brief sync backoff for Windows file-handle release after child exit.
      }
    }
  }
  fs.rmSync(targetDir, { recursive: true, force: true });
}

export async function startCockpitHarness(): Promise<CockpitHarness> {
  const thisDir = path.dirname(fileURLToPath(import.meta.url));
  const cockpitRoot = path.resolve(thisDir, '..', '..');
  const monorepoRoot = path.resolve(cockpitRoot, '..');

  const tmpRoot = fs.mkdtempSync(path.join(os.tmpdir(), 'fibcockpit-e2e-'));
  const dataDir = path.join(tmpRoot, 'data');
  fs.mkdirSync(dataDir, { recursive: true });
  seedSampleCheckpoint(dataDir);

  let child: ChildProcess | null = null;
  try {
    const sandboxRepo = prepareSandboxRepo(monorepoRoot, tmpRoot);
    const cockpitBin = resolveCockpitBinary(cockpitRoot, tmpRoot);

    child = spawn(cockpitBin, ['--addr', '127.0.0.1:0', '--repo-root', sandboxRepo, '--data-dir', dataDir], {
      cwd: cockpitRoot,
      env: { ...process.env, GOTOOLCHAIN: 'local' },
      stdio: ['ignore', 'pipe', 'pipe'],
    });

    const baseUrl = await waitForListeningUrl(child);

    return {
      baseUrl,
      tmpRoot,
      dataDir,
      repoRoot: sandboxRepo,
      stop: async () => {
        if (child) {
          await stopChildProcess(child);
        }
        removeDirWithRetry(tmpRoot);
      },
    };
  } catch (err) {
    if (child) {
      await stopChildProcess(child);
    }
    removeDirWithRetry(tmpRoot);
    throw err;
  }
}

export function getScreenshotDirs(): string[] {
  const raw = process.env['COCKPIT_E2E_SCREENSHOT_DIRS'];
  if (!raw) {
    return [];
  }
  return raw
    .split(path.delimiter)
    .map((dir) => dir.trim())
    .filter((dir) => dir.length > 0);
}
