# 6. Use the Control Tower as it is

Status: accepted

## Context

The Agent Control Tower already exists. An earlier draft of this project defined its own API for it.

## Decision

`control-tower.yaml` uses the tower's own manifest format, and every command and generated service uses the routes the tower has. Missing parts are written down in `CONTROL_TOWER.md` as gaps, with what `asdlc-init` needs. The client already calls the proposed routes and explains when they are absent.

## Consequences

Registration and the kill switch work today, and no second catalog format exists. Report storage, governance bundles and machine login wait for changes in the tower.
