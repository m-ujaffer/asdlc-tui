"""Health routes for the platform and the Control Tower."""

from typing import Any

from fastapi import APIRouter, Response

from control_tower import Guard
from core.settings import Settings


class Health:
    """Liveness, readiness and the agent status."""

    def __init__(self, settings: Settings, guard: Guard) -> None:
        self.ready = False
        self._settings = settings
        self._guard = guard

    def status(self) -> dict[str, Any]:
        """The agent status. It holds no secrets."""
        return {
            "component_id": self._settings.component_id,
            "environment": self._settings.environment,
            "autonomy_level": self._settings.autonomy,
            "status": "stopped" if self._guard.stopped else "ok" if self.ready else "starting",
            "stop_reason": self._guard.stopped,
            "tower": self._guard.tower_state,
            "budget": self._guard.budget.snapshot(),
        }

    def router(self) -> APIRouter:
        """The routes that model/contracts/platform.openapi.yaml declares."""
        router = APIRouter(prefix="/health", tags=["health"])

        @router.get("/live", operation_id="healthLive")
        async def live() -> dict[str, str]:
            return {"status": "ok"}

        @router.get("/ready", operation_id="healthReady")
        async def ready(response: Response) -> dict[str, str]:
            if self.ready:
                return {"status": "ok"}
            response.status_code = 503
            return {"status": "starting"}

        @router.get("/agent", operation_id="healthAgent")
        async def agent() -> dict[str, Any]:
            return self.status()

        return router
