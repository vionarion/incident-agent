# incident-agent eval: deepseek/deepseek-v4.1-flash-1017

**9/9 passed**, 46 model calls, 204054 prompt + 11473 completion tokens, $0.0128 total

| scenario | result | confidence | steps | tokens in/out | cost, $ | time, s |
|---|---|---|---|---|---|---|
| oomkill | PASS | High | 4 | 16663/1178 | 0.0011 | 12.8 |
| crashloop-bad-config | PASS | High | 4 | 10566/844 | 0.0016 | 5.2 |
| image-pull-error | PASS | High | 4 | 12390/772 | 0.0006 | 6.5 |
| failing-probe | PASS | High | 4 | 18038/1008 | 0.0011 | 7.3 |
| disk-pressure-eviction | PASS | High | 4 | 17941/1054 | 0.0006 | 8.5 |
| cpu-throttle-latency | PASS | High | 5 | 23584/1543 | 0.0018 | 13.2 |
| pending-unschedulable | PASS | High | 7 | 33939/1613 | 0.0017 | 13.8 |
| missing-configmap | PASS | High | 7 | 30613/1458 | 0.0031 | 8.4 |
| service-no-endpoints | PASS | High | 7 | 40320/2003 | 0.0013 | 14.5 |

## Tools

| tool | calls | errors | avg output, tokens ≈ |
|---|---|---|---|
| k8s_describe | 12 | 1 | 547 |
| k8s_events | 9 | 0 | 2820 |
| k8s_get | 15 | 2 | 39 |
| k8s_logs | 9 | 2 | 113 |
| prom_query | 38 | 0 | 205 |
