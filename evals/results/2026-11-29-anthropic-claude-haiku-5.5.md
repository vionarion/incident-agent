# incident-agent eval: anthropic/claude-haiku-5.5

**9/9 passed**, 27 model calls, 100460 prompt + 10949 completion tokens, $0.0155 total

| scenario | result | confidence | steps | tokens in/out | cost, $ | time, s |
|---|---|---|---|---|---|---|
| oomkill | PASS | Medium | 4 | 13416/1923 | 0.0023 | 10.1 |
| crashloop-bad-config | PASS | High | 3 | 9653/930 | 0.0014 | 5.7 |
| image-pull-error | PASS | High | 2 | 5587/799 | 0.0010 | 4.5 |
| failing-probe | PASS | High | 3 | 11371/1045 | 0.0017 | 5.8 |
| disk-pressure-eviction | PASS | Medium | 4 | 16905/1761 | 0.0026 | 9.8 |
| cpu-throttle-latency | PASS | Medium | 3 | 12781/1379 | 0.0020 | 7.3 |
| pending-unschedulable | PASS | High | 2 | 5981/795 | 0.0010 | 4.3 |
| missing-configmap | PASS | High | 3 | 11337/750 | 0.0015 | 4.5 |
| service-no-endpoints | PASS | High | 3 | 13429/1567 | 0.0021 | 8.4 |

## Tools

| tool | calls | errors | avg output, tokens ≈ |
|---|---|---|---|
| k8s_describe | 11 | 0 | 588 |
| k8s_events | 9 | 0 | 1040 |
| k8s_get | 4 | 0 | 41 |
| k8s_logs | 7 | 2 | 70 |
| prom_query | 7 | 0 | 141 |
