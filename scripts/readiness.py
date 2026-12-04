#!/usr/bin/env python3
"""接口就绪表：对照契约与真实注册的处理器，算出"57 条接口里到底做完了几条"。

用途有三个：
  1. 站会报数：`python scripts/readiness.py` 直接给出"已实现 13 / 占位 44"和按成员的分项；
  2. 演示降级：`--json frontend/public/readiness.json` 产出一份清单，前端据此把未实现的模块
     标成"演示数据"，而不是让评委看到满屏"后端开发中"；
  3. 交付验收：谁把占位换成真实实现，这张表立刻反映，不靠口头汇报。

判定方式：contracts/routes.json 是"应该存在"的全集；backend-go/internal/handler/routes.go
里 methods 映射的键是"真的绑定了处理器"的集合。差集就是 501 占位。

退出码：0 正常；1 契约或路由文件读不到 / 解析失败。
"""

import argparse
import json
import re
import sys
from collections import OrderedDict
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
ROUTES_JSON = ROOT / "contracts" / "routes.json"
ROUTES_GO = ROOT / "backend-go" / "internal" / "handler" / "routes.go"

# 负责人归属按文档 03 §3.1 的路由总表划分，用于站会报数。
# 课题级接口统一挂在 /api/v1/projects/:id 下，先剥掉这段前缀再判归属，
# 否则 "/projects" 会匹配到所有课题级路由（这个坑踩过一次）。
PROJECT_PREFIX = "/api/v1/projects/:id"

ABSOLUTE_OWNERS = {
    "/api/v1/auth/login": "成员1",
    "/api/v1/auth/demo-switch": "成员1",
    "/api/v1/me": "成员1",
    "/api/v1/projects": "成员1",
    "/api/v1/projects/:id/overview": "成员1",
    "/api/v1/mentor/overview": "成员2",
    "/api/v1/router/simulate": "成员5",
    "/api/v1/router/metrics": "成员5",
}

TAIL_RULES = [
    ("成员2", lambda tail: tail.startswith(("/planning", "/schedule", "/feedbacks", "/mentor"))),
    (
        "成员4",
        lambda tail: tail.endswith("/keypoints")
        or tail == "/papers/compare"
        or tail.startswith(("/annotations", "/notes", "/experiments", "/reports")),
    ),
    ("成员3", lambda tail: tail.startswith(("/papers", "/search"))),
    ("成员5", lambda tail: tail.startswith(("/qa", "/recommendations"))),
]

MODULE_NAMES = {
    "成员1": "平台与课题空间",
    "成员2": "规划、排期与导师协同",
    "成员3": "文献入库与检索",
    "成员4": "阅读笔记与实验证据",
    "成员5": "调度问答与推荐",
}


def owner_of(path):
    """先按绝对路径判，再剥掉课题前缀按后缀规则判。"""
    if path in ABSOLUTE_OWNERS:
        return ABSOLUTE_OWNERS[path]
    if path.startswith(PROJECT_PREFIX):
        tail = path[len(PROJECT_PREFIX):] or "/"
    else:
        tail = path
    for owner, matches in TAIL_RULES:
        if matches(tail):
            return owner
    return "未分配"


def load_contract_routes():
    try:
        data = json.loads(ROUTES_JSON.read_text(encoding="utf-8"))
    except (OSError, ValueError) as exc:
        raise SystemExit("读取 contracts/routes.json 失败：{}".format(exc))
    routes = []
    for item in data:
        method = item.get("method", "")
        path = item.get("path", "")
        access = item.get("access", "")
        if not method or not path:
            continue
        routes.append({"method": method, "path": path, "access": access})
    return routes


def load_bound_routes():
    """解析 routes.go 里 methods 映射的键，例如 "GET /projects/:id/overview": a.overview。"""
    try:
        source = ROUTES_GO.read_text(encoding="utf-8")
    except OSError as exc:
        raise SystemExit("读取 handler/routes.go 失败：{}".format(exc))
    bound = set()
    pattern = re.compile(r'"([A-Z]+)\s+(/[^"]*)"\s*:\s*[A-Za-z_][\w.]*,')
    for method, path in pattern.findall(source):
        bound.add((method, path))
    return bound


def build_report(routes, bound):
    rows = []
    for route in routes:
        method, path, access = route["method"], route["path"], route["access"]
        trimmed = path[len("/api/v1"):] if path.startswith("/api/v1") else path
        implemented = (method, trimmed) in bound
        rows.append(
            {
                "method": method,
                "path": path,
                "access": access,
                "owner": owner_of(path),
                "implemented": implemented,
                "status": "已实现" if implemented else "501 占位",
            }
        )
    return rows


