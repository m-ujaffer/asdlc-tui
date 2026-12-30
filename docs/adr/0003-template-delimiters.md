# 0003. Use <% %> template delimiters

Status: accepted

## Context

Generated files include Helm charts and GitHub Actions workflows, which use double braces.

## Decision

Render only .tmpl files, with <% and %> as delimiters and missing keys as errors.

## Consequences

Helm and workflow files stay readable. Editors do not highlight the delimiters by default.
