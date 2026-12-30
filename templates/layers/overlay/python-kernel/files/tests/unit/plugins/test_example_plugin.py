from plugins.example_plugin import EchoInput, ExamplePlugin
from sdk import Context


async def test_echo_adds_the_configured_prefix() -> None:
    plugin = ExamplePlugin(Context(config={"prefix": "> "}))
    assert await plugin.echo(EchoInput(text="hello")) == {"text": "> hello"}
    assert await plugin.prompt_context() == ""
