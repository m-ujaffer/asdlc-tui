---
name: security-check
description: Scan the current change for security problems and report them by severity. Use before a pull request or after a dependency change.
---

# Security check

1. Run `make security`. If a scanner is missing, stop and say which one. Do not report a partial scan as clean.
2. Run `make audit-deps`. If there is no network, report it as not run.
3. Use the `security-auditor` agent on the current diff.
4. Merge the results and remove duplicates. Drop a scanner finding only if you can show why it is false.
5. Report a table: severity, file and line, problem, fix. Then list the checks that did not run.

Do not fix anything unless asked. If you find a live secret, do not print it. Say where it is, and that it must be revoked first.
