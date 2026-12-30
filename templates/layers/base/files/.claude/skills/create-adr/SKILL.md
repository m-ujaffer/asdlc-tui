---
name: create-adr
description: Write an architecture decision record in docs/adr. Use when a change makes a decision that is costly to reverse.
argument-hint: "[decision title]"
---

# Create an ADR

1. Read `docs/adr/`. If an accepted ADR covers the subject, the new one replaces it: name it under Context.
2. Take the next free number. Name the file `docs/adr/NNNN-short-title.md`.
3. Copy `docs/adr/0000-template.md` and fill in every section:
   - **Context**: the facts and limits that force a decision, including the NFRs and model elements involved.
   - **Options**: at least two real ones, each with its main gain and its main cost.
   - **Decision**: one paragraph in the active voice.
   - **Consequences**: what gets easier, what gets harder, and what must be watched.
4. Set the status to `proposed`. Only the Solution Architect sets `accepted`.
5. If the decision changes an interface, dependency or state, list the change to `model/` that the architect must make. Do not make it yourself.
6. Report the path and the one question the architect must answer.
