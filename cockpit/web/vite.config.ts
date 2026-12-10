import fs from "node:fs";
import path from "node:path";
import { defineConfig } from "vitest/config";
import react from "@vitejs/plugin-react";
import type { Plugin } from "vite";

const DEFAULT_DEV_TOKEN_PATH = path.resolve(
  __dirname,
  "../.cockpit-data/.dev-token",
);

export function readDevToken(tokenPath: string = DEFAULT_DEV_TOKEN_PATH): string {
  try {
    return fs.readFileSync(tokenPath, "utf8").trim();
  } catch {
    return "";
  }
}

function cockpitDevTokenPlugin(tokenPath: string = DEFAULT_DEV_TOKEN_PATH): Plugin {
  return {
    name: "cockpit-dev-token",
    apply: "serve",
    transformIndexHtml(html: string): string {
      const token = readDevToken(tokenPath);
      if (!token) {
        return html;
      }
      return html.replace("__COCKPIT_TOKEN__", token);
    },
  };
}

export default defineConfig({
  plugins: [react(), cockpitDevTokenPlugin()],
  server: {
    host: "127.0.0.1",
    port: 5173,
    strictPort: false,
    proxy: {
      "/api": {
        target: "http://127.0.0.1:8765",
        changeOrigin: false,
        configure: (proxy) => {
          proxy.on("proxyReq", (proxyReq) => {
            if (!proxyReq.getHeader("X-Cockpit-Token")) {
              const token = readDevToken();
              if (token) {
                proxyReq.setHeader("X-Cockpit-Token", token);
              }
            }
          });
        },
      },
      "/architecture-docs": {
        target: "http://127.0.0.1:8765",
        changeOrigin: false,
      },
    },
  },
  build: {
    outDir: "dist",
    emptyOutDir: true,
    sourcemap: false,
  },
  test: {
    environment: "jsdom",
    globals: false,
    setupFiles: ["./src/__tests__/setup.ts"],
    include: ["src/__tests__/**/*.test.{ts,tsx}"],
  },
});
