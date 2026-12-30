// @vitest-environment jsdom
import { act, fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, expect, test, vi } from "vitest";
import { App } from "../../../src/core/App.tsx";
import type { RuntimeConfig } from "../../../src/core/config.ts";
import { createRegistry } from "../../../src/core/registry.ts";
import { Telemetry } from "../../../src/core/telemetry.ts";
import { CONTRACT_VERSION, type Plugin } from "../../../src/sdk/index.ts";

const config: RuntimeConfig = {
  component: "console",
  environment: "test",
  telemetry: false,
  apis: {},
};

const plugin: Plugin = {
  name: "pages",
  version: "1.0.0",
  contractVersion: CONTRACT_VERSION,
  apis: [],
  pages: [
    { path: "/", title: "Home", Component: () => <p>home page</p> },
    { path: "/orders", title: "Orders", Component: () => <p>order page</p> },
    {
      path: "/broken",
      title: "Broken",
      Component: () => {
        throw new TypeError("private detail");
      },
    },
  ],
};

function health(status: string) {
  return vi.fn(async () => Response.json({ status }));
}

async function show(path = "/") {
  window.history.replaceState(null, "", path);
  const telemetry = new Telemetry(config);
  const event = vi.spyOn(telemetry, "event");
  const registry = createRegistry([{ plugin, apis: [], config: {} }], config, telemetry);
  await act(async () => {
    render(<App config={config} registry={registry} telemetry={telemetry} />);
  });
  return event;
}

beforeEach(() => vi.stubGlobal("fetch", health("ok")));

test("a link opens a page, moves the focus and sets the title", async () => {
  const event = await show();
  expect(screen.getByText("home page")).toBeVisible();
  fireEvent.click(screen.getByRole("link", { name: "Orders" }));
  expect(screen.getByText("order page")).toBeVisible();
  expect(screen.getByRole("heading", { name: "Orders" })).toHaveFocus();
  expect(screen.getByRole("link", { name: "Orders" })).toHaveAttribute("aria-current", "page");
  expect(document.title).toBe("Orders | console");
  expect(event).toHaveBeenLastCalledWith("page_view", { "url.template": "/orders" });
});

test("a click with a modifier key stays with the browser", async () => {
  await show();
  window.addEventListener("click", (event) => event.preventDefault(), { once: true });
  fireEvent.click(screen.getByRole("link", { name: "Orders" }), { ctrlKey: true });
  expect(screen.getByText("home page")).toBeVisible();
});

test("an unknown page keeps the menu", async () => {
  const event = await show("/private-name");
  expect(screen.getByRole("heading", { name: "Page not found" })).toBeVisible();
  expect(screen.getByRole("link", { name: "Home" })).toBeVisible();
  expect(event).toHaveBeenCalledWith("page_view", { "url.template": "unknown" });
});

test("a broken page does not take the menu down", async () => {
  vi.spyOn(console, "error").mockImplementation(() => {});
  const event = await show("/broken");
  expect(screen.getByRole("alert")).toHaveTextContent("This page has a problem");
  expect(event).toHaveBeenCalledWith(
    "page_error",
    { "url.template": "/broken", "asdlc.plugin": "pages" },
    "TypeError",
  );
  fireEvent.click(screen.getByRole("link", { name: "Home" }));
  expect(screen.getByText("home page")).toBeVisible();
});

test("a hold pauses the application, and the release brings it back", async () => {
  vi.useFakeTimers();
  vi.stubGlobal("fetch", health("stopped"));
  await show();
  expect(screen.getByRole("heading", { name: "console is paused" })).toBeVisible();
  vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new Error("offline")));
  await act(() => vi.advanceTimersByTimeAsync(30_000));
  expect(screen.getByRole("status")).toBeVisible();
  vi.stubGlobal("fetch", health("ok"));
  await act(() => vi.advanceTimersByTimeAsync(30_000));
  expect(screen.getByText("home page")).toBeVisible();
  vi.useRealTimers();
});
