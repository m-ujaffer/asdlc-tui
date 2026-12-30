from collections.abc import Iterator
from typing import Any

import pytest
from fastapi.testclient import TestClient

import main
from core.app import Kernel


@pytest.fixture
def mcp(kernel: Kernel) -> Iterator[TestClient]:
    with TestClient(main.build(kernel.settings, kernel), base_url="http://127.0.0.1:8080") as client:
        yield client


def call(client: TestClient, method: str, **params: Any) -> Any:
    response = client.post(
        "/mcp",
        json={"jsonrpc": "2.0", "id": 1, "method": method, "params": params},
        headers={"Accept": "application/json, text/event-stream", "MCP-Protocol-Version": "2025-06-18"},
    )
    assert response.status_code == 200, response.text
    return response.json()["result"]


def test_tools_are_listed_with_their_schema(mcp: TestClient) -> None:
    (tool,) = call(mcp, "tools/list")["tools"]
    assert tool["name"] == "echo"
    assert tool["inputSchema"]["required"] == ["text"]


def test_a_tool_can_be_called(mcp: TestClient) -> None:
    result = call(mcp, "tools/call", name="echo", arguments={"text": "hi"})
    assert result["content"][0]["text"] == '{"text": "hi"}'


def test_a_wrong_call_is_an_error_result(mcp: TestClient) -> None:
    result = call(mcp, "tools/call", name="missing", arguments={})
    assert result["isError"]


def test_health_still_answers(mcp: TestClient) -> None:
    assert mcp.get("/health/ready").status_code == 200
