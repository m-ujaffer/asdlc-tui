from collections.abc import Callable
from dataclasses import dataclass

import pytest

from control_tower import Guard, Refused
from core.settings import Limits
from tests.conftest import FakeTower


@dataclass(frozen=True)
class FakeTool:
    name: str = "read_order"
    scopes: frozenset[str] = frozenset({"orders:read"})
    high_impact: bool = False


CANCEL = FakeTool("cancel_order", frozenset({"orders:write"}), high_impact=True)


@dataclass
class Clock:
    now: float = 0.0

    def __call__(self) -> float:
        return self.now


def make(tower: FakeTower, clock: Callable[[], float] = Clock()) -> Guard:  # noqa: B008
    return Guard("bounded-autonomous", Limits(tokens_per_run=100), tower=tower.client(), clock=clock)


async def test_without_a_tower_local_rules_decide() -> None:
    guard = Guard("bounded-autonomous", Limits())
    await guard.authorize_tool(CANCEL)
    await guard.heartbeat({"status": "ok"})
    await guard.close()
    assert guard.tower_state == "not configured"


async def test_kill_switch_refuses_everything() -> None:
    guard = Guard("bounded-autonomous", Limits(), kill_switch=True)
    with pytest.raises(Refused) as error:
        await guard.authorize_model("m", "p", run_tokens=0)
    assert (error.value.code, error.value.http_status) == ("killed", 503)


async def test_decisions_are_cached_for_their_lifetime(tower: FakeTower) -> None:
    clock = Clock()
    guard = make(tower, clock)
    for _ in range(3):
        await guard.authorize_tool(FakeTool())
    assert len(tower.requests) == 1
    clock.now = 31
    await guard.authorize_tool(FakeTool())
    assert len(tower.requests) == 2


async def test_high_impact_tools_always_ask(tower: FakeTower) -> None:
    guard = make(tower)
    await guard.authorize_tool(CANCEL)
    tower.answers["cancel_order"] = {"decision": "block", "policy_key": "no-cancel"}
    with pytest.raises(Refused, match="no-cancel"):
        await guard.authorize_tool(CANCEL)


async def test_warnings_do_not_block(tower: FakeTower) -> None:
    tower.answers["*"] = {"decision": "warn", "policy_key": "p", "reason": "careful"}
    await make(tower).authorize_model("m", "p", run_tokens=0)


async def test_a_hold_stops_the_agent_until_it_is_released(tower: FakeTower) -> None:
    guard = make(tower)
    tower.answers["*"] = {"decision": "block", "reason": "hold:7"}
    with pytest.raises(Refused) as error:
        await guard.authorize_model("m", "p", run_tokens=0)
    assert error.value.code == "killed"
    tower.answers.clear()
    await guard.heartbeat({"status": "stopped"})
    await guard.authorize_model("m", "p", run_tokens=0)
    assert guard.stopped == ""


@pytest.mark.parametrize("break_it", ["status", "answer"])
async def test_without_an_answer_only_ordinary_calls_continue(tower: FakeTower, break_it: str) -> None:
    if break_it == "status":
        tower.status = 503
    else:
        tower.answers["*"] = {"decision": "perhaps"}
    guard = make(tower)
    await guard.authorize_tool(FakeTool())
    with pytest.raises(Refused, match="not available"):
        await guard.authorize_tool(CANCEL)
    await guard.heartbeat({"status": "ok"})
    assert guard.tower_state == "unavailable"


async def test_the_tower_gets_names_only(tower: FakeTower) -> None:
    await make(tower).authorize_tool(FakeTool(), arg_keys=["number"])
    ((path, body),) = tower.requests
    assert path == "/api/v1/decide"
    assert body == {
        "stage": "pre_mcp",
        "agent_key_alias": "agent",
        "trace_id": None,
        "tool": {"name": "read_order", "arg_keys": ["number"]},
    }


async def test_a_run_budget_refuses_the_next_model_call(tower: FakeTower) -> None:
    with pytest.raises(Refused, match="tokens_per_run") as error:
        await make(tower).authorize_model("m", "p", run_tokens=100)
    assert error.value.http_status == 429


async def test_the_cache_is_bounded(tower: FakeTower, monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr("control_tower.guard.CACHE_LIMIT", 1)
    guard = make(tower)
    for name in ("a", "b", "a"):
        await guard.authorize_tool(FakeTool(name))
    assert len(tower.requests) == 3
