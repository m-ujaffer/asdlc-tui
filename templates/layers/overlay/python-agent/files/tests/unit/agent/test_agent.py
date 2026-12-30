import json
from typing import Any

import httpx
import pytest
from fastapi.testclient import TestClient
from opentelemetry.sdk.trace.export.in_memory_span_exporter import InMemorySpanExporter

import main
from core.app import Kernel
from core.settings import Settings
from tests.conftest import FakeModel, FakeTower


def run(client: TestClient, text: str = "hello", **fields: object) -> Any:
    return client.post("/v1/runs", json={"input": text, **fields})


def test_a_plain_answer(agent_client: TestClient, model: FakeModel) -> None:
    model.say("Hi")
    assert run(agent_client).json() == {"output": "Hi", "tools_used": [], "tokens": 20}
    (request,) = model.requests
    assert [message["role"] for message in request["messages"]] == ["system", "user"]
    assert request["tools"][0]["function"]["name"] == "echo"


def test_tool_results_go_back_to_the_model(agent_client: TestClient, model: FakeModel) -> None:
    model.say("", ("echo", '{"text": "ping"}'))
    model.say("Done")
    assert run(agent_client).json()["tools_used"] == ["echo"]
    assistant, tool = model.requests[1]["messages"][-2:]
    assert assistant["tool_calls"][0]["function"]["arguments"] == '{"text": "ping"}'
    assert (tool["tool_call_id"], json.loads(tool["content"])) == ("call-0", {"text": "ping"})


@pytest.mark.parametrize(
    ("name", "arguments", "expected"),
    [
        ("echo", "not json", "not a JSON object"),
        ("echo", "[1]", "not a JSON object"),
        ("echo", "{}", "Check: text"),
        ("rm", "{}", "no tool named rm"),
    ],
)
def test_the_model_reads_tool_errors(
    agent_client: TestClient, model: FakeModel, name: str, arguments: str, expected: str
) -> None:
    model.say("", (name, arguments))
    model.say("Sorry")
    assert run(agent_client).status_code == 200
    assert expected in model.requests[1]["messages"][-1]["content"]


def test_a_refused_tool_ends_the_run(agent_client: TestClient, model: FakeModel, tower: FakeTower) -> None:
    tower.answers["echo"] = {"decision": "block", "policy_key": "no-echo"}
    model.say("", ("echo", '{"text": "ping"}'))
    response = run(agent_client)
    assert (response.status_code, response.json()["code"]) == (403, "policy")


def test_the_budget_ends_a_long_run(agent_client: TestClient, model: FakeModel) -> None:
    model.say("", ("echo", '{"text": "ping"}'), tokens=30_000)
    response = run(agent_client)
    assert (response.status_code, response.json()["code"]) == (429, "budget")


def test_a_loop_ends(agent_client: TestClient, model: FakeModel) -> None:
    for _ in range(30):
        model.say("", ("echo", '{"text": "again"}'))
    response = run(agent_client)
    assert response.status_code == 502
    assert "in time" in response.json()["detail"]


@pytest.mark.parametrize(
    "answer", [httpx.Response(500), httpx.Response(200, json={"choices": []}), httpx.Response(200, text="x")]
)
def test_model_problems_are_reported(
    agent_client: TestClient, model: FakeModel, answer: httpx.Response
) -> None:
    model.answers.append(answer)
    assert run(agent_client).status_code == 502


def test_wrong_requests_are_refused(agent_client: TestClient) -> None:
    assert run(agent_client, "").status_code == 422
    assert run(agent_client, "x", surprise=1).status_code == 422


def test_spans_hold_usage_and_no_content(
    agent_client: TestClient, model: FakeModel, spans: InMemorySpanExporter
) -> None:
    model.say("a private answer")
    run(agent_client, "a private question")
    chat, invoke = spans.get_finished_spans()
    assert chat.attributes is not None
    assert chat.attributes["gen_ai.usage.input_tokens"] == 10
    assert chat.attributes["gen_ai.response.model"] == "model-v1"
    assert invoke.name.startswith("invoke_agent")
    assert "private" not in chat.to_json() + invoke.to_json()


def test_without_an_endpoint_runs_fail_and_health_answers(settings: Settings, kernel: Kernel) -> None:
    with TestClient(main.build(settings, kernel)) as client:
        assert client.get("/health/ready").status_code == 200
        assert run(client).status_code == 502
