"""Entry point: `python -m app`."""

import os
import signal
import sys

from waitress import serve

from app.settings import load
from app.web import create_app

# As process 1 in a container, Python ignores SIGTERM unless it is handled.
signal.signal(signal.SIGTERM, lambda *_: sys.exit(0))
settings = load(os.environ)
serve(create_app(settings), host=settings.host, port=settings.port, ident=None)
