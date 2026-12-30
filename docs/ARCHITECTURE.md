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
| `internal/model` | System model types, three importers, component slice | none |
| `internal/spec` | The scaffold request and its validation | none |
| `internal/manifest` | `.asdlc-manifest.yaml` and `control-tower.yaml` | `spec` |
| `internal/audit`, `internal/syncer` | Day-2 commands | kernel packages |
| `internal/tower` | Control Tower HTTP client | none |
| `templates` | Built-in layers, embedded in the binary | none |

Nothing in the kernel knows the name of a language, component type or CI provider. Those come from layers, so a plugin can add one and it appears in the wizard, in validation and in `list-templates`.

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

Order: base (0), language (100), component (200), overlay (300), runtime (400), tier (500), ci (600), tower (700), model (800), plugin overlays (900). Equal orders sort by id, so output is deterministic.

Four rules keep the number of layers additive instead of multiplicative:

1. **Vars before files.** Layers contribute `vars`: maps merge, lists append without duplicates, scalars override. The base `Makefile` renders `commands.lint`, whatever language supplied it. All vars are resolved before any file is rendered.
2. **Explicit collisions.** If two layers write the same path, the later one must name a strategy: `merge` (YAML and JSON), `append` or `replace`. Without one, the run fails.
3. **Overlays only for real pairs.** An overlay exists only when a combination needs its own code, such as the Python plugin kernel.
4. **Repetition is declared.** `for_each` renders one file per model interface or contract.

Templates use Go `text/template` with `<% %>` delimiters, so Helm (`{{ }}`) and GitHub Actions (`${{ }}`) syntax pass through unchanged. Only files ending in `.tmpl` are rendered. An unknown variable is an error.

`--template-repo` points at a directory, archive, Git or OCI source with a `layers/` tree. A layer with a built-in id replaces the built-in layer. A new id is added.

## Writing to disk

Every path is checked against escape from the target directory. Files are first written to a staging directory beside the target, then moved into place. A failure removes whatever was moved. The target must be missing, empty, or contain only `.git`.

## Governance after day one

Layers mark governance files as `managed`. Their checksums, and the full spec, are stored in `.asdlc-manifest.yaml`.

- **audit** compares managed files to the manifest, checks the harness, the ownership gates and the model traceability, then runs plugin rules. Exit code 0 is pass, 2 is failed compliance, and 1 is an operational error.
- **sync** renders the managed files again from the recorded spec and current layers, or takes a bundle from the Control Tower. It shows a diff and writes only managed paths. A file edited locally since the last sync is a conflict, and needs `--force`.
- **register** sends the manifest identity, agents and policy checksum with an idempotent `PUT`.

The Control Tower API that these commands use is defined in [control-tower-api.yaml](control-tower-api.yaml). It is a proposed contract: a tower must implement it before `connected` mode is useful.

## Known limits

- Git sources and `git init` use the `git` program already on the machine, so company credential helpers and SSH agents work. Directory, archive and OCI sources need no other program.
- The generated agent hooks need Python 3. If it is missing they block the tool call instead of letting it through unchecked.
- Command filtering in agent hooks stops mistakes, and is not a sandbox against a hostile process.
