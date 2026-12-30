# Plugin contract

A plugin adds templates or behavior without a change to `asdlc-init`. Contract version: 1.

```
asdlc-init plugin install ./my-plugin                      # a directory
asdlc-init plugin install my-plugin-1.0.0.tar.gz
asdlc-init plugin install https://github.com/acme/my-plugin.git#v1.0.0
asdlc-init plugin install oci://registry.acme.com/asdlc/my-plugin:1.0.0
asdlc-init plugin list | verify | remove <name>
```

Installed plugins take part in every command. `plugins.lock.yaml` holds their digests, and a plugin that changed after installation does not load.

Two examples are in [examples/plugins](../examples/plugins).

## Declarative plugin

[acme-standards](../examples/plugins/acme-standards) adds one checklist to enterprise repositories:

```
plugin-manifest.yaml
layers/pci/layer.yaml
layers/pci/files/docs/PCI.md.tmpl
```

A layer with a new value on an axis, such as `axis: language` and `value: kotlin`, appears in the wizard as a new choice. The formats are in [SCHEMAS.md](SCHEMAS.md). A plugin cannot replace a built-in layer. Use `--template-repo` for that.

Templates see these values:

| Value | Content |
|---|---|
| `.Name`, `.Pkg` | Repository name, as `fraud-agent` and `fraud_agent` |
| `.Spec` | The whole scaffold spec, such as `.Spec.Repo.OwnerSquad` |
| `.V` | Merged layer vars |
| `.Slice`, `.Contracts`, `.HTTP`, `.Traces` | Data from the system model |
| `.Item` | The current element in a `for_each` file |
| `.ToolVersion` | Version of `asdlc-init` |

Functions: `json`, `jsonIndent`, `yaml`, `indent`, `snake`, `pascal`, `lower`, `join`, `has`, `contains`, `replace`, `pathParams`.

## Executable plugin

[budget-guard](../examples/plugins/budget-guard) is a normal Go program, compiled to WASM:

```
cd examples/plugins/budget-guard
GOOS=wasip1 GOARCH=wasm go build -o plugin.wasm .
asdlc-init plugin install .
```

Any language that compiles to WASI preview 1 works. For each hook the module starts once, reads one JSON object from stdin and writes one to stdout:

```json
{"contract_version": 1, "hook": "PreScaffold", "payload": {"spec": {}, "paths": []}}
```

| Hook | Payload | Answer |
|---|---|---|
| `ImportModel` | `name`, `content` | `{"model": {...}}`, a canonical system model |
| `PreScaffold` | `spec` | `{"diagnostics": [{"level": "info\|warn\|error", "message": "..."}]}` |
| `Render` | `spec`, `paths` | `{"files": [{"path": "...", "content": "..."}]}` |
| `PostScaffold` | `spec`, `paths` | Same as `PreScaffold` |
| `Audit` | `spec`, `files` | `{"findings": [{"rule": "...", "status": "pass\|warn\|fail", "message": "...", "path": "..."}]}` |

- An `error` from `PreScaffold` stops the run before anything is written.
- `Render` adds files. It cannot replace a file or write outside the repository.
- `Audit` receives governance files, `control-tower.yaml`, the Makefile and the model documents. It never receives application code.
- An exit code other than 0 is a failure, and stderr is shown to the person.

A module has no files, network, environment variables or clock of the host. The limits are 30 seconds and 256 MiB of memory per call, and 64 MiB of output.
