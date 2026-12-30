"""Stop hook. Asks the agent to fix model drift before it finishes.

It runs only when src/ or model/ has uncommitted changes, and it blocks at
most once per stop, so it cannot loop.
"""

from __future__ import annotations

import json
import os
import subprocess
import sys


def run(*args: str) -> subprocess.CompletedProcess[str]:
    root = os.environ.get("CLAUDE_PROJECT_DIR")
    return subprocess.run(args, cwd=root, capture_output=True, text=True, timeout=170, check=False)


def main() -> int:
    if json.load(sys.stdin).get("stop_hook_active"):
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
    print(
        "make verify-model fails. Fix the drift, or explain why it must stay:\n"
        + (result.stdout + result.stderr)[-4000:],
        file=sys.stderr,
    )
    return 2


if __name__ == "__main__":
    sys.exit(main())
