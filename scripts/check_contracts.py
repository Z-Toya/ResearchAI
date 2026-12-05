#!/usr/bin/env python3
"""契约样例校验：检查 contracts/*.json 的结构是否自洽。

与 `make check-contracts`、CI 的 contracts job 共用，不依赖第三方库。

校验项：
  1. routes.json：方法、/api/v1 前缀、权限级别、路径参数写法、重复登记
  2. http.json：响应信封字段类型、同一业务码不得对应多种 message
  3. sse.json：事件种类、done 必须是最后一帧、trace 步号单调且 completed 覆盖 1..4
  4. rag.json：Go <-> RAG 内部契约的四组样例齐全

退出码：0 通过；1 有错误（打印 file:line:reason）。
"""

from __future__ import annotations

import json
import re
import sys
from collections import Counter
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
CONTRACTS = ROOT / "contracts"

METHODS = {"GET", "POST", "PUT", "PATCH", "DELETE"}
ACCESS_LEVELS = {"public", "user", "student", "mentor", "member", "aggregate"}
SSE_EVENTS = {"trace", "delta", "citations", "done"}
TRACE_STEPS = {1, 2, 3, 4}
PARAM_SEGMENT = re.compile(r"^:[A-Za-z_][A-Za-z0-9_]*$")

problems: list[str] = []


def fail(where: str, reason: str) -> None:
    problems.append("{}: {}".format(where, reason))


def load(name: str):
    path = CONTRACTS / name
    if not path.exists():
        fail("contracts/" + name, "文件缺失")
        return None
    try:
        return json.loads(path.read_text(encoding="utf-8"))
    except json.JSONDecodeError as exc:
        fail("contracts/" + name, "不是合法 JSON：{}".format(exc))
        return None


def check_routes(data) -> Counter:
    counts: Counter = Counter()
    if not isinstance(data, list) or not data:
        fail("contracts/routes.json", "应为非空数组")
        return counts
    seen = {}
    for index, item in enumerate(data):
        where = "contracts/routes.json[{}]".format(index)
        if not isinstance(item, dict):
            fail(where, "每一项应为对象")
            continue
        method = item.get("method")
        path = item.get("path")
        access = item.get("access")
        if method not in METHODS:
            fail(where, "method 非法：{!r}".format(method))
        if not isinstance(path, str) or not path.startswith("/api/v1/"):
            fail(where, "path 必须以 /api/v1/ 开头：{!r}".format(path))
            continue
        if path.endswith("/"):
            fail(where, "path 不能以 / 结尾：{!r}".format(path))
        segments = path[len("/api/v1/"):].split("/")
        if any(segment == "" for segment in segments):
            fail(where, "path 出现空段（//）：{!r}".format(path))
        for segment in segments:
            if segment.startswith(":") and not PARAM_SEGMENT.match(segment):
                fail(where, "路径参数应写成 :name：{!r}".format(segment))
        if access not in ACCESS_LEVELS:
            fail(where, "access 非法：{!r}".format(access))
        else:
            counts[access] += 1
        key = (method, path)
        if key in seen:
            fail(where, "与第 {} 条重复：{} {}".format(seen[key], method, path))
        else:
            seen[key] = index
    return counts


def check_http(data):
    """返回 (信封样例数, 说明块数)。说明块指不含 code 的文档性条目，只做类型检查。"""
    if not isinstance(data, dict) or not data:
        fail("contracts/http.json", "应为非空对象")
        return 0, 0
    codes = {}
    envelopes = 0
    notes = 0
    for name, entry in data.items():
        where = "contracts/http.json.{}".format(name)
        if not isinstance(entry, dict):
            fail(where, "样例应为对象")
            continue
        if "code" not in entry:
            notes += 1
            continue
        envelopes += 1
        for field in ("code", "message", "trace_id", "data"):
            if field not in entry:
                fail(where, "缺少字段 {}".format(field))
        if not isinstance(entry.get("code"), int):
            fail(where, "code 应为整数")
            continue
        if not isinstance(entry.get("message"), str) or not entry.get("message"):
            fail(where, "message 应为非空字符串")
        code = entry["code"]
        if code == 0:
            continue
        if code in codes and codes[code] != entry.get("message"):
            fail(
                where,
                "业务码 {} 已定义为 {!r}，同一码不得对应两种 message".format(code, codes[code]),
            )
        codes.setdefault(code, entry.get("message"))
    return envelopes, notes


