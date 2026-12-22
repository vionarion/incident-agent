// Command incident-eval runs the scenario suite in scenarios/ against a
// real k3s namespace, for one or more models, and writes a scored report
// with tokens and cost per scenario — the same idea as devops-mcp's
// cmd/devops-eval, extended to inject a real fault into the cluster
// instead of a fixture host.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/vionarion/incident-agent/internal/agent"
	"github.com/vionarion/incident-agent/internal/scenario"
)

func main() {
	scenariosDir := flag.String("scenarios", "scenarios", "directory with scenario subdirectories")
	models := flag.String("models", "anthropic/claude-haiku-5.5,deepseek/deepseek-v4.1-flash-1017", "comma-separated OpenRouter model ids")
	baseURL := flag.String("base-url", "https://openrouter.ai/api/v1", "OpenAI-compatible API base URL")
	keyEnv := flag.String("key-env", "OPENROUTER_API_KEY", "env var holding the API key")
	k8sMCPBin := flag.String("k8s-mcp", "./bin/k8s-mcp", "path to the k8s-mcp binary")
	namespace := flag.String("namespace", "incident-lab", "namespace k8s-mcp may read")
	promURL := flag.String("prom-url", "http://127.0.0.1:19090", "Prometheus base URL")
	devopsMCPBin := flag.String("devops-mcp", "", "optional path to a devops-mcp binary for node-level tools")
	devopsConfig := flag.String("devops-mcp-config", "", "config file for -devops-mcp")
	outDir := flag.String("out", "evals/results", "directory for the markdown and JSON reports")
	only := flag.String("only", "", "run only scenarios whose name contains this string")
	runs := flag.Int("runs", 1, "how many times to run every scenario")
	rescore := flag.String("rescore", "", "re-score a saved JSON report against the current scenarios, without calling a model")
	flag.Parse()

	if *rescore != "" {
		if err := rescoreReport(*rescore, *scenariosDir); err != nil {
			log.Fatal(err)
		}
		return
	}

	key := os.Getenv(*keyEnv)
	if key == "" {
		log.Fatalf("%s is not set", *keyEnv)
	}
	all, err := scenario.LoadScenarios(*scenariosDir)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(*outDir, 0o750); err != nil {
		log.Fatal(err)
	}

	for _, modelID := range strings.Split(*models, ",") {
		modelID = strings.TrimSpace(modelID)
		if modelID == "" {
			continue
		}
		m := &agent.OpenAICompatible{BaseURL: *baseURL, APIKey: key, Model: modelID}
		var results []agent.Result
		for _, s := range all {
			if *only != "" && !strings.Contains(s.Name, *only) {
				continue
			}
			for run := 1; run <= *runs; run++ {
				log.Printf("=== %s / %s (run %d/%d) ===", modelID, s.Name, run, *runs)
				r := runScenario(s, m, *k8sMCPBin, *namespace, *promURL, *devopsMCPBin, *devopsConfig)
				status := "PASS"
				if !r.Passed {
					status = "FAIL " + strings.Join(r.Failures, "; ")
				}
				log.Printf("%-28s %s (steps %d, confidence %s, $%.4f)", s.Name, status, r.Steps, r.Confidence, r.Usage.CostUSD)
				results = append(results, r)
			}
		}
		base := filepath.Join(*outDir, time.Now().Format("2006-01-02")+"-"+slug(modelID))
		if err := writeReports(base, results); err != nil {
			log.Fatal(err)
		}
		log.Println(base + ".md")
	}
}

// rescoreReport rewrites a saved report (JSON and markdown) using the current expectations.
func rescoreReport(path, scenariosDir string) error {
	all, err := scenario.LoadScenarios(scenariosDir)
	if err != nil {
		return err
	}
	expect := map[string]scenario.Expect{}
	for _, s := range all {
		expect[s.Name] = s.Expect
	}
	data, err := os.ReadFile(path) //nolint:gosec // G304: operator-supplied report path
	if err != nil {
		return err
	}
	var results []agent.Result
	if err := json.Unmarshal(data, &results); err != nil {
		return err
	}
	for i := range results {
		r := &results[i]
		e, ok := expect[r.Scenario]
		if !ok {
			return fmt.Errorf("unknown scenario %q in %s", r.Scenario, path)
		}
		if r.Error == "" {
			r.Failures = scenario.Score(e, *r)
			r.Passed = len(r.Failures) == 0
		}
	}
	return writeReports(strings.TrimSuffix(path, ".json"), results)
}

func runScenario(s scenario.Scenario, m agent.Model, k8sMCPBin, namespace, promURL, devopsMCPBin, devopsConfig string) agent.Result {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()

	if err := s.Apply(ctx); err != nil {
		return failed(s.Name, m.Name(), "apply: "+err.Error())
	}
	defer func() {
		cctx, ccancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer ccancel()
		_ = s.Cleanup(cctx)
	}()

	if err := s.WaitForFault(ctx); err != nil {
		return failed(s.Name, m.Name(), "wait: "+err.Error())
	}

	raw, err := os.ReadFile(s.AlertPath()) //nolint:gosec // G304: scenario dir is operator-controlled, loaded via LoadScenarios
	if err != nil {
		return failed(s.Name, m.Name(), "read alert: "+err.Error())
	}
	var alert agent.Alert
	if err := json.Unmarshal(raw, &alert); err != nil {
		return failed(s.Name, m.Name(), "parse alert: "+err.Error())
	}

	specs := []agent.ServerSpec{
		{Name: "k8s-mcp", Path: k8sMCPBin, Args: []string{"-namespace", namespace, "-prom-url", promURL}},
	}
	if devopsMCPBin != "" {
		specs = append(specs, agent.ServerSpec{Name: "devops-mcp", Path: devopsMCPBin, Args: []string{"-config", devopsConfig}})
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "incident-eval", Version: "0.1.0"}, nil)
	sessions, closeAll, err := agent.Connect(ctx, client, specs)
	if err != nil {
		return failed(s.Name, m.Name(), "connect: "+err.Error())
	}
	defer closeAll()

	r := agent.Run(ctx, m, sessions, alert, agent.DefaultLimits)
	r.Scenario = s.Name
	r.Failures = scenario.Score(s.Expect, r)
	r.Passed = len(r.Failures) == 0
	return r
}

func failed(name, model, msg string) agent.Result {
	return agent.Result{Scenario: name, Model: model, Error: msg, Failures: []string{msg}}
}

func writeReports(base string, results []agent.Result) error {
	md, err := os.Create(base + ".md") //nolint:gosec // G304: path built from the operator's -out flag
	if err != nil {
		return err
	}
	defer func() { _ = md.Close() }()
	if err := scenario.WriteMarkdown(md, results); err != nil {
		return err
	}
	data, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(base+".json", data, 0o600)
}

var nonSlug = regexp.MustCompile(`[^a-z0-9.]+`)

func slug(s string) string {
	return strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(s), "-"), "-")
}
