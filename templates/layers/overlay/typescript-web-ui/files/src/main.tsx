import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { App } from "./core/App.tsx";
import { loadRuntimeConfig } from "./core/config.ts";
import { installedPlugins } from "./core/plugins.ts";
import { createRegistry } from "./core/registry.ts";
import { Telemetry } from "./core/telemetry.ts";
import "./core/styles.css";

const root = createRoot(document.getElementById("root") as HTMLElement);
try {
  const config = await loadRuntimeConfig();
  const telemetry = new Telemetry(config);
  const registry = createRegistry(installedPlugins(), config, telemetry);
  root.render(
    <StrictMode>
      <App config={config} registry={registry} telemetry={telemetry} />
    </StrictMode>,
  );
} catch (error) {
  console.error(error);
  root.render(<p role="alert">The application could not start. Reload the page.</p>);
}
