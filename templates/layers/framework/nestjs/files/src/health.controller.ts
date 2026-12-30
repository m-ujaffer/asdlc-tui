import { Controller, Get, Inject } from "@nestjs/common";
import { agentStatus } from "./health.ts";
import type { Settings } from "./settings.ts";

export const SETTINGS = Symbol("settings");

@Controller("health")
export class HealthController {
  readonly #settings: Settings;

  // Name every token with @Inject. The tests do not emit type metadata.
  constructor(@Inject(SETTINGS) settings: Settings) {
    this.#settings = settings;
  }

  @Get(["live", "ready"])
  live() {
    return { status: "ok" };
  }

  @Get("agent")
  agent() {
    return agentStatus(this.#settings);
  }
}
