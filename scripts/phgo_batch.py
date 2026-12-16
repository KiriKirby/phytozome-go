"""Run a declarative phytozome GO workflow request from Python.

This script is deliberately generic. Research-specific identifiers and target
panels belong in a local JSON request, not in the public repository.
"""

from __future__ import annotations

import argparse
import json
import sys
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parents[1]
SDK_ROOT = REPO_ROOT / "sdk" / "python"
sys.path.insert(0, str(SDK_ROOT))

from phgo import PhgoClient  # noqa: E402


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("request", type=Path, help="workflow.run JSON params file")
    parser.add_argument("--executable", default=str(REPO_ROOT / "bin" / "phytozome-go_windows_amd64_wezterm" / "core.bin"))
    parser.add_argument("--result", type=Path, help="optional JSON result path")
    args = parser.parse_args()

    request = json.loads(args.request.read_text(encoding="utf-8"))
    result = PhgoClient(args.executable).run_workflow(request)
    rendered = json.dumps(result, ensure_ascii=False, indent=2)
    if args.result:
        args.result.parent.mkdir(parents=True, exist_ok=True)
        args.result.write_text(rendered + "\n", encoding="utf-8")
    print(rendered)
    return 0 if result.get("failed", 0) == 0 else 2


if __name__ == "__main__":
    raise SystemExit(main())

