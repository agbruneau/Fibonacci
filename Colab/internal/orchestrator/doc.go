// Package orchestrator coordinates FibColab workflows (auth-check, plan,
// probe, run, cross-verify, session, stop) over an injectable colabcli.Client
// with guaranteed teardown leases, exit code normalization, and local
// cryptographic verification.
package orchestrator
