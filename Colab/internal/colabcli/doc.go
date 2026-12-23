// Package colabcli is an I/O leaf providing a testable transport over
// google-colab-cli (v0.8.1+) via direct execution on Linux or wsl.exe -e on
// Windows (zero shell interpolation, SEC-EXEC-01), persistent server endpoint
// lease tracking (leases.json), and an embedded stdlib Python remote agent.
package colabcli
