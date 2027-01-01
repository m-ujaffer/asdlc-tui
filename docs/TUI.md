# Wizard flow

`asdlc-init new` opens the wizard when it has a terminal. `--non-interactive` never does.

Every question with a fixed set of answers is a numbered list. Type the number, or use the arrows, and press `enter`. The line at the bottom shows how many choices there are. You type text only for what nobody else can know: names, owners, emails, addresses and the project key.

| Step | Screen | Fields | Skipped or changed when |
|---|---|---|---|
| 1 | System model | No model, a model found on disk, or a path or URL. Then the component | Filled in by `--from-model` and `--component`. Models are looked for in the current directory and in `models`, `architecture`, `docs` and `docs/architecture` |
| 2 | Identity | Name, description, domain, squad, project key, architect, code owners, license | Fields from the model show a `[Model-Locked]` badge and cannot be edited |
| 3 | Component type | What to build | Locked when the model sets it |
| 4 | Language | Language and toolchain. `[starter]` marks the ones without a complete application | Only languages that support the type |
| 5 | Framework | Framework for that language and type, recommended one first | Skipped when there is only one |
| 6 | Runtime | Kubernetes, managed cloud, hybrid or air-gapped | |
| 7 | Kubernetes | Platform, delivery, and the Git address for Argo CD | Skipped without Kubernetes, and for libraries and infrastructure modules. An air-gapped site is offered no managed cluster |
| 8 | Container registry | Whether there is one, then its host and path. Without one, CI builds the image and does not push it | Skipped for components without a container, such as libraries |
| 9 | Coding agents | One or several of Claude Code, OpenCode, Codex, GitHub Copilot, Gemini CLI and Grok Build | |
| 10 | Quality | Tier, coverage, CI provider, OpenTelemetry | `enterprise-prod` is offered 80 percent and more. Use `--config` for another percentage |
| 11 | Control Tower | Mode, URL, accountable owner, environment, governance tier, policy profile, autonomy | URL and owner only for `connected` |
| 12 | Output | Directory, Git, registration | Registration only for `connected`. It shows whether the tower answers |
| 13 | Preview | File tree and file contents. Nothing is written yet | `enter` writes, `esc` goes back |
| 14 | Result | What was written, warnings and next commands | |

## Keys

| Key | Action |
|---|---|
| A number | Move to that choice. For coding agents, select it or clear it |
| `enter` or `tab` | Accept the answer and move on. While typing the path of a model, `tab` completes it |
| `shift+tab` | Previous field |
| `esc` | Previous question or step. On the first one, asks before quitting |
| `ctrl+c` | Quit. Nothing has been written before the preview is confirmed |
| `↑` `↓` `pgup` `pgdn` | Move in lists and in the preview |
| `space` | Select a coding agent. In the preview, open or close the selected file |

Validation runs as each field is left, and uses the same rules as `--config`. Going back keeps every answer. A choice that no longer fits, such as a framework after a change of language, goes back to the recommended one.

The sidebar with step names hides below 90 columns. Color follows the terminal, and `NO_COLOR` is respected. No state is shown by color alone.
