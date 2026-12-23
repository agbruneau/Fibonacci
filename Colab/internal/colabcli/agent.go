package colabcli

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
)

//go:embed embedded/remote_agent.py
var remoteAgentScript []byte

// RemoteAgentSource returns a defensive copy of embedded/remote_agent.py.
func RemoteAgentSource() []byte {
	out := make([]byte, len(remoteAgentScript))
	copy(out, remoteAgentScript)
	return out
}

// EncodeAgentSpec serializes spec as compact base64-encoded JSON for --env FIBCOLAB_SPEC_B64.
func EncodeAgentSpec(spec AgentSpec) (string, error) {
	raw, err := json.Marshal(spec)
	if err != nil {
		return "", fmt.Errorf("colabcli: encode agent spec: %w", err)
	}
	return base64.StdEncoding.EncodeToString(raw), nil
}
