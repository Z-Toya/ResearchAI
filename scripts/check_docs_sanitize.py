#!/usr/bin/env python3
"""接口文档脱敏检查：确保 docs/ 与根目录 Markdown 里没有真实地址、凭据或宿主机路径。

依据飞书《接口文档模板》的"编写与脱敏规范"：
  Base URL 统一 {{BASE_URL}}，严禁出现真实 IP、内网域名、宿主机目录路径、账号密码、API Key 或真实 JWT。

约定：
  - 需要豁免某一行时，在该行任意位置加注释 `<!-- sanitize-allow -->`。
  - 只扫描文档（*.md），不扫描代码、契约 JSON 与构建产物。

退出码：0 通过；1 命中任意一项。
"""

from __future__ import annotations

import re
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
EXCLUDE_DIRS = {".git", "node_modules", "dist", ".runtime", "__pycache__"}
ALLOW_MARK = "sanitize-allow"

RULES = [
    (
        "内网/私网 IP",
        re.compile(
            r"\b(?:10\.\d{1,3}\.\d{1,3}\.\d{1,3}"
            r"|172\.(?:1[6-9]|2\d|3[01])\.\d{1,3}\.\d{1,3}"
            r"|192\.168\.\d{1,3}\.\d{1,3})\b"
        ),
    ),
    ("真实 JWT", re.compile(r"eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}")),
    ("API Key", re.compile(r"\b(?:sk-|ghp_|AKIA)[A-Za-z0-9]{12,}")),
    ("宿主机目录", re.compile(r"/data/ztoya|/home/cg/|[A-Za-z]:\\\\Users\\\\")),
    ("账号@密码", re.compile(r"\b(?:student|mentor|admin)_[A-Za-z0-9_]+@[A-Za-z0-9_\-]{8,}")),
]


def scan_text(text: str, where: str, findings: list) -> None:
    for lineno, line in enumerate(text.splitlines(), start=1):
        if ALLOW_MARK in line:
            continue
        for name, pattern in RULES:
            match = pattern.search(line)
            if match:
                value = match.group(0)
                masked = value[:3] + "***" + value[-2:] if len(value) > 6 else "***"
                findings.append("{}:{}: {}（{}）".format(where, lineno, name, masked))


def password_rule(lineno_line: str):
    """密码赋值单独处理：允许 <占位符>、{{变量}}、***、xxxx 这类写法。"""
    match = re.search(r"(?i)(password|passwd|pwd|密码)\s*[:=：]\s*(\S{6,})", lineno_line)
    if not match:
        return None
    value = match.group(2)
    if value[:1] in "<{*" or value.lower().startswith(("xxx", "your", "示例", "redacted")):
        return None
    return match


def markdown_files() -> list:
    if (ROOT / ".git").exists():
        proc = subprocess.run(
            ["git", "-C", str(ROOT), "ls-files", "-z", "--cached", "--others", "--exclude-standard"],
            capture_output=True,
            check=False,
        )
        if proc.returncode == 0:
            tracked_or_unignored = []
            for raw in proc.stdout.decode("utf-8", errors="replace").split("\0"):
                if not raw or not raw.endswith(".md"):
                    continue
                rel = Path(raw)
                if len(rel.parts) == 1 or (rel.parts and rel.parts[0] == "docs"):
                    full = ROOT / rel
                    if full.is_file() and not any(part in EXCLUDE_DIRS for part in full.parts):
                        tracked_or_unignored.append(full)
            return sorted(tracked_or_unignored)

    files = sorted(ROOT.glob("*.md"))
    docs = ROOT / "docs"
    if docs.is_dir():
        for path in sorted(docs.rglob("*.md")):
            if not any(part in EXCLUDE_DIRS for part in path.parts):
                files.append(path)
    return files


def main() -> int:
    for stream in (sys.stdout, sys.stderr):
        try:
            stream.reconfigure(encoding="utf-8")
        except (AttributeError, ValueError):
            pass

    findings: list = []
    files = markdown_files()
    for path in files:
        where = path.relative_to(ROOT).as_posix()
        text = path.read_text(encoding="utf-8", errors="replace")
        scan_text(text, where, findings)
        for lineno, line in enumerate(text.splitlines(), start=1):
            if ALLOW_MARK in line:
                continue
            if password_rule(line):
                findings.append("{}:{}: 明文密码".format(where, lineno))

    if findings:
        for finding in findings:
            print("✗ " + finding, file=sys.stderr)
        print(
            "\n脱敏检查失败：{} 处。改为 {{BASE_URL}} / <JWT_TOKEN> / {{ENV}} 占位，"
            "确需保留时在该行加 <!-- sanitize-allow -->".format(len(findings)),
            file=sys.stderr,
        )
        return 1

    print("✓ 脱敏检查通过：扫描 {} 个 Markdown 文件，未发现真实地址、凭据或宿主机路径".format(len(files)))
    return 0


if __name__ == "__main__":
    sys.exit(main())
