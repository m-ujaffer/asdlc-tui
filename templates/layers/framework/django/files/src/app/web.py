"""The Django application.

It starts without a database. Add DATABASES and INSTALLED_APPS when the
component needs them.
"""

import django
from django.conf import settings as django_settings
from django.core.handlers.wsgi import WSGIHandler
from django.core.wsgi import get_wsgi_application
from django.http import HttpRequest, JsonResponse
from django.urls import path

from app.settings import Settings


class Routes:
    """The routes of the service."""

    def __init__(self, settings: Settings) -> None:
        self._settings = settings
        self.urlpatterns = [
            path("health/live", self.health),
            path("health/ready", self.health),
            path("health/agent", self.agent),
        ]

    def health(self, _: HttpRequest) -> JsonResponse:
        return JsonResponse({"status": "ok"})

    def agent(self, _: HttpRequest) -> JsonResponse:
        return JsonResponse(self._settings.status())


def create_app(settings: Settings) -> WSGIHandler:
    """Build the application. Django allows one per process."""
    django_settings.configure(
        # The platform checks the Host header before a request arrives.
        ALLOWED_HOSTS=["*"],
        DATA_UPLOAD_MAX_MEMORY_SIZE=1024 * 1024,
        DEBUG=False,
        MIDDLEWARE=["django.middleware.security.SecurityMiddleware"],
        ROOT_URLCONF=Routes(settings),
    )
    django.setup(set_prefix=False)
    return get_wsgi_application()
