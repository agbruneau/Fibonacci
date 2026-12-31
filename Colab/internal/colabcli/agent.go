package colabcli

import (
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
)

//go:embed embedded/remote_agent.py
var remoteAgentScript []byte

const sshRemoteBootstrapPyExpr = `import sys;line=sys.stdin.buffer.readline(64);n=int(line);assert 0<n<=1048576;code=sys.stdin.buffer.read(n);assert len(code)==n;exec(compile(code,"remote_agent.py","exec"),{"__name__":"__main__"})`

// SSHRemoteBootstrapCmd is the constant remote command passed to OpenSSH without
// any user-input interpolation. It reads a bounded length-prefixed Python agent
// script from stdin, asserts exact byte length, and executes it while leaving
// subsequent frames on stdin.
const SSHRemoteBootstrapCmd = `/usr/bin/python3 -I -c '` + sshRemoteBootstrapPyExpr + `'`

// RemoteAgentSource returns a defensive copy of embedded/remote_agent.py.
func RemoteAgentSource() []byte {
	out := make([]byte, len(remoteAgentScript))
	copy(out, remoteAgentScript)
	return out
}

// GenerateAgentNonce returns a 32-character random hexadecimal sentinel nonce.
func GenerateAgentNonce() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return ""
	}
	return hex.EncodeToString(b[:])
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
