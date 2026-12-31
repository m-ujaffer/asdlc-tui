# Architecture

`asdlc-init` creates repositories that follow the organization's Agentic SDLC standards, and keeps them compliant afterwards. This document covers the design. The file formats are in [SCHEMAS.md](SCHEMAS.md), the wizard is in [TUI.md](TUI.md), and the reasons behind the main choices are in [adr/](adr/).

![Solution overview](diagrams/solution-overview.png)

The editable source is [diagrams/asdlc-init-solution.drawio](diagrams/asdlc-init-solution.drawio).

## Code layout

| Path | Responsibility | May import |
|---|---|---|
| `cmd/asdlc-init` | Process entry point and exit code | `internal/cli` |
| `internal/cli` | Cobra commands, flags, output | everything below |
| `internal/tui` | Wizard. Talks to the engine through one `Backend` interface | `spec`, `layer`, `model` |
| `internal/scaffold` | The kernel: runs the lifecycle, writes to disk | `plugin`, `layer`, `manifest`, `model`, `spec` |
| `internal/plugin` | Plugin contract, store, sources, WASM runtime | `layer`, `model`, `spec` |
| `internal/layer` | Layer catalog, resolution, rendering, merging | `spec`, `model` |
| `internal/model` | System model types, three importers, component slice | `spec` |
| `internal/spec` | The scaffold request and its validation | none |
| `internal/manifest` | `.asdlc-manifest.yaml` | `layer`, `plugin`, `spec` |
| `internal/audit`, `internal/syncer` | Day-2 commands | kernel packages |
| `internal/tower` | Control Tower HTTP client | `manifest`, `plugin`, `spec` |
| `internal/testkit` | Fixtures for tests | everything |
| `templates` | Built-in layers, embedded in the binary | none |

Nothing in the kernel knows the name of a language, framework, component type or CI provider. Those come from layers, so a plugin can add one and it appears in the wizard, in validation and in `list-templates`.

## Lifecycle

| Hook | Runs | A plugin receives | A plugin may return |
|---|---|---|---|
| `ImportModel` | `new --from-model` | Raw model bytes and a file name | A canonical system model |
| `PreScaffold` | Before layers resolve | The spec | Diagnostics. An `error` stops the run |
| `Render` | After layers render | The spec and rendered paths | Extra files. It cannot replace an existing file |
| `PostScaffold` | After files are written | The spec and written paths | Diagnostics |
| `Audit` | `audit` | The manifest and the governance files | Findings: pass, warn or fail |

Built-in importers and audit rules implement the same Go interfaces that the WASM adapter implements, so built-in and external behavior follow one path.

## Plugins

A plugin is a directory with a `plugin-manifest.yaml`. It is installed from a local directory, a `.tar.gz`, a Git URL or an OCI reference.

- **Declarative** plugins carry layers only. They hold no executable code for `asdlc-init` to run.
- **Executable** plugins carry a WASI module. Each hook call starts a fresh instance, writes one JSON request to stdin and reads one JSON response from stdout. The module gets no file system, no network, no environment and no real arguments. Memory and time are capped by the host.

`plugin install` stores the bundle under the user configuration directory (or `$ASDLC_HOME`) and records its content digest in `plugins.lock.yaml`. Every later load recomputes the digest and refuses a changed bundle. A layer that writes a generated file can still influence what developers run later, so installing any plugin is a trust decision.

## Composable layers

![How layers assemble a repository](diagrams/template-layers.png)

A layer is a directory with a `layer.yaml` and a `files/` tree. It is selected by one axis value (`language: python`) or by a condition across axes (`when: {language: [python], component: [agent-service]}`).

Order: base (0), language (100), component (200), framework (250), overlay (300), runtime (400), platform (420), delivery (440), tier (500), ci (600), tower (700), model (800). A layer can set its own `order`. Equal orders sort by id, so output is deterministic.

Four rules keep the number of layers additive instead of multiplicative:

