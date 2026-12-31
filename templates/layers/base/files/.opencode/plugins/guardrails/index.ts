// Runs the shared guardrail hooks in .agents/hooks from OpenCode 2.
// A hook that fails or crashes blocks the tool call.
import { spawnSync } from "node:child_process"
import path from "node:path"
import { fileURLToPath } from "node:url"

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../../..")

function hook(name: string, event: object, timeout: number) {
  return spawnSync("python3", [path.join(root, ".agents/hooks", `${name}.py`), "opencode"], {
    cwd: root,
    input: JSON.stringify(event),
    encoding: "utf8",
    timeout,
  })
}

export default {
  id: "asdlc-guardrails",
  setup(ctx: any) {
    const describe = (name: string, event: any) => ({
      hook_event_name: name,
      tool_name: event.tool,
      tool_input: event.input,
      session_id: event.sessionID,
      agent_type: event.agent,
      cwd: event.input?.workdir ?? ctx.location?.directory ?? root,
    })
    ctx.tool.hook("execute.before", (event: any) => {
      const result = hook("guard", describe("PreToolUse", event), 10_000)
      if (result.status !== 0) throw new Error(result.stderr || "Blocked: the guard did not run.")
    })
    ctx.tool.hook("execute.after", (event: any) => {
      const call = describe(event.status === "error" ? "PostToolUseFailure" : "PostToolUse", event)
      hook("telemetry", call, 10_000)
      hook("format_file", call, 60_000)
    })
  },
}
