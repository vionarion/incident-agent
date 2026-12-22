package k8stools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Handlers holds the dependencies shared by all k8s tool implementations.
type Handlers struct {
	run  Runner
	cfg  *Config
	http *http.Client
}

// New creates a Handlers using the given kubectl runner and allowlist config.
func New(run Runner, cfg *Config) *Handlers {
	return &Handlers{run: run, cfg: cfg, http: &http.Client{Timeout: 5 * time.Second}}
}

var readOnly = &mcp.ToolAnnotations{ReadOnlyHint: true}

// Register adds every tool to server.
func (h *Handlers) Register(server *mcp.Server) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "k8s_get",
		Description: fmt.Sprintf("List resources in the %s namespace. kind must be one of: %s. Read-only.", h.cfg.Namespace, strings.Join(h.cfg.Kinds, ", ")),
		Annotations: readOnly,
	}, h.get)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "k8s_describe",
		Description: fmt.Sprintf("Describe one resource (kind + name) in the %s namespace: status, conditions, events, container states. Read-only.", h.cfg.Namespace),
		Annotations: readOnly,
	}, h.describe)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "k8s_logs",
		Description: "Tail logs of a pod (optionally one container, optionally the previous crashed instance), up to 200 lines, secrets redacted. Read-only.",
		Annotations: readOnly,
	}, h.logs)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "k8s_events",
		Description: fmt.Sprintf("List recent events in the %s namespace, most recent last. Read-only.", h.cfg.Namespace),
		Annotations: readOnly,
	}, h.events)

	if h.cfg.PromBaseURL != "" {
		mcp.AddTool(server, &mcp.Tool{
			Name:        "prom_query",
			Description: "Run a PromQL instant query against the cluster's Prometheus (CPU, memory, restarts, throttling, disk). Read-only.",
			Annotations: readOnly,
		}, h.promQuery)
	}
}

type getIn struct {
	Kind string `json:"kind" jsonschema:"resource kind, e.g. pod, deployment, service, event"`
	Name string `json:"name,omitempty" jsonschema:"optional: a specific resource name instead of listing all"`
}

func (h *Handlers) get(ctx context.Context, _ *mcp.CallToolRequest, in getIn) (*mcp.CallToolResult, any, error) {
	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	if !h.cfg.kindAllowed(kind) {
		return errResult("kind %q is not allowed, use one of: %s", kind, strings.Join(h.cfg.Kinds, ", "))
	}
	args := []string{"get", kind, "-n", h.cfg.Namespace, "-o", "wide"}
	if in.Name != "" {
		if !validName(in.Name) {
			return errResult("invalid resource name %q", in.Name)
		}
		args = append(args, in.Name)
	}
	return h.runAndReturn(ctx, args...)
}

type describeIn struct {
	Kind string `json:"kind" jsonschema:"resource kind"`
	Name string `json:"name" jsonschema:"resource name"`
}

func (h *Handlers) describe(ctx context.Context, _ *mcp.CallToolRequest, in describeIn) (*mcp.CallToolResult, any, error) {
	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	if !h.cfg.kindAllowed(kind) {
		return errResult("kind %q is not allowed, use one of: %s", kind, strings.Join(h.cfg.Kinds, ", "))
	}
	if !validName(in.Name) {
		return errResult("a valid resource name is required, got %q", in.Name)
	}
	return h.runAndReturn(ctx, "describe", kind, in.Name, "-n", h.cfg.Namespace)
}

type logsIn struct {
	Pod       string `json:"pod" jsonschema:"pod name"`
	Container string `json:"container,omitempty" jsonschema:"optional container name"`
	Previous  bool   `json:"previous,omitempty" jsonschema:"true to read the crashed instance's logs before the last restart"`
	TailLines int    `json:"tail_lines,omitempty" jsonschema:"max 200, default 100"`
}

func (h *Handlers) logs(ctx context.Context, _ *mcp.CallToolRequest, in logsIn) (*mcp.CallToolResult, any, error) {
	if !validName(in.Pod) {
		return errResult("a valid pod name is required, got %q", in.Pod)
	}
	if in.Container != "" && !validName(in.Container) {
		return errResult("invalid container name %q", in.Container)
	}
	tail := in.TailLines
	if tail <= 0 || tail > 200 {
		tail = 100
	}
	args := []string{"logs", in.Pod, "-n", h.cfg.Namespace, "--tail", fmt.Sprint(tail)}
	if in.Container != "" {
		args = append(args, "-c", in.Container)
	}
	if in.Previous {
		args = append(args, "-p")
	}
	return h.runAndReturn(ctx, args...)
}

func (h *Handlers) events(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
	return h.runAndReturn(ctx, "get", "events", "-n", h.cfg.Namespace, "--sort-by=.lastTimestamp")
}

type promIn struct {
	Query string `json:"query" jsonschema:"PromQL instant query, e.g. container_memory_working_set_bytes{namespace=\"incident-lab\"}"`
}

func (h *Handlers) promQuery(ctx context.Context, _ *mcp.CallToolRequest, in promIn) (*mcp.CallToolResult, any, error) {
	if in.Query == "" {
		return errResult("query is required")
	}
	u := strings.TrimRight(h.cfg.PromBaseURL, "/") + "/api/v1/query?" + url.Values{"query": {in.Query}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return errResult("build request: %v", err)
	}
	resp, err := h.http.Do(req)
	if err != nil {
		return errResult("prometheus unreachable: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<10))
	var pretty map[string]any
	if json.Unmarshal(body, &pretty) == nil {
		if b, err := json.MarshalIndent(pretty, "", "  "); err == nil {
			body = b
		}
	}
	return textResult(Redact(string(body)))
}

func (h *Handlers) runAndReturn(ctx context.Context, args ...string) (*mcp.CallToolResult, any, error) {
	out, exitCode, err := h.run.Run(ctx, args...)
	if err != nil {
		return errResult("kubectl %s: %v", strings.Join(args, " "), err)
	}
	out = Redact(out)
	if exitCode != 0 {
		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: out}}}, nil, nil
	}
	return textResult(out)
}

func textResult(s string) (*mcp.CallToolResult, any, error) {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}, nil, nil
}

func errResult(format string, a ...any) (*mcp.CallToolResult, any, error) {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: fmt.Sprintf(format, a...)}}}, nil, nil
}
