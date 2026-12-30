import httpx
import pytest

from app.settings import load
from app.web import create_app

APP = create_app(load({"AGENT_KILL_SWITCH": "true"}))


def get(path: str) -> httpx.Response:
    with httpx.Client(transport=httpx.WSGITransport(APP), base_url="http://localhost") as client:
        return client.get(path)


@pytest.mark.parametrize("name", ["live", "ready"])
def test_health_routes_answer(name: str) -> None:
    assert get(f"/health/{name}").json() == {"status": "ok"}


def test_the_kill_switch_shows_in_the_status() -> None:
    assert get("/health/agent").json()["status"] == "stopped"


def test_other_routes_do_not_exist() -> None:
    assert get("/private").status_code == 404


def test_a_wrong_port_stops_the_start() -> None:
    with pytest.raises(ValueError, match="PORT"):
        load({"PORT": "many"})
