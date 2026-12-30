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
  owner_squad: risk-ai
  architect: "@acme/solution-architects"
  project_key: RISK              # Jira or Plane
  license: internal-proprietary  # or apache-2.0, mit
  code_owners: ["@acme/risk-ai"]
component: agent-service
language: python
runtime: containerized-k8s
quality:
  tier: enterprise-prod          # or poc
  ci: github-actions             # or gitlab-ci, azure-devops
  coverage: 80
  observability: true
tower:
  mode: gitops-only              # or connected, standalone
  url: ""                        # required for connected
  environment: dev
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

`policy.checksum` is a digest over all managed files. It is what the runtime reports in `/health/agent`, and what `register` sends.

## `control-tower.yaml`

```yaml
api_version: asdlc.dev/v1
kind: FleetCatalogEntry
metadata: {component_id: fraud-agent, name: fraud-agent, description: ..., domain: payments, owner_squad: risk-ai, architect: ..., project_key: RISK}
runtime: {component: agent-service, language: python, runtime: containerized-k8s, environment: dev}
governance: {mode: gitops-only, policy_profile: standard, policy_version: 1.0.0, autonomy_level: supervised, tier: enterprise-prod}
limits: {tokens_per_run: 50000, tokens_per_day: 2000000, cost_usd_per_day: 25}
endpoints: {url: "", health: /health/agent}
registered_agents: [...]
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
axis: language          # base, language, component, overlay, runtime, tier, ci, tower, model
value: rust
maturity: stable        # or baseline
supports: {component: [api-service, shared-lib]}   # combinations offered in the wizard
when: {}                # overlay condition: every listed axis must match
managed: ["rustfmt.toml"]
vars:
  commands: {lint: cargo clippy -- -D warnings, test: cargo test}
files:
  - {path: .gitignore, strategy: append}
```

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
