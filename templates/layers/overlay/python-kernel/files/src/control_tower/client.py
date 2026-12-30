"""HTTP client for the Agent Control Tower."""

from __future__ import annotations

import json
import time
from collections.abc import Mapping, Sequence
from typing import Any, Literal

import httpx
from pydantic import BaseModel, Field, ValidationError


class TowerUnavailable(Exception):
    """The tower did not give a usable answer."""


class Decision(BaseModel):
    """The tower's answer for one call."""

    decision: Literal["allow", "warn", "block"]
    policy_key: str | None = None
    reason: str = ""
    ttl_seconds: int = Field(default=30, ge=0, le=3600)


class TowerClient:
    """Sends names and counts to the tower. It never sends content."""

    def __init__(
        self,
        url: str,
        agent_key: str,
        *,
        decide_token: str = "",
        ingest_token: str = "",
        transport: httpx.AsyncBaseTransport | None = None,
    ) -> None:
        self._agent_key = agent_key
        self._decide_headers = {"x-ct-decide-token": decide_token}
        self._ingest_headers = {"x-ct-ingest-token": ingest_token}
        self._http = httpx.AsyncClient(base_url=url, timeout=2.0, transport=transport)

    async def _post(self, path: str, body: Mapping[str, Any], headers: Mapping[str, str]) -> httpx.Response:
        try:
            response = await self._http.post(path, json=body, headers=headers)
            response.raise_for_status()
        except httpx.HTTPError as error:
            raise TowerUnavailable(f"{path}: {type(error).__name__}") from error
        return response

    async def decide(
        self,
        stage: Literal["pre_llm", "pre_mcp"],
        *,
        trace_id: str | None = None,
        model: str | None = None,
        provider: str | None = None,
        tool: str | None = None,
        arg_keys: Sequence[str] = (),
    ) -> Decision:
        """Ask whether one model or tool call may run."""
        body: dict[str, Any] = {"stage": stage, "agent_key_alias": self._agent_key, "trace_id": trace_id}
        if model:
            body |= {"model": model, "provider": provider}
        if tool:
            body["tool"] = {"name": tool, "arg_keys": list(arg_keys)}
        response = await self._post("/api/v1/decide", body, self._decide_headers)
        try:
            return Decision.model_validate_json(response.content)
        except ValidationError as error:
            raise TowerUnavailable("the decision could not be read") from error

    async def heartbeat(self, status: Mapping[str, Any]) -> None:
        """Send the agent status as an OTLP log record."""

        def text(key: str, value: str) -> dict[str, Any]:
            return {"key": key, "value": {"stringValue": value}}

        record = {
            "timeUnixNano": str(time.time_ns()),
            "severityText": "INFO",
            "body": {"stringValue": json.dumps(status)},
            "attributes": [
                text("event.name", "asdlc.heartbeat"),
                text("asdlc.status", str(status["status"])),
            ],
        }
        resource = {
            "attributes": [
                text("service.name", self._agent_key),
                text("controltower.agent_key", self._agent_key),
            ]
        }
        scope = {"scope": {"name": "asdlc"}, "logRecords": [record]}
        payload = {"resourceLogs": [{"resource": resource, "scopeLogs": [scope]}]}
        await self._post("/otlp/v1/logs", payload, self._ingest_headers)

    async def close(self) -> None:
        """Close connections."""
        await self._http.aclose()
