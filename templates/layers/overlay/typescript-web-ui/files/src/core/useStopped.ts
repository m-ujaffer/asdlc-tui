import { useEffect, useState } from "react";
import { isRecord } from "./config.ts";

const POLL_MS = 30_000;

async function isStopped(): Promise<boolean | undefined> {
  try {
    const response = await fetch("/health/agent", { signal: AbortSignal.timeout(5_000) });
    const status: unknown = response.ok ? await response.json() : undefined;
    return isRecord(status) ? status.status === "stopped" : undefined;
  } catch {
    // Unknown. A short network problem must not hide a working page.
    return undefined;
  }
}

/** True while an operator holds this component, from the kill switch or the Control Tower. */
export function useStopped(): boolean {
  const [stopped, setStopped] = useState(false);
  useEffect(() => {
    let active = true;
    const poll = async () => {
      const answer = await isStopped();
      if (active && answer !== undefined) {
        setStopped(answer);
      }
    };
    void poll();
    const timer = setInterval(poll, POLL_MS);
    return () => {
      active = false;
      clearInterval(timer);
    };
  }, []);
  return stopped;
}