def check_sse(data) -> int:
    if not isinstance(data, list) or not data:
        fail("contracts/sse.json", "应为非空数组")
        return 0
    frames = []
    for index, frame in enumerate(data):
        where = "contracts/sse.json[{}]".format(index)
        if not isinstance(frame, dict):
            fail(where, "帧应为对象")
            continue
        event = frame.get("event")
        if event not in SSE_EVENTS:
            fail(where, "event 非法：{!r}".format(event))
        if not isinstance(frame.get("data"), dict):
            fail(where, "data 应为对象")
        frames.append(frame)

    done = [f for f in frames if f.get("event") == "done"]
    if len(done) != 1:
        fail("contracts/sse.json", "done 必须恰好一帧，实际 {}".format(len(done)))
    elif frames[-1] is not done[0]:
        fail("contracts/sse.json", "done 必须是最后一帧")

    steps = [f["data"].get("step") for f in frames if f.get("event") == "trace" and isinstance(f.get("data"), dict)]
    numeric = [s for s in steps if isinstance(s, int)]
    if len(numeric) != len(steps):
        fail("contracts/sse.json", "trace 帧的 data.step 应为整数")
    else:
        if any(b < a for a, b in zip(numeric, numeric[1:])):
            fail("contracts/sse.json", "trace 步号必须单调不减：{}".format(numeric))
        if numeric and numeric[0] != 1:
            fail("contracts/sse.json", "第一帧 trace 的 step 应为 1：{}".format(numeric))
        unknown = set(numeric) - TRACE_STEPS
        if unknown:
            fail("contracts/sse.json", "trace 步号超出 1..4：{}".format(sorted(unknown)))
        status = done[0]["data"].get("status") if done and isinstance(done[0].get("data"), dict) else None
        if status == "completed" and set(numeric) != TRACE_STEPS:
            fail("contracts/sse.json", "completed 样例应覆盖 1..4 步，实际 {}".format(sorted(set(numeric))))
    return len(frames)


def check_rag(data) -> int:
    required = ("parse_request", "parse_response", "search_request", "search_response")
    if not isinstance(data, dict):
        fail("contracts/rag.json", "应为对象")
        return 0
    for key in required:
        where = "contracts/rag.json.{}".format(key)
        if key not in data:
            fail(where, "缺少样例")
        elif not isinstance(data[key], dict) or not data[key]:
            fail(where, "样例应为非空对象")
    return sum(1 for key in required if isinstance(data.get(key), dict))


def main() -> int:
    for stream in (sys.stdout, sys.stderr):
        try:
            stream.reconfigure(encoding="utf-8")
        except (AttributeError, ValueError):
            pass

    if not CONTRACTS.is_dir():
        print("contracts/ 目录不存在", file=sys.stderr)
        return 1

    routes = load("routes.json")
    http = load("http.json")
    sse = load("sse.json")
    rag = load("rag.json")

    counts = check_routes(routes) if routes is not None else Counter()
    envelopes, notes = check_http(http) if http is not None else (0, 0)
    frames = check_sse(sse) if sse is not None else 0
    samples = check_rag(rag) if rag is not None else 0

    if problems:
        for problem in problems:
            print("✗ " + problem, file=sys.stderr)
        print("\n契约校验失败：{} 个问题".format(len(problems)), file=sys.stderr)
        return 1

    order = ["public", "user", "student", "mentor", "member", "aggregate"]
    breakdown = " / ".join("{} {}".format(level, counts[level]) for level in order if counts[level])
    print("✓ 契约校验通过")
    print("  routes.json : {} 条路由（{}）".format(sum(counts.values()), breakdown))
    print("  http.json   : {} 个信封样例 + {} 段说明".format(envelopes, notes))
    print("  sse.json    : {} 帧事件序列，done 收尾".format(frames))
    print("  rag.json    : {} 组 Go<->RAG 样例".format(samples))
    return 0


if __name__ == "__main__":
    sys.exit(main())
