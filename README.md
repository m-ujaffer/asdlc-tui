# asdlc-init

A terminal wizard and command line tool that creates repositories with your organization's Agentic SDLC standards built in, and keeps them compliant afterwards.

A new repository comes with a harness for the coding agents your team uses (rules, five subagents, three skills, guardrail hooks), a model slice with requirement traceability, tests, Git hooks, CI with an SBOM and image scan, a container, deployment files, and a connection to the [Agent Control Tower](docs/CONTROL_TOWER.md).

![Solution overview](docs/diagrams/solution-overview.png)

## Install

On Linux, macOS or WSL:

```
git clone https://github.com/m-ujaffer/asdlc-tui.git && cd asdlc-tui
make install
```

This builds the program and puts it in `~/.local/bin`, without root access. If Go is missing or older than 1.26, it first downloads Go, checks the published checksum, and keeps it in `~/.local/share/asdlc-init`, apart from any Go you have. Without `make`, run `sh scripts/install.sh`. On Windows outside WSL, install Go from [go.dev](https://go.dev/dl/) and run `go install ./cmd/asdlc-init`.

A tag such as `v0.1.0` starts the release workflow, which publishes binaries for Linux, macOS and Windows. Generated repositories download `asdlc-init` from that release in CI and in the dev container.

## Create a repository

```
asdlc-init new
```

The wizard asks for the system model (optional), identity, component type, language, framework, runtime, Kubernetes platform and delivery, container registry, coding agents, quality level and Control Tower settings. It then shows every file before it writes anything. [docs/TUI.md](docs/TUI.md) lists the steps and keys.

The same without a terminal, for CI and agents:

```
asdlc-init new --config examples/specs/fraud-agent.yaml \
  --from-model examples/models/payments-system.yaml --component FraudAgent \
  --non-interactive --output ../fraud-agent
cd ../fraud-agent && make setup && make verify-all
```

`--dry-run` prints the file tree and writes nothing.

| Choice | Values |
|---|---|
| Component | Backend API, agent service, MCP server, orchestrator, web UI, shared library, infrastructure module |
| Language | Python, TypeScript, JavaScript, Go, Java, C#, Rust, Terraform |
| Framework | FastAPI, LangGraph, Flask, Django, Fastify, Express, NestJS, React, Vue, Svelte, net/http, Gin, Echo, Spring Boot, Quarkus, ASP.NET Core, Blazor, Axum, Actix Web, MCP SDK |
| Runtime | Kubernetes, managed cloud, hybrid, air-gapped |
| Kubernetes platform | Any Kubernetes, Red Hat OpenShift, Google GKE, Amazon EKS, Azure AKS |
| Delivery | Helm from a pipeline, or Argo CD |
| Container registry | Any. You give the address, and CI pushes there after a merge |
| Coding agents | Claude Code, OpenCode, Codex, GitHub Copilot, Gemini CLI, Grok Build (formerly Cursor). One or several |
| CI | GitHub Actions, GitLab CI, Azure DevOps, Jenkins, Tekton |

Python with FastAPI, LangGraph or the MCP SDK, and TypeScript with React, are complete applications. The rest are marked `[starter]`: full governance and tooling around a small service. [The full table](docs/ARCHITECTURE.md#languages-and-frameworks) shows what fits together.

[docs/KUBERNETES.md](docs/KUBERNETES.md) explains the platforms, Argo CD, container registries, Jenkins and Tekton. [docs/HARNESSES.md](docs/HARNESSES.md) shows what each coding agent can enforce.

## After day one

| Command | Purpose |
|---|---|
| `asdlc-init audit [path]` | Check the repository. Exit code 2 means it does not comply. `--format json`, `--strict`, `--report-to-tower` |
| `asdlc-init sync [path]` | Update governance files and show the diff. Application code is never touched. `--check`, `--from-tower` |
| `asdlc-init register [path]` | Create or update the agent in the Control Tower |
| `asdlc-init plugin install\|list\|verify\|remove` | Manage template and WASM plugins |
| `asdlc-init list-templates` | List every layer |

## Documentation

- [Architecture](docs/ARCHITECTURE.md) and [decisions](docs/adr)
- [File formats](docs/SCHEMAS.md)
- [System models: YAML, SysML v2, Structurizr](docs/MODELS.md)
- [Writing a plugin](docs/PLUGIN_CONTRACT.md)
- [Control Tower: routes, settings and gaps](docs/CONTROL_TOWER.md)

## Development

`make check` runs everything that CI runs: lint, tests with the coverage gates, the race detector and the vulnerability scan. It needs [golangci-lint](https://golangci-lint.run) 2.x, Python 3 and Git.
