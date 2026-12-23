# Root POSIX/WSL Makefile for the Fib monorepo (CPU/ FibCalc + GPU/ FibTitan).
# On native Windows hosts, run scripts/check.ps1 and scripts/test-interop.ps1.

.PHONY: help check check-cpu check-gpu test-interop build clean

## help: Display available monorepo targets
help:
	@echo "Fib monorepo targets:"
	@awk 'BEGIN {FS = ":[[:space:]]*"} /^##[[:space:]]+/ {sub(/^##[[:space:]]+/, "", $$0); split($$0, a, ":[[:space:]]*"); printf "  %-16s %s\n", a[1], substr($$0, length(a[1]) + 2)}' $(MAKEFILE_LIST)

## check: Run the full monorepo quality gate (root checks, CPU, GPU, and cross-engine interop)
check:
	@bash scripts/check.sh

## check-cpu: Run the CPU/ (FibCalc) quality gate
check-cpu:
	@$(MAKE) -C CPU check

## check-gpu: Run the GPU/ (FibTitan) quality gate
check-gpu:
	@$(MAKE) -C GPU check

## test-interop: Run cross-engine FIBC v1 and scientific notation interoperability tests
test-interop:
	@bash scripts/test-interop.sh

## build: Build CPU/ (fibcalc) and GPU/ (fibtitan) binaries
build:
	@$(MAKE) -C CPU build
	@$(MAKE) -C GPU build

## clean: Remove build and coverage artifacts across root, CPU/, and GPU/
clean:
	@$(MAKE) -C CPU clean
	@$(MAKE) -C GPU clean
	@if [ -f GPU/engines/cpu/Makefile ]; then $(MAKE) -C GPU/engines/cpu clean; fi
	@if [ -f GPU/engines/cuda/Makefile ]; then $(MAKE) -C GPU/engines/cuda clean; fi
	@rm -rf build dist coverage.out coverage.html

.DEFAULT_GOAL := help
