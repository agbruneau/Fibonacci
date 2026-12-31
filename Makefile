# Root POSIX/WSL Makefile for the Fib monorepo (CPU/ FibCalc + GPU/ FibTitan + Colab/ FibColab + Cockpit/ FibCockpit).
# On native Windows hosts, run scripts/check.ps1 and scripts/test-interop.ps1.

.PHONY: help check check-cpu check-gpu check-colab check-cockpit test-interop test-wasm-verifier verify-formal build clean

## help: Display available monorepo targets
help:
	@echo "Fib monorepo targets:"
	@awk 'BEGIN {FS = ":[[:space:]]*"} /^##[[:space:]]+/ {sub(/^##[[:space:]]+/, "", $$0); split($$0, a, ":[[:space:]]*"); printf "  %-20s %s\n", a[1], substr($$0, length(a[1]) + 2)}' $(MAKEFILE_LIST)

## check: Run the full monorepo quality gate (root checks, CPU, GPU, Colab 0 CU, Cockpit 0 CU, and cross-engine interop)
check:
	@bash scripts/check.sh

## check-cpu: Run the CPU/ (FibCalc) quality gate
check-cpu:
	@$(MAKE) -C CPU check

## check-gpu: Run the GPU/ (FibTitan) quality gate
check-gpu:
	@$(MAKE) -C GPU check

## check-colab: Run the Colab/ (FibColab) quality gate (0 CU)
check-colab:
	@$(MAKE) -C Colab check

## check-cockpit: Run the Cockpit/ (FibCockpit) quality gate (0 CU; auto --go-only without native Linux Node >= 22 + pnpm)
check-cockpit:
	@PATH="$$HOME/.local/bin:$$PATH"; \
	node_bin="$$(command -v node 2>/dev/null || true)"; \
	pnpm_bin="$$(command -v pnpm 2>/dev/null || true)"; \
	use_full=0; \
	case "$$node_bin:$$pnpm_bin" in \
		"":*|*:"") ;; \
		/mnt/*|*:/mnt/*) ;; \
		*) \
			node_major="$$(node -p 'process.versions.node.split(".")[0]' 2>/dev/null || echo 0)"; \
			if [ "$$node_major" -ge 22 ] 2>/dev/null; then use_full=1; fi ;; \
	esac; \
	if [ "$$use_full" -eq 1 ]; then \
		$(MAKE) -C Cockpit check; \
	else \
		echo "INFO: native Linux node >= 22 and non-/mnt/* pnpm not found (node=$${node_bin:-none}, pnpm=$${pnpm_bin:-none}); running Cockpit/ check-go (0 CU)."; \
		$(MAKE) -C Cockpit check-go; \
	fi

## test-interop: Run cross-engine FIBC v1, LUCC v1, TitanCert v1.1/v1.2 and scientific notation interoperability tests
test-interop:
	@bash scripts/test-interop.sh

## test-wasm-verifier: Build titancert-wasm and run offline tsc + Playwright E2E verifier gate (0 CU / 0 USD)
test-wasm-verifier:
	@bash scripts/test-wasm-verifier.sh

## verify-formal: Run the unified formal verification gate (gen_smt, Z3, rapid/fuzz, TLA+ TLC; < 60s, 0 CU / 0 USD)
verify-formal:
	@bash formal/scripts/verify-formal.sh

## test-mutations: Run the 14/14 formal mutation qualification harness in isolated temp dirs (0 repo edits)
test-mutations:
	@bash formal/scripts/test-mutations.sh

## build: Build CPU/ (fibcalc), GPU/ (fibtitan), Colab/ (fibcolab), and Cockpit/ (cockpit) binaries
build:
	@$(MAKE) -C CPU build
	@$(MAKE) -C GPU build
	@$(MAKE) -C Colab build
	@PATH="$$HOME/.local/bin:$$PATH"; \
	node_bin="$$(command -v node 2>/dev/null || true)"; \
	pnpm_bin="$$(command -v pnpm 2>/dev/null || true)"; \
	use_embed=0; \
	case "$$node_bin:$$pnpm_bin" in \
		"":*|*:"") ;; \
		/mnt/*|*:/mnt/*) ;; \
		*) \
			node_major="$$(node -p 'process.versions.node.split(".")[0]' 2>/dev/null || echo 0)"; \
			if [ "$$node_major" -ge 22 ] 2>/dev/null; then use_embed=1; fi ;; \
	esac; \
	if [ "$$use_embed" -eq 1 ]; then \
		$(MAKE) -C Cockpit build; \
	else \
		echo "INFO: native Linux node >= 22 and non-/mnt/* pnpm not found; building Cockpit/ with build-dev (without -tags embed_web)."; \
		$(MAKE) -C Cockpit build-dev; \
	fi

## clean: Remove build and coverage artifacts across root, CPU/, GPU/, Colab/, and Cockpit/
clean:
	@$(MAKE) -C CPU clean
	@$(MAKE) -C GPU clean
	@$(MAKE) -C Colab clean
	@$(MAKE) -C Cockpit clean
	@if [ -f GPU/engines/cpu/Makefile ]; then $(MAKE) -C GPU/engines/cpu clean; fi
	@if [ -f GPU/engines/cuda/Makefile ]; then $(MAKE) -C GPU/engines/cuda clean; fi
	@rm -rf build dist coverage.out coverage.html \
		formal/tla/states formal/tla/*_TTrace_* \
		scripts/wasm-verifier-e2e/test-results scripts/wasm-verifier-e2e/playwright-report

.DEFAULT_GOAL := help
