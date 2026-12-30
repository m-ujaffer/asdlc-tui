import { expect, test, vi } from "vitest";
import { loadRuntimeConfig } from "../../../src/core/config.ts";

const good = {
  component: "c",
  environment: "dev",
  telemetry: true,
  apis: { orders: "https://o.test" },
};

function answer(response: Response): void {
  vi.stubGlobal("fetch", async () => response);
}

test("the runtime configuration is loaded", async () => {
  answer(Response.json(good));
  await expect(loadRuntimeConfig()).resolves.toEqual(good);
});

test.each([null, [], {}, { ...good, apis: { orders: 1 } }, { ...good, telemetry: "yes" }])(
  "%j is refused",
  async (value) => {
    answer(Response.json(value));
    await expect(loadRuntimeConfig()).rejects.toThrow("unexpected format");
  },
);

test("a failed request is reported", async () => {
  answer(new Response("", { status: 500 }));
  await expect(loadRuntimeConfig()).rejects.toThrow("500");
});
