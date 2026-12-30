// Plugin contracts. Plugins import this module and React, and nothing else.
import type { ComponentType } from "react";

/** Raise this for a breaking change, and record the reason in an ADR. */
export const CONTRACT_VERSION = 1;

/** Checks data from outside and returns it with a type. It throws when the data is wrong. */
export type Parser<T> = (value: unknown) => T;

/** Calls one API that config/plugins.json grants. */
export interface ApiClient {
  get<T>(path: string, parse: Parser<T>, signal?: AbortSignal): Promise<T>;
  send<T>(
    method: "POST" | "PUT" | "PATCH" | "DELETE",
    path: string,
    body: unknown,
    parse: Parser<T>,
  ): Promise<T>;
}

/** An answer that is not a success. The message is safe to show. */
export class ApiError extends Error {
  readonly status: number;

  constructor(message: string, status: number) {
    super(message);
    this.name = "ApiError";
    this.status = status;
  }
}

/** What the kernel gives a plugin. */
export interface PluginContext {
  /** The plugin's own section of config/plugins.json. */
  readonly config: Readonly<Record<string, unknown>>;
  /** Returns the client of a granted API. It throws for any other name. */
  api(name: string): ApiClient;
}

/** One page. Declare it in model/contracts/ui-routes.yaml first. */
export interface Page {
  readonly path: string;
  readonly title: string;
  readonly Component: ComponentType<{ context: PluginContext }>;
}

/** What src/plugins/<name>/index.tsx exports as default. */
export interface Plugin {
  readonly name: string;
  readonly version: string;
  readonly contractVersion: number;
  /** Interfaces from the system model that the plugin calls. */
  readonly apis: readonly string[];
  readonly pages: readonly Page[];
}
