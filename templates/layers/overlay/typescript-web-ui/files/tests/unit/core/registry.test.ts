// @vitest-environment jsdom
import { expect, test } from "vitest";
import type { RuntimeConfig } from "../../../src/core/config.ts";
import { installedPlugins } from "../../../src/core/plugins.ts";
import { createRegistry, type InstalledPlugin } from "../../../src/core/registry.ts";
import { Telemetry } from "../../../src/core/telemetry.ts";
import { CONTRACT_VERSION, type Plugin } from "../../../src/sdk/index.ts";

const runtime: RuntimeConfig = {
  component: "c",
  environment: "test",
  telemetry: false,
  apis: { orders: "https://orders.test" },
};

function install(change: Partial<Plugin>, apis: string[] = []): InstalledPlugin {
  const page = { path: "/orders", title: "Orders", Component: () => null };
  const plugin = {
    name: "p",
    version: "1.0.0",
    contractVersion: CONTRACT_VERSION,
    apis: [],
    pages: [page],
  };
  return { plugin: { ...plugin, ...change }, apis, config: {} };
}

function registry(...installed: InstalledPlugin[]) {
  return createRegistry(installed, runtime, new Telemetry(runtime));
}

test("pages are found with and without a final slash", () => {
  const routes = registry(install({}));
  expect(routes.find("/orders/")?.plugin).toBe("p");
  expect(routes.find("/")).toBeUndefined();
});

test("two plugins cannot share a page", () => {
  expect(() => registry(install({}), install({}))).toThrow("Two plugins");
});

test("another contract version is refused", () => {
  expect(() => registry(install({ contractVersion: 0 }))).toThrow("contract version 0");
});

test("a plugin gets only the APIs that are granted", () => {
  expect(() => registry(install({ apis: ["orders"] }))).toThrow("not granted: orders");
  const context = registry(install({ apis: ["orders"] }, ["orders", "ledger"])).routes[0]?.context;
  expect(context?.api("orders")).toBe(context?.api("orders"));
  expect(() => context?.api("payroll")).toThrow("does not grant p the API payroll");
  expect(() => context?.api("ledger")).toThrow("no address for ledger");
});

test("a missing module stops the start", () => {
  expect(() => installedPlugins([{ module: "gone", apis: [], config: {} }])).toThrow(
    "src/plugins/gone",
  );
});
