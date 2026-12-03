package agent

import (
	"context"
	"os/exec"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ServerSpec is one MCP server to spawn as a subprocess for a run: the
// binary and its arguments. Running real binaries over stdio (not an
// in-process fake) is what actually exercises the allowlist and the
// read-only guarantees end to end.
type ServerSpec struct {
	Name string
	Path string
	Args []string
}

// Connect starts every server in specs and returns live tool sessions
// plus a function that closes all of them.
func Connect(ctx context.Context, client *mcp.Client, specs []ServerSpec) ([]Session, func(), error) {
	var sessions []Session
	var sessionObjs []*mcp.ClientSession
	closeAll := func() {
		for _, s := range sessionObjs {
			_ = s.Close()
		}
	}
	for _, spec := range specs {
		cmd := exec.CommandContext(ctx, spec.Path, spec.Args...) //nolint:gosec // G204: operator-controlled binary path and args from main's flags
		session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
		if err != nil {
			closeAll()
			return nil, nil, err
		}
		sessionObjs = append(sessionObjs, session)
		sessions = append(sessions, Session{Name: spec.Name, Client: session})
	}
	return sessions, closeAll, nil
}
