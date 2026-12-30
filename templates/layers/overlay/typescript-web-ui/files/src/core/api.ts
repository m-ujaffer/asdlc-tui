import { type ApiClient, ApiError, type Parser } from "../sdk/index.ts";
import type { Telemetry } from "./telemetry.ts";

const TIMEOUT_MS = 15_000;

/** A client for one API. Requests can never leave the API's base URL. */
export function createApiClient(name: string, baseUrl: string, telemetry: Telemetry): ApiClient {
  async function request<T>(
    method: string,
    path: string,
    parse: Parser<T>,
    body?: unknown,
    signal?: AbortSignal,
  ): Promise<T> {
    if (!path.startsWith("/") || path.startsWith("//") || path.split(/[/?#]/).includes("..")) {
      throw new Error("An API path starts with one slash and has no .. part");
    }
    // The span holds the API name only. A path can hold personal data.
    const span = telemetry.start(`${method} ${name}`, {
      "http.request.method": method,
      "asdlc.api": name,
    });
    const timeout = AbortSignal.timeout(TIMEOUT_MS);
    try {
      const response = await fetch(baseUrl.replace(/\/$/, "") + path, {
        method,
        credentials: "include",
        headers: {
          Accept: "application/json",
          traceparent: span.traceparent,
          ...(body === undefined ? {} : { "Content-Type": "application/json" }),
        },
        signal: signal ? AbortSignal.any([signal, timeout]) : timeout,
        ...(body === undefined ? {} : { body: JSON.stringify(body) }),
      });
      if (!response.ok) {
        throw new ApiError(`${name} answered ${response.status}`, response.status);
      }
      const data = parse(response.status === 204 ? undefined : await response.json());
      span.end();
      return data;
    } catch (error) {
      span.end(error instanceof Error ? error.name : "Error");
      throw error;
    }
  }

  return {
    get: (path, parse, signal) => request("GET", path, parse, undefined, signal),
    send: (method, path, body, parse) => request(method, path, parse, body),
  };
}
