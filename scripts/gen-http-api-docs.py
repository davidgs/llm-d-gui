#!/usr/bin/env python3
"""Generate HTTP OpenAPI + Markdown reference from Go mux.HandleFunc registrations.

Reads internal/api/*.go for:
  mux.HandleFunc("METHOD /path", s.handleName)
and the godoc comment above func (s *Server) handleName(...)

Writes:
  docs/api/openapi.yaml
  docs/api/http.md
"""
from __future__ import annotations

import re
import sys
from collections import defaultdict
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
API_DIR = ROOT / "internal" / "api"
OUT_DIR = ROOT / "docs" / "api"

HANDLE_RE = re.compile(
    r'mux\.HandleFunc\(\s*"(?P<method>[A-Z]+)\s+(?P<path>[^"]+)"\s*,\s*s\.(?P<handler>\w+)\s*\)'
)
FUNC_RE = re.compile(r"^func \(s \*Server\) (?P<name>\w+)\(", re.M)
COMMENT_BLOCK_RE = re.compile(
    r"(?P<comment>(?:^//[^\n]*\n)+)^func \(s \*Server\) (?P<name>\w+)\(",
    re.M,
)


def load_handler_docs() -> dict[str, str]:
    docs: dict[str, str] = {}
    for path in sorted(API_DIR.glob("*.go")):
        if path.name.endswith("_test.go"):
            continue
        text = path.read_text()
        for m in COMMENT_BLOCK_RE.finditer(text):
            name = m.group("name")
            lines = []
            for line in m.group("comment").splitlines():
                line = line.lstrip("/")
                if line.startswith(" "):
                    line = line[1:]
                lines.append(line)
            # Drop leading "handleFoo " repetition if present
            summary = " ".join(l for l in lines if l.strip()).strip()
            if summary.lower().startswith(name.lower()):
                summary = summary[len(name) :].lstrip(" :-")
            docs[name] = summary or f"Handler `{name}`"
    return docs


def load_routes() -> list[tuple[str, str, str]]:
    routes: list[tuple[str, str, str]] = []
    text = (API_DIR / "handlers_phase1.go").read_text()
    for m in HANDLE_RE.finditer(text):
        method, path, handler = m.group("method"), m.group("path"), m.group("handler")
        if path == "/":
            continue  # SPA fallback
        routes.append((method, path, handler))
    return routes


def openapi_path_item(method: str, summary: str) -> dict:
    op = {
        "summary": summary,
        "responses": {
            "200": {"description": "Success"},
            "400": {"description": "Bad request"},
            "403": {"description": "Forbidden"},
            "500": {"description": "Server error"},
        },
    }
    if method in ("POST", "PUT", "PATCH"):
        op["requestBody"] = {
            "required": False,
            "content": {
                "application/json": {
                    "schema": {"type": "object", "additionalProperties": True}
                }
            },
        }
    return {method.lower(): op}


def emit_openapi(routes: list[tuple[str, str, str]], docs: dict[str, str]) -> str:
    paths: dict[str, dict] = defaultdict(dict)
    for method, path, handler in routes:
        # Convert Go 1.22 {param} to OpenAPI {param}
        oas_path = path
        summary = docs.get(handler, handler)
        paths[oas_path].update(openapi_path_item(method, summary))

    lines = [
        "openapi: 3.0.3",
        "info:",
        "  title: llm-d-gui HTTP API",
        "  version: 0.1.0",
        "  description: |",
        "    REST and SSE endpoints served by the Go backend (`cmd/server`).",
        "    Generated from `mux.HandleFunc` registrations and handler godoc.",
        "servers:",
        "  - url: http://localhost:8080",
        "    description: Local / lab GUI",
        "paths:",
    ]
    for path in sorted(paths):
        lines.append(f"  {path}:")
        for method, op in sorted(paths[path].items()):
            lines.append(f"    {method}:")
            lines.append(f"      summary: {yaml_escape(op['summary'])}")
            if "requestBody" in op:
                lines.append("      requestBody:")
                lines.append("        required: false")
                lines.append("        content:")
                lines.append("          application/json:")
                lines.append("            schema:")
                lines.append("              type: object")
                lines.append("              additionalProperties: true")
            lines.append("      responses:")
            for code, resp in op["responses"].items():
                lines.append(f"        '{code}':")
                lines.append(f"          description: {resp['description']}")
    return "\n".join(lines) + "\n"


def yaml_escape(s: str) -> str:
    s = " ".join(s.split())
    if any(c in s for c in ":#{}[],&*?|>!%@`'\""):
        return '"' + s.replace("\\", "\\\\").replace('"', '\\"') + '"'
    return s


def emit_markdown(routes: list[tuple[str, str, str]], docs: dict[str, str]) -> str:
    lines = [
        "# llm-d-gui HTTP API",
        "",
        "Generated from Go `mux.HandleFunc` registrations and handler comments.",
        "Machine-readable: [openapi.yaml](./openapi.yaml).",
        "",
        "| Method | Path | Summary |",
        "|--------|------|---------|",
    ]
    for method, path, handler in routes:
        summary = docs.get(handler, handler).replace("|", "\\|")
        lines.append(f"| `{method}` | `{path}` | {summary} |")
    lines.append("")
    lines.append("Regenerate with `make docs-http`.")
    lines.append("")
    return "\n".join(lines)


def main() -> int:
    docs = load_handler_docs()
    routes = load_routes()
    if not routes:
        print("no routes found", file=sys.stderr)
        return 1
    OUT_DIR.mkdir(parents=True, exist_ok=True)
    (OUT_DIR / "openapi.yaml").write_text(emit_openapi(routes, docs))
    (OUT_DIR / "http.md").write_text(emit_markdown(routes, docs))
    print(f"wrote {OUT_DIR / 'openapi.yaml'} ({len(routes)} operations)")
    print(f"wrote {OUT_DIR / 'http.md'}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
