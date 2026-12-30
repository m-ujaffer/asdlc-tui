# 0001. Run executable plugins as WASM

Status: accepted

## Context

Executable plugins could use HashiCorp go-plugin (a native process over gRPC) or WASM through wazero. The tool must be one binary, work offline and run plugins written by several teams.

## Decision

Use WASI modules on wazero with one JSON request and one JSON response per hook call.

## Consequences

One plugin file works on every platform. A plugin has no access to files or the network. Plugins that need the network must receive their data another way. Each call pays module start-up time.
