# 7. One guardrail set for every coding agent

Status: accepted

## Context

Teams prefer different coding agents. Each has its own hook events, tool names and settings, and they change often. Separate rules for each would drift apart, and the standard would depend on the tool.

## Decision

The guide, rules, skills and hook scripts exist once. Each harness gets only a thin settings file that calls the shared scripts, and `events.py` translates its events. Subagents are written in the Claude Code format and converted when the repository is rendered. The list of harnesses is part of the kernel, not a layer axis, because a person can choose several.

## Consequences

A new guardrail reaches every harness at once. A new harness needs an entry in `internal/harness`, a settings file, and its event names in `events.py`. Some harnesses enforce less than others, and [HARNESSES.md](../HARNESSES.md) says where.
