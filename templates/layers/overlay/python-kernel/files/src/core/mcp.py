"""Serves the plugins' tools over the Model Context Protocol, at /mcp."""

from __future__ import annotations

from contextlib import AbstractAsyncContextManager
from dataclasses import dataclass

from mcp import types
from mcp.server import Server, ServerRequestContext
from starlette.applications import Starlette

from control_tower import Refused
from core.app import Kernel
from sdk import ToolError


@dataclass(frozen=True)
class McpApp:
    """The MCP server, ready to mount."""

    server: Server[object]
    app: Starlette

    def lifespan(self) -> AbstractAsyncContextManager[None]:
        """Runs the session manager."""
        return self.server.session_manager.run()


def create_mcp(kernel: Kernel) -> McpApp:
    """Build the MCP server from the registry."""

    async def list_tools(
        _: ServerRequestContext[object], __: types.PaginatedRequestParams | None
    ) -> types.ListToolsResult:
        return types.ListToolsResult(
            tools=[
                types.Tool(
                    name=tool.name,
                    description=tool.description,
                    input_schema=tool.input_schema(),
                    annotations=types.ToolAnnotations(destructive_hint=tool.high_impact),
                )
                for tool in kernel.registry.tools.values()
            ]
        )

    async def call_tool(
        _: ServerRequestContext[object], params: types.CallToolRequestParams
    ) -> types.CallToolResult:
        try:
            text, failed = await kernel.tools.run(params.name, params.arguments or {}), False
        except (ToolError, Refused) as error:
            text, failed = str(error), True
        return types.CallToolResult(content=[types.TextContent(type="text", text=text)], is_error=failed)

    server: Server[object] = Server(
        kernel.settings.component_id, version="0.1.0", on_list_tools=list_tools, on_call_tool=call_tool
    )
    return McpApp(server, server.streamable_http_app(stateless_http=True, json_response=True))