1. **Vars before files.** Layers contribute `vars`: maps merge, lists append without duplicates, scalars override. A list entry whose `name` is already present updates that entry. The base `Makefile` renders `commands.lint`, whatever language supplied it. All vars are resolved before any file is rendered.
2. **Explicit collisions.** If two layers write the same path, the later one must name a strategy: `merge` (YAML and JSON), `append` or `replace`. Without one, the run fails.
3. **Overlays only for real pairs.** An overlay exists only when a combination needs its own code, such as the Python plugin kernel.
4. **Repetition is declared.** `for_each` renders one file per model interface or contract.

Templates use Go `text/template` with `<% %>` delimiters, so Helm (`{{ }}`) and GitHub Actions (`${{ }}`) or Tekton syntax pass through unchanged. Only files ending in `.tmpl` are rendered. An unknown variable is an error.

## Languages and frameworks

The wizard first asks for the component type, then for a language that supports it, then for a framework that fits both. A step with one possible answer is skipped.

| Language | Backend API, orchestrator | Agent service | MCP server | Web UI |
|---|---|---|---|---|
| Python | **FastAPI**, Flask, Django (API only), LangGraph (orchestrator only) | **LangGraph** | **MCP SDK** | |
| TypeScript | **Fastify**, Express, NestJS | **Fastify**, Express, NestJS | **MCP SDK** | **React**, Vue, Svelte |
| JavaScript | **Fastify**, Express | **Fastify**, Express | **MCP SDK** | **React**, Vue, Svelte |
| Go | **net/http**, Gin, Echo | **net/http**, Gin, Echo | **MCP SDK** | |
| Java | **Spring Boot**, Quarkus | **Spring Boot**, Quarkus | **Spring Boot**, Quarkus | |
| C# | **ASP.NET Core** | **ASP.NET Core** | **ASP.NET Core** | **Blazor** |
| Rust | **Axum**, Actix Web | **Axum**, Actix Web | **Axum**, Actix Web | |

Bold marks the recommended choice. Every language above also has a shared library, and Terraform (HCL) has an infrastructure module.

Complete applications: Python with FastAPI, LangGraph or the MCP SDK, and TypeScript with React. They have the plugin kernel, the typed plugin SDK, an example plugin with contract tests, and the Control Tower client with kill switch and budget.

All other stacks are marked `[starter]`. They have the same governance files, tooling and quality gate, plus a small service with health routes, a local kill switch, tests, a container and a Helm chart. The domain code, and a Control Tower client inside the service, are left to the team.

`--template-repo` points at a directory, archive, Git or OCI source with a `layers/` tree. A layer with a built-in id replaces the built-in layer. A new id is added.

## Writing to disk

Every path is checked against escape from the target directory. Files are first written to a staging directory beside the target, then moved into place. A failure removes whatever was moved. The target must be missing, empty, or contain only `.git`.

## Governance after day one

Layers mark governance files as `managed`. Their checksums, and the full spec, are stored in `.asdlc-manifest.yaml`.

- **audit** compares managed files to the manifest, checks the harness, the ownership gates and the model traceability, then runs plugin rules. Exit code 0 is pass, 2 is failed compliance, and 1 is an operational error.
- **sync** renders the managed files again from the recorded spec and current layers, or takes a bundle from the Control Tower. It shows a diff and writes only managed paths. A file edited locally since the last sync is a conflict, and needs `--force`.
- **register** sends `control-tower.yaml` to the Control Tower. The file is in the tower's own manifest format, and repeating the command changes nothing.

[CONTROL_TOWER.md](CONTROL_TOWER.md) lists the tower routes in use, and the ones that are still missing.

## Tests

`make cover` fails when the wizard is below 100 percent statement coverage or all packages are below 95. The wizard tests press keys and read the screen, with a fake clock. One test renders every component, language and framework that fit together, twelve times each with rotating runtimes, Kubernetes platforms, deliveries, tiers, CI providers and tower modes, and parses every YAML and JSON file. CI then creates both complete stacks and runs their own `make verify-all`.

## Known limits

- Git sources and `git init` use the `git` program already on the machine, so company credential helpers and SSH agents work. Directory, archive and OCI sources need no other program.
- The generated agent hooks need Python 3. If it is missing they block the tool call instead of letting it through unchecked.
- The generated CI and dev container download `asdlc-init` from the GitHub release of the version that made the repository, so that release must exist.
- Command filtering in agent hooks stops mistakes, and is not a sandbox against a hostile process.
