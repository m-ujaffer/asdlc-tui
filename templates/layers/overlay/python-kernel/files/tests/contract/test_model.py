"""The drift check finds nothing here, and finds each kind of drift."""

import shutil
from pathlib import Path
from typing import Any

import pytest
import yaml

from tools.verify_model import verify


@pytest.fixture
def copy(tmp_path: Path) -> Path:
    for name in ("model", "tests"):
        shutil.copytree(name, tmp_path / name)
    shutil.copy("control-tower.yaml", tmp_path)
    (tmp_path / "src/plugins").mkdir(parents=True)
    return tmp_path


def edit(path: Path, change: dict[str, Any]) -> None:
    path.write_text(yaml.safe_dump(yaml.safe_load(path.read_text("utf-8")) | change), "utf-8")


def test_the_code_follows_the_model() -> None:
    assert verify(Path()) == []


def test_routes_that_differ(copy: Path) -> None:
    edit(
        copy / "model/contracts/platform.openapi.yaml",
        {
            "paths": {
                "/health/live": {"get": {"operationId": "other"}},
                "/new": {"post": {"operationId": "x"}},
            }
        },
    )
    problems = "\n".join(verify(copy))
    assert "declares POST /new, and the code does not serve it" in problems
    assert "serves GET /health/ready, and model/contracts does not declare it" in problems
    assert "GET /health/live is other in the contract" in problems


def test_tools_that_differ(copy: Path) -> None:
    path = copy / "model/contracts/tools.yaml"
    echo = yaml.safe_load(path.read_text("utf-8"))["tools"][0]
    edit(path, {"tools": [echo | {"high_impact": True}, echo | {"name": "ghost"}]})
    problems = "\n".join(verify(copy))
    assert "echo has another high_impact" in problems
    assert "ghost is in tools.yaml, and no plugin offers it" in problems


def test_requirements_without_a_test(copy: Path) -> None:
    slice_path = copy / "model/component-slice.yaml"
    element = yaml.safe_load(slice_path.read_text("utf-8"))["element_ids"][0]
    edit(slice_path, {"requirements": [{"id": "R1", "text": "x"}, {"id": "R2", "text": "y"}]})
    tests = copy / "tests/requirements/test_drift.py"
    tests.write_text("@pytest.mark.xfail\ndef test_a(): ...\ndef test_b(): ...\n", "utf-8")

    def link(requirement: str, test: str, status: str, **other: str) -> dict[str, str]:
        base = {"requirement_id": requirement, "model_element_id": element, "source_path": "src/plugins"}
        return base | {"test_case_id": test, "status": status} | other

    file = "tests/requirements/test_drift.py"
    links = [
        link("R1", f"{file}::test_a", "verified"),
        link("R1", f"{file}::test_b", "planned"),
        link("R1", f"{file}::test_c", "planned", source_path="src/gone", model_element_id="E9"),
        link("R1", "tests/gone.py::test_a", "planned"),
    ]
    edit(copy / "model/traceability.yaml", {"links": links})
    problems = "\n".join(verify(copy))
    for expected in (
        "R2 has no mapped test",
        "verified, and the test is marked as planned",
        "not marked as planned",
        "has no test test_c",
        "src/gone does not exist",
        "E9 is not in component-slice.yaml",
        "tests/gone.py does not exist",
    ):
        assert expected in problems
