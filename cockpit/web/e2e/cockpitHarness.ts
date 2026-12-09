import { spawn, type ChildProcess } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

const HERE = path.dirname(fileURLToPath(import.meta.url));

export interface CockpitInstance {
  url: string;
  port: number;
  dataDir: string;
  stop: () => Promise<void>;
}

const COCKPIT_BIN = path.resolve(
  HERE,
  process.platform === "win32" ? "../../build/cockpit.exe" : "../../build/cockpit",
);

const REPO_ROOT = path.resolve(HERE, "../../..");

export async function startCockpitServer(): Promise<CockpitInstance> {
  if (!fs.existsSync(COCKPIT_BIN)) {
    throw new Error(`Cockpit binary not found at ${COCKPIT_BIN}`);
  }

  const dataDir = fs.mkdtempSync(path.join(os.tmpdir(), "cockpit-e2e-"));

  const child: ChildProcess = spawn(
    COCKPIT_BIN,
    ["--port", "0", "--no-open", "--data-dir", dataDir, "--root", REPO_ROOT],
    {
      stdio: ["ignore", "pipe", "pipe"],
      windowsHide: true,
    },
  );

  const stderrLines: string[] = [];
  const url = await new Promise<string>((resolve, reject) => {
    const timer = setTimeout(() => {
      reject(
        new Error(
          `Timed out waiting for COCKPIT_READY. stderr:\n${stderrLines.join("")}`,
        ),
      );
    }, 15_000);

    let stdoutBuf = "";
    child.stdout?.setEncoding("utf8");
    child.stdout?.on("data", (chunk: string) => {
      stdoutBuf += chunk;
      const match = stdoutBuf.match(/COCKPIT_READY\s+url=(http:\/\/127\.0\.0\.1:(\d+))/);
      if (match && match[1]) {
        clearTimeout(timer);
        resolve(match[1]);
      }
    });

    child.stderr?.setEncoding("utf8");
    child.stderr?.on("data", (chunk: string) => {
      stderrLines.push(chunk);
    });

    child.once("exit", (code) => {
      clearTimeout(timer);
      reject(
        new Error(
          `cockpit exited prematurely with code ${String(code)}. stderr:\n${stderrLines.join("")}`,
        ),
      );
    });
  });

  const port = Number(new URL(url).port);

  const stop = async (): Promise<void> => {
    if (child.exitCode === null && !child.killed) {
      const exited = new Promise<void>((resolve) => {
        child.once("exit", () => resolve());
      });
      child.kill("SIGINT");
      await Promise.race([
        exited,
        new Promise<void>((resolve) =>
          setTimeout(() => {
            if (child.exitCode === null) {
              child.kill("SIGKILL");
            }
            resolve();
          }, 5_000),
        ),
      ]);
    }
    try {
      fs.rmSync(dataDir, { recursive: true, force: true });
    } catch {
      // ignore cleanup race on Windows
    }
  };

  return { url, port, dataDir, stop };
}
