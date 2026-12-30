"""Token and cost budgets for this process."""

from __future__ import annotations

from collections.abc import Callable
from datetime import UTC, date, datetime
from typing import Protocol


class Limits(Protocol):
    """The limits from control-tower.yaml."""

    @property
    def tokens_per_run(self) -> int: ...
    @property
    def tokens_per_day(self) -> int: ...
    @property
    def cost_usd_per_day(self) -> float: ...


def _today() -> date:
    return datetime.now(UTC).date()


class Budget:
    """Counts usage per UTC day.

    The numbers live in memory, so each replica has its own. The gateway holds
    the budget for the whole fleet.
    """

    def __init__(self, limits: Limits, today: Callable[[], date] = _today) -> None:
        self._limits = limits
        self._today = today
        self._day = today()
        self._tokens = 0
        self._cost = 0.0

    def _roll(self) -> None:
        if self._today() != self._day:
            self._day, self._tokens, self._cost = self._today(), 0, 0.0

    def add(self, tokens: int, cost_usd: float) -> None:
        """Record usage."""
        self._roll()
        self._tokens += tokens
        self._cost += cost_usd

    def exhausted(self, run_tokens: int) -> str:
        """The limit that is used up, or an empty string."""
        self._roll()
        if run_tokens >= self._limits.tokens_per_run:
            return "tokens_per_run"
        if self._tokens >= self._limits.tokens_per_day:
            return "tokens_per_day"
        if self._cost >= self._limits.cost_usd_per_day:
            return "cost_usd_per_day"
        return ""

    def snapshot(self) -> dict[str, float]:
        """Usage and limits for the status route."""
        self._roll()
        return {
            "tokens_today": self._tokens,
            "tokens_per_day": self._limits.tokens_per_day,
            "cost_usd_today": round(self._cost, 6),
            "cost_usd_per_day": self._limits.cost_usd_per_day,
        }
