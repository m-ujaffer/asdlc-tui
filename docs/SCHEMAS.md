# File schemas

All files carry `api_version: asdlc.dev/v1` and a `kind`. Unknown fields are rejected in files that people write (`ScaffoldSpec`, `SystemModel`, `Layer`, `Plugin`), so a typo is an error.

## Scaffold spec (`new --config spec.yaml`)

```yaml
api_version: asdlc.dev/v1
kind: ScaffoldSpec
repo:
  name: fraud-agent              # lowercase letters, digits and hyphens
  description: Scores card transactions for fraud
  domain: payments
  owner_squad: risk-ai           # the team key in the Control Tower
  owner_email: lead@example.com  # accountable owner, required for connected
  architect: "@acme/solution-architects"
  project_key: RISK              # Jira or Plane
  license: internal-proprietary  # or apache-2.0, mit
  code_owners: ["@acme/risk-ai"]
component: agent-service
language: python
framework: langgraph             # empty picks the recommended one
runtime: containerized-k8s
kubernetes:                      # leave it out for the defaults
  platform: generic              # or openshift, gke, eks, aks, none
  delivery: helm                 # or argocd, none
  repo_url: ""                   # clone URL, required for argocd
registry: ""                     # host and path for the image, such as registry.example.com/team. Empty never pushes
harnesses: [claude-code]         # one or more of claude-code, opencode, codex, copilot, gemini-cli, grok-build
quality:
  tier: enterprise-prod          # or poc
  ci: github-actions             # or gitlab-ci, azure-devops, jenkins, tekton
  coverage: 80
  observability: true
tower:
  mode: gitops-only              # or connected, standalone
  url: ""                        # required for connected
  environment: dev               # or staging, prod
  risk_tier: medium              # or low, high
  policy_profile: standard
  autonomy: supervised           # or bounded-autonomous, read-only
```

## `system-model.yaml` (canonical model)

The SysML v2 JSON and Structurizr DSL importers convert to this form.

```yaml
api_version: asdlc.dev/v1
kind: SystemModel
id: payments-platform
version: 2.3.0
requirements:
  - {id: REQ-FRD-001, text: Score a transaction in under 300 ms}
components:
  - id: fraud-agent
    name: fraud-agent
    description: Scores card transactions for fraud
    type: agent-service
    bounded_context: payments
    owner_squad: risk-ai
    architect: "@acme/solution-architects"
    requirements: [REQ-FRD-001]
    depends_on: [ledger-api]
    nfrs:
      - {id: NFR-LAT-01, category: latency, target: p95 < 300ms}
    state_transitions:
      - {from: received, to: scored, trigger: assess}
    exposes:
      - id: IF-ASSESS
        name: assessment
        protocol: openapi        # asyncapi, jsonschema, protobuf
        version: 1.0.0
        operations:
          - {id: assessTransaction, method: POST, path: /v1/assessments}
        contract_ref: contracts/assessment.openapi.yaml   # optional, relative to the model
    consumes:
      - {id: IF-LEDGER, name: ledger, protocol: openapi, version: 1.2.0, provider: ledger-api}
```

Fields that the model supplies are locked: name, description, component type, domain (bounded context), owner squad and architect. Only fields that have a value in the model are locked.

## `model/component-slice.yaml`

```yaml
api_version: asdlc.dev/v1
kind: ComponentSlice
source: {model_id: payments-platform, version: 2.3.0, format: system-model, sha256: "..."}
component: {id: fraud-agent, name: fraud-agent, bounded_context: payments, type: agent-service}
element_ids: [fraud-agent, IF-ASSESS, IF-LEDGER, NFR-LAT-01]
requirements: [{id: REQ-FRD-001, text: ...}]
nfrs: [...]
exposes: [{id: IF-ASSESS, contract: contracts/assessment.openapi.yaml, ...}]
consumes: [...]
depends_on: [...]
state_transitions: [...]
```

A repository created without a model gets a slice with `format: local`, so the same checks run.

## `model/traceability.yaml`

