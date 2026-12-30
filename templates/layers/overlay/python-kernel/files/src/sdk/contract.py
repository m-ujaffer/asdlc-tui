"""The versioned contract between the kernel and its plugins."""

from __future__ import annotations

from collections.abc import Awaitable, Callable, Mapping, Sequence
from dataclasses import dataclass, field
from typing import Any, ClassVar

from pydantic import BaseModel

from sdk.http import Router

CONTRACT_VERSION = 1
"""Raise this for a breaking change, and record the reason in an ADR."""


class ToolError(Exception):
    """A failure that the model or the caller may read. Put no secrets in it."""


@dataclass(frozen=True)
class Tool[Input: BaseModel]:
    """One capability a model or a caller can use."""

    name: str
    """Lowercase words joined by underscores, unique in the component."""
    description: str
    input_model: type[Input]
    handler: Callable[[Input], Awaitable[Any]]
    """Gets validated input and returns something JSON can hold."""
    scopes: frozenset[str]
    """What the tool may do, such as orders:read or orders:write."""
    high_impact: bool = False
    """True when the effect is costly to undo."""
    timeout_seconds: float = 30.0

    def input_schema(self) -> dict[str, Any]:
        """The JSON Schema of the input, without the name and notes of the class."""
        schema = self.input_model.model_json_schema()
        return {key: value for key, value in schema.items() if key not in {"title", "description"}}


@dataclass(frozen=True)
class Context:
    """What the kernel gives a plugin."""

    config: Mapping[str, Any] = field(default_factory=dict)
    """The plugin's own section of config/plugins.yaml."""
    secrets: Callable[[str], str | None] = lambda _name: None
    """Reads an environment variable that the configuration grants."""


class Plugin:
    """Base class of every plugin. Override only what the plugin needs."""

    name: ClassVar[str]
    version: ClassVar[str]
    contract_version: ClassVar[int] = CONTRACT_VERSION
    scopes: ClassVar[frozenset[str]] = frozenset()
    """All the scopes that the tools use. config/plugins.yaml must grant them."""

    def __init__(self, context: Context) -> None:
        self.context = context

    def tools(self) -> Sequence[Tool[Any]]:
        """Tools for models and callers."""
        return ()

    def router(self) -> Router | None:
        """HTTP routes. Declare each one in model/contracts first."""
        return None

    async def prompt_context(self) -> str:
        """Trusted text added to the system prompt. Never return user input."""
        return ""

    async def start(self) -> None:
        """Open connections."""

    async def stop(self) -> None:
        """Close connections."""
