"""Every enabled plugin keeps the promises of the SDK."""

import re

import pytest

from core.app import create_kernel
from core.plugins import load_registry
from core.settings import load
from sdk import CONTRACT_VERSION, Plugin

PLUGINS = load_registry(load(env={}).plugins_file).plugins


@pytest.mark.parametrize("plugin", PLUGINS, ids=lambda plugin: plugin.name)
def test_plugin_metadata_and_tools(plugin: Plugin) -> None:
    assert plugin.contract_version == CONTRACT_VERSION
    assert re.fullmatch(r"\d+\.\d+\.\d+", plugin.version)
    for tool in plugin.tools():
        assert re.fullmatch(r"[a-z][a-z0-9_]{0,63}", tool.name)
        assert tool.description
        assert tool.scopes, "a tool declares what it may do"
        assert all(re.fullmatch(r"[a-z_]+:(read|write)", scope) for scope in tool.scopes)
        assert tool.input_schema()["type"] == "object"


async def test_every_plugin_starts_and_stops() -> None:
    kernel = create_kernel(load(env={}))
    await kernel.registry.start()
    await kernel.registry.stop()
