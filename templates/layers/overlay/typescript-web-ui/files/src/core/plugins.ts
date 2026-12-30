import settings from "../../config/plugins.json";
import type { Plugin } from "../sdk/index.ts";
import type { InstalledPlugin } from "./registry.ts";

const modules = import.meta.glob<{ default: Plugin }>("../plugins/*/index.tsx", { eager: true });

interface Entry {
  readonly module: string;
  readonly apis: readonly string[];
  readonly config: Readonly<Record<string, unknown>>;
}

/** The plugins that config/plugins.json lists. */
export function installedPlugins(entries: readonly Entry[] = settings.plugins): InstalledPlugin[] {
  return entries.map(({ module, apis, config }) => {
    const plugin = modules[`../plugins/${module}/index.tsx`]?.default;
    if (!plugin) {
      throw new Error(`src/plugins/${module}/index.tsx has no default export`);
    }
    return { plugin, apis, config };
  });
}
