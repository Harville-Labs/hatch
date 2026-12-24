# Monitoring

The gateway, the hatch API, the idler and the [egress proxy](egress.md) each serve Prometheus metrics, a liveness check and a readiness check on one port, 9090 by default. The chart can add a PodMonitor, a Grafana dashboard and alert rules for the [Prometheus Operator](https://prometheus-operator.dev/). All three are off by default.

## Turn it on

With [kube-prometheus-stack](https://github.com/prometheus-community/helm-charts/tree/main/charts/kube-prometheus-stack) in the namespace `monitoring`, installed as the release `kube-prometheus-stack`:

```yaml
metrics:
  networkPolicy:
    namespace: monitoring
  podMonitor:
    enabled: true
    labels:
      release: kube-prometheus-stack
  dashboard:
    enabled: true
  prometheusRule:
    enabled: true
    labels:
      release: kube-prometheus-stack
```

kube-prometheus-stack's Prometheus picks up only PodMonitors and PrometheusRules labeled with its release, unless you set its `podMonitorSelectorNilUsesHelmValues` and `ruleSelectorNilUsesHelmValues` to `false`. Its Grafana loads every ConfigMap labeled `grafana_dashboard: "1"` in the namespaces its dashboard sidecar searches. If the sidecar searches only its own namespace, set `metrics.dashboard.namespace: monitoring`.

The PodMonitor sets each target's `job` label to `hatch-gateway`, `hatch-api`, `hatch-idler` or `hatch-egress`. The dashboard and the alerts select on it.

## Who can scrape

`metrics.networkPolicy.enabled` is on by default. It adds a NetworkPolicy for each component that admits the metrics port only from pods in `metrics.networkPolicy.namespace` (default `monitoring`), narrowed to `metrics.networkPolicy.podLabels` if you set them. The gateway's SSH port and the API's SSH and HTTP ports stay open to every pod, as they were before. Workspaces can't reach any of them: their own NetworkPolicy lets them reach only DNS and the internet.

The kubelet probes the same port from the pod's node. Kubernetes network plugins admit that traffic whatever the policy says; the end-to-end test runs the probes with the policies on.

## The dashboard

The dashboard, `hatch`, answers four questions for one release namespace:

- **What's up.** Gateway, API and idler targets, whether the API could list the inventory, Users, running and sleeping workspaces, and open SSH sessions.
- **Who owns what.** Every workspace with its owner, state and size, each User's quota use, and each workspace's CPU and memory from cAdvisor.
- **Logins and wakes.** Logins, refused key offers by reason, wake time (median and 95th percentile), wakes by result, and host key refusals.
- **MCP, builds and the idler.** Tool calls by tool and result, refused bearer tokens, builds by state and owner, suspensions, and the time since the idler's last round.

## Metrics

Every name starts with `hatch_`. Labels hold a User's name, a workspace's name, a tool name, or one of a fixed set of results and reasons. No label holds an SSH key, a token, an address, a tool's arguments or anything from inside a workspace.

| Metric | Type | Labels | From | Meaning |
|---|---|---|---|---|
| `hatch_gateway_logins_total` | counter | `target` | gateway | Logins the gateway routed upstream. `target` is `workspace` or `api`. |
| `hatch_gateway_login_refusals_total` | counter | `target`, `reason` | gateway | Public key offers the gateway refused. See [Refusal reasons](#refusal-reasons). |
| `hatch_gateway_wake_duration_seconds` | histogram | `result` | gateway | Time from resuming a sleeping workspace to the login settling. `result` is `ready`, `timeout` or `error`. Wakes from `wake_workspace` aren't counted. |
| `hatch_gateway_sessions` | gauge | `target` | gateway | SSH connections the gateway is piping now. |
| `hatch_gateway_host_key_refusals_total` | counter | `target` | gateway | Upstream host keys that didn't match the pin. |
| `hatch_api_tool_calls_total` | counter | `tool`, `result` | API | MCP tool calls over SSH and HTTP. `result` is `ok` or `error`. A tool the server doesn't have counts as `unknown`. |
| `hatch_api_http_token_refusals_total` | counter | `reason` | API | Bearer tokens the HTTP endpoint refused. `reason` is `invalid` (signature, issuer, audience or expiry), `unmapped` (no User or several map the identity) or `error` (the API couldn't check it). |
| `hatch_api_workspace_start_duration_seconds` | histogram | `source`, `result` | API | Time from asking for a workspace until it is ready. `source` is `new` (`create_workspace`) or `pool` (`request_workspace`). `result` is `ready`, `timeout` (10 minutes) or `error`. A workspace deleted or put to sleep before it is ready isn't counted. |
| `hatch_inventory_up` | gauge | | API | 1 when the API listed Users, workspaces and builds for this scrape. |
| `hatch_workspace_info` | gauge | `workspace`, `owner`, `state`, `size` | API | One series per workspace. `owner` is empty when no User owns it. `state` is `running`, `starting`, `suspended` or `expired`. |
| `hatch_quota_limit` | gauge | `owner`, `resource` | API | Each User's quota. `resource` is `workspaces`, `cpu` (cores), `memory` or `storage` (bytes), or `gpu`. |
| `hatch_quota_used` | gauge | `owner`, `resource` | API | What the User's workspaces count against it, summed the way the MCP tools enforce quota. |
| `hatch_builds` | gauge | `owner`, `state` | API | Build Jobs Kubernetes keeps, for an hour after they finish. `state` is `running`, `succeeded` or `failed`. |
| `hatch_egress_requests_total` | counter | `result` | egress proxy | Tunnels and requests workspaces asked for. `result` is `allowed`, `refused` (by a rule) or `failed`. The proxy's log names the workspace, host and reason. |
| `hatch_idler_rounds_total` | counter | `result` | idler | Rounds over every workspace. `error` means the idler couldn't list them. |
| `hatch_idler_last_round_timestamp_seconds` | gauge | | idler | When the last round finished. |
| `hatch_idler_suspensions_total` | counter | `result` | idler | Workspaces suspended for idleness. `error` means the patch failed. |
| `hatch_idler_update_restarts_total` | counter | `step`, `result` | idler | Restarts of unused workspaces onto new images. `step` is `suspend` or `resume`; `error` means the patch failed. |
| `hatch_idler_unanswered_reports_total` | counter | | idler | Activity reports that didn't come, or came malformed. Such a workspace keeps running. |

Each component also serves the Go runtime's `go_*` and the process's `process_*` metrics.

The API lists Users, Sandboxes and build Jobs at each scrape, with a 10-second limit. A Prometheus that scrapes every 30 seconds adds three list calls to the Kubernetes API each time.

### Refusal reasons

| Reason | Meaning |
|---|---|
| `unproven` | The client named a key without signing with it, and the workspace is asleep. Every login to a sleeping workspace starts this way, so the dashboard leaves it out. |
| `key_not_authorized` | The owner's `spec.sshKeys`, or for the API no User's, holds the key. A client that offers several keys is counted once per key it doesn't own. |
| `key_shared` | More than one User lists the key, so it can't say who logs in to the API. |
| `invalid_name` | The username isn't a DNS-1123 label. |
| `not_found`, `not_workspace`, `no_owner`, `owner_not_found` | The Sandbox is missing, unlabeled, has no owner label, or its owner has no User. |
| `expired` | The workspace passed its ttl. |
| `over_quota` | Waking the workspace would pass its owner's quota. |
| `wake_timeout` | The workspace didn't become ready within `HATCH_WAKE_TIMEOUT`. |
| `error` | Anything else, such as a Kubernetes API error. The gateway's log says what. |

## Alerts

| Alert | Fires when | Severity |
|---|---|---|
| `HatchGatewayDown` | No gateway target is up for 5 minutes. | critical |
| `HatchAPIDown` | No API target is up for 5 minutes. | critical |
| `HatchIdlerDown` | No idler target is up for 15 minutes. | warning |
| `HatchInventoryFailing` | The API can't list the inventory for 10 minutes. | warning |
| `HatchWakesFailing` | More than a quarter of wakes in 15 minutes timed out or failed. | warning |
| `HatchWakesSlow` | The 95th percentile wake over 30 minutes takes more than 60 seconds. | warning |
| `HatchBuildsFailing` | At least 3 builds kept failed, and more failed than succeeded. | warning |
| `HatchUserAtQuota` | A User uses all of a resource's quota for 15 minutes. | info |

The rules live in [charts/hatch/files/prometheus-rules.yaml](https://github.com/Harville-Labs/hatch/blob/main/charts/hatch/files/prometheus-rules.yaml). `test/e2e/run.sh` runs `promtool check rules` on them and the unit tests in `test/prometheus/rules_test.yaml`.

## Probes

| Path | Answers 200 when |
|---|---|
| `/healthz` | The process serves HTTP. The idler also needs a round to have finished within three intervals plus a minute, so a hung idler is restarted. |
| `/readyz` | The API, the idler and the egress proxy serve. The gateway also needs sshpiperd to accept a TCP connection on port 2222. |

The chart points each Deployment's liveness probe at `/healthz` and its readiness probe at `/readyz`.

## Why the gateway serves its own port

The gateway is sshpiperd running hatch as a plugin. sshpiperd starts the plugin as a child process and talks gRPC to it over stdin and stdout, so it has no way to pass a scrape on. The plugin opens its own listener instead. It runs in the gateway pod's network namespace, so the port is the pod's port. sshpiperd's own metrics plugin does the same.

## Logs

`logging.format` (`text` or `json`) and `logging.level` (`debug`, `info`, `warn` or `error`) apply to every component, sshpiperd included. At `debug`, the API logs why it refused each bearer token. It never logs the token.
