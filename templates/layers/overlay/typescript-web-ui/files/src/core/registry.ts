import {
  type ApiClient,
  CONTRACT_VERSION,
  type Page,
  type Plugin,
  type PluginContext,
} from "../sdk/index.ts";
import { createApiClient } from "./api.ts";
import type { RuntimeConfig } from "./config.ts";
import type { Telemetry } from "./telemetry.ts";

/** One entry in config/plugins.json with the module it names. */
export interface InstalledPlugin {
  readonly plugin: Plugin;
  readonly apis: readonly string[];
  readonly config: Readonly<Record<string, unknown>>;
}

export interface Route {
  readonly page: Page;
  readonly plugin: string;
  readonly context: PluginContext;
}

export interface Registry {
  readonly routes: readonly Route[];
  find(path: string): Route | undefined;
}

function createContext(
  { plugin, apis, config }: InstalledPlugin,
  runtime: RuntimeConfig,
  telemetry: Telemetry,
): PluginContext {
  const clients = new Map<string, ApiClient>();
  return {
    config,
    api(name) {
      if (!apis.includes(name)) {
        throw new Error(`config/plugins.json does not grant ${plugin.name} the API ${name}`);
      }
      const baseUrl = runtime.apis[name];
      if (baseUrl === undefined) {
        throw new Error(`API_URLS has no address for ${name}`);
      }
      const client = clients.get(name) ?? createApiClient(name, baseUrl, telemetry);
      clients.set(name, client);
      return client;
    },
  };
}

/** Checks every plugin and collects its pages. A bad plugin stops the start. */
export function createRegistry(
  installed: readonly InstalledPlugin[],
  runtime: RuntimeConfig,
  telemetry: Telemetry,
): Registry {
  const routes = new Map<string, Route>();
  for (const entry of installed) {
    const { plugin, apis } = entry;
    if (plugin.contractVersion !== CONTRACT_VERSION) {
      throw new Error(
        `${plugin.name} uses contract version ${plugin.contractVersion}. This kernel has version ${CONTRACT_VERSION}`,
      );
    }
    const missing = plugin.apis.filter((name) => !apis.includes(name));
    if (missing.length > 0) {
      throw new Error(`${plugin.name} needs APIs that are not granted: ${missing.join(", ")}`);
    }
    const context = createContext(entry, runtime, telemetry);
    for (const page of plugin.pages) {
      if (routes.has(page.path)) {
        throw new Error(`Two plugins declare the page ${page.path}`);
      }
      routes.set(page.path, { page, plugin: plugin.name, context });
    }
  }
  return {
    routes: [...routes.values()],
    find: (path) => routes.get(path.length > 1 ? path.replace(/\/+$/, "") : path),
  };
}
