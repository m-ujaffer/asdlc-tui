"""OpenTelemetry setup with GenAI attribute names.

Attributes hold names, counts and results. Prompts, answers and tool arguments
are never recorded.
"""

from __future__ import annotations

from collections.abc import Iterator
from contextlib import contextmanager

from opentelemetry import trace
from opentelemetry.exporter.otlp.proto.http.trace_exporter import OTLPSpanExporter
from opentelemetry.sdk.resources import Resource
from opentelemetry.sdk.trace import TracerProvider
from opentelemetry.sdk.trace.export import BatchSpanProcessor
from opentelemetry.trace import Span, SpanKind, StatusCode

from core.settings import Settings

type Attribute = str | int | float | bool


def tracer_provider(settings: Settings) -> TracerProvider:
    """A provider that exports only when an endpoint is set."""
    provider = TracerProvider(
        resource=Resource.create(
            {
                "service.name": settings.component_id,
                "deployment.environment.name": settings.environment,
                "controltower.agent_key": settings.component_id,
            }
        )
    )
    if settings.otlp_endpoint:
        endpoint = settings.otlp_endpoint.rstrip("/") + "/v1/traces"
        provider.add_span_processor(BatchSpanProcessor(OTLPSpanExporter(endpoint=endpoint, timeout=5)))
    return provider


class Telemetry:
    """Creates spans for one component."""

    def __init__(self, provider: trace.TracerProvider) -> None:
        self._provider = provider
        self._tracer = provider.get_tracer("asdlc")

    @contextmanager
    def span(self, name: str, kind: SpanKind = SpanKind.INTERNAL, **attributes: Attribute) -> Iterator[Span]:
        """A span. Double underscores in attribute names become dots."""
        values = {key.replace("__", "."): value for key, value in attributes.items()}
        with self._tracer.start_as_current_span(
            name, kind=kind, attributes=values, record_exception=False, set_status_on_exception=False
        ) as span:
            try:
                yield span
            except Exception as error:
                # The type only. A message can hold user data.
                span.set_attribute("error.type", type(error).__name__)
                span.set_status(StatusCode.ERROR)
                raise

    def close(self) -> None:
        """Send what is left."""
        if isinstance(self._provider, TracerProvider):
            self._provider.shutdown()


def trace_id() -> str | None:
    """The current trace id, so that the tower can match a decision to a trace."""
    context = trace.get_current_span().get_span_context()
    return trace.format_trace_id(context.trace_id) if context.is_valid else None
