// Command incident-agent takes one alert (Alertmanager-style JSON) and
// writes a root-cause report for it, using the read-only MCP servers in
// this repo and (optionally) devops-mcp for node-level signals. This is
// the single-incident entry point; cmd/incident-eval runs the same loop
// in bulk over the scenario suite and scores it.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/vionarion/incident-agent/internal/agent"
)

func main() {
	alertPath := flag.String("alert", "", "path to an Alertmanager-style alert JSON file")
	outPath := flag.String("out", "", "path to write the report (default: stdout)")
	model := flag.String("model", "anthropic/claude-haiku-5.5", "OpenRouter model id")
	baseURL := flag.String("base-url", "https://openrouter.ai/api/v1", "OpenAI-compatible API base URL")
	keyEnv := flag.String("key-env", "OPENROUTER_API_KEY", "env var holding the API key")
	k8sMCPBin := flag.String("k8s-mcp", "./bin/k8s-mcp", "path to the k8s-mcp binary")
	namespace := flag.String("namespace", "incident-lab", "namespace k8s-mcp may read")
	promURL := flag.String("prom-url", "http://127.0.0.1:19090", "Prometheus base URL")
	devopsMCPBin := flag.String("devops-mcp", "", "optional path to a devops-mcp binary for node-level tools")
	devopsConfig := flag.String("devops-mcp-config", "", "config file for -devops-mcp")
	maxSteps := flag.Int("max-steps", agent.DefaultLimits.MaxSteps, "max model calls before giving up")
	flag.Parse()

	if *alertPath == "" {
		log.Fatal("-alert is required")
	}
	key := os.Getenv(*keyEnv)
	if key == "" {
		log.Fatalf("%s is not set", *keyEnv)
	}
	raw, err := os.ReadFile(*alertPath) //nolint:gosec // G304: operator-supplied path via -alert
	if err != nil {
		log.Fatal(err)
	}
	var alert agent.Alert
	if err := json.Unmarshal(raw, &alert); err != nil {
		log.Fatal(err)
	}

	specs := []agent.ServerSpec{
		{Name: "k8s-mcp", Path: *k8sMCPBin, Args: []string{"-namespace", *namespace, "-prom-url", *promURL}},
	}
	if *devopsMCPBin != "" {
		specs = append(specs, agent.ServerSpec{Name: "devops-mcp", Path: *devopsMCPBin, Args: []string{"-config", *devopsConfig}})
	}

	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "incident-agent", Version: "0.1.0"}, nil)
	sessions, closeAll, err := agent.Connect(ctx, client, specs)
	if err != nil {
		log.Fatal(err)
	}
	defer closeAll()

	m := &agent.OpenAICompatible{BaseURL: *baseURL, APIKey: key, Model: *model}
	limits := agent.DefaultLimits
	limits.MaxSteps = *maxSteps
	res := agent.Run(ctx, m, sessions, alert, limits)

	out := os.Stdout
	if *outPath != "" {
		f, err := os.Create(*outPath) //nolint:gosec // G304: operator-supplied path via -out
		if err != nil {
			log.Fatal(err)
		}
		defer func() { _ = f.Close() }()
		out = f
	}
	if res.Error != "" {
		log.Printf("run error: %s", res.Error)
	}
	fmt.Fprintf(out, "%s\n\n---\nsteps: %d, tokens: %d/%d, cost: $%.4f, time: %s\n",
		res.Report, res.Steps, res.Usage.PromptTokens, res.Usage.CompletionTokens, res.Usage.CostUSD, res.Duration.Round(time.Millisecond))
}
