#!/usr/bin/env python3
"""ResearchAI Benchmark 40 题评测集校验脚本（零第三方依赖）。

用法：
    python3 benchmark/datasets/validate_dataset.py benchmark/datasets/sample_questions.json
    python3 benchmark/datasets/validate_dataset.py --strict-40 benchmark/datasets/questions_v1.json
"""

from __future__ import annotations

import argparse
import json
import re
import sys
from collections import Counter
from pathlib import Path

VALID_CATEGORIES = {
    "retrieval_classify",
    "long_extract",
    "complex_reasoning",
    "cross_project_distractor",
}
VALID_TIERS = {"light", "long_context", "reasoning", "code"}
TARGET_COUNTS_40 = {
    "retrieval_classify": 15,
    "long_extract": 10,
    "complex_reasoning": 10,
    "cross_project_distractor": 5,
}
QID_PATTERN = re.compile(r"^Q[0-9]{2,3}$")


def validate(data: object, strict_40: bool) -> tuple[list[str], Counter]:
    errors: list[str] = []
    counts: Counter = Counter()

    if not isinstance(data, dict):
        return ["顶层必须是 JSON 对象"], counts

    for key in ("dataset_version", "projects", "questions"):
        if key not in data:
            errors.append(f"缺少顶层必填字段: {key}")

    version = data.get("dataset_version")
    if not isinstance(version, str) or not version.strip():
        errors.append("dataset_version 必须为非空字符串")

    projects_raw = data.get("projects")
    project_papers: dict[str, set[str]] = {}
    if not isinstance(projects_raw, list) or len(projects_raw) < 2:
        errors.append("projects 必须为至少包含 2 个独立测试课题的数组")
    else:
        for idx, proj in enumerate(projects_raw):
            where = f"projects[{idx}]"
            if not isinstance(proj, dict):
                errors.append(f"{where}: 必须为对象")
                continue
            pkey = proj.get("project_key")
            domain = proj.get("domain")
            pkeys = proj.get("paper_keys")
            if not isinstance(pkey, str) or not pkey.strip():
                errors.append(f"{where}.project_key 必须为非空字符串")
                continue
            if pkey in project_papers:
                errors.append(f"{where}.project_key 重复: {pkey}")
            if not isinstance(domain, str) or not domain.strip():
                errors.append(f"{where}.domain 必须为非空字符串")
            if not isinstance(pkeys, list) or not pkeys or not all(isinstance(x, str) and x.strip() for x in pkeys):
                errors.append(f"{where}.paper_keys 必须为非空字符串数组")
                project_papers[pkey] = set()
            else:
                project_papers[pkey] = set(pkeys)

    questions = data.get("questions")
    if not isinstance(questions, list) or not questions:
        errors.append("questions 必须为非空数组")
        return errors, counts

    seen_qids: set[str] = set()
    for idx, q in enumerate(questions):
        where = f"questions[{idx}]"
        if not isinstance(q, dict):
            errors.append(f"{where}: 必须为对象")
            continue

        qid = q.get("question_id")
        if not isinstance(qid, str) or not QID_PATTERN.match(qid):
            errors.append(f"{where}.question_id 格式非法（期望 Q01..Q999）: {qid!r}")
        elif qid in seen_qids:
            errors.append(f"{where}.question_id 重复: {qid}")
        else:
            seen_qids.add(qid)

        cat = q.get("category")
        if cat not in VALID_CATEGORIES:
            errors.append(f"{where}.category 非法: {cat!r}")
        else:
            counts[cat] += 1

        pkey = q.get("project_key")
        if not isinstance(pkey, str) or pkey not in project_papers:
            errors.append(f"{where}.project_key 未在 projects 中声明: {pkey!r}")

        query = q.get("query")
        if not isinstance(query, str) or len(query.strip()) < 4:
            errors.append(f"{where}.query 必须为至少 4 个字符的字符串")

        tier = q.get("expected_tier")
        if tier not in VALID_TIERS:
            errors.append(f"{where}.expected_tier 非法: {tier!r}")

        scope = q.get("scope")
        if not isinstance(scope, dict) or not isinstance(scope.get("paper_keys"), list):
            errors.append(f"{where}.scope 必须为对象且包含 paper_keys 数组")
        elif pkey in project_papers:
            for sp in scope["paper_keys"]:
                if sp not in project_papers[pkey]:
                    errors.append(f"{where}.scope.paper_keys 包含不属于 {pkey} 的文献: {sp!r}")

        must_not = q.get("must_say_not_mentioned")
        if not isinstance(must_not, bool):
            errors.append(f"{where}.must_say_not_mentioned 必须为布尔值")

        forbidden = q.get("forbidden_project_keys")
        if not isinstance(forbidden, list) or not all(isinstance(x, str) and x.strip() for x in forbidden):
            errors.append(f"{where}.forbidden_project_keys 必须为字符串数组")
        else:
            if pkey in forbidden:
                errors.append(f"{where}.forbidden_project_keys 不得包含题目所属课题 {pkey}")
            for fk in forbidden:
                if fk not in project_papers:
                    errors.append(f"{where}.forbidden_project_keys 引用了未声明课题: {fk!r}")
            if cat == "cross_project_distractor" and not forbidden:
                errors.append(f"{where}: cross_project_distractor 题型必须填写至少一个 forbidden_project_keys")

        gold = q.get("gold_citations")
        if not isinstance(gold, list):
            errors.append(f"{where}.gold_citations 必须为数组")
        else:
            if cat == "cross_project_distractor" and gold:
                errors.append(f"{where}: cross_project_distractor 题型的 gold_citations 应为空数组")
            if cat != "cross_project_distractor" and not must_not and not gold:
                errors.append(f"{where}: 非干扰且非未提及题型必须提供至少一条 gold_citations")
            for cidx, cite in enumerate(gold):
                cwhere = f"{where}.gold_citations[{cidx}]"
                if not isinstance(cite, dict):
                    errors.append(f"{cwhere}: 必须为对象")
                    continue
                cpaper = cite.get("paper_key")
                cpage = cite.get("page_no")
                canchor = cite.get("excerpt_anchor")
                if pkey in project_papers and cpaper not in project_papers[pkey]:
                    errors.append(f"{cwhere}.paper_key 不属于课题 {pkey}: {cpaper!r}")
                if not isinstance(cpage, int) or isinstance(cpage, bool) or cpage < 1:
                    errors.append(f"{cwhere}.page_no 必须为正整数: {cpage!r}")
                if not isinstance(canchor, str) or len(canchor.strip()) < 2:
                    errors.append(f"{cwhere}.excerpt_anchor 必须为非空摘录锚点")

    if strict_40:
        if len(questions) != 40:
            errors.append(f"严格模式要求总题数 = 40，实际 {len(questions)}")
        for cat, target in TARGET_COUNTS_40.items():
            if counts[cat] != target:
                errors.append(f"严格模式要求 {cat} = {target} 题，实际 {counts[cat]}")

    return errors, counts


