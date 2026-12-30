from core.settings import Settings
from core.telemetry import Telemetry, trace_id, tracer_provider


def test_trace_id_exists_only_inside_a_span(telemetry: Telemetry) -> None:
    assert trace_id() is None
    with telemetry.span("work"):
        assert len(trace_id() or "") == 32


def test_resource_names_the_component(settings: Settings) -> None:
    provider = tracer_provider(settings.model_copy(update={"otlp_endpoint": "http://127.0.0.1:1"}))
    assert provider.resource.attributes["controltower.agent_key"] == settings.component_id
    Telemetry(provider).close()
