# 0004. Store the spec in the manifest

Status: accepted

## Context

sync must render governance files again months later, without the original answers.

## Decision

Record the full spec, layer versions, plugin digests and managed file checksums in .asdlc-manifest.yaml. Never record secrets.

## Consequences

sync and audit need only the repository. Changing the spec section by hand changes what sync renders.
