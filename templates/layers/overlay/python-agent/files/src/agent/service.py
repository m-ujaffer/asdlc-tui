"""Runs the agent and serves it over HTTP."""

from __future__ import annotations

from collections.abc import AsyncIterator
from contextlib import asynccontextmanager
from importlib.resources import files
from typing import Annotated

from fastapi import APIRouter, HTTPException
from langgraph.errors import GraphRecursionError
from pydantic import BaseModel, ConfigDict, Field

from agent.graph import State, build_graph
from agent.llm import ChatModel, Message, ModelError
from core.app import Kernel
from sdk import ToolError

MAX_STEPS = 25
"""Model and tool steps in one run, so that a confused model cannot loop."""


class RunRequest(BaseModel):
    """A request to the agent."""

    model_config = ConfigDict(extra="forbid")

    input: Annotated[str, Field(min_length=1, max_length=20_000)]
    approved_tools: Annotated[frozenset[str], Field(max_length=50)] = frozenset()
    """High-impact tools that a person approved. The caller must have asked them."""


class RunResult(BaseModel):
    """The outcome of one run."""

    output: str
    tools_used: list[str]
    tokens: int


class Agent:
    """One agent with its model and tools."""

    def __init__(self, kernel: Kernel, model: ChatModel) -> None:
        self._kernel = kernel
        self._model = model
        self._graph = build_graph(kernel, model)
        self._instructions = files("agent").joinpath("instructions.md").read_text("utf-8")

    async def run(self, request: RunRequest) -> RunResult:
        """Run until the model answers without a tool."""
        parts = [self._instructions]
        parts += [text for plugin in self._kernel.registry.plugins if (text := await plugin.prompt_context())]
        name = self._kernel.settings.component_id
        start: State = {
            "messages": [
                Message(role="system", content="\n\n".join(parts)),
                Message(role="user", content=request.input),
            ],
            "approved": request.approved_tools,
            "tokens": 0,
            "tools_used": [],
        }
        with self._kernel.telemetry.span(
            f"invoke_agent {name}", gen_ai__operation__name="invoke_agent", gen_ai__agent__name=name
        ):
            self._kernel.guard.check_running()
            state = await self._graph.ainvoke(start, {"recursion_limit": MAX_STEPS})
        return RunResult(
            output=state["messages"][-1].content, tools_used=state["tools_used"], tokens=state["tokens"]
        )

    def router(self) -> APIRouter:
        """The route in model/contracts/platform.openapi.yaml."""
        router = APIRouter(tags=["agent"])

        @router.post("/v1/runs", operation_id="createRun")
        async def create_run(request: RunRequest) -> RunResult:
            try:
                return await self.run(request)
            except (ModelError, GraphRecursionError) as error:
                detail = str(error) if isinstance(error, ModelError) else "The agent did not finish in time"
                raise HTTPException(502, detail) from error

        return router

    @asynccontextmanager
    async def lifespan(self) -> AsyncIterator[None]:
        """Close the model client at the end."""
        try:
            yield
        finally:
            await self._model.close()


def create_agent(kernel: Kernel, model: ChatModel | None = None) -> Agent:
    """Create the agent. Tests pass a model client with a fake transport."""
    settings = kernel.settings
    if model is None:
        # Without an endpoint the process starts, and runs answer 502.
        base_url = settings.llm_base_url or "http://llm.invalid"
        model = ChatModel(base_url, settings.llm_api_key.get_secret_value(), settings.llm_model)
    return Agent(kernel, model)


__all__ = ["Agent", "RunRequest", "RunResult", "ToolError", "create_agent"]