```yaml
api_version: asdlc.dev/v1
kind: Traceability
links:
  - requirement_id: REQ-FRD-001
    model_element_id: fraud-agent
    source_path: src/plugins
    test_case_id: tests/requirements/test_requirements.py::test_req_frd_001
    status: planned              # or verified
```

`make verify-model` fails if a requirement has no link, a path or test is missing, or a contract and the code disagree. A `planned` test exists and is an expected failure. `asdlc-init audit` reports it as a warning.

## `.asdlc-manifest.yaml`

```yaml
api_version: asdlc.dev/v1
kind: RepositoryManifest
component_id: fraud-agent
domain: payments
owner_squad: risk-ai
autonomy_level: supervised
registered_agents: [architect-reviewer, docs-adr-maintainer, ...]
policy: {profile: standard, version: 1.0.0, checksum: "sha256:..."}
template:
  tool_version: 0.1.0
  source: builtin                # or the --template-repo value
  layers: [{id: base, version: 1.0.0}, {id: language/python, version: 1.0.0}]
plugins: [{name: rust-stack, version: 1.0.0, digest: "sha256:..."}]
managed_files: [{path: .claude/settings.json, sha256: "..."}]
spec: {...}                      # the full scaffold spec, used by sync
```

`policy.checksum` is a digest over all managed files. `audit` checks it, and `audit --report-to-tower` sends it.

## `control-tower.yaml`

```yaml
# Fleet catalog entry, in the Agent Control Tower's own manifest format.
# `asdlc-init register` sends this file. It holds no secrets.
apiVersion: controltower/v1
kind: Agent
metadata:
  key: fraud-agent
  name: fraud-agent
  description: "Scores card payments and explains why a payment was held."
spec:
  owner: payments@example.com
  team: payments
  environment: dev
  riskTier: high
  authorityLevel: read_write
  schedule: { kind: on_demand }
  links:
    service_name: fraud-agent
    gateway_key_alias: fraud-agent
  tools:
    - { name: echo, kind: function }
  # The tower ignores this section. asdlc-init and the runtime read it.
  asdlc:
    component: agent-service
    domain: risk
    architect: "@acme-architect"
    project_key: RISK
    mode: gitops-only
    policy_profile: regulated
    autonomy_level: supervised
    health: /health/agent
    limits:
      tokens_per_run: 50000
      tokens_per_day: 2000000
      cost_usd_per_day: 25
```

It holds no secrets. The token is read from `CONTROL_TOWER_TOKEN`.

## `layer.yaml`

```yaml
api_version: asdlc.dev/v1
kind: Layer
id: language/rust
version: 1.0.0
title: Rust
description: cargo, clippy, rustfmt
axis: language          # base, language, component, framework, overlay, runtime, platform, delivery, tier, ci, tower, model
value: rust
maturity: stable        # or baseline
recommended: false      # true lists the choice first
order: 0                # replaces the default order of the axis
supports: {component: [api-service, shared-lib]}   # combinations offered in the wizard
when: {}                # overlay condition: every listed axis must match
excludes: []            # conditions. An overlay does not apply, and a choice is not offered
managed: ["rustfmt.toml"]
vars:
  commands: {lint: cargo clippy -- -D warnings, test: cargo test}
files:
  - {path: .gitignore, strategy: append}                       # merge, append or replace
  - {path: scripts/run.sh, mode: "0755"}
  - {path: infra/otel.yaml, if: "<% .Spec.Quality.Observability %>"}
  - {path: "src/plugins/__item__.py", for_each: http_interfaces} # or contracts, agent_homes, harnesses
```

File names may contain `__pkg__` (name in snake_case), `__name__`, `__item__` (inside `for_each`) and `__ext__` (the var `source_ext`). `agent_homes` repeats a file for `.agents` and `.claude`, as needed. `harnesses` converts a subagent in the Claude Code format for each chosen coding agent.

## `plugin-manifest.yaml`

```yaml
api_version: asdlc.dev/v1
kind: Plugin
name: rust-stack
version: 1.0.0
description: Rust language layer
contract_version: 1
type: declarative       # or executable
layers: layers          # directory of layers
# executable only:
wasm:
  module: plugin.wasm
  hooks: [Audit]
  model_extensions: [.reqif]   # for ImportModel
```