def summarize(rows):
    total = len(rows)
    done = sum(1 for row in rows if row["implemented"])
    by_owner = OrderedDict()
    for name in list(MODULE_NAMES.keys()) + ["未分配"]:
        subset = [row for row in rows if row["owner"] == name]
        if not subset:
            continue
        by_owner[name] = {
            "module": MODULE_NAMES.get(name, "未分配"),
            "total": len(subset),
            "implemented": sum(1 for row in subset if row["implemented"]),
        }
    return {
        "total": total,
        "implemented": done,
        "placeholder": total - done,
        "ratio": round(done / total * 100, 1) if total else 0.0,
        "by_owner": by_owner,
    }


def print_table(rows, summary):
    print("接口就绪表（契约 57 条 vs 真实注册的处理器）")
    print("=" * 72)
    for name, info in summary["by_owner"].items():
        bar_total = max(info["total"], 1)
        filled = int(round(info["implemented"] / bar_total * 20))
        bar = "█" * filled + "·" * (20 - filled)
        print(
            "{:<6} {:<14} {:>2}/{:<2} {} {}".format(
                name, info["module"], info["implemented"], info["total"], bar,
                "" if info["implemented"] == info["total"] else "  ← 待交付",
            )
        )
    print("-" * 72)
    print(
        "合计：已实现 {} 条 / 占位 {} 条，完成度 {:.1f}%".format(
            summary["implemented"], summary["placeholder"], summary["ratio"]
        )
    )
    pending = [row for row in rows if not row["implemented"]]
    if pending:
        print("\n仍未实现（按负责人）：")
        for name in summary["by_owner"]:
            subset = [row for row in pending if row["owner"] == name]
            if not subset:
                continue
            print("  {}（{} 条）".format(name, len(subset)))
            for row in subset:
                print("    {:<6} {:<46} [{}]".format(row["method"], row["path"], row["access"]))


def main(argv=None):
    parser = argparse.ArgumentParser(description="生成接口就绪表")
    parser.add_argument("--json", metavar="PATH", help="额外输出 JSON（供前端读取，建议 frontend/public/readiness.json）")
    parser.add_argument("--md", metavar="PATH", help="额外输出 Markdown 表格")
    parser.add_argument("--pending-only", action="store_true", help="只列出未实现的接口")
    args = parser.parse_args(argv)

    for stream in (sys.stdout, sys.stderr):
        try:
            stream.reconfigure(encoding="utf-8")
        except (AttributeError, ValueError):
            pass

    rows = build_report(load_contract_routes(), load_bound_routes())
    summary = summarize(rows)

    payload = {
        "generated_by": "scripts/readiness.py",
        "summary": summary,
        "routes": rows,
    }

    if args.json:
        target = Path(args.json)
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_text(json.dumps(payload, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        print("JSON 已写入 {}".format(target))

    if args.md:
        target = Path(args.md)
        target.parent.mkdir(parents=True, exist_ok=True)
        lines = [
            "# 接口就绪表",
            "",
            "> 由 `scripts/readiness.py` 生成，勿手工编辑。以 `contracts/routes.json` 与 `backend-go/internal/handler/routes.go` 为准。",
            "",
            "合计：**已实现 {} / {}**，完成度 {:.1f}%。".format(
                summary["implemented"], summary["total"], summary["ratio"]
            ),
            "",
            "| 负责 | 模块 | 已实现 | 总数 |",
            "| --- | --- | --- | --- |",
        ]
        for name, info in summary["by_owner"].items():
            lines.append("| {} | {} | {} | {} |".format(name, info["module"], info["implemented"], info["total"]))
        lines += ["", "| 方法 | 路径 | 权限 | 负责 | 状态 |", "| --- | --- | --- | --- | --- |"]
        for row in rows:
            if args.pending_only and row["implemented"]:
                continue
            lines.append(
                "| {} | `{}` | {} | {} | {} |".format(
                    row["method"], row["path"], row["access"], row["owner"], row["status"]
                )
            )
        target.write_text("\n".join(lines) + "\n", encoding="utf-8")
        print("Markdown 已写入 {}".format(target))

    if not (args.json or args.md):
        print_table(rows, summary)
    return 0


if __name__ == "__main__":
    sys.exit(main())
