"""Asks the agent to fix model drift before it finishes.

It runs only when src/ or model/ has uncommitted changes, and it blocks at
most once per stop, so it cannot loop.
"""

from __future__ import annotations

import subprocess
import sys

import events


def run(*args: str) -> subprocess.CompletedProcess[str]:
    return subprocess.run(args, cwd=events.ROOT, capture_output=True, text=True, timeout=170, check=False)


def main() -> int:
    event = events.read()
    if event.stopping_again or event.foreign:
        return 0
    try:
        if not run("git", "status", "--porcelain", "--", "src", "model").stdout.strip():
            return 0
        result = run("make", "-s", "verify-model")
    except (OSError, subprocess.TimeoutExpired) as error:
        print(f"The model check did not run: {error}", file=sys.stderr)
        return 1
    if result.returncode == 0:
        return 0
    output = (result.stdout + result.stderr)[-4000:]
    return events.keep_working(event, f"make verify-model fails. Fix the drift, or explain why it must stay:\n{output}")


if __name__ == "__main__":
    sys.exit(main())
