# 0002. Compose templates from layers

Status: accepted

## Context

Seven component types, eight languages and twenty frameworks give 69 stacks that fit together. With four runtimes, two tiers, three CI providers and three tower modes that is 4,968 combinations.

## Decision

Select one small layer per axis value, resolve variables first, then render files with explicit collision strategies.

## Consequences

A new language is one layer. Authors must learn the strategies. An undeclared collision fails, so mistakes are found early.
