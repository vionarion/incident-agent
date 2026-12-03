// Command k8s-mcp is a read-only MCP server exposing kubectl-based
// inspection tools scoped to one Kubernetes namespace, for an on-call
// agent to diagnose pod/deployment/service incidents without being able
// to change anything. See internal/k8stools for the security model.
package main

import (
	"context"
	"flag"
	"log"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/vionarion/incident-agent/internal/k8stools"
)

func main() {
	namespace := flag.String("namespace", "incident-lab", "the only namespace tools may read")
	kubeconfig := flag.String("kubeconfig", "", "path to kubeconfig (empty = default)")
	promURL := flag.String("prom-url", "", "Prometheus base URL, e.g. http://127.0.0.1:9090 (empty disables prom_query)")
	timeout := flag.Duration("timeout", 15*time.Second, "timeout for each kubectl call")
	flag.Parse()

	cfg := &k8stools.Config{Namespace: *namespace, Kinds: k8stools.DefaultKinds, PromBaseURL: *promURL}
	run := k8stools.Exec{Kubeconfig: *kubeconfig, Timeout: *timeout}

	server := mcp.NewServer(&mcp.Implementation{Name: "k8s-mcp", Version: "0.1.0"}, nil)
	k8stools.New(run, cfg).Register(server)

	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		log.Fatal(err)
	}
}
