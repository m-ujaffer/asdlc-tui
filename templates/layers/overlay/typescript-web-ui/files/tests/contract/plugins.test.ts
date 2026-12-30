// @vitest-environment jsdom
// Every enabled plugin keeps the promises of the SDK.
import { describe, expect, test } from "vitest";
import { installedPlugins } from "../../src/core/plugins.ts";
import { CONTRACT_VERSION } from "../../src/sdk/index.ts";

describe.each(installedPlugins().map((entry) => ({ name: entry.plugin.name, ...entry })))(
  "$name",
  ({ plugin, apis }) => {
    test("metadata", () => {
      expect(plugin.contractVersion).toBe(CONTRACT_VERSION);
      expect(plugin.version).toMatch(/^\d+\.\d+\.\d+$/);
      expect(plugin.name).toMatch(/^[a-z][a-z0-9_]*$/);
    });

    test("pages have a path and a title", () => {
      expect(plugin.pages.length).toBeGreaterThan(0);
      for (const page of plugin.pages) {
        expect(page.path).toMatch(/^\/([a-z0-9-]+(\/[a-z0-9-]+)*)?$/);
        expect(page.title).not.toBe("");
      }
    });

    test("it is granted exactly the APIs that it declares", () => {
      expect([...apis].sort()).toEqual([...plugin.apis].sort());
    });
  },
);
