"""Runs tools: validation, authorization, a time limit and a span, in one place."""

from __future__ import annotations

import asyncio
import json
from collections.abc import Mapping
from typing import Any

from pydantic import ValidationError

from control_tower import Guard
from core.plugins import Registry
from core.telemetry import Telemetry
from sdk import ToolError


class ToolRunner:
    """The only way to call a tool."""

    def __init__(self, registry: Registry, guard: Guard, telemetry: Telemetry) -> None:
        self._registry = registry
        self._guard = guard
        self._telemetry = telemetry

    async def run(
        self, name: str, arguments: Mapping[str, Any], *, approved: frozenset[str] = frozenset()
    ) -> str:
        """Run a tool and return its result as JSON.

        `approved` names the high-impact tools that a person approved for this
        request. A ToolError is safe to show to a model. A Refused error from
        the guard ends the run.
        """
        tool = self._registry.tools.get(name)
        if tool is None:
            raise ToolError(f"There is no tool named {name}")
        with self._telemetry.span(
            f"execute_tool {name}",
            gen_ai__operation__name="execute_tool",
            gen_ai__tool__name=name,
            gen_ai__tool__type="function",
        ):
            try:
                data = tool.input_model.model_validate(dict(arguments))
            except ValidationError as error:
                fields = ", ".join(".".join(map(str, e["loc"])) or "input" for e in error.errors())
                raise ToolError(f"The input of {name} is not valid. Check: {fields}") from None
            await self._guard.authorize_tool(tool, arg_keys=sorted(arguments), approved=approved)
            try:
                async with asyncio.timeout(tool.timeout_seconds):
                    result = await tool.handler(data)
            except TimeoutError:
                raise ToolError(f"{name} did not answer within {tool.timeout_seconds:g} seconds") from None
            return json.dumps(result, ensure_ascii=False)
