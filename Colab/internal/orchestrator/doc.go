// Package orchestrator coordinates FibColab v1.0.0 workflows (auth-check, plan,
// probe, run, cross-verify, campaign, session, stop) over an injectable
// colabcli.Client (Colab WSL or hardened OpenSSH) with bounded isolated
// teardown leases, CU/USD FinOps enforcement, per-artifact SHA-256 remote
// caching, checkpoint resume resolution, ARC-07 exit normalization, and local
// cryptographic verification with atomic publish-after-verify.
package orchestrator
