// Package k8stools implements read-only MCP tools for a single Kubernetes
// namespace, in the same spirit as devops-mcp's internal/tools: no shell,
// explicit argument arrays, a fixed allowlist, secrets redacted before the
// text ever reaches the model.
package k8stools

import (
	"context"
	"errors"
	"os/exec"
	"time"
)

// Runner executes kubectl with a timeout. Production code uses Exec.
type Runner interface {
	Run(ctx context.Context, args ...string) (stdout string, exitCode int, err error)
}

// Exec runs real kubectl commands. Arguments are passed as an array
// straight to execve, never through a shell.
type Exec struct {
	Kubeconfig string
	Timeout    time.Duration
}

const defaultTimeout = 15 * time.Second
const maxOutput = 64 << 10 // 64 KiB: enough for any read-only kubectl answer, caps a runaway tool result

func (e Exec) Run(ctx context.Context, args ...string) (string, int, error) {
	timeout := e.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if e.Kubeconfig != "" {
		args = append([]string{"--kubeconfig", e.Kubeconfig}, args...)
	}
	cmd := exec.CommandContext(ctx, "kubectl", args...) //nolint:gosec // G204: fixed binary, args is a typed array, see package doc
	out, err := cmd.Output()
	if len(out) > maxOutput {
		out = out[:maxOutput]
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		stderr := exitErr.Stderr
		if len(stderr) > 2<<10 {
			stderr = stderr[:2<<10]
		}
		return string(out) + string(stderr), exitErr.ExitCode(), nil
	}
	if err != nil {
		return "", -1, err
	}
	return string(out), 0, nil
}
