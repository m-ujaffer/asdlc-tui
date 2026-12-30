import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import type { Server } from "node:http";
import { type AddressInfo, connect } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { createApp } from "../../../server/app.ts";
import { ControlTower } from "../../../server/control-tower.ts";
import { loadSettings } from "../../../server/settings.ts";

let root: string;
let server: Server | undefined;

beforeEach(() => {
  root = mkdtempSync(join(tmpdir(), "site-"));
  mkdirSync(join(root, "dist/assets"), { recursive: true });
  writeFileSync(join(root, "dist/index.html"), "<title>app</title>");
  writeFileSync(join(root, "dist/assets/app-1a2b.js"), "1");
  writeFileSync(join(root, "dist/data.bin"), "1");
  writeFileSync(join(root, "secret.txt"), "secret");
});

afterEach(() => {
  server?.closeAllConnections();
  server?.close();
  rmSync(root, { recursive: true });
});

async function start(env: Record<string, string> = {}): Promise<string> {
  const settings = loadSettings(env);
  const app = createApp(settings, new ControlTower(settings), join(root, "dist"));
  server = app;
  await new Promise<void>((resolve) => app.listen(0, "127.0.0.1", resolve));
  return `http://127.0.0.1:${(app.address() as AddressInfo).port}`;
}

test("health and configuration", async () => {
  const url = await start({ API_URLS: '{"orders":"https://orders.test/v1/"}' });
  expect(await (await fetch(`${url}/health/live`)).json()).toEqual({ status: "ok" });
  expect((await fetch(`${url}/health/ready`)).status).toBe(200);
  expect(await (await fetch(`${url}/health/agent`)).json()).toMatchObject({ status: "ok" });
  expect(await (await fetch(`${url}/config.json`)).json()).toMatchObject({
    telemetry: false,
    apis: { orders: "https://orders.test/v1" },
  });
});

test("pages get strict security headers and allow only the listed APIs", async () => {
  const url = await start({ API_URLS: '{"orders":"https://orders.test/v1"}' });
  const response = await fetch(`${url}/any/page?x=1`);
  expect(await response.text()).toBe("<title>app</title>");
  const policy = response.headers.get("content-security-policy");
  expect(policy).toContain("connect-src 'self' https://orders.test;");
  expect(policy).not.toContain("unsafe-inline");
  expect(response.headers.get("cache-control")).toBe("no-cache");
});

test("files with a hash are cached, and missing files are not a page", async () => {
  const url = await start();
  const asset = await fetch(`${url}/assets/app-1a2b.js`, { method: "HEAD" });
  expect(asset.headers.get("cache-control")).toContain("immutable");
  expect(asset.headers.get("content-type")).toContain("text/javascript");
  const other = await fetch(`${url}/data.bin`);
  expect(other.headers.get("content-type")).toBe("application/octet-stream");
  expect((await fetch(`${url}/assets/gone.js`)).status).toBe(404);
  expect((await fetch(url, { method: "DELETE" })).status).toBe(405);
});

test("a path cannot leave the site", async () => {
  const url = new URL(await start());
  // fetch would clean the path, so write the request by hand.
  const answer = await new Promise<string>((resolve) => {
    const socket = connect(Number(url.port), url.hostname, () => {
      socket.write("GET /../secret.txt HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n");
    });
    let text = "";
    socket.on("data", (data) => {
      text += data;
    });
    socket.on("close", () => resolve(text));
  });
  expect(answer).toContain("404");
  expect(answer).not.toContain("secret\r");
});

test("telemetry from anywhere but this site is refused", async () => {
  const url = await start();
  const response = await fetch(`${url}/otlp/v1/traces`, { method: "POST", body: "{}" });
  expect(response.status).toBe(403);
});

function post(url: string, body: string): Promise<string> {
  const { port, hostname } = new URL(url);
  return new Promise((resolve) => {
    const socket = connect(Number(port), hostname, () => {
      socket.write(
        `POST /otlp/v1/traces HTTP/1.1\r\nHost: x\r\nSec-Fetch-Site: same-origin\r\nConnection: close\r\nContent-Length: ${body.length}\r\n\r\n${body}`,
      );
    });
    socket.once("data", (data) => {
      resolve(String(data).split("\r\n")[0] ?? "");
      socket.destroy();
    });
  });
}

test("the collector gets the body, and its failure stays hidden", async () => {
  const collector = vi.fn<typeof fetch>().mockResolvedValue(new Response());
  const url = await start({ OTEL_EXPORTER_OTLP_ENDPOINT: "http://collector.test/" });
  vi.stubGlobal("fetch", collector);
  expect(await post(url, '{"a":1}')).toContain("204");
  expect(collector.mock.calls[0]?.[0]).toBe("http://collector.test/v1/traces");
  vi.spyOn(console, "warn").mockImplementation(() => {});
  collector.mockRejectedValue(new Error("down"));
  expect(await post(url, "{}")).toContain("204");
});

test("large telemetry is refused, and without a collector it is dropped", async () => {
  const url = await start();
  expect(await post(url, "x".repeat(300_000))).toContain("413");
  expect(await post(url, "{}")).toContain("204");
});

test("a missing build stops the start", () => {
  const settings = loadSettings({});
  expect(() => createApp(settings, new ControlTower(settings), join(root, "dist/assets"))).toThrow(
    "pnpm run build",
  );
});
