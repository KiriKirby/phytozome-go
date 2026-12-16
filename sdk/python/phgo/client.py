"""Dependency-free subprocess client for the phytozome GO JSON API."""

from __future__ import annotations

import json
import subprocess
from pathlib import Path
from typing import Any, Mapping


class PhgoAPIError(RuntimeError):
    """Raised when phytozome GO rejects an API request."""


class PhgoClient:
    """Call a local phytozome GO executable with JSON-compatible values.

    One-shot calls are intentionally the default: they are easy to retry,
    isolate process failures, and work from any Python version with no package
    dependencies. Long-running controllers can use ``api serve`` directly as
    newline-delimited JSON-RPC 2.0 and consume ``event`` notifications.
    """

    def __init__(self, executable: str | Path = "phytozome-go") -> None:
        self.executable = str(executable)

    def call(self, method: str, params: Mapping[str, Any] | None = None) -> Any:
        payload = json.dumps(params or {}, ensure_ascii=False).encode("utf-8")
        completed = subprocess.run(
            [self.executable, "api", "call", "--request", "-", method],
            input=payload,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            check=False,
        )
        if completed.returncode != 0:
            message = completed.stderr.decode("utf-8", errors="replace").strip()
            raise PhgoAPIError(message or f"phytozome GO exited with {completed.returncode}")
        try:
            return json.loads(completed.stdout.decode("utf-8"))
        except json.JSONDecodeError as exc:
            raise PhgoAPIError("phytozome GO returned invalid JSON") from exc

    def describe(self) -> dict[str, Any]:
        return self.call("system.describe")

    def list_species(self, database: str, search: str = "") -> dict[str, Any]:
        return self.call("species.list", {"database": database, "search": search})

    def search_keywords(self, params: Mapping[str, Any]) -> dict[str, Any]:
        return self.call("keyword.search", params)

    def run_keyword(self, params: Mapping[str, Any]) -> dict[str, Any]:
        return self.call("keyword.run", params)

    def resolve_sequence(self, params: Mapping[str, Any]) -> dict[str, Any]:
        return self.call("sequence.resolve", params)

    def runtime_status(self, components: list[str] | None = None) -> dict[str, Any]:
        return self.call("runtime.status", {"components": components or []})

    def install_runtime(self, component: str, path: str = "") -> dict[str, Any]:
        params: dict[str, Any] = {"component": component}
        if path:
            params["path"] = path
        return self.call("runtime.install", params)

    def inspect_session(self, path: str | Path) -> dict[str, Any]:
        return self.call("session.inspect", {"path": str(path)})

    def run_workflow(self, request: Mapping[str, Any]) -> dict[str, Any]:
        return self.call("workflow.run", request)

