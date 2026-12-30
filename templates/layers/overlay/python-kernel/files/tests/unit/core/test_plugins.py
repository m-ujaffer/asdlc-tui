from collections.abc import Callable
from pathlib import Path
from types import SimpleNamespace
from typing import Any

import pytest

from core.plugins import PluginEntry, PluginError, Registry, create, load_registry
from plugins.example_plugin import ExamplePlugin
from sdk import Context, Plugin


def entry(*scopes: str) -> PluginEntry:
    return PluginEntry(module="plugins.x", scopes=frozenset(scopes))


def loader(value: Any) -> Callable[[str], Any]:
    return lambda _: SimpleNamespace(PLUGIN=value)


class OldPlugin(Plugin):
    name = "old"
    version = "1"
    contract_version = 0


class Recorder(Plugin):
    version = "1"
    log: list[str]

    def __init__(self, name: str, log: list[str], fail: bool = False) -> None:
        super().__init__(Context())
        self.label, self.log, self.fail = name, log, fail

    async def start(self) -> None:
        if self.fail:
            raise RuntimeError(self.label)
        self.log.append(f"start {self.label}")

    async def stop(self) -> None:
        self.log.append(f"stop {self.label}")


def test_missing_scopes_are_refused() -> None:
    with pytest.raises(PluginError, match="text:read"):
        create(entry(), loader(ExamplePlugin))


def test_other_contract_versions_are_refused() -> None:
    with pytest.raises(PluginError, match="contract version 0"):
        create(entry(), loader(OldPlugin))


def test_only_plugin_classes_are_accepted() -> None:
    with pytest.raises(PluginError, match="not a Plugin class"):
        create(entry(), loader(object()))


def test_modules_outside_the_plugins_package_are_refused() -> None:
    with pytest.raises(ValueError, match="pattern"):
        PluginEntry(module="os.path")


def test_disabled_plugins_do_not_load(plugins_file: Callable[[str], Path]) -> None:
    path = plugins_file("plugins: [{module: plugins.missing, enabled: false}]")
    assert load_registry(path).plugins == []
    assert load_registry(plugins_file("")).tools == {}


def test_tool_names_are_unique() -> None:
    plugin = ExamplePlugin(Context())
    with pytest.raises(PluginError, match="two plugins"):
        Registry([plugin, plugin])


def test_tools_cannot_use_undeclared_scopes() -> None:
    class Greedy(ExamplePlugin):
        name = "greedy"
        scopes = frozenset()

    with pytest.raises(PluginError, match="undeclared scopes"):
        Registry([Greedy(Context())])


async def test_plugins_stop_in_the_opposite_order() -> None:
    log: list[str] = []
    registry = Registry([Recorder("a", log), Recorder("b", log)])
    await registry.start()
    await registry.stop()
    assert log == ["start a", "start b", "stop b", "stop a"]


async def test_a_failed_start_stops_the_others() -> None:
    log: list[str] = []
    registry = Registry([Recorder("a", log), Recorder("b", log, fail=True)])
    with pytest.raises(RuntimeError):
        await registry.start()
    assert log == ["start a", "stop a"]
