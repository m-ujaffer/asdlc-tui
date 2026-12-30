# 0002. Compose templates from layers

Status: accepted

## Context

Seven component types, five languages, four runtimes, two tiers, three CI providers and three tower modes give up to 2,520 combinations.

## Decision

Select one small layer per axis value, resolve variables first, then render files with explicit collision strategies.

## Consequences

A new language is one layer. Authors must learn the strategies. An undeclared collision fails, so mistakes are found early.
