from datetime import date

from control_tower import Budget
from core.settings import Limits


def test_daily_limits_reset_the_next_day() -> None:
    day = [date(2030, 1, 1)]
    budget = Budget(Limits(tokens_per_day=100, cost_usd_per_day=1), today=lambda: day[0])
    budget.add(60, 0.5)
    assert budget.exhausted(0) == ""
    budget.add(40, 0.1)
    assert budget.exhausted(0) == "tokens_per_day"
    day[0] = date(2030, 1, 2)
    assert budget.exhausted(0) == ""
    budget.add(1, 1.0)
    assert budget.exhausted(0) == "cost_usd_per_day"
    assert budget.snapshot()["cost_usd_today"] == 1.0
