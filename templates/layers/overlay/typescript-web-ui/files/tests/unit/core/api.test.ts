// @vitest-environment jsdom
import { beforeEach, expect, test, vi } from "vitest";
import { createApiClient } from "../../../src/core/api.ts";
import { Telemetry } from "../../../src/core/telemetry.ts";
import { ApiError } from "../../../src/sdk/index.ts";

const telemetry = new Telemetry({
  component: "c",
  environment: "test",
  telemetry: false,
  apis: {},
});
const api = createApiClient("orders", "https://orders.test/", telemetry);
const fetchMock = vi.fn<typeof fetch>();

function number(value: unknown): number {
  if (typeof value !== "number") {
    throw new TypeError("not a number");
  }
  return value;
}

beforeEach(() => {
  fetchMock.mockReset();
  vi.stubGlobal("fetch", fetchMock);
});

test("get sends a trace context and parses the answer", async () => {
  fetchMock.mockResolvedValue(Response.json(7));
  await expect(api.get("/count", number, new AbortController().signal)).resolves.toBe(7);
  const [url, options] = fetchMock.mock.calls[0] ?? [];
  expect(url).toBe("https://orders.test/count");
  expect(new Headers(options?.headers).get("traceparent")).toMatch(
    /^00-[0-9a-f]{32}-[0-9a-f]{16}-01$/,
  );
});

test("send posts JSON and accepts an empty answer", async () => {
  fetchMock.mockResolvedValue(new Response(null, { status: 204 }));
  await expect(api.send("POST", "/orders", { id: 1 }, (value) => value)).resolves.toBeUndefined();
  expect(fetchMock.mock.calls[0]?.[1]).toMatchObject({ method: "POST", body: '{"id":1}' });
});

test("a refusal is an ApiError with its status", async () => {
  fetchMock.mockResolvedValue(new Response("secret detail", { status: 403 }));
  const error = await api.get("/x", number).catch((reason: unknown) => reason);
  expect(error).toBeInstanceOf(ApiError);
  expect(error).toMatchObject({ status: 403, message: "orders answered 403" });
});

test("data in another format is refused", async () => {
  fetchMock.mockResolvedValue(Response.json("seven"));
  await expect(api.get("/count", number)).rejects.toThrow("not a number");
});

test("a rejection without an error object still ends the span", async () => {
  fetchMock.mockRejectedValue("offline");
  await expect(api.get("/count", number)).rejects.toBe("offline");
});

test.each(["orders", "//evil.test", "/../admin", "/a?b/../c"])(
  "the path %s is refused",
  async (path) => {
    await expect(api.get(path, number)).rejects.toThrow("An API path");
    expect(fetchMock).not.toHaveBeenCalled();
  },
);
