"""A complete plugin to copy. Remove it when you have your own."""

from pydantic import BaseModel, ConfigDict, Field

from sdk import Plugin, Tool


class EchoInput(BaseModel):
    """Input of the echo tool."""

    model_config = ConfigDict(extra="forbid")

    text: str = Field(min_length=1, max_length=1000, description="The text to repeat")


class ExamplePlugin(Plugin):
    """Offers one harmless tool."""

    name = "example_plugin"
    version = "0.1.0"
    scopes = frozenset({"text:read"})

    def tools(self) -> list[Tool[EchoInput]]:
        return [
            Tool(
                name="echo",
                description="Repeat a text. Use it to check that tools work.",
                input_model=EchoInput,
                handler=self.echo,
                scopes=frozenset({"text:read"}),
            )
        ]

    async def echo(self, data: EchoInput) -> dict[str, str]:
        """Return the text with the configured prefix."""
        return {"text": f"{self.context.config.get('prefix', '')}{data.text}"}


PLUGIN = ExamplePlugin
