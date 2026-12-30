// Serves the built files, the runtime configuration and the health routes.
import { createReadStream, readdirSync, statSync } from "node:fs";
import { createServer, type IncomingMessage, type Server, type ServerResponse } from "node:http";
import { extname, join, relative, sep } from "node:path";
import { pipeline } from "node:stream";
import type { ControlTower } from "./control-tower.ts";
import type { Settings } from "./settings.ts";

const TYPES: Readonly<Record<string, string>> = {
  ".css": "text/css; charset=utf-8",
  ".html": "text/html; charset=utf-8",
  ".ico": "image/x-icon",
  ".js": "text/javascript; charset=utf-8",
  ".json": "application/json",
  ".map": "application/json",
  ".png": "image/png",
  ".svg": "image/svg+xml",
  ".webp": "image/webp",
  ".woff2": "font/woff2",
};
const MAX_TELEMETRY_BYTES = 256 * 1024;

/** Lists the files once. Requests can only name a file from this list. */
function listFiles(root: string): Map<string, string> {
  const files = new Map<string, string>();
  for (const name of readdirSync(root, { recursive: true, encoding: "utf8" })) {
    const file = join(root, name);
    if (statSync(file).isFile()) {
      files.set(`/${relative(root, file).split(sep).join("/")}`, file);
    }
  }
  return files;
}

function securityHeaders(settings: Settings): Record<string, string> {
  const apis = [...new Set(Object.values(settings.apis).map((url) => new URL(url).origin))];
  return {
    "Content-Security-Policy": [
      "default-src 'self'",
      `connect-src ${["'self'", ...apis].join(" ")}`,
      "img-src 'self' data:",
      "object-src 'none'",
      "base-uri 'none'",
      "form-action 'self'",
      "frame-ancestors 'none'",
    ].join("; "),
    "Cross-Origin-Opener-Policy": "same-origin",
    "Permissions-Policy": "camera=(), geolocation=(), microphone=()",
    "Referrer-Policy": "no-referrer",
    "Strict-Transport-Security": "max-age=31536000; includeSubDomains",
    "X-Content-Type-Options": "nosniff",
  };
}

async function readBody(request: IncomingMessage, limit: number): Promise<Buffer | undefined> {
  const chunks: Buffer[] = [];
  let size = 0;
  for await (const chunk of request) {
    size += chunk.length;
    if (size > limit) {
      return undefined;
    }
    chunks.push(chunk);
  }
  return Buffer.concat(chunks);
}

export function createApp(settings: Settings, tower: ControlTower, root: string): Server {
  const files = listFiles(root);
  const index = files.get("/index.html");
  if (!index) {
    throw new Error(`${root} has no index.html. Run pnpm run build`);
  }
  const headers = securityHeaders(settings);
  const config = {
    component: settings.component,
    environment: settings.environment,
    telemetry: settings.otlpEndpoint !== "",
    apis: settings.apis,
  };

  function json(response: ServerResponse, status: number, body: object): void {
    response.writeHead(status, { "Content-Type": "application/json", "Cache-Control": "no-store" });
    response.end(JSON.stringify(body));
  }

  async function forwardTelemetry(
    request: IncomingMessage,
    response: ServerResponse,
  ): Promise<void> {
    // Browsers send this header. It keeps other sites from posting here.
    if (request.headers["sec-fetch-site"] !== "same-origin") {
      return json(response, 403, { error: "Only this site may send telemetry" });
    }
    const body = await readBody(request, MAX_TELEMETRY_BYTES);
    if (body === undefined) {
      response.setHeader("Connection", "close");
      return json(response, 413, { error: "Too large" });
    }
    if (settings.otlpEndpoint) {
      try {
        await fetch(`${settings.otlpEndpoint}/v1/traces`, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: new Uint8Array(body),
          signal: AbortSignal.timeout(5_000),
        });
      } catch {
        // Telemetry must never disturb a user.
        console.warn("The telemetry collector did not answer");
      }
    }
    response.writeHead(204).end();
  }

  function sendFile(request: IncomingMessage, response: ServerResponse, path: string): void {
    // Unknown paths without an extension are pages that the browser routes.
    const file = files.get(path) ?? (extname(path) === "" ? index : undefined);
    if (!file) {
      json(response, 404, { error: "Not found" });
      return;
    }
    response.writeHead(200, {
      "Content-Type": TYPES[extname(file)] ?? "application/octet-stream",
      // Vite puts a content hash in the name of every file in assets/.
      "Cache-Control": path.startsWith("/assets/")
        ? "public, max-age=31536000, immutable"
        : "no-cache",
    });
    if (request.method === "HEAD") {
      response.end();
      return;
    }
    pipeline(createReadStream(file), response, (error) => {
      if (error) {
        console.warn(`${path}: ${error.message}`);
      }
    });
  }

  return createServer((request, response) => {
    for (const [name, value] of Object.entries(headers)) {
      response.setHeader(name, value);
    }
    const path = (request.url ?? "/").replace(/[?#].*$/, "");
    if (path === "/otlp/v1/traces" && request.method === "POST") {
      forwardTelemetry(request, response).catch(() => response.destroy());
      return;
    }
    if (request.method !== "GET" && request.method !== "HEAD") {
      return json(response, 405, { error: "Method not allowed" });
    }
    switch (path) {
      case "/health/live":
      case "/health/ready":
        return json(response, 200, { status: "ok" });
      case "/health/agent":
        return json(response, 200, tower.status());
      case "/config.json":
        return json(response, 200, config);
      default:
        return sendFile(request, response, path);
    }
  });
}
