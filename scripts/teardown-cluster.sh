#!/usr/bin/env bash
# Removes everything incident-agent put on the cluster, including any
# fault still applied from an interrupted scenario run.
set -euo pipefail
cd "$(dirname "$0")/.."

pkill -f "port-forward --address 127.0.0.1 svc/prometheus" 2>/dev/null || true
for d in scenarios/*/; do
  kubectl delete -f "${d}manifest.yaml" --ignore-not-found --wait=true --timeout=60s 2>/dev/null || true
done
kubectl delete -f deploy/monitoring/prometheus.yaml --ignore-not-found
kubectl delete -f deploy/monitoring/kube-state-metrics.yaml --ignore-not-found
kubectl delete -f deploy/monitoring/rbac.yaml --ignore-not-found
kubectl delete -f deploy/namespace/namespace.yaml --ignore-not-found
echo "incident-agent cluster resources removed."
