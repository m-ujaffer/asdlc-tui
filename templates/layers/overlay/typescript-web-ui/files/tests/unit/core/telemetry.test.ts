// @vitest-environment jsdom
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { Telemetry } from "../../../src/core/telemetry.ts";

const config = { component: "console", environment: "test", telemetry: true, apis: {} };
const beacon = vi.fn<(url: string, body: Blob) => boolean>();

beforeEach(() => {
  vi.useFakeTimers();
  beacon.mockReset();
  Object.defineProperty(navigator, "sendBeacon", { value: beacon, configurable: true });
});
afterEach(() => vi.useRealTimers());

async function sent() {
  const body = beacon.mock.calls[0]?.[1];
  return JSON.parse((await body?.text()) ?? "{}").resourceSpans[0];
}

test("spans are sent in one batch with the resource", async () => {
  const telemetry = new Telemetry(config);
  telemetry.event("page_view", { "url.template": "/" });
  telemetry.start("GET orders").end("TypeError");
  expect(beacon).not.toHaveBeenCalled();
  vi.advanceTimersByTime(5_000);
  expect(beacon).toHaveBeenCalledOnce();
  const { resource, scopeSpans } = await sent();
  expect(resource.attributes[0]).toEqual({
    key: "service.name",
    value: { stringValue: "console" },
  });
  const [view, call] = scopeSpans[0].spans;
  expect(view.status.code).toBe(0);
  expect(call.status.code).toBe(2);
  expect(BigInt(view.startTimeUnixNano)).toBeLessThanOrEqual(BigInt(view.endTimeUnixNano));
});

test("a full batch goes out at once", () => {
  const telemetry = new Telemetry(config);
  for (let i = 0; i < 50; i++) {
    telemetry.event("e", {});
  }
  expect(beacon).toHaveBeenCalledOnce();
});

test("leaving the page sends what is left, and nothing when empty", () => {
  const telemetry = new Telemetry(config);
  telemetry.event("e", {});
  document.dispatchEvent(new Event("visibilitychange"));
  expect(beacon).not.toHaveBeenCalled();
  vi.spyOn(document, "visibilityState", "get").mockReturnValue("hidden");
  document.dispatchEvent(new Event("visibilitychange"));
  document.dispatchEvent(new Event("visibilitychange"));
  expect(beacon).toHaveBeenCalledOnce();
});

test("nothing is sent when telemetry is off", () => {
  new Telemetry({ ...config, telemetry: false }).event("e", {});
  vi.advanceTimersByTime(60_000);
  expect(beacon).not.toHaveBeenCalled();
});
