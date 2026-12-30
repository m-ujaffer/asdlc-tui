"""Fails when the code and model/ disagree.

It checks the HTTP routes, the tools and the requirement-to-test map. Run it
with `make verify-model`.
"""

from __future__ import annotations

import ast
import sys
from collections.abc import Iterable, Mapping
from pathlib import Path
from typing import Any

import yaml
from fastapi import FastAPI

from core.app import create_kernel
from core.plugins import Registry
from core.settings import load
from main import build

METHODS = {"get", "post", "put", "patch", "delete"}
type Json = Mapping[str, Any]


def read(path: Path) -> Any:
    return yaml.safe_load(path.read_text("utf-8"))


def operations(document: Json) -> dict[tuple[str, str], str]:
    """Method and path to operation id, for one OpenAPI document."""
    return {
        (method.upper(), path): operation.get("operationId", "")
        for path, item in (document.get("paths") or {}).items()
        for method, operation in item.items()
        if method in METHODS
    }


def declared_routes(root: Path) -> dict[tuple[str, str], str]:
    """Operations in the exposed OpenAPI contracts, and the platform contract."""
    model = root / "model"
    files = [model / "contracts/platform.openapi.yaml"]
    exposed = read(model / "component-slice.yaml")["exposes"]
    files += [model / item["contract"] for item in exposed if item["protocol"] == "openapi"]
    found: dict[tuple[str, str], str] = {}
    for file in files:
        found |= operations(read(file))
    return found


def check_routes(app: FastAPI, declared: Mapping[tuple[str, str], str]) -> Iterable[str]:
    served = operations(app.openapi())
    for method, path in sorted(declared.keys() - served.keys()):
        yield f"model/contracts declares {method} {path}, and the code does not serve it"
    for method, path in sorted(served.keys() - declared.keys()):
        yield f"The code serves {method} {path}, and model/contracts does not declare it"
    for key in sorted(served.keys() & declared.keys()):
        if declared[key] and served[key] != declared[key]:
            yield f"{key[0]} {key[1]} is {declared[key]} in the contract and {served[key]} in the code"


def plain(schema: Any) -> Any:
    """A JSON Schema without the titles that Pydantic adds."""
    if isinstance(schema, dict):
        return {
            key: plain(value)
            for key, value in schema.items()
            if not (key == "title" and isinstance(value, str))
        }
    if isinstance(schema, list):
        return [plain(value) for value in schema]
    return schema


def check_tools(registry: Registry, declared: Iterable[Json]) -> Iterable[str]:
    expected = {tool["name"]: tool for tool in declared}
    for name in sorted(expected.keys() ^ registry.tools.keys()):
        place = (
            "tools.yaml, and no plugin offers it" if name in expected else "a plugin, and not in tools.yaml"
        )
        yield f"The tool {name} is in {place}"
    for name in sorted(expected.keys() & registry.tools.keys()):
        tool, want = registry.tools[name], expected[name]
        have = {
            "description": tool.description,
            "scopes": sorted(tool.scopes),
            "high_impact": tool.high_impact,
            "input_schema": plain(tool.input_schema()),
        }
        want = {**want, "scopes": sorted(want.get("scopes", []))}
        for key, value in have.items():
            if want.get(key) != value:
                yield f"The tool {name} has another {key} in the code than in tools.yaml"


def is_planned(function: ast.AST) -> bool:
    """True for a test with the xfail mark."""
    decorators = getattr(function, "decorator_list", [])
    return any("pytest.mark.xfail" in ast.unparse(decorator) for decorator in decorators)


def check_test(root: Path, link: Json) -> str:
    """A problem with one mapped test, or an empty string."""
    file, _, name = str(link["test_case_id"]).partition("::")
    path = root / file
    if not path.is_file():
        return f"the test file {file} does not exist"
    functions = {
        node.name: node
        for node in ast.walk(ast.parse(path.read_text("utf-8")))
        if isinstance(node, ast.FunctionDef | ast.AsyncFunctionDef)
    }
    if name not in functions:
        return f"{file} has no test {name}"
    planned = is_planned(functions[name])
    if link["status"] == "verified" and planned:
        return "the status is verified, and the test is marked as planned"
    if link["status"] == "planned" and not planned:
        return "the test is not marked as planned. Set the status to verified"
    return ""


def check_traceability(root: Path, component: Json, links: Iterable[Json]) -> Iterable[str]:
    mapped = set()
    for link in links:
        requirement = link["requirement_id"]
        mapped.add(requirement)
        if link["model_element_id"] not in component["element_ids"]:
            yield f"{requirement}: {link['model_element_id']} is not in component-slice.yaml"
        if not (root / link["source_path"]).exists():
            yield f"{requirement}: the source path {link['source_path']} does not exist"
        if problem := check_test(root, link):
            yield f"{requirement}: {problem}"
    for requirement in component["requirements"]:
        if requirement["id"] not in mapped:
            yield f"{requirement['id']} has no mapped test in traceability.yaml"


def verify(root: Path) -> list[str]:
    """Every difference between the code and the model."""
    kernel = create_kernel(load(env={}, catalog=root / "control-tower.yaml"))
    return [
        *check_routes(build(kernel.settings, kernel), declared_routes(root)),
        *check_tools(kernel.registry, read(root / "model/contracts/tools.yaml")["tools"] or []),
        *check_traceability(
            root,
            read(root / "model/component-slice.yaml"),
            read(root / "model/traceability.yaml")["links"] or [],
        ),
    ]


if __name__ == "__main__":
    problems = verify(Path())
    print("\n".join(f"FAIL {problem}" for problem in problems) or "The code and the model agree")
    sys.exit(1 if problems else 0)
