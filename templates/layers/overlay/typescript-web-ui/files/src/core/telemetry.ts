import type { RuntimeConfig } from "./config.ts";

const MAX_BATCH = 50;
const FLUSH_MS = 5_000;

type Attributes = Readonly<Record<string, string>>;

export interface Span {
  /** W3C trace context for outgoing requests. */
  readonly traceparent: string;
  end(errorType?: string): void;
}

function hex(bytes: number): string {
  return Array.from(crypto.getRandomValues(new Uint8Array(bytes)), (byte) =>
    byte.toString(16).padStart(2, "0"),
  ).join("");
}

function nanoseconds(milliseconds: number): string {
  return `${BigInt(Math.round(milliseconds * 1000)) * 1000n}`;
}

function list(attributes: Attributes) {
  return Object.entries(attributes).map(([key, value]) => ({ key, value: { stringValue: value } }));
}

/**
 * Sends spans as OTLP JSON to this site's own server, which forwards them to
 * the collector. The browser never sees a token. Spans hold names and results,
 * and no user input.
 */
export class Telemetry {
  readonly #config: RuntimeConfig;
  #spans: object[] = [];
  #timer: ReturnType<typeof setTimeout> | undefined;

  constructor(config: RuntimeConfig) {
    this.#config = config;
    if (config.telemetry) {
      document.addEventListener("visibilitychange", () => {
        if (document.visibilityState === "hidden") {
          this.flush();
        }
      });
    }
  }

  start(name: string, attributes: Attributes = {}): Span {
    const traceId = hex(16);
    const spanId = hex(8);
    const startedAt = performance.timeOrigin + performance.now();
    return {
      traceparent: `00-${traceId}-${spanId}-01`,
      end: (errorType) => {
        this.#add({
          traceId,
          spanId,
          name,
          kind: 3,
          startTimeUnixNano: nanoseconds(startedAt),
          endTimeUnixNano: nanoseconds(performance.timeOrigin + performance.now()),
          attributes: list(errorType ? { ...attributes, "error.type": errorType } : attributes),
          status: { code: errorType ? 2 : 0 },
        });
      },
    };
  }

  /** Records something without a duration, such as a page view. */
  event(name: string, attributes: Attributes, errorType?: string): void {
    this.start(name, attributes).end(errorType);
  }

  #add(span: object): void {
    if (!this.#config.telemetry) {
      return;
    }
    this.#spans.push(span);
    if (this.#spans.length >= MAX_BATCH) {
      this.flush();
    } else {
      this.#timer ??= setTimeout(() => this.flush(), FLUSH_MS);
    }
  }

  flush(): void {
    clearTimeout(this.#timer);
    this.#timer = undefined;
    if (this.#spans.length === 0) {
      return;
    }
    const { component, environment } = this.#config;
    const resource = {
      attributes: list({
        "service.name": component,
        "deployment.environment.name": environment,
        "controltower.agent_key": component,
      }),
    };
    const scopeSpans = [{ scope: { name: "asdlc" }, spans: this.#spans }];
    const body = JSON.stringify({ resourceSpans: [{ resource, scopeSpans }] });
    this.#spans = [];
    // A beacon survives closing the page. Losing telemetry is acceptable.
    navigator.sendBeacon("/otlp/v1/traces", new Blob([body], { type: "application/json" }));
  }
}
