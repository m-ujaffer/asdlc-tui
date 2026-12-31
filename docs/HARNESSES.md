# Coding agents

A harness is the coding agent that works in a repository, such as Claude Code or OpenCode. The wizard asks which ones your team uses, and you can pick several. In a config file it is the list `harnesses`. The default is `claude-code`.

| Choice | Id | License of the command line tool | Files it gets |
|---|---|---|---|
| Claude Code | `claude-code` | Proprietary | `CLAUDE.md`, `.claude/`, `.mcp.json` |
| [OpenCode](https://opencode.ai) 2 | `opencode` | MIT | `.opencode/`, `opencode.json` |
| Codex | `codex` | Apache 2.0 | `.codex/` |
| GitHub Copilot | `copilot` | Proprietary | `.github/hooks/`, `.github/agents/` |
| Gemini CLI | `gemini-cli` | Apache 2.0 | `.gemini/` |
| Grok Build, called Cursor until December 2026 | `grok-build` | Apache 2.0 | `.grok/`, `.cursor/` |

OpenCode is the open choice that is not tied to a model vendor. It works with hosted models and with local ones.

## One set of rules

Every harness gets the same content, so the work meets the same standard whichever one a person prefers.

- `AGENTS.md` is the guide. `CLAUDE.md` only imports it.
- `.agents/hooks/` holds the guardrails. The settings of each harness call the same scripts. `events.py` translates their events.
- `.agents/rules/` and `.agents/skills/` hold the rules and skills. Claude Code reads only its own directory, so it gets the same files in `.claude/`.
- The five subagents are written once and converted to the format of each harness.

These files are governed: `asdlc-init sync` updates them, `asdlc-init audit` finds local changes, and agents may not edit them. Git hooks and CI do not depend on the harness, so they catch what an agent gets past.

## What each harness enforces

| | Claude Code | OpenCode | Codex | Copilot | Gemini CLI | Grok Build terminal |
|---|---|---|---|---|---|---|
| Guard blocks secrets, governed files, production, force pushes and skipped hooks | Yes | Yes | Yes | Yes | Yes | Yes |
| Second layer that does not need the hook | Deny rules | Deny rules | Sandbox | None | None | None |
| A guard that crashes blocks the call | Yes | Yes | Yes | Yes | Yes | Yes |
| A guard that runs into its time limit blocks the call | No | Yes | No | No | Not documented | Yes |
| Changed files are formatted | Yes | Yes | Yes | Yes | Yes | Yes |
| The agent hears about model drift before it stops | Yes | No | Yes | Yes | Yes | No |
| Audit events for the Control Tower | Yes | Yes | Yes | Yes | Yes | Yes |

The guard stops mistakes. It is not a sandbox, because a program that the agent runs can still open files.

- **Trust comes first.** A new clone runs no project hooks until a person trusts the folder. Codex also asks once for the hooks, and again after they change. Until then, only its sandbox protects the files. Gemini CLI also asks before it uses the subagents.
- **Codex** does not send its hosted tools, such as web search, through the hooks.
- **Copilot** and **Grok Build** also read the hooks of Claude Code. When you pick both, the guard runs twice, and the other hooks run once.
- **Grok Build** has two hook formats. The terminal reads `.grok/hooks/`, and the Agents Window reads `.cursor/hooks.json`.
- **OpenCode 1** refuses the settings with a clear message. Install version 2, which is `@opencode/cli` on npm.
- **Gemini CLI** no longer serves personal Google accounts. It needs an API key or an enterprise license. [Google moved personal accounts to Antigravity CLI](https://github.com/google-gemini/gemini-cli/discussions/28017), which is not a choice here yet.
- **MCP servers** differ too much to share one file. Claude Code, OpenCode and Grok Build get an example entry. For the others, add servers in your own settings.

## What was tested

Codex 0.180, OpenCode 2.7, Copilot CLI 1.0.129, Gemini CLI 0.74 and Grok Build 1.0.122 ran in a generated repository against a scripted model. The model asked for a secret file, a governed file and normal work. Each tool blocked the first two and allowed the rest. Each loaded `AGENTS.md`. The check before stopping ran in Codex, Copilot and Gemini CLI. The Claude Code deny rules ran in the same way, and its hooks were tested with its event format.

Not tested: real models, the cloud agents, editor extensions, and the Agents Window of Grok Build.

The formats come from the documentation of each vendor as of December 31, 2026: [Codex](https://learn.chatgpt.com/docs/hooks), [Copilot](https://docs.github.com/en/copilot/reference/hooks-reference), [Gemini CLI](https://geminicli.com/docs/hooks/reference), [Grok Build](https://docs.grok.com/build/features/hooks) and its [Agents Window](https://docs.grok.com/build/agents-window/hooks), and [OpenCode](https://opencode.ai/docs/permissions).
