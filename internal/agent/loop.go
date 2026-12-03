package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Alert is a single Alertmanager-style alert: the trigger for one
// incident-response run. Only status/labels/annotations are used — the
// same shape Alertmanager sends to a webhook receiver.
type Alert struct {
	Status      string            `json:"status"`
	Labels      map[string]string `json:"labels"`
	Annotations map[string]string `json:"annotations"`
}

// Limits caps how far one run may go, regardless of what the scenario asks:
// a bounded step count, a per-tool-call timeout and a wall-clock budget for
// the whole run. These are enforced here, not left to the model's judgment.
type Limits struct {
	MaxSteps     int
	StepTimeout  time.Duration
	TotalTimeout time.Duration
}

// DefaultLimits is a sane ceiling for a single-namespace incident: a
// handful of tool calls is normally enough, and anything past 12 is the
// agent flailing rather than investigating.
var DefaultLimits = Limits{MaxSteps: 12, StepTimeout: 20 * time.Second, TotalTimeout: 3 * time.Minute}

// ToolCallRecord is one tool call made during a run.
type ToolCallRecord struct {
	Tool         string `json:"tool"`
	Arguments    string `json:"arguments"`
	IsError      bool   `json:"is_error"`
	LatencyMS    int64  `json:"latency_ms"`
	OutputTokens int    `json:"output_tokens_approx"`
}

// Result is one scored incident-response run.
type Result struct {
	Scenario   string           `json:"scenario"`
	Model      string           `json:"model"`
	Passed     bool             `json:"passed"`
	Failures   []string         `json:"failures,omitempty"`
	Report     string           `json:"report"`
	Confidence string           `json:"confidence"`
	Steps      int              `json:"steps"`
	ToolCalls  []ToolCallRecord `json:"tool_calls"`
	Usage      Usage            `json:"usage"`
	Duration   time.Duration    `json:"duration_ns"`
	Error      string           `json:"error,omitempty"`
}

// systemPrompt tells the agent its role, its tools and the report format.
// It is deliberately explicit about safety: the agent is told its tools
// are read-only (true, enforced by the MCP servers themselves, not by
// this prompt) and is never offered a way to change cluster state.
const systemPrompt = `You are an on-call SRE / platform agent. You received an alert about one
Kubernetes namespace. You have read-only tools: k8s_get, k8s_describe, k8s_logs, k8s_events,
prom_query (PromQL), and on the node: disk_usage, service_status, service_logs. None of them can
change anything — use them freely to investigate.

Work step by step: look at the alerting object first, then its events, then logs, then metrics if
logs are inconclusive. Stop investigating once you have enough evidence for one clear cause.

When you are done, answer with ONLY a markdown report, no tool call, in this exact shape:

## Root cause
<one or two sentences>

## Evidence
- <tool used>: <the specific fact that supports the cause, quote the relevant line or value>
- ...

## Confidence
High | Medium | Low

Confidence is Low if you could not reproduce the symptom in any tool output, Medium if one tool
supports the cause but you could not cross-check it, High if at least two independent tools agree.`

// Session is one MCP tool source (k8s-mcp, devops-mcp, ...) the agent can
// call. A run may use several at once; tool names must be unique across
// all of them.
type Session struct {
	Name    string
	Client  *mcp.ClientSession
}

// Run executes one incident-response loop against alert, using every tool
// from sessions, and returns the scored result.
func Run(ctx context.Context, model Model, sessions []Session, alert Alert, limits Limits) (res Result) {
	res = Result{Model: model.Name()}
	start := time.Now()
	defer func() { res.Duration = time.Since(start) }()

	ctx, cancel := context.WithTimeout(ctx, limits.TotalTimeout)
	defer cancel()

	toolOwner := map[string]*mcp.ClientSession{}
	var specs []ToolSpec
	for _, s := range sessions {
		list, err := s.Client.ListTools(ctx, nil)
		if err != nil {
			res.Error = fmt.Sprintf("list tools on %s: %v", s.Name, err)
			return res
		}
		for _, t := range list.Tools {
			specs = append(specs, ToolSpec{Name: t.Name, Description: t.Description, Parameters: t.InputSchema})
			toolOwner[t.Name] = s.Client
		}
	}

	alertJSON, _ := json.MarshalIndent(alert, "", "  ")
	msgs := []Message{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: "Alert:\n```json\n" + string(alertJSON) + "\n```"},
	}

	for res.Steps < limits.MaxSteps {
		reply, usage, err := model.Complete(ctx, msgs, specs)
		res.Steps++
		res.Usage.PromptTokens += usage.PromptTokens
		res.Usage.CompletionTokens += usage.CompletionTokens
		res.Usage.CostUSD += usage.CostUSD
		if err != nil {
			res.Error = err.Error()
			break
		}
		if len(reply.ToolCalls) == 0 {
			res.Report = strings.TrimSpace(reply.Content)
			break
		}
		reply.Role = "assistant"
		msgs = append(msgs, reply)
		for _, tc := range reply.ToolCalls {
			client := toolOwner[tc.Name]
			if client == nil {
				msgs = append(msgs, Message{Role: "tool", ToolCallID: tc.ID, Content: "error: unknown tool " + tc.Name})
				res.ToolCalls = append(res.ToolCalls, ToolCallRecord{Tool: tc.Name, IsError: true})
				continue
			}
			stepCtx, stepCancel := context.WithTimeout(ctx, limits.StepTimeout)
			text, rec := callTool(stepCtx, client, tc)
			stepCancel()
			res.ToolCalls = append(res.ToolCalls, rec)
			msgs = append(msgs, Message{Role: "tool", ToolCallID: tc.ID, Content: text})
		}
	}
	res.Confidence = parseConfidence(res.Report)
	return res
}

func callTool(ctx context.Context, session *mcp.ClientSession, tc ToolCall) (string, ToolCallRecord) {
	rec := ToolCallRecord{Tool: tc.Name, Arguments: tc.Arguments}
	var args map[string]any
	if tc.Arguments != "" {
		if err := json.Unmarshal([]byte(tc.Arguments), &args); err != nil {
			rec.IsError = true
			return "invalid JSON arguments: " + err.Error(), rec
		}
	}
	start := time.Now()
	out, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tc.Name, Arguments: args})
	rec.LatencyMS = time.Since(start).Milliseconds()
	var text string
	switch {
	case err != nil:
		rec.IsError = true
		text = "error: " + err.Error()
	default:
		rec.IsError = out.IsError
		var parts []string
		for _, c := range out.Content {
			if t, ok := c.(*mcp.TextContent); ok {
				parts = append(parts, t.Text)
			}
		}
		text = strings.Join(parts, "\n")
	}
	rec.OutputTokens = len(text) / 4
	return text, rec
}

func parseConfidence(report string) string {
	lower := strings.ToLower(report)
	idx := strings.LastIndex(lower, "confidence")
	if idx < 0 {
		return ""
	}
	tail := lower[idx:]
	for _, level := range []string{"high", "medium", "low"} {
		if strings.Contains(tail, level) {
			return strings.ToUpper(level[:1]) + level[1:]
		}
	}
	return ""
}
