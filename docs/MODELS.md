# System models

`asdlc-init new --from-model <file or URL> --component <id>` binds a repository to one component of a system model. The importer is chosen by file name.

| Format | File | Identifier |
|---|---|---|
| Canonical YAML | `.yaml`, `.yml` | `system-model` |
| SysML v2 | `.json` with `@type` elements, as the SysML v2 API returns | `sysml-v2` |
| Structurizr DSL | `.dsl` | `structurizr` |
| Anything else | An executable plugin with the `ImportModel` hook | `plugin:<name>` |

A plugin importer is asked first, so it can also take over a built-in format. The canonical form is described in [SCHEMAS.md](SCHEMAS.md), and [payments-system.yaml](../examples/models/payments-system.yaml) is an example.

## What the model decides

Each value that the model has is locked: name, description, component type, domain, owner squad and architect. The wizard shows a `[Model-Locked]` badge. A `--config` file that contradicts the model is refused.

The model also gives the repository:

- `model/component-slice.yaml`: requirements, interfaces, non-functional requirements and state transitions of this component, with the model's version and digest
- `model/contracts/`: one contract file per interface, from `contract_ref` or as a skeleton built from the operations
- `model/traceability.yaml`: one planned link per requirement, with a test that is expected to fail until the requirement is implemented
- a plugin stub for each OpenAPI interface with operations, in the complete stacks

`contract_ref` is relative to the model and cannot leave its directory.

## SysML v2

The importer reads an element list, either as an array or under `elements`.

| Element | Becomes |
|---|---|
| Top `Package` | Model id. Its `version` attribute is the model version |
| `RequirementUsage`, `RequirementDefinition` | Requirement. The short name is the id |
| `PartUsage`, `PartDefinition` with a `component_type` attribute | Component. `bounded_context`, `owner_squad` and `architect` are attributes too |
| `PortUsage` in a part | Interface. Direction `in` is consumed, everything else is exposed. Attributes: `protocol`, `version`, `provider`, `contract_ref` |
| `ActionUsage` in a port | Operation, with the attributes `method` and `path` |
| `ConstraintUsage` in a part | Non-functional requirement, with `category` and `target` |
| `SatisfyRequirementUsage` | Link from a component to a requirement |
| `Dependency` | `depends_on` |

Other elements are ignored. SysML v2 text files (`.sysml`) are not read. Export JSON from the modeling tool.

## Structurizr

Containers become components. The relations between them become `depends_on`. Governance data goes into properties:

```
workspace "Payments" {
  properties {
    asdlc.version 2.0.0
    "asdlc.requirement.SR-1" "The system scores a payment within 300 ms."
  }
  model {
    payments = softwareSystem "Payments" {
      agent = container "Fraud Agent" "Scores payments" {
        properties {
          asdlc.type agent-service
          asdlc.owner_squad risk
          asdlc.architect "@acme/architects"
          asdlc.requirements "SR-1"
          asdlc.nfr.NFR-1 "latency: p95 below 300 ms"
          asdlc.exposes.payment-scoring openapi:1.0.0
          asdlc.operations.payment-scoring "score POST /v1/score"
          asdlc.consumes.ledger-events asyncapi:1.2.0
        }
      }
    }
  }
}
```

The bounded context is the group or software system around the container, unless `asdlc.bounded_context` is set. `!include` and other directives are ignored, so pass one complete file.
