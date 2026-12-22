# incident-agent

An LLM agent that takes one Kubernetes alert (Alertmanager-style JSON) and writes a root-cause report.
It investigates with **read-only** tools exposed over MCP and is scored against a suite of
reproducible failure scenarios.

## What is inside

- `cmd/incident-agent`: single-incident entry point (alert in, report out).
- `cmd/k8s-mcp`: read-only MCP server (`k8s_get`, `k8s_describe`, `k8s_events`, `k8s_logs`, `prom_query`), limited to one namespace by an allowlist; output is redacted.
- `cmd/incident-eval`: runs the agent over every scenario and scores the result.
- `scenarios/`: 9 failure scenarios (OOMKill, crashloop, image pull error, failing probe, disk pressure, CPU throttling, unschedulable pod, missing ConfigMap, service without endpoints). Each has a manifest, an alert and the expected root cause.
- `deploy/`: namespace and a minimal monitoring stack (Prometheus, kube-state-metrics).
- `scripts/`: set up and tear down a local test cluster.
- Optional: node-level tools from [devops-mcp](https://github.com/vionarion/devops-mcp) via `-devops-mcp`.

## Run

```
go build -o bin/ ./cmd/...
export OPENROUTER_API_KEY=...            # any OpenAI-compatible API works via -base-url
./bin/incident-agent -alert scenarios/01-oomkill/alert.json
./bin/incident-eval -models anthropic/claude-haiku-5.5
```

## Results

Both models solved 9/9 scenarios, for about a cent or two per full run
(see `evals/results/`, 2026-11-29):

| model | passed | cost per run | model calls |
|---|---|---|---|
| anthropic/claude-haiku-5.5 | 9/9 | $0.0155 | 27 |
| deepseek/deepseek-v4.1-flash-1017 | 9/9 | $0.0128 | 46 |

Pass means the report names the expected root cause, reaches the minimum confidence and stays within the step limit.
Nine scenarios and one run per model are a small sample; treat this as a smoke test, not a benchmark.

## Safety

The agent can only read. `k8s-mcp` is started with one allowed namespace (`-namespace`, default `incident-lab`), tool output is passed through a redaction filter, and the loop has a step limit.
These guards are not yet covered by automated tests (the repo has no Go unit tests), so treat them as a design intent verified only by the scenario runs.

## Requirements and limits

- A local test cluster (`scripts/setup-cluster.sh`, k3s-style) with the monitoring stack from `deploy/`; the scenarios inject faults into it.
- Go to build the binaries, and an API key for an OpenAI-compatible endpoint.
- Two models and one run each so far; no statistical claims.
