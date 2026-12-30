# Wizard flow

`asdlc-init new` opens the wizard when it has a terminal. `--non-interactive` never does.

| Step | Screen | Fields | Skipped or changed when |
|---|---|---|---|
| 0 | System model | Model path or URI, then component | Filled in by `--from-model` and `--component`. An empty path skips the model |
| 1 | Identity | Name, description, domain, squad, architect, project key, license, code owners | Model-supplied fields show a `[Model-Locked]` badge and cannot take focus |
| 2 | Component | Component type | Locked when the model sets it |
| 3 | Language | Language and toolchain | Only languages that support the chosen type |
| 4 | Runtime | Target runtime | |
| 5 | Quality | Tier, coverage, observability, CI provider | |
| 6 | Control Tower | Mode, URL, environment, policy profile, autonomy | URL is required only for `connected` |
| 7 | Preview | Scrollable file tree and file contents. Nothing is written | `enter` writes, `esc` goes back |
| 8 | Result | What was written, warnings and next commands | |

## Keys

| Key | Action |
|---|---|
| `enter` or `tab` | Accept the field and move on |
| `shift+tab` | Previous field |
| `esc` | Previous step. On the first step, asks before quitting |
| `ctrl+c` | Quit. Nothing has been written before the preview is confirmed |
| `↑` `↓` `pgup` `pgdn` | Move in lists and in the preview |
| `space` | In the preview, open or close the selected file |

Validation runs as each field is left, and uses the same rules as `--config`. Going back keeps every answer. Changing the component type clears a language that does not support it.

The sidebar with step names hides below 90 columns. Color follows the terminal, and `NO_COLOR` is respected. No state is shown by color alone.
