"""Checks that YAML and JSON files can be parsed. The pre-commit hook calls it."""

import json
import sys
from pathlib import Path

import yaml


def problems(names: list[str]) -> list[str]:
    """One message per file that cannot be parsed."""
    found = []
    for name in names:
        path = Path(name)
        try:
            if path.suffix == ".json":
                json.loads(path.read_text("utf-8"))
            elif path.suffix in {".yaml", ".yml"}:
                list(yaml.safe_load_all(path.read_text("utf-8")))
        except (ValueError, yaml.YAMLError) as error:
            found.append(f"{name}: {error}")
    return found


if __name__ == "__main__":
    messages = problems(sys.argv[1:])
    print("\n".join(messages), file=sys.stderr)
    sys.exit(1 if messages else 0)
