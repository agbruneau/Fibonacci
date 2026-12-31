// Package bundle is an I/O leaf responsible for local 0-CU cross-compilation
// of CPU/ (fibcalc) and GPU/ (fibtitan) Linux binaries (linux/amd64 and
// linux/arm64, stripped with -ldflags=-s -w), Go >= 1.26.1 toolchain
// resolution, deterministic in-memory engines.tar.gz packaging, and parallel
// native host binary builds with prebuilt freshness/architecture validation.
package bundle
