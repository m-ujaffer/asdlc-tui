"""Client for any endpoint that speaks the OpenAI chat completions format.

LiteLLM, vLLM and most providers do. The gateway key and the base URL come
from the environment, so an air-gapped installation only changes settings.
"""

from __future__ import annotations

import json
from collections.abc import Sequence
from typing import Any, Literal

import httpx
from pydantic import BaseModel, ConfigDict, Field, ValidationError

from sdk import Tool


class ModelError(Exception):
    """The model did not give a usable answer."""


class ToolCall(BaseModel):
    """A tool the model wants to use. The arguments are not trusted."""

    id: str
    name: str
    arguments: dict[str, Any] | None
    """None when the model wrote something that is not a JSON object."""


class Message(BaseModel):
    """One message in a run."""

    model_config = ConfigDict(frozen=True)

    role: Literal["system", "user", "assistant", "tool"]
    content: str = ""
    tool_calls: tuple[ToolCall, ...] = ()
    tool_call_id: str = ""

    def wire(self) -> dict[str, Any]:
        """The message in the API's format."""
        body: dict[str, Any] = {"role": self.role, "content": self.content}
        if self.tool_calls:
            body["tool_calls"] = [
                {
                    "id": call.id,
                    "type": "function",
                    "function": {"name": call.name, "arguments": json.dumps(call.arguments or {})},
                }
                for call in self.tool_calls
            ]
        if self.role == "tool":
            body["tool_call_id"] = self.tool_call_id
        return body


class Answer(BaseModel):
    """What one model call returned."""

    message: Message
    model: str
    input_tokens: int
    output_tokens: int


class _Function(BaseModel):
    name: str
    arguments: str = ""


class _Call(BaseModel):
    id: str
    function: _Function


class _Message(BaseModel):
    content: str | None = None
    tool_calls: list[_Call] | None = None


class _Choice(BaseModel):
    message: _Message


class _Usage(BaseModel):
    prompt_tokens: int = Field(ge=0)
    completion_tokens: int = Field(ge=0)


class _Completion(BaseModel):
    model: str
    choices: list[_Choice] = Field(min_length=1)
    usage: _Usage


def _arguments(text: str) -> dict[str, Any] | None:
    try:
        value = json.loads(text or "{}")
    except ValueError:
        return None
    return value if isinstance(value, dict) else None


class ChatModel:
    """Calls the model once per request, without hidden retries."""

    def __init__(
        self, base_url: str, api_key: str, model: str, *, transport: httpx.AsyncBaseTransport | None = None
    ) -> None:
        self.model = model
        headers = {"Authorization": f"Bearer {api_key}"} if api_key else {}
        self._http = httpx.AsyncClient(base_url=base_url, headers=headers, timeout=120.0, transport=transport)

    async def complete(
        self, messages: Sequence[Message], tools: Sequence[Tool[Any]], max_tokens: int
    ) -> Answer:
        """Send the conversation and return the next message."""
        body: dict[str, Any] = {
            "model": self.model,
            "messages": [message.wire() for message in messages],
            "max_tokens": max_tokens,
        }
        if tools:
            body["tools"] = [
                {
                    "type": "function",
                    "function": {
                        "name": tool.name,
                        "description": tool.description,
                        "parameters": tool.input_schema(),
                    },
                }
                for tool in tools
            ]
        try:
            response = await self._http.post("chat/completions", json=body)
            response.raise_for_status()
            completion = _Completion.model_validate_json(response.content)
        except httpx.HTTPStatusError as error:
            raise ModelError(f"The model endpoint answered {error.response.status_code}") from error
        except httpx.HTTPError as error:
            raise ModelError(f"The model endpoint did not answer: {type(error).__name__}") from error
        except ValidationError as error:
            raise ModelError("The model endpoint sent an answer in another format") from error
        reply = completion.choices[0].message
        calls = tuple(
            ToolCall(id=call.id, name=call.function.name, arguments=_arguments(call.function.arguments))
            for call in reply.tool_calls or ()
        )
        return Answer(
            message=Message(role="assistant", content=reply.content or "", tool_calls=calls),
            model=completion.model,
            input_tokens=completion.usage.prompt_tokens,
            output_tokens=completion.usage.completion_tokens,
        )

    async def close(self) -> None:
        """Close connections."""
        await self._http.aclose()
