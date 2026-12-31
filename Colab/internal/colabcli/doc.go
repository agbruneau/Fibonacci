// Package colabcli is an I/O leaf providing testable transports over
// google-colab-cli (>= 0.8.1 via direct execution on Linux or wsl.exe -e on
// Windows) and hardened OpenSSH (zero third-party dependencies, zero shell
// interpolation, SEC-EXEC-01), cross-process locked lease tracking
// (leases.json), strict output/error classification, and an embedded stdlib
// Python remote agent with nonce-tagged sentinel framing and D-08 purge.
package colabcli
