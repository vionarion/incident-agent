package k8stools

// Config is the allowlist every tool checks before touching the cluster.
type Config struct {
	// Namespace is the only namespace any tool may read. There is no
	// "all namespaces" option: an incident agent for one app does not
	// need to see the rest of the cluster.
	Namespace string
	// Kinds allowed for k8s_get / k8s_describe.
	Kinds []string
	// PromBaseURL is the single allowlisted Prometheus HTTP API base
	// (e.g. http://127.0.0.1:9090). Empty disables prom_query.
	PromBaseURL string
}

func (c *Config) kindAllowed(kind string) bool {
	for _, k := range c.Kinds {
		if k == kind {
			return true
		}
	}
	return false
}

// DefaultKinds is the read-only, namespaced resource set an on-call agent
// needs to diagnose a pod/deployment/service incident.
var DefaultKinds = []string{"pod", "deployment", "replicaset", "service", "endpoints", "pvc", "event", "configmap"}
