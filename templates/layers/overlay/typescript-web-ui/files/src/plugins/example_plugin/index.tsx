// A complete plugin to copy. Remove it when you have your own.
import { useId, useState } from "react";
import { CONTRACT_VERSION, type Plugin, type PluginContext } from "../../sdk/index.ts";

export function Greeting({ context }: { context: PluginContext }) {
  const id = useId();
  const [name, setName] = useState("");
  return (
    <>
      <label htmlFor={id}>Your name</label>
      <input
        id={id}
        value={name}
        maxLength={100}
        autoComplete="given-name"
        onChange={(event) => setName(event.target.value)}
      />
      <p role="status">
        {String(context.config.greeting)}
        {name && `, ${name}`}!
      </p>
    </>
  );
}

const plugin: Plugin = {
  name: "example_plugin",
  version: "0.1.0",
  contractVersion: CONTRACT_VERSION,
  apis: [],
  pages: [{ path: "/", title: "Welcome", Component: Greeting }],
};

export default plugin;