def main() -> int:
    for stream in (sys.stdout, sys.stderr):
        try:
            stream.reconfigure(encoding="utf-8")
        except (AttributeError, ValueError):
            pass

    parser = argparse.ArgumentParser(description="校验 ResearchAI Benchmark 数据集")
    parser.add_argument("dataset", type=Path, help="待校验的 JSON 数据集文件路径")
    parser.add_argument("--strict-40", action="store_true", help="强制校验总题数 40 及 15/10/10/5 配比")
    args = parser.parse_args()

    if not args.dataset.is_file():
        print(f"✗ 文件不存在: {args.dataset}", file=sys.stderr)
        return 1

    try:
        data = json.loads(args.dataset.read_text(encoding="utf-8"))
    except json.JSONDecodeError as exc:
        print(f"✗ JSON 解析失败: {exc}", file=sys.stderr)
        return 1

    errors, counts = validate(data, strict_40=args.strict_40)
    if errors:
        for err in errors:
            print(f"✗ {err}", file=sys.stderr)
        print(f"\n数据集校验失败：{len(errors)} 个问题", file=sys.stderr)
        return 1

    total = sum(counts.values())
    breakdown = " / ".join(f"{cat}={counts[cat]}" for cat in sorted(VALID_CATEGORIES))
    mode = "严格 40 题模式" if args.strict_40 else "样例/结构校验模式"
    print(f"✓ 数据集校验通过（{mode}）：共 {total} 题（{breakdown}）")
    return 0


if __name__ == "__main__":
    sys.exit(main())
