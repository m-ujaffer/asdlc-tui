import asyncio
import json
from typing import Any

import pytest
from opentelemetry.sdk.trace.export.in_memory_span_exporter import InMemorySpanExporter
from pydantic import BaseModel

from control_tower import Guard, Refused
from core.plugins import Registry
from core.settings import Limits
from core.telemetry import Telemetry
from core.tools import ToolRunner
from sdk import Context, Plugin, Tool, ToolError


class Order(BaseModel):
    number: int


async def cancel(order: Order) -> dict[str, int]:
    return {"cancelled": order.number}


async def slow(_: Order) -> None:
    await asyncio.sleep(60)


class Orders(Plugin):
    name = "orders"
    version = "1"
    scopes = frozenset({"orders:write", "orders:read"})

    def tools(self) -> list[Tool[Any]]:
        write, read = frozenset({"orders:write"}), frozenset({"orders:read"})
        return [
            Tool("cancel_order", "Cancel", Order, cancel, write, high_impact=True),
            Tool("slow", "Slow", Order, slow, read, timeout_seconds=0.01),
        ]


def runner(telemetry: Telemetry, autonomy: str = "supervised") -> ToolRunner:
    return ToolRunner(Registry([Orders(Context())]), Guard(autonomy, Limits()), telemetry)


async def test_high_impact_tools_need_approval(telemetry: Telemetry) -> None:
    tools = runner(telemetry)
    with pytest.raises(Refused, match="approval"):
        await tools.run("cancel_order", {"number": 7})
    result = await tools.run("cancel_order", {"number": 7}, approved=frozenset({"cancel_order"}))
    assert json.loads(result) == {"cancelled": 7}


async def test_read_only_agents_cannot_write(telemetry: Telemetry) -> None:
    with pytest.raises(Refused, match="read-only"):
        await runner(telemetry, "read-only").run(
            "cancel_order", {"number": 7}, approved=frozenset({"cancel_order"})
        )


async def test_errors_are_specific_and_hold_no_input(telemetry: Telemetry) -> None:
    tools = runner(telemetry)
    with pytest.raises(ToolError, match="no tool named x"):
        await tools.run("x", {})
    with pytest.raises(ToolError, match="Check: number") as error:
        await tools.run("cancel_order", {"number": "4111-1111"})
    assert "4111" not in str(error.value)
    with pytest.raises(ToolError, match=r"within 0\.01 seconds"):
        await tools.run("slow", {"number": 1})


async def test_spans_hold_names_and_no_arguments(telemetry: Telemetry, spans: InMemorySpanExporter) -> None:
    with pytest.raises(Refused):
        await runner(telemetry).run("cancel_order", {"number": 4111})
    (span,) = spans.get_finished_spans()
    assert span.attributes is not None
    assert span.attributes["gen_ai.tool.name"] == "cancel_order"
    assert span.attributes["error.type"] == "Refused"
    assert "4111" not in span.to_json()
