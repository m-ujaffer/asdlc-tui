from pathlib import Path

import pytest
from pydantic import ValidationError

from core.settings import load, secret_reader


def test_catalog_gives_identity_and_limits() -> None:
    settings = load(env={})
    assert settings.limits.tokens_per_run == 50_000
    assert not settings.kill_switch


def test_environment_wins_and_empty_values_do_not_count() -> None:
    settings = load(env={"AGENT_KILL_SWITCH": "true", "PORT": "", "CONTROL_TOWER_DECIDE_TOKEN": "s3cret"})
    assert settings.kill_switch
    assert settings.port == load(env={}).port
    assert "s3cret" not in repr(settings)


def test_a_wrong_value_stops_the_start() -> None:
    with pytest.raises(ValidationError):
        load(env={"PORT": "many"})


def test_a_missing_catalog_stops_the_start(tmp_path: Path) -> None:
    with pytest.raises(FileNotFoundError):
        load(env={}, catalog=tmp_path / "control-tower.yaml")


def test_plugins_read_only_granted_variables() -> None:
    read = secret_reader(frozenset({"ALLOWED"}), {"ALLOWED": "yes", "OTHER": "no"})
    assert read("ALLOWED") == "yes"
    with pytest.raises(PermissionError, match="OTHER"):
        read("OTHER")
