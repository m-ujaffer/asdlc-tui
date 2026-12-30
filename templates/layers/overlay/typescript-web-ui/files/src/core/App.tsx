import { type MouseEvent, useEffect, useRef } from "react";
import type { RuntimeConfig } from "./config.ts";
import { ErrorBoundary } from "./ErrorBoundary.tsx";
import { navigate, usePath } from "./navigation.ts";
import type { Registry } from "./registry.ts";
import type { Telemetry } from "./telemetry.ts";
import { useStopped } from "./useStopped.ts";

interface Props {
  readonly config: RuntimeConfig;
  readonly registry: Registry;
  readonly telemetry: Telemetry;
}

function follow(event: MouseEvent<HTMLAnchorElement>): void {
  // Let the browser open new tabs and windows itself.
  if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) {
    return;
  }
  event.preventDefault();
  navigate(event.currentTarget.pathname);
}

export function App({ config, registry, telemetry }: Props) {
  const path = usePath();
  const stopped = useStopped();
  const heading = useRef<HTMLHeadingElement>(null);
  const firstPath = useRef(path);
  const route = registry.find(path);
  const title = route?.page.title ?? "Page not found";

  useEffect(() => {
    document.title = `${title} | ${config.component}`;
    telemetry.event("page_view", { "url.template": route?.page.path ?? "unknown" });
  }, [title, route, config.component, telemetry]);

  useEffect(() => {
    // Screen readers announce the new page. The first load needs no help.
    if (path !== firstPath.current) {
      firstPath.current = path;
      heading.current?.focus();
    }
  }, [path]);

  if (stopped) {
    return (
      <main id="main">
        <h1>{config.component} is paused</h1>
        <p role="status">An operator paused this application. It returns by itself.</p>
      </main>
    );
  }
  return (
    <>
      <a className="skip" href="#main">
        Skip to content
      </a>
      <header>
        <strong>{config.component}</strong>
        <nav aria-label="Main">
          {registry.routes.map(({ page }) => (
            <a
              key={page.path}
              href={page.path}
              aria-current={page === route?.page ? "page" : undefined}
              onClick={follow}
            >
              {page.title}
            </a>
          ))}
        </nav>
      </header>
      <main id="main">
        <h1 ref={heading} tabIndex={-1}>
          {title}
        </h1>
        {route ? (
          <ErrorBoundary
            key={route.page.path}
            onError={(error) =>
              telemetry.event(
                "page_error",
                { "url.template": route.page.path, "asdlc.plugin": route.plugin },
                error instanceof Error ? error.name : "Error",
              )
            }
          >
            <route.page.Component context={route.context} />
          </ErrorBoundary>
        ) : (
          <p>Choose a page from the menu.</p>
        )}
      </main>
    </>
  );
}
