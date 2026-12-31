---
name: prepare-pr
description: Check that the branch is ready and draft the pull request description. Use when the work is finished.
---

# Prepare a pull request

1. Use the `pr-readiness-agent`. If it answers `NOT READY`, report the failed checks and stop.
2. If the diff touches `model/`, `src/core/`, interfaces or dependencies, use the `architect-reviewer`. Stop on `REJECT`.
3. Fill in the repository's pull request template. Keep all its headings.
4. In the AI disclosure, say which parts an agent wrote and how a person can verify them.
5. Give a rollback plan that works for this change. "Revert the commit" is enough only if nothing was migrated.
6. Show the title and the description. Push and open the pull request only when the person asks.
