"""Reads the hook events of every supported coding agent in one form.

Each harness names its events, tools and fields in its own way. The other hooks
use only what this module returns. The first argument of every hook is the
harness, such as claude-code.
"""

from __future__ import annotations

import json
import os
import re
import sys
from dataclasses import dataclass, field
from pathlib import Path, PurePosixPath

ROOT = Path(os.path.realpath(__file__)).parents[2]

SHELL = {"bash", "shell", "powershell", "run_shell_command", "run_terminal_cmd", "run_terminal_command", "exec_command", "local_shell"}
WRITE = {"edit", "write", "multiedit", "notebookedit", "delete", "patch", "apply_patch", "create", "replace", "write_file",
         "str_replace_editor", "search_replace"}  # fmt: skip
PATH_FIELDS = ("file_path", "notebook_path", "path", "filePath", "target_file", "absolute_path", "paths", "include")
PATCH_FIELDS = ("patchText", "patch", "input", "command")
PATCH_PATH = re.compile(r"^\*\*\* (?:Add File|Update File|Delete File|Move to): (.+?)\s*$", re.MULTILINE)
AFTER = {"posttooluse", "aftertool"}


@dataclass
class Event:
    """One hook call. The kind is shell, write or other."""

    harness: str
    hook: str = ""
    tool: str = ""
    kind: str = "other"
    command: str = ""
    paths: list[str] = field(default_factory=list)
    session: str = ""
    agent: str = "main"
    failed: bool = False
    stopping_again: bool = False
    foreign: bool = False


def relative(path: str, cwd: Path) -> str:
    """The path below the repository, or the full path when it is outside."""
    target = Path(path.removeprefix("file://")).expanduser()
    full = Path(os.path.realpath(target if target.is_absolute() else cwd / target))
    try:
        return PurePosixPath(full.relative_to(ROOT)).as_posix()
    except ValueError:
        return full.as_posix()


def first(raw: dict, *names: str) -> object:
    return next((raw[name] for name in names if raw.get(name)), "")


def parse(raw: dict, harness: str) -> Event:
    """Turn the JSON of a harness into an Event."""
    tool = str(first(raw, "tool_name", "toolName"))
    data = first(raw, "tool_input", "toolInput", "toolArgs") or {}
    if isinstance(data, str):  # some harnesses send the arguments as text
        try:
            data = json.loads(data)
        except ValueError:
            data = {"command": data}
    if not isinstance(data, dict):
        raise ValueError("The tool input is not an object")
    hook = str(first(raw, "hook_event_name", "hookEventName"))
    name = tool.lower()
    event = Event(
        harness=harness,
        hook=hook,
        tool=tool,
        session=str(first(raw, "session_id", "sessionId", "conversation_id")),
        agent=str(raw.get("agent_type") or "main"),
        stopping_again=bool(raw.get("stop_hook_active") or raw.get("loop_count")),
        # Grok Build and Copilot also run the hooks of Claude Code.
        foreign=harness == "claude-code" and any(os.environ.get(v) for v in ("COPILOT_CLI", "CURSOR_VERSION", "GROK_SESSION_ID")),
    )
    result = raw.get("tool_response") or raw.get("tool_result")
    event.failed = hook.lower() == "posttoolusefailure" or (isinstance(result, dict) and bool(result.get("error")))

    found: list[str] = []
    for key in PATH_FIELDS:
        value = data.get(key)
        found += [str(v) for v in value] if isinstance(value, list) else [str(value)] if value else []
    patch = next((str(data[k]) for k in PATCH_FIELDS if "*** Begin Patch" in str(data.get(k, ""))), "")
    if name in SHELL:
        # A patch can also arrive as a shell command, so its files count too.
        event.kind, event.command = "shell", command_text(data.get("command"))
    elif name in WRITE or patch:
        event.kind = "write"
    if patch:
        found += PATCH_PATH.findall(patch)
    if name == "apply_patch" and not found:
        raise ValueError("The patch names no file")
    cwd = Path(str(raw.get("cwd") or ROOT))
    event.paths = [relative(p, cwd) for p in found]
    return event


def command_text(value: object) -> str:
    return " ".join(map(str, value)) if isinstance(value, list) else str(value or "")


def read() -> Event:
    """The event on standard input."""
    raw = json.load(sys.stdin)
    if not isinstance(raw, dict):
        raise ValueError("The event is not an object")
    return parse(raw, sys.argv[1])


def deny(event: Event, reason: str) -> int:
    """Block the tool call, in the way the harness understands."""
    if event.harness == "copilot":
        # Copilot also blocks on an exit code, but then drops the reason.
        print(json.dumps({"permissionDecision": "deny", "permissionDecisionReason": reason}))
        return 0
    print(reason, file=sys.stderr)
    return 2


def advise(event: Event, text: str) -> int:
    """Tell the agent about a problem after a tool call. The change stays."""
    replies = {
        "copilot": {"additionalContext": text},
        "grok-build": {"additional_context": text},
        "gemini-cli": {"hookSpecificOutput": {"hookEventName": "AfterTool", "additionalContext": text}},
    }
    if event.harness in replies:
        print(json.dumps(replies[event.harness]))
        return 0
    print(text, file=sys.stderr)
    return 2


def keep_working(event: Event, reason: str) -> int:
    """Send the agent back to work when it wants to stop."""
    replies = {
        "copilot": {"decision": "block", "reason": reason},
        "gemini-cli": {"decision": "deny", "reason": reason},
        "grok-build": {"followup_message": reason},
    }
    if event.harness in replies:
        print(json.dumps(replies[event.harness]))
        return 0
    print(reason, file=sys.stderr)
    return 2
