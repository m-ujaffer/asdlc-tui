// Control Tower client: heartbeat out, holds in.
import type { Settings } from "./settings.ts";

const HOLD = "hold:";
const TIMEOUT_MS = 2_000;

export interface AgentStatus {
  readonly component_id: string;
  readonly environment: string;
  readonly autonomy_level: string;
  readonly status: "ok" | "stopped";
  readonly stop_reason: string;
  readonly tower: string;
}

/** Knows whether this component may run. Without a tower only the local kill switch counts. */
export class ControlTower {
  readonly #settings: Settings;
  #hold = "";
  #state: string;

  constructor(settings: Settings) {
    this.#settings = settings;
    this.#state = settings.towerUrl ? "unknown" : "not configured";
  }

  status(): AgentStatus {
    const reason = this.#settings.killSwitch ? "kill switch" : this.#hold;
    return {
      component_id: this.#settings.component,
      environment: this.#settings.environment,
      autonomy_level: this.#settings.autonomy,
      status: reason ? "stopped" : "ok",
      stop_reason: reason,
      tower: this.#state,
    };
  }

  /** Reports the status, then asks whether an operator holds this component. */
  async heartbeat(): Promise<void> {
    if (!this.#settings.towerUrl) {
      return;
    }
    try {
      await this.#post(
        "/otlp/v1/logs",
        this.#record(),
        "x-ct-ingest-token",
        this.#settings.towerIngestToken,
      );
      const response = await this.#post(
        "/api/v1/decide",
        { stage: "pre_llm", agent_key_alias: this.#settings.component },
        "x-ct-decide-token",
        this.#settings.towerDecideToken,
      );
      const answer = (await response.json()) as { decision?: unknown; reason?: unknown };
      const reason = typeof answer.reason === "string" ? answer.reason : "";
      this.#hold = answer.decision === "block" && reason.startsWith(HOLD) ? reason : "";
      this.#state = "ok";
    } catch (error) {
      // Keep the last known hold. Silence must not release it.
      this.#state = "unavailable";
      console.warn(`Control Tower: ${error instanceof Error ? error.message : "no answer"}`);
    }
  }

  async #post(path: string, body: object, header: string, token: string): Promise<Response> {
    const response = await fetch(this.#settings.towerUrl + path, {
      method: "POST",
      headers: { "Content-Type": "application/json", [header]: token },
      body: JSON.stringify(body),
      signal: AbortSignal.timeout(TIMEOUT_MS),
    });
    if (!response.ok) {
      throw new Error(`${path} answered ${response.status}`);
    }
    return response;
  }

  #record(): object {
    const text = (key: string, value: string) => ({ key, value: { stringValue: value } });
    const status = this.status();
    return {
      resourceLogs: [
        {
          resource: {
            attributes: [
              text("service.name", status.component_id),
              text("controltower.agent_key", status.component_id),
            ],
          },
          scopeLogs: [
            {
              scope: { name: "asdlc" },
              logRecords: [
                {
                  timeUnixNano: `${BigInt(Date.now()) * 1_000_000n}`,
                  severityText: "INFO",
                  body: { stringValue: JSON.stringify(status) },
                  attributes: [
                    text("event.name", "asdlc.heartbeat"),
                    text("asdlc.status", status.status),
                  ],
                },
              ],
            },
          ],
        },
      ],
    };
  }
}
