# Control Tower

`asdlc-init` and the repositories it creates work with the Agent Control Tower in [agent-control-tower](https://github.com/m-ujaffer/agent-control-tower). The contract follows the routes that the tower has today. Registration, checks, telemetry and the kill switch were tested against a running tower, version 0.1.0.

## Routes in use

| Caller | Route | Purpose |
|---|---|---|
| Wizard | `GET /healthz`, `GET /api/v1/policies` | Show whether the tower answers and how many policies it enforces |
| `register` | `POST /api/v1/manifests` | Create or update the agent from `control-tower.yaml` |
| `audit --report-to-tower` | `POST /api/v1/checks` | Add the tower's pre-deploy checks to the report |
| Complete stacks | `POST /api/v1/decide` | Policy decision and kill switch, before model and tool calls |
| Complete stacks | `POST /otlp/v1/logs` | Heartbeat every 30 seconds |
| Coding agent hooks | `POST /otlp/v1/logs` | One record per tool call, with names and results only |
| Collector | `POST /otlp/v1/traces` | `gen_ai.*` spans, when OpenTelemetry is on |

"Complete stacks" are the ones without the `[starter]` mark in the wizard. A starter reads only the local kill switch.

The team in `owner_squad` must exist in the tower before the first `register`.

## Settings

| Variable | Used for |
|---|---|
| `CONTROL_TOWER_URL` | Base URL. It wins over the URL in the manifest |
| `CONTROL_TOWER_TOKEN` | Bearer token for `register` and `audit`. See gap 3 |
| `CONTROL_TOWER_ACTOR` | The `x-ct-actor` header. The default is `api:asdlc-init` |
| `CONTROL_TOWER_DECIDE_TOKEN` | `x-ct-decide-token`, for services |
| `CONTROL_TOWER_INGEST_TOKEN` | `x-ct-ingest-token`, for telemetry |

## Kill switch

A hold in the tower (`POST /api/v1/holds`) stops an agent. The service then answers 503 with the code `killed`, and `/health/agent` reports `stopped`. The tower lets a decision be reused for 30 seconds, so a stop or a release takes up to 30 seconds to arrive. `AGENT_KILL_SWITCH=true` stops a service without a tower, at once after a restart.

## Gaps in the tower

These parts of `asdlc-init` are finished and wait for the tower. Until then the commands say that the route is missing, and everything else works.

### 1. Store compliance reports

`audit --report-to-tower` sends the report here:

```
POST /api/v1/agents/{key}/compliance-reports
{"status": "pass|warn|fail", "policy_checksum": "sha256:...",
 "findings": [{"rule": "...", "status": "pass|warn|fail", "message": "...", "path": "..."}]}
```

`asdlc-init` needs: any 2xx answer, a 404 with an error message when the agent is unknown, and the newest report shown with the agent. Today the route does not exist, and the CLI prints a note.

### 2. Governance bundles

`sync --from-tower` downloads approved governance files:

```
GET /api/v1/governance/bundles/{policy_profile}
200, body: tar.gz
X-Policy-Version: 1.4.0
X-Content-SHA256: <hex digest of the body>
```

`asdlc-init` needs: regular files only, at their path in the repository, and only under `.agents/`, `.claude/`, `.codex/`, `.cursor/`, `.gemini/`, `.grok/`, `.opencode/`, `.github/`, `.gitlab/`, `.tekton/`, `scripts/hooks/` and `scripts/ci/`, or one of `SECURITY.md`, `lefthook.yml`, `.editorconfig`, `.gitleaks.toml`, `CODEOWNERS` and `Jenkinsfile`. A wrong digest or any other path is refused.

### 3. Login for machines

With OIDC on, the tower accepts browser sessions only. `register`, `audit --report-to-tower` and pipelines have no way to sign in.

`asdlc-init` needs: `Authorization: Bearer <token>` accepted on `/api/v1/manifests`, `/api/v1/checks`, `/api/v1/policies` and the two routes above. It already sends the header when `CONTROL_TOWER_TOKEN` is set.

### 4. Keep agent audit events and heartbeats

The tower accepts these two log events and does not store them: `asdlc.agent_audit` from the coding agent hooks and `asdlc.heartbeat` from services. Both carry the resource attribute `controltower.agent_key`.

`asdlc-init` needs: the last heartbeat shown per agent, from the attribute `asdlc.status` and the JSON status in the log body, and the audit events listed per agent with `asdlc.hook`, `asdlc.outcome`, `asdlc.guardrail` and `gen_ai.tool.name`.
