# 0005. Write all or nothing

Status: accepted

## Context

A half-written repository looks valid but is not.

## Decision

Render in memory, write to a staging directory, then move into an empty target and roll back on failure.

## Consequences

new does not merge into an existing project. Adopting existing repositories is out of scope.
