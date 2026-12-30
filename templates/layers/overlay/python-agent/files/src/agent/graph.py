"""The loop: ask the model, run the tools it chose, and repeat."""

from __future__ import annotations

import operator
from collections.abc import Sequence
from typing import Annotated, Any, TypedDict

from langgraph.graph import END, START, StateGraph
from langgraph.graph.state import CompiledStateGraph
from opentelemetry.trace import SpanKind

from agent.llm import ChatModel, Message, ToolCall
from core.app import Kernel
from sdk import ToolError

MAX_OUTPUT_TOKENS = 4096


class State(TypedDict):
    """What one run remembers. It lives in memory and ends with the run."""

    messages: Annotated[list[Message], operator.add]
    approved: frozenset[str]
    tokens: Annotated[int, operator.add]
    tools_used: Annotated[list[str], operator.add]


type Graph = CompiledStateGraph[State, None, State, State]


class Loop:
    """The nodes of the graph."""

    def __init__(self, kernel: Kernel, model: ChatModel) -> None:
        self._kernel = kernel
        self._model = model

    async def think(self, state: State) -> dict[str, Any]:
        """Call the model once, inside the guard and a span."""
        kernel, settings = self._kernel, self._kernel.settings
        with kernel.telemetry.span(
            f"chat {self._model.model}",
            SpanKind.CLIENT,
            gen_ai__operation__name="chat",
            gen_ai__provider__name=settings.llm_provider,
            gen_ai__request__model=self._model.model,
        ) as span:
            await kernel.guard.authorize_model(
                self._model.model, settings.llm_provider, run_tokens=state["tokens"]
            )
            room = settings.limits.tokens_per_run - state["tokens"]
            answer = await self._model.complete(
                state["messages"], list(kernel.registry.tools.values()), min(room, MAX_OUTPUT_TOKENS)
            )
            tokens = answer.input_tokens + answer.output_tokens
            cost = (
                answer.input_tokens * settings.llm_input_usd_per_million
                + answer.output_tokens * settings.llm_output_usd_per_million
            ) / 1_000_000
            kernel.guard.budget.add(tokens, cost)
            span.set_attributes(
                {
                    "gen_ai.response.model": answer.model,
                    "gen_ai.usage.input_tokens": answer.input_tokens,
                    "gen_ai.usage.output_tokens": answer.output_tokens,
                    "asdlc.usage.cost_usd": cost,
                }
            )
        return {"messages": [answer.message], "tokens": tokens}

    async def act(self, state: State) -> dict[str, Any]:
        """Run the chosen tools in order. A refusal by the guard ends the run."""
        calls: Sequence[ToolCall] = state["messages"][-1].tool_calls
        results = []
        for call in calls:
            try:
                if call.arguments is None:
                    raise ToolError("The arguments are not a JSON object")
                content = await self._kernel.tools.run(call.name, call.arguments, approved=state["approved"])
            except ToolError as error:
                content = f"ERROR: {error}"
            results.append(Message(role="tool", content=content, tool_call_id=call.id))
        return {"messages": results, "tools_used": [call.name for call in calls]}


def _next(state: State) -> str:
    return "act" if state["messages"][-1].tool_calls else END


def build_graph(kernel: Kernel, model: ChatModel) -> Graph:
    """Compile the loop."""
    loop = Loop(kernel, model)
    graph = StateGraph(State)
    graph.add_node("think", loop.think)
    graph.add_node("act", loop.act)
    graph.add_edge(START, "think")
    graph.add_conditional_edges("think", _next, ["act", END])
    graph.add_edge("act", "think")
    return graph.compile()
