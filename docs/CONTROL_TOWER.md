# Control Tower

`asdlc-init` and the repositories it creates work with the Agent Control Tower in [agent-control-tower](https://github.com/m-ujaffer/agent-control-tower). The contract follows the routes that the tower has today. Registration, checks, reports, bundles, tokens, telemetry and the kill switch were tested against a running tower, version 0.1.0. Reports, bundles and tokens need a tower from January 2027 or later.

## Routes in use

| Caller | Route | Purpose |
|---|---|---|
| Wizard | `GET /healthz`, `GET /api/v1/policies` | Show whether the tower answers and how many policies it enforces |
| `register` | `POST /api/v1/manifests` | Create or update the agent from `control-tower.yaml` |
| `audit --report-to-tower` | `POST /api/v1/checks` | Add the tower's pre-deploy checks to the report |
| `audit --report-to-tower` | `POST /api/v1/agents/{key}/compliance-reports` | Store the report. The agent's page shows the newest one and the history |
| `sync --from-tower` | `GET /api/v1/governance/bundles/{policy_profile}` | Download the approved governance files |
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
| `CONTROL_TOWER_TOKEN` | Bearer token for `register` and `audit`. See [Token](#token) |
| `CONTROL_TOWER_ACTOR` | The `x-ct-actor` header. The default is `api:asdlc-init` |
| `CONTROL_TOWER_DECIDE_TOKEN` | `x-ct-decide-token`, for services |
| `CONTROL_TOWER_INGEST_TOKEN` | `x-ct-ingest-token`, for telemetry |

## Token

While OIDC is on, the commands need a token. An admin of the tower creates it at `/admin/tokens`. It starts with `ctk_`, is shown once, and expires after 90 days by default and 365 at most. It can be limited to one agent. Keep it in the secrets of your CI system.

| Command | Scopes |
|---|---|
| Wizard, connection check | `policies:read` |
| `register` | `manifests:write` |
| `audit --report-to-tower` | `checks:run`, `reports:write` |
| `sync --from-tower` | `bundles:read` |

## Compliance reports

```
{"status": "pass|warn|fail", "policy_checksum": "sha256:...",
 "findings": [{"rule": "...", "status": "pass|warn|fail", "message": "...", "path": "..."}]}
```

The status is the worst one among the findings. The agent must be registered first. On an older tower without this route, the command prints a note.

## Governance bundles

A bundle is a tar.gz with regular files at their path in the repository. The tower serves it after a second person has approved it, with its version in `X-Policy-Version` and its digest in `X-Content-SHA256`. The tower takes at most 500 files, 2 MiB packed and 10 MiB unpacked. `asdlc-init` refuses a wrong digest, and any path outside `.agents/`, `.claude/`, `.codex/`, `.cursor/`, `.gemini/`, `.grok/`, `.opencode/`, `.github/`, `.gitlab/`, `.tekton/`, `scripts/hooks/` and `scripts/ci/`, or other than `SECURITY.md`, `lefthook.yml`, `.editorconfig`, `.gitleaks.toml`, `CODEOWNERS` and `Jenkinsfile`.

## Kill switch

A hold in the tower (`POST /api/v1/holds`) stops an agent. The service then answers 503 with the code `killed`, and `/health/agent` reports `stopped`. The tower lets a decision be reused for 30 seconds, so a stop or a release takes up to 30 seconds to arrive. `AGENT_KILL_SWITCH=true` stops a service without a tower, at once after a restart.

## Gaps in the tower

These parts wait for the tower. Everything else works without them.

### 1. Keep agent audit events and heartbeats

The tower accepts these two log events and does not store them: `asdlc.agent_audit` from the coding agent hooks and `asdlc.heartbeat` from services. Both carry the resource attribute `controltower.agent_key`.

`asdlc-init` needs: the last heartbeat shown per agent, from the attribute `asdlc.status` and the JSON status in the log body, and the audit events listed per agent with `asdlc.hook`, `asdlc.outcome`, `asdlc.guardrail` and `gen_ai.tool.name`.

### 2. Bundles with the files of every coding agent

The tower accepts bundle files under `.claude/`, `.github/`, `.gitlab/` and `scripts/hooks/`, and five files at the top level. It refuses the other paths that `asdlc-init` can update.

`asdlc-init` needs: `.agents/`, `.codex/`, `.cursor/`, `.gemini/`, `.grok/`, `.opencode/`, `.tekton/`, `scripts/ci/` and `Jenkinsfile` accepted too. The shared rules, skills and guardrail hooks are in `.agents/`, so until then a bundle cannot update them. `asdlc-init sync` updates them from the templates.
