"""Decides whether a model or tool call may run.

Order: kill switch, autonomy level, budget, then the tower's policies. When the
tower cannot answer, ordinary calls continue under the local limits, and
high-impact tools are refused.
"""

from __future__ import annotations

import logging
import time
from collections.abc import Callable, Mapping, Sequence
from typing import Any, Literal, Protocol

from control_tower.budget import Budget, Limits
from control_tower.client import Decision, TowerClient, TowerUnavailable

log = logging.getLogger(__name__)
HOLD = "hold:"
"""The tower's reason starts with this while an operator holds the agent."""
CACHE_LIMIT = 1024


class Refused(Exception):
    """A call must not run. The message is safe to show."""

    def __init__(
        self, code: Literal["killed", "autonomy", "approval", "budget", "policy"], message: str
    ) -> None:
        super().__init__(message)
        self.code = code
        self.http_status = {"killed": 503, "budget": 429}.get(code, 403)


class GuardedTool(Protocol):
    """What the guard needs to know about a tool."""

    @property
    def name(self) -> str: ...
    @property
    def scopes(self) -> frozenset[str]: ...
    @property
    def high_impact(self) -> bool: ...


class Guard:
    """The single authorization point of the component."""

    def __init__(
        self,
        autonomy: str,
        limits: Limits,
        *,
        tower: TowerClient | None = None,
        kill_switch: bool = False,
        clock: Callable[[], float] = time.monotonic,
        trace_id: Callable[[], str | None] = lambda: None,
    ) -> None:
        self.budget = Budget(limits)
        self.tower_state = "not configured" if tower is None else "unknown"
        self._autonomy = autonomy
        self._tower = tower
        self._kill_switch = kill_switch
        self._clock = clock
        self._trace_id = trace_id
        self._hold = ""
        self._cache: dict[tuple[str, ...], tuple[float, Decision]] = {}

    @property
    def stopped(self) -> str:
        """Why all work is refused, or an empty string."""
        return "kill switch" if self._kill_switch else self._hold

    def check_running(self) -> None:
        """Refuse work while the agent is stopped."""
        if self.stopped:
            raise Refused("killed", f"The agent is stopped: {self.stopped}")

    async def authorize_model(self, model: str, provider: str, *, run_tokens: int) -> None:
        """Allow or refuse one model call."""
        self.check_running()
        if limit := self.budget.exhausted(run_tokens):
            raise Refused("budget", f"The budget {limit} is used up")
        await self._policy(("pre_llm", model, provider), high_impact=False)

    async def authorize_tool(
        self, tool: GuardedTool, *, arg_keys: Sequence[str] = (), approved: frozenset[str] = frozenset()
    ) -> None:
        """Allow or refuse one tool call."""
        self.check_running()
        reads_only = not tool.high_impact and all(scope.endswith(":read") for scope in tool.scopes)
        if self._autonomy == "read-only" and not reads_only:
            raise Refused("autonomy", f"{tool.name} changes something, and this agent is read-only")
        if self._autonomy == "supervised" and tool.high_impact and tool.name not in approved:
            raise Refused("approval", f"{tool.name} needs a person's approval")
        await self._policy(("pre_mcp", tool.name, *arg_keys), high_impact=tool.high_impact)

    async def _policy(self, call: tuple[str, ...], *, high_impact: bool) -> None:
        if self._tower is None:
            return
        until, decision = self._cache.get(call, (0.0, None))
        # A costly step always asks again, so that a hold works at once.
        if decision is None or high_impact or self._clock() >= until:
            try:
                decision = await self._ask(self._tower, call)
            except TowerUnavailable as error:
                self.tower_state = "unavailable"
                log.warning("Control Tower: %s", error)
                if high_impact:
                    raise Refused(
                        "policy", "The Control Tower is not available to approve this step"
                    ) from error
                return
            self.tower_state = "ok"
            if len(self._cache) >= CACHE_LIMIT:
                self._cache.clear()
            self._cache[call] = (self._clock() + decision.ttl_seconds, decision)
        self._hold = (
            decision.reason if decision.decision == "block" and decision.reason.startswith(HOLD) else ""
        )
        self.check_running()
        if decision.decision == "block":
            raise Refused(
                "policy", f"Control Tower policy {decision.policy_key or 'unknown'} blocks this call"
            )
        if decision.decision == "warn":
            log.warning("Control Tower policy %s warns: %s", decision.policy_key, decision.reason)

    async def _ask(self, tower: TowerClient, call: tuple[str, ...]) -> Decision:
        if call[0] == "pre_llm":
            return await tower.decide("pre_llm", model=call[1], provider=call[2], trace_id=self._trace_id())
        return await tower.decide("pre_mcp", tool=call[1], arg_keys=call[2:], trace_id=self._trace_id())

    async def heartbeat(self, status: Mapping[str, Any]) -> None:
        """Report the status, and learn about a new or released hold."""
        if self._tower is None:
            return
        try:
            await self._tower.heartbeat(status)
            decision = await self._tower.decide("pre_llm")
        except TowerUnavailable as error:
            self.tower_state = "unavailable"
            log.warning("Control Tower: %s", error)
            return
        self.tower_state = "ok"
        held = decision.decision == "block" and decision.reason.startswith(HOLD)
        if bool(self._hold) != held:
            self._cache.clear()
        self._hold = decision.reason if held else ""

    async def close(self) -> None:
        """Close the tower client."""
        if self._tower is not None:
            await self._tower.close()
