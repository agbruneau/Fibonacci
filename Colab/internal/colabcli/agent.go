package colabcli

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
)

//go:embed embedded/remote_agent.py
var remoteAgentScript []byte

// SSHRemoteBootstrapCmd is the constant remote command passed to OpenSSH without
// any user-input interpolation. It reads a length-prefixed Python agent script
// from stdin and executes it while leaving subsequent frames on stdin.
const SSHRemoteBootstrapCmd = `/usr/bin/python3 -I -c 'import sys;n=int(sys.stdin.buffer.readline());exec(compile(sys.stdin.buffer.read(n),"remote_agent.py","exec"),{"__name__":"__main__"})'`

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

// EncodeLengthPrefixedFrame encodes payload as "<decimal-byte-len>\n<payload>"
// for streaming over stdin to SSHRemoteBootstrapCmd / remote_agent.py.
func EncodeLengthPrefixedFrame(payload []byte) []byte {
	hdr := strconv.Itoa(len(payload)) + "\n"
	out := make([]byte, len(hdr)+len(payload))
	copy(out, hdr)
	copy(out[len(hdr):], payload)
	return out
}
