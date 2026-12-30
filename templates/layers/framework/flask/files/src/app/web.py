"""The Flask application."""

from flask import Flask

from app.settings import Settings


def create_app(settings: Settings) -> Flask:
    """Build the application."""
    app = Flask(__name__)
    app.config["MAX_CONTENT_LENGTH"] = 1024 * 1024

    @app.get("/health/live")
    @app.get("/health/ready")
    def health() -> dict[str, str]:
        return {"status": "ok"}

    @app.get("/health/agent")
    def agent() -> dict[str, str]:
        return settings.status()

    return app
