#!/usr/bin/env bash
# Creates the incident-lab namespace and a namespace-scoped, resource-capped
# Prometheus + kube-state-metrics, then port-forwards Prometheus to
# 127.0.0.1:9090 only (no NodePort, nothing reachable off the host).
set -euo pipefail
cd "$(dirname "$0")/.."

kubectl apply -f deploy/namespace/namespace.yaml
kubectl apply -f deploy/monitoring/rbac.yaml
kubectl apply -f deploy/monitoring/kube-state-metrics.yaml
kubectl apply -f deploy/monitoring/prometheus.yaml

kubectl -n incident-monitoring rollout status deployment/kube-state-metrics --timeout=120s
kubectl -n incident-monitoring rollout status deployment/incident-prometheus --timeout=120s

# 9090 is taken by another project's Prometheus on this shared host; use
# 19090 so we never touch it.
pkill -f "port-forward --address 127.0.0.1 svc/prometheus" 2>/dev/null || true
nohup kubectl -n incident-monitoring port-forward --address 127.0.0.1 svc/prometheus 19090:9090 \
  > /tmp/incident-agent-prometheus-pf.log 2>&1 &
sleep 2
if ! ss -ltn 2>/dev/null | grep -q 127.0.0.1:19090; then
  echo "port-forward failed, see /tmp/incident-agent-prometheus-pf.log" >&2
  exit 1
fi
echo "Prometheus port-forwarded to http://127.0.0.1:19090 (pid $!)"
