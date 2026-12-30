import { expect, test } from "vitest";
import { loadSettings } from "../../../server/settings.ts";

test("empty variables use the defaults", () => {
  expect(loadSettings({ PORT: "", API_URLS: "" })).toMatchObject({
    host: "127.0.0.1",
    apis: {},
    killSwitch: false,
  });
});

test.each([
  [{ PORT: "many" }, "PORT"],
  [{ PORT: "70000" }, "PORT"],
  [{ API_URLS: "x" }, "not JSON"],
  [{ API_URLS: "[]" }, "JSON object"],
  [{ API_URLS: '{"orders":"nope"}' }, "API_URLS.orders is not a URL"],
  [{ API_URLS: '{"orders":"javascript:alert(1)"}' }, "http or https"],
  [{ CONTROL_TOWER_URL: "https://user:pass@tower.test" }, "without credentials"],
])("%j stops the start", (env, message) => {
  expect(() => loadSettings(env)).toThrow(message);
});
