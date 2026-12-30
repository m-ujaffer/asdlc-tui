"""Loads the plugins that config/plugins.yaml enables, with the scopes it grants."""

from __future__ import annotations

import importlib
from collections.abc import Callable, Iterable
from pathlib import Path
from typing import Any

import yaml
from pydantic import BaseModel, ConfigDict, Field

from core.settings import secret_reader
from sdk import CONTRACT_VERSION, Context, Plugin, Tool


class PluginError(Exception):
    """A plugin cannot run. The component must not start without it."""


class PluginEntry(BaseModel):
    """One entry in config/plugins.yaml."""

    model_config = ConfigDict(extra="forbid")

    module: str = Field(pattern=r"^plugins\.[a-z][a-z0-9_]*$")
    enabled: bool = True
    scopes: frozenset[str] = frozenset()
    secrets: frozenset[str] = frozenset()
    config: dict[str, Any] = {}


class PluginFile(BaseModel):
    """The whole of config/plugins.yaml."""

    model_config = ConfigDict(extra="forbid")

    plugins: list[PluginEntry] = []


class Registry:
    """The running plugins and their tools."""

    def __init__(self, plugins: Iterable[Plugin] = ()) -> None:
        self.plugins = list(plugins)
        self.tools: dict[str, Tool[Any]] = {}
        for plugin in self.plugins:
            for tool in plugin.tools():
                if tool.name in self.tools:
                    raise PluginError(f"two plugins declare the tool {tool.name}")
                if missing := tool.scopes - plugin.scopes:
                    raise PluginError(f"{plugin.name}: {tool.name} uses undeclared scopes {sorted(missing)}")
                self.tools[tool.name] = tool

    async def start(self) -> None:
        """Start every plugin. If one fails, stop those that started."""
        started: list[Plugin] = []
        try:
            for plugin in self.plugins:
                await plugin.start()
                started.append(plugin)
        except Exception:
            for plugin in reversed(started):
                await plugin.stop()
            raise

    async def stop(self) -> None:
        """Stop in the opposite order."""
        for plugin in reversed(self.plugins):
            await plugin.stop()


def create(entry: PluginEntry, load: Callable[[str], Any] = importlib.import_module) -> Plugin:
    """Create one plugin after checking its contract version and scopes."""
    try:
        plugin_class = load(entry.module).PLUGIN
    except (ImportError, AttributeError) as error:
        raise PluginError(f"{entry.module} does not export PLUGIN: {error}") from error
    if not (isinstance(plugin_class, type) and issubclass(plugin_class, Plugin)):
        raise PluginError(f"{entry.module}.PLUGIN is not a Plugin class")
    if plugin_class.contract_version != CONTRACT_VERSION:
        raise PluginError(
            f"{plugin_class.name} uses contract version {plugin_class.contract_version}. "
            f"This kernel has version {CONTRACT_VERSION}"
        )
    if missing := plugin_class.scopes - entry.scopes:
        raise PluginError(f"{plugin_class.name} needs scopes that are not granted: {sorted(missing)}")
    return plugin_class(Context(config=entry.config, secrets=secret_reader(entry.secrets)))


def load_registry(path: Path) -> Registry:
    """Load every enabled plugin."""
    document = PluginFile.model_validate(yaml.safe_load(path.read_text("utf-8")) or {})
    return Registry(create(entry) for entry in document.plugins if entry.enabled)
