import { beforeEach, expect, test, vi } from "vitest";
import { ControlTower } from "../../../server/control-tower.ts";
import { loadSettings } from "../../../server/settings.ts";

const fetchMock = vi.fn<typeof fetch>();
const env = {
  CONTROL_TOWER_URL: "https://tower.test/",
  CONTROL_TOWER_DECIDE_TOKEN: "d",
  CONTROL_TOWER_INGEST_TOKEN: "i",
};

beforeEach(() => {
  fetchMock.mockReset();
  vi.stubGlobal("fetch", fetchMock);
});

function decide(answer: object): void {
  fetchMock.mockImplementation(async (url) =>
    Response.json(String(url).endsWith("/decide") ? answer : {}),
  );
}

test("without a tower only the kill switch counts", async () => {
  const tower = new ControlTower(loadSettings({ AGENT_KILL_SWITCH: "true" }));
  await tower.heartbeat();
  expect(fetchMock).not.toHaveBeenCalled();
  expect(tower.status()).toMatchObject({
    status: "stopped",
    stop_reason: "kill switch",
    tower: "not configured",
  });
});

test("a hold stops the component until the tower releases it", async () => {
  const tower = new ControlTower(loadSettings(env));
  decide({ decision: "block", reason: "hold:9" });
  await tower.heartbeat();
  expect(tower.status()).toMatchObject({ status: "stopped", stop_reason: "hold:9", tower: "ok" });

  vi.spyOn(console, "warn").mockImplementation(() => {});
  fetchMock.mockResolvedValue(new Response("", { status: 503 }));
  await tower.heartbeat();
  expect(tower.status()).toMatchObject({ status: "stopped", tower: "unavailable" });
  fetchMock.mockRejectedValue("offline");
  await tower.heartbeat();

  decide({ decision: "allow" });
  await tower.heartbeat();
  expect(tower.status().status).toBe("ok");
});

test("a policy block for models does not stop a user interface", async () => {
  const tower = new ControlTower(loadSettings(env));
  decide({ decision: "block", reason: "model not allowed" });
  await tower.heartbeat();
  expect(tower.status().status).toBe("ok");
});

test("each route gets its own token", async () => {
  decide({});
  await new ControlTower(loadSettings(env)).heartbeat();
  const [logs, asked] = fetchMock.mock.calls.map(([url, options]) => [url, options?.headers]);
  expect(logs).toEqual([
    "https://tower.test/otlp/v1/logs",
    { "Content-Type": "application/json", "x-ct-ingest-token": "i" },
  ]);
  expect(asked).toEqual([
    "https://tower.test/api/v1/decide",
    { "Content-Type": "application/json", "x-ct-decide-token": "d" },
  ]);
});
