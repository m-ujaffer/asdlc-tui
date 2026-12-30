/** Settings that the server sends at start, so that one build runs everywhere. */
export interface RuntimeConfig {
  readonly component: string;
  readonly environment: string;
  readonly telemetry: boolean;
  /** Base URL of each API, by interface name. */
  readonly apis: Readonly<Record<string, string>>;
}

export function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function parse(value: unknown): RuntimeConfig {
  if (
    !isRecord(value) ||
    typeof value.component !== "string" ||
    typeof value.environment !== "string" ||
    typeof value.telemetry !== "boolean" ||
    !isRecord(value.apis) ||
    !Object.values(value.apis).every((url) => typeof url === "string")
  ) {
    throw new Error("config.json has an unexpected format");
  }
  return value as unknown as RuntimeConfig;
}

export async function loadRuntimeConfig(): Promise<RuntimeConfig> {
  const response = await fetch("/config.json", { signal: AbortSignal.timeout(10_000) });
  if (!response.ok) {
    throw new Error(`config.json answered ${response.status}`);
  }
  return parse(await response.json());
}
