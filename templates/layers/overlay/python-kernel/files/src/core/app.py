"""Builds the HTTP application from settings and plugins."""

from __future__ import annotations

import asyncio
import contextlib
from collections.abc import AsyncIterator, Callable
from contextlib import AsyncExitStack, asynccontextmanager
from dataclasses import dataclass

from fastapi import APIRouter, FastAPI, Request
from fastapi.responses import JSONResponse

from control_tower import Guard, Refused, TowerClient
from core.health import Health
from core.plugins import Registry, load_registry
from core.settings import Settings
from core.telemetry import Telemetry, trace_id, tracer_provider
from core.tools import ToolRunner


@dataclass(frozen=True)
class Kernel:
    """What the entry point can use to add its own routes."""

    settings: Settings
    registry: Registry
    guard: Guard
    telemetry: Telemetry
    tools: ToolRunner


def create_kernel(
    settings: Settings, telemetry: Telemetry | None = None, tower: TowerClient | None = None
) -> Kernel:
    """Wire the kernel. Tests pass their own telemetry and tower client."""
    telemetry = telemetry or Telemetry(tracer_provider(settings))
    if tower is None and settings.tower_url:
        tower = TowerClient(
            settings.tower_url,
            settings.component_id,
            decide_token=settings.tower_decide_token.get_secret_value(),
            ingest_token=settings.tower_ingest_token.get_secret_value(),
        )
    guard = Guard(
        settings.autonomy, settings.limits, tower=tower, kill_switch=settings.kill_switch, trace_id=trace_id
    )
    registry = load_registry(settings.plugins_file)
    return Kernel(settings, registry, guard, telemetry, ToolRunner(registry, guard, telemetry))


async def _heartbeat(guard: Guard, health: Health, seconds: float) -> None:
    while True:
        await guard.heartbeat(health.status())
        await asyncio.sleep(seconds)


def create_app(
    kernel: Kernel,
    *routers: APIRouter,
    lifespan: Callable[[], contextlib.AbstractAsyncContextManager[object]] | None = None,
) -> FastAPI:
    """Create the application. `lifespan` wraps resources of the entry point."""
    health = Health(kernel.settings, kernel.guard)

    @asynccontextmanager
    async def run(_: FastAPI) -> AsyncIterator[None]:
        async with AsyncExitStack() as stack:
            stack.callback(kernel.telemetry.close)
            stack.push_async_callback(kernel.guard.close)
            await kernel.registry.start()
            stack.push_async_callback(kernel.registry.stop)
            if lifespan is not None:
                await stack.enter_async_context(lifespan())
            beat = asyncio.create_task(_heartbeat(kernel.guard, health, kernel.settings.heartbeat_seconds))
            health.ready = True
            try:
                yield
            finally:
                health.ready = False
                beat.cancel()
                with contextlib.suppress(asyncio.CancelledError):
                    await beat

    app = FastAPI(
        title=kernel.settings.component_id, lifespan=run, docs_url=None, redoc_url=None, openapi_url=None
    )

    @app.exception_handler(Refused)
    async def refused(_: Request, error: Refused) -> JSONResponse:
        return JSONResponse({"detail": str(error), "code": error.code}, status_code=error.http_status)

    app.include_router(health.router())
    for plugin in kernel.registry.plugins:
        router = plugin.router()
        if router is not None:
            app.include_router(router)
    for router in routers:
        app.include_router(router)
    return app
