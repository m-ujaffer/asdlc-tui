import { fileURLToPath } from "node:url";
import { createApp } from "./app.ts";
import { ControlTower } from "./control-tower.ts";
import { loadSettings } from "./settings.ts";

const HEARTBEAT_MS = 30_000;

const settings = loadSettings(process.env);
const tower = new ControlTower(settings);
const app = createApp(settings, tower, fileURLToPath(new URL("../dist", import.meta.url)));

app.listen(settings.port, settings.host, () => {
  console.info(`${settings.component} listens on http://${settings.host}:${settings.port}`);
});
void tower.heartbeat();
const timer = setInterval(() => void tower.heartbeat(), HEARTBEAT_MS);

for (const signal of ["SIGINT", "SIGTERM"] as const) {
  process.once(signal, () => {
    clearInterval(timer);
    app.close();
    app.closeIdleConnections();
  });
}
