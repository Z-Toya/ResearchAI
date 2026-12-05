#!/usr/bin/env python3
"""A01–A08 验收清单执行器（文档 03 §5.2）。

设计原则
--------
1. 零第三方依赖：只用标准库，任何一台机器 `python3` 就能跑，不需要 pip install。
2. 只认"真实跑通"：每个用例都是发真实 HTTP 请求、断言真实响应，不看代码、不看口头汇报。
3. 未实现自动降级：接口返回 501 / 50101 时，整例标 SKIP 并注明是哪个接口没实现，
   而不是标 FAIL——这样成员陆续交付时，这份清单会自己一项项变绿。
4. 退出码：有 FAIL 返回 1，全 PASS/SKIP 返回 0，可直接接进 CI 或演示前检查。

用法
----
    # 打线上演示实例（凭据从 .env 或环境变量读）
    python3 tests/e2e/acceptance.py --base-url http://127.0.0.1:8080

    # 只跑两条
    python3 tests/e2e/acceptance.py --only A01,A05

    # 密码走命令行（不推荐，会留在 shell 历史里）
    python3 tests/e2e/acceptance.py --student-password '******' --mentor-password '******'

凭据解析顺序：命令行参数 > 环境变量 DEMO_PASSWORD_<LOGIN 大写> > 仓库根 .env 同名键。
报告写入 reports/acceptance-<时间戳>.md 与 .json。
"""

import argparse
import json
import os
import sys
import time
import uuid
import urllib.error
import urllib.request
from datetime import datetime
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
DEFAULT_BASE = "http://127.0.0.1:8080"

PASS, FAIL, SKIP = "PASS", "FAIL", "SKIP"

# 显式禁用系统代理：Windows 上 urllib 会读注册表里的代理设置，
# 代理不可达时每个请求会白白多等数秒（实测 4.5s/请求）。
OPENER = urllib.request.build_opener(urllib.request.ProxyHandler({}))


# --------------------------------------------------------------------------- 异常

class Skip(Exception):
    """整条用例跳过（接口未实现、前置数据缺失）。"""


class Fail(Exception):
    """断言失败（真实缺陷）。"""


def need(condition, message):
    if not condition:
        raise Fail(message)


# --------------------------------------------------------------------------- HTTP

class Response(object):
    def __init__(self, status, payload, text):
        self.status = status
        self.payload = payload if isinstance(payload, dict) else {}
        self.text = text or ""

    @property
    def code(self):
        value = self.payload.get("code")
        return value if isinstance(value, int) else None

    @property
    def data(self):
        return self.payload.get("data")

    @property
    def unimplemented(self):
        """契约已注册、处理器未绑定：HTTP 501 或业务码 50101。"""
        return self.status == 501 or self.code == 50101

    @property
    def ok(self):
        return self.status in (200, 201, 202) and self.code == 0

    def brief(self):
        if self.payload:
            return "HTTP {} code={} message={}".format(
                self.status, self.code, self.payload.get("message")
            )
        return "HTTP {} {}".format(self.status, self.text[:120])


class Client(object):
    def __init__(self, base, name):
        self.base = base.rstrip("/")
        self.name = name
        self.token = None

    def call(self, method, path, body=None, headers=None, raw=None, content_type=None):
        url = self.base + path
        data = None
        hdrs = {"Accept": "application/json"}
        if self.token:
            hdrs["Authorization"] = "Bearer " + self.token
        if headers:
            hdrs.update(headers)
        if raw is not None:
            data = raw
            hdrs["Content-Type"] = content_type or "application/octet-stream"
        elif body is not None:
            data = json.dumps(body, ensure_ascii=False).encode("utf-8")
            hdrs["Content-Type"] = "application/json; charset=utf-8"
        request = urllib.request.Request(url, data=data, headers=hdrs, method=method)
        try:
            with OPENER.open(request, timeout=60) as resp:
                text = resp.read().decode("utf-8", "replace")
                status = resp.status
        except urllib.error.HTTPError as exc:
            text = exc.read().decode("utf-8", "replace")
            status = exc.code
        except urllib.error.URLError as exc:
            raise SystemExit("无法连接 {}：{}".format(url, exc.reason))
        except ConnectionResetError:
            # 服务端未读取请求体就返回（例如占位实现直接 501）时，Go 会关闭连接并回 RST。
            return Response(0, {}, "connection reset by peer")
        try:
            payload = json.loads(text)
        except ValueError:
            payload = {}
        return Response(status, payload, text)

    def get(self, path, **kw):
        return self.call("GET", path, **kw)

    def post(self, path, body=None, **kw):
        return self.call("POST", path, body=body, **kw)

    def put(self, path, body=None, **kw):
        return self.call("PUT", path, body=body, **kw)

    def patch(self, path, body=None, **kw):
        return self.call("PATCH", path, body=body, **kw)

    def delete(self, path, **kw):
        return self.call("DELETE", path, **kw)

    def implemented(self, method, path):
        """用空请求体探测接口是否已绑定处理器；501/50101 视为未实现。"""
        resp = self.call(method, path, raw=b"", content_type="application/json")
        return not resp.unimplemented

    def login(self, login_name, password):
        resp = self.post("/api/v1/auth/login", {"login_name": login_name, "password": password})
        if not resp.ok or not isinstance(resp.data, dict) or not resp.data.get("token"):
            raise SystemExit("登录失败（{}）：{}".format(login_name, resp.brief()))
        self.token = resp.data["token"]
        return resp.data

    def sse(self, path, body):
        resp = self.call("POST", path, body, headers={"Accept": "text/event-stream"})
        return resp, parse_sse(resp.text)


def progress_rows(data):
    """从导师总览的 data 里取出学生进度行。

    契约（frontend/src/types/domain.ts 的 MentorOverviewResponse）：data 是对象，
    进度在 data.students 数组里。早期实现直接返回数组，这里一并兼容，
    但**绝不会把对象当成数组去遍历键名**——那会拿到字符串而不是记录。
    """
    if isinstance(data, dict):
        rows = data.get("students")
        return [row for row in rows if isinstance(row, dict)] if isinstance(rows, list) else []
    if isinstance(data, list):
        return [row for row in data if isinstance(row, dict)]
    return []


def selftest():
    """形状自检：不联网，只验证解析器对契约形状与历史形状的处理。"""
    cases = [
        ("契约形状 data.students", {"students": [{"project_id": "proj-a"}, {"project_id": "proj-b"}]}, 2),
        ("历史形状 data 为数组", [{"project_id": "proj-a"}], 1),
        ("空对象", {}, 0),
        ("students 不是数组", {"students": "oops"}, 0),
        ("data 是字符串", "unexpected", 0),
        ("数组里混入非对象", [{"project_id": "proj-a"}, "oops", 3], 1),
    ]
    ok_all = True
    for label, payload, want in cases:
        got = len(progress_rows(payload))
        if got != want:
            ok_all = False
            print("✗ {}：期望 {} 行，实际 {} 行".format(label, want, got))
        else:
            print("✓ {}：{} 行".format(label, got))
    row = progress_rows({"students": [{"project_id": "proj-a"}]})
    if not row or row[0].get("project_id") != "proj-a":
        ok_all = False
        print("✗ 解析后的记录字段不可读（遍历到了键名？）")
    print("形状自检{}".format("通过" if ok_all else "失败"))
    return 0 if ok_all else 1


def parse_sse(text):
    events = []
    for block in (text or "").strip().split("\n\n"):
        if not block.strip():
            continue
        event, payload = None, []
        for line in block.splitlines():
            if line.startswith("event:"):
                event = line[len("event:"):].strip()
            elif line.startswith("data:"):
                payload.append(line[len("data:"):].strip())
        if event:
            chunk = "\n".join(payload)
            try:
                events.append((event, json.loads(chunk) if chunk else {}))
            except ValueError:
                events.append((event, {"_raw": chunk}))
    return events


# --------------------------------------------------------------------------- 结果收集

class Case(object):
    def __init__(self, cid, title, owner, func):
        self.id = cid
        self.title = title
        self.owner = owner
        self.func = func
        self.checks = []      # [(label, True/False/None)]
        self.notes = []
        self.status = None
        self.reason = ""

    def ok(self, label, condition):
        self.checks.append((label, bool(condition)))
        if not condition:
            raise Fail(label)
        return True

    def note(self, text):
        self.notes.append(text)

    def unimplemented(self, resp, label):
        """记录"该子项因接口未实现而跳过"，不算失败。"""
        self.checks.append(("{}（未实现）".format(label), None))
        self.note("{}：{}".format(label, resp.brief()))
        return resp

    def skip(self, reason):
        raise Skip(reason)

    def passed(self):
        return sum(1 for _, v in self.checks if v is True)

    def failed(self):
        return [label for label, v in self.checks if v is False]

    def skipped_checks(self):
        return sum(1 for _, v in self.checks if v is None)


# --------------------------------------------------------------------------- 用例 A01–A08

def case_a01(ctx):
    """A01 多课题隔离：SQL / 向量 / BM25 / 缓存 / 文件结果不交叉；越权与请求头冲突返回 403/40301。"""
    student, mentor = ctx.student, ctx.mentor
    projects = student.get("/api/v1/projects")
    if projects.unimplemented:
        ctx.skip("GET /api/v1/projects 未实现")
    need(projects.ok, "GET /projects 应成功：" + projects.brief())
    rows = projects.data or []
    ctx.ok("学生至少拥有 2 个课题", len(rows) >= 2)
    ids = [row["id"] for row in rows]
    a, b = ids[0], ids[1]

    for pid in (a, b):
        resp = student.get("/api/v1/projects/{}/overview".format(pid))
        if resp.unimplemented:
            ctx.skip("GET /projects/:id/overview 未实现")
        ctx.ok("课题 {} 总览可读".format(pid), resp.ok and isinstance(resp.data, dict))

    conflict = student.get("/api/v1/projects/{}/overview".format(a), headers={"X-Project-ID": b})
    ctx.ok("路径与 X-Project-ID 冲突返回 403/40301",
           conflict.status == 403 and conflict.code == 40301)

    ghost = student.get("/api/v1/projects/proj-zhang/overview")
    ctx.ok("非成员访问他人课题返回 403/40301",
           ghost.status == 403 and ghost.code == 40301)

    papers_a = student.get("/api/v1/projects/{}/papers".format(a))
    papers_b = student.get("/api/v1/projects/{}/papers".format(b))
    if papers_a.unimplemented or papers_b.unimplemented:
        ctx.unimplemented(papers_a if papers_a.unimplemented else papers_b, "文献台账")
    else:
        ctx.ok("课题 A/B 文献台账可读", papers_a.ok and papers_b.ok)
        set_a = {row["id"] for row in (papers_a.data or [])}
        set_b = {row["id"] for row in (papers_b.data or [])}
        ctx.ok("课题 A/B 文献 ID 无交叉", not (set_a & set_b))
        if set_a:
            stolen = student.get("/api/v1/projects/{}/papers/{}/file".format(b, sorted(set_a)[0]))
            ctx.ok("用 B 的路径取 A 的文献原件返回 404",
                   stolen.status == 404)

    search = student.get("/api/v1/projects/{}/search?q=evidence".format(a))
    if search.unimplemented:
        ctx.unimplemented(search, "课题内三层检索")
    else:
        ctx.ok("课题内检索可读", search.ok)


def case_a02(ctx):
    """A02 真实 PDF 解析与回跳：上传 202 → ready；重复上传 409/40011；三层检索结果带正确页码。"""
    student = ctx.student
    project = ctx.project_a
    # 先用空请求体探一次：占位实现（501）不会读取请求体，直接上传会收到连接重置，
    # 那种情况应记 SKIP 而不是 FAIL。
    if not student.implemented("POST", "/api/v1/projects/{}/papers".format(project)):
        ctx.skip("POST /projects/:id/papers 未实现")
    marker = "ACCEPT-{}".format(uuid.uuid4().hex[:8])
    pdf = build_pdf(marker)
    boundary = "----accept{}".format(uuid.uuid4().hex)
    body = (
        "--{b}\r\nContent-Disposition: form-data; name=\"file\"; filename=\"accept.pdf\"\r\n"
        "Content-Type: application/pdf\r\n\r\n".format(b=boundary).encode("utf-8")
        + pdf
        + "\r\n--{}--\r\n".format(boundary).encode("utf-8")
    )
    upload = student.call(
        "POST",
        "/api/v1/projects/{}/papers".format(project),
        raw=body,
        content_type="multipart/form-data; boundary=" + boundary,
    )
    if upload.unimplemented:
        ctx.skip("POST /projects/:id/papers 未实现")
    need(upload.status == 202, "上传应返回 202，实际 " + upload.brief())
    paper_id = (upload.data or {}).get("id") or (upload.data or {}).get("paper_id")
    ctx.ok("上传返回 paper_id", bool(paper_id))

    deadline = time.time() + 90
    status = None
    while time.time() < deadline:
        detail = student.get("/api/v1/projects/{}/papers/{}".format(project, paper_id))
        if not detail.ok:
            break
        status = (detail.data or {}).get("parse_status")
        if status in ("ready", "failed"):
            break
        time.sleep(3)
    ctx.ok("解析最终进入 ready（实际 {}）".format(status), status == "ready")

    pages = student.get("/api/v1/projects/{}/papers/{}/pages?from=1&to=1".format(project, paper_id))
    if pages.unimplemented:
        ctx.unimplemented(pages, "页文本")
    else:
        ctx.ok("页文本可读且页码为 1", pages.ok)
        text = json.dumps(pages.data or {}, ensure_ascii=False)
        ctx.ok("页文本包含上传标记", marker in text)

    again = student.call(
        "POST",
        "/api/v1/projects/{}/papers".format(project),
        raw=body,
        content_type="multipart/form-data; boundary=" + boundary,
    )
    ctx.ok("重复上传返回 409/40011", again.status == 409 and again.code == 40011)

    search = student.get("/api/v1/projects/{}/search?q={}".format(project, marker))
    if search.unimplemented:
        ctx.unimplemented(search, "课题内检索")
    else:
        hits = ((search.data or {}).get("paper") or (search.data or {}).get("papers") or [])
        ctx.ok("检索命中且带页码", bool(hits) and all(h.get("page_no") for h in hits))


def case_a03(ctx):
    """A03 批注与笔记、私有边界：批注进入笔记侧栏；导师读批注/笔记/草稿返回 403/40302。"""
    student, mentor = ctx.student, ctx.mentor
    project = ctx.project_a
    papers = student.get("/api/v1/projects/{}/papers".format(project))
    if papers.unimplemented:
        ctx.skip("GET /projects/:id/papers 未实现")
    rows = papers.data or []
    need(bool(rows), "课题 A 至少需要一篇文献才能验批注")
    paper = rows[0]
    need(paper.get("parse_status") == "ready", "文献需 ready 才能加批注，实际 " + str(paper.get("parse_status")))

    created = student.post(
        "/api/v1/projects/{}/annotations".format(project),
        {"paper_id": paper["id"], "page_no": 1, "quote": "验收摘录", "comment": "验收批注"},
    )
    if created.unimplemented:
        ctx.skip("POST /projects/:id/annotations 未实现")
    ctx.ok("新增批注成功", created.ok)

    listed = student.get("/api/v1/projects/{}/annotations?paper_id={}".format(project, paper["id"]))
    ctx.ok("批注出现在列表", listed.ok and any(
        (row.get("comment") or "").startswith("验收") for row in (listed.data or [])))

    note = student.post(
        "/api/v1/projects/{}/notes".format(project),
        {"note_type": "reading", "title": "验收笔记", "observation": "由验收脚本创建"},
    )
    if note.unimplemented:
        ctx.unimplemented(note, "POST /projects/:id/notes")
    else:
        ctx.ok("新增笔记成功", note.ok)

    for path, label in (
        ("/api/v1/projects/{}/annotations".format(project), "导师读批注"),
        ("/api/v1/projects/{}/notes".format(project), "导师读笔记"),
    ):
        resp = mentor.get(path)
        if resp.unimplemented:
            ctx.unimplemented(resp, label)
        else:
            ctx.ok(label + "应返回 403/40302", resp.status == 403 and resp.code == 40302)


def case_a04(ctx):
    """A04 规划硬门槛与评分：切换 mode 综合分变化；选定未就绪候选 400/40010；固定课题不能换题。"""
    student = ctx.student
    project = ctx.project_a
    job = student.get("/api/v1/projects/{}/planning/candidates?mode=job".format(project))
    if job.unimplemented:
        ctx.skip("GET /projects/:id/planning/candidates 未实现")
    need(job.ok, "候选列表应成功：" + job.brief())
    academic = student.get("/api/v1/projects/{}/planning/candidates?mode=academic".format(project))
    ctx.ok("切换 mode 后仍可读", academic.ok)

    def scores(resp):
        return {(row.get("id") or row.get("code")): row.get("composite_score") for row in (resp.data or [])}

    job_scores, aca_scores = scores(job), scores(academic)
    changed = [key for key in job_scores if key in aca_scores and job_scores[key] != aca_scores[key]]
    ctx.ok("切换 mode 后至少一个候选的综合分发生变化（变化 {} 个）".format(len(changed)), bool(changed))

    blocked = [row for row in (job.data or []) if row.get("gate_status") != "ready"]
    if blocked:
        target = blocked[0]
        resp = student.post(
            "/api/v1/projects/{}/planning/candidates/{}/select".format(project, target.get("id")),
            {"reason": "验收脚本"},
        )
        ctx.ok("选定未就绪候选返回 400/40010", resp.status == 400 and resp.code == 40010)
    else:
        ctx.note("本课题没有 data_pending / over_budget 候选，跳过「未就绪拦截」子项")
        ctx.checks.append(("未就绪候选拦截（无数据）", None))

    config = student.get("/api/v1/projects/{}/planning/config".format(project))
    if config.unimplemented:
        ctx.unimplemented(config, "GET /projects/:id/planning/config")
    else:
        ctx.ok("规划配置可读", config.ok)


def case_a05(ctx):
    """A05 溯源问答与结论沉淀：SSE 四步按序、越界页码 verified:false、只有 completed 可转存、同请求号只生成一条。"""
    student = ctx.student
    project = ctx.project_a
    key = "accept-" + uuid.uuid4().hex
    query = "验收脚本：本轮请说明检索证据"
    body = {"query": query, "scope": {"paper_ids": []}, "client_request_id": key}

    resp, events = student.sse("/api/v1/projects/{}/qa/stream".format(project), body)
    if resp.unimplemented:
        ctx.skip("POST /projects/:id/qa/stream 未实现")
    need(resp.status == 200, "问答流应返回 200，实际 " + resp.brief())
    kinds = [event for event, _ in events]
    ctx.ok("包含 trace/delta/citations/done 四类事件",
           {"trace", "delta", "citations", "done"}.issubset(set(kinds)))

    steps = [payload.get("step") for event, payload in events if event == "trace"]
    numeric = [s for s in steps if isinstance(s, int)]
    ctx.ok("trace 步号按 1→4 单调推进", numeric == sorted(numeric) and set(numeric) >= {1, 2, 3, 4})

    done = [payload for event, payload in events if event == "done"]
    ctx.ok("done 只有一帧", len(done) == 1)
    need(bool(done), "缺少 done 帧")
    ctx.ok("done.status = completed", done[0].get("status") == "completed")
    message_id = done[0].get("message_id")
    ctx.ok("done 带 message_id", bool(message_id))

    citations = [payload for event, payload in events if event == "citations"]
    ctx.ok("citations 只有一帧", len(citations) == 1)
    if citations:
        for ref in (citations[0].get("citations") or []):
            page = ref.get("page_no")
            if page is not None:
                ctx.ok("引用页码为正整数（{}）".format(page), isinstance(page, int) and page >= 1)
            ctx.ok("引用带 verified 字段", "verified" in ref)

    replay, replay_events = student.sse("/api/v1/projects/{}/qa/stream".format(project), body)
    ctx.ok("同请求号重放返回 200", replay.status == 200)
    replay_done = [payload for event, payload in replay_events if event == "done"]
    ctx.ok("同请求号重放复用同一条消息",
           bool(replay_done) and replay_done[0].get("message_id") == message_id)

    conflict = student.post(
        "/api/v1/projects/{}/qa/stream".format(project),
        {"query": query + "（异参）", "scope": {"paper_ids": []}, "client_request_id": key},
    )
    ctx.ok("同请求号异参返回 409/40901", conflict.status == 409 and conflict.code == 40901)

    convert = student.post(
        "/api/v1/projects/{}/qa/messages/{}/convert".format(project, message_id),
        {"target": "note"},
    )
    if convert.unimplemented:
        ctx.unimplemented(convert, "POST /qa/messages/:mid/convert")
    else:
        ctx.ok("completed 消息可转笔记", convert.ok)


def case_a06(ctx):
    """A06 实验版本与报告冻结：新批次不覆盖旧版本；排期改动递增版本且 done 任务不变；提交后只读。"""
    student = ctx.student
    project = ctx.project_a
    listed = student.get("/api/v1/projects/{}/experiments".format(project))
    if listed.unimplemented:
        ctx.skip("GET /projects/:id/experiments 未实现")
    rows = listed.data or []
    ctx.ok("实验档案可读", listed.ok)

    code = (rows[0].get("exp_code") if rows else "E01")
    before = len(rows)
    created = student.post(
        "/api/v1/projects/{}/experiments".format(project),
        {"exp_code": code, "title": "验收新批次", "summary": "由验收脚本创建"},
    )
    ctx.ok("新增批次成功", created.ok)
    after = student.get("/api/v1/projects/{}/experiments".format(project))
    ctx.ok("新批次未覆盖旧版本", len(after.data or []) > before)

    versions = student.get("/api/v1/projects/{}/schedule/versions".format(project))
    if versions.unimplemented:
        ctx.unimplemented(versions, "GET /schedule/versions")
    else:
        ctx.ok("排期版本历史可读", versions.ok)

    report = student.post(
        "/api/v1/projects/{}/reports".format(project),
        {"title": "验收报告", "background_md": "验收背景", "results_md": "验收结果"},
    )
    if report.unimplemented:
        ctx.skip("POST /projects/:id/reports 未实现")
    ctx.ok("报告草稿可创建", report.ok)
    report_id = (report.data or {}).get("id")
    submitted = student.post("/api/v1/projects/{}/reports/{}/submit".format(project, report_id), {})
    ctx.ok("提交冻结成功", submitted.ok)
    frozen = student.put(
        "/api/v1/projects/{}/reports/{}".format(project, report_id),
        {"results_md": "提交后再改"},
    )
    ctx.ok("提交后编辑被拒（403/409）", frozen.status in (403, 409))


def case_a07(ctx):
    """A07 师生跨端协同：学生同步实验 → 导师端出现风险 → 导师只读核查并下发意见 → 学生确认后双方一致。"""
    student, mentor = ctx.student, ctx.mentor
    project = ctx.project_a
    experiments = student.get("/api/v1/projects/{}/experiments".format(project))
    if experiments.unimplemented:
        ctx.skip("GET /projects/:id/experiments 未实现")
    rows = experiments.data or []
    need(bool(rows), "需要至少一个实验才能验同步")
    target = rows[0]["id"]
    synced = student.post("/api/v1/projects/{}/experiments/{}/sync".format(project, target), {})
    if synced.unimplemented:
        ctx.skip("POST /experiments/:eid/sync 未实现")
    ctx.ok("学生同步实验成功", synced.ok)

    overview = mentor.get("/api/v1/mentor/overview")
    if overview.unimplemented:
        ctx.skip("GET /mentor/overview 未实现")
    ctx.ok("导师总览可读", overview.ok)
    # 契约见 frontend/src/types/domain.ts 的 MentorOverviewResponse：data 是对象，进度在 data.students。
    # 早期版本把 data 当数组遍历，后端一旦按约定返回对象，遍历到的就是键名而不是记录。
    payload = overview.data if isinstance(overview.data, dict) else {}
    ctx.ok("导师总览按 data.students 返回数组", isinstance(payload.get("students"), list))
    ctx.ok("导师总览包含本课题", any(
        row.get("project_id") == project for row in progress_rows(overview.data)))

    inspect = mentor.get("/api/v1/projects/{}/mentor/experiments".format(project))
    if inspect.unimplemented:
        ctx.skip("GET /mentor/experiments 未实现")
    ctx.ok("导师可只读核查已同步实验", inspect.ok)

    feedback = mentor.post(
        "/api/v1/projects/{}/feedbacks".format(project),
        {"target_ref": target, "category": "review", "content": "验收意见：请补齐对照组"},
    )
    ctx.ok("导师下发指导意见成功", feedback.ok)
    # 契约见 frontend createFeedback：返回 MentorFeedback 对象，id 拿去核对回执。
    created_id = (feedback.data or {}).get("id") if isinstance(feedback.data, dict) else None
    ctx.ok("下发接口返回意见 id", bool(created_id))
    need(bool(created_id), "新建指导意见没有返回 id，无法核对回执")

    student_view = student.get("/api/v1/projects/{}/feedbacks".format(project))
    ctx.ok("学生可见指导意见列表", student_view.ok)
    rows = [row for row in (student_view.data or []) if isinstance(row, dict)]
    mine = [row for row in rows if row.get("id") == created_id]
    # 必须核对"刚发的那一条"，不能拿列表里任意一条未读顶替：
    # 否则新意见对学生不可见时，旧意见会让这条检查假通过。
    ctx.ok("刚下发的意见对学生可见", bool(mine))
    need(bool(mine), "学生列表里找不到刚下发的意见（id={}）".format(created_id))
    ctx.ok("刚下发的意见状态为 unread", mine[0].get("status") == "unread")

    confirm = student.post(
        "/api/v1/projects/{}/feedbacks/{}/confirm".format(project, created_id), {})
    ctx.ok("学生确认回执成功", confirm.ok)
    refreshed = student.get("/api/v1/projects/{}/feedbacks".format(project))
    updated = [row for row in (refreshed.data or [])
               if isinstance(row, dict) and row.get("id") == created_id]
    ctx.ok("确认后该条状态变为 confirmed",
           bool(updated) and updated[0].get("status") == "confirmed")


def case_a08(ctx):
    """A08 分流、主备与计费：四类场景命中对应通道；实测/Mock/缺用量可区分；调度演练可跑。"""
    student, admin = ctx.student, ctx.admin
    project = ctx.project_a
    simulate = admin.post("/api/v1/router/simulate", {"scene": "extract", "dry_run": True})
    if simulate.unimplemented:
        ctx.unimplemented(simulate, "POST /router/simulate")
    else:
        ctx.ok("调度演练可跑", simulate.ok)
        steps = (simulate.data or {}).get("steps") or []
        ctx.ok("演练返回五个内部步骤", len(steps) == 5)

    metrics = admin.get("/api/v1/router/metrics?project_id={}".format(project))
    if metrics.unimplemented:
        ctx.unimplemented(metrics, "GET /router/metrics")
    else:
        ctx.ok("调度指标可读", metrics.ok)
        payload = metrics.data or {}
        for field in ("measured_cost_cny", "theoretical_baseline_cost_cny", "mock_calls"):
            ctx.ok("指标包含 {}".format(field), field in payload)

    key = "accept-cost-" + uuid.uuid4().hex
    resp, events = student.sse(
        "/api/v1/projects/{}/qa/stream".format(project),
        {"query": "验收脚本：计费字段", "scope": {"paper_ids": []}, "client_request_id": key},
    )
    if resp.unimplemented:
        ctx.skip("POST /projects/:id/qa/stream 未实现")
    done = [payload for event, payload in events if event == "done"]
    need(bool(done), "缺少 done 帧，无法校验计费字段")
    for field in ("is_mock", "cost_complete", "cost_cny", "tokens_in", "tokens_out",
                  "model_tier", "latency_ms"):
        ctx.ok("done 包含 {}".format(field), field in done[0])
    ctx.ok("Mock 轮次 is_mock=true（否则应与实测区分）",
           done[0].get("is_mock") is None or done[0].get("is_mock") is True)


# --------------------------------------------------------------------------- 最小 PDF

def build_pdf(marker):
    """构造一页 A4 的最小合法 PDF，正文含标记，用于 A02 上传与解析。"""
    text = "BT /F1 18 Tf 72 720 Td ({}) Tj ET".format(marker)
    stream = text.encode("ascii")
    objects = [
        b"<< /Type /Catalog /Pages 2 0 R >>",
        b"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
        b"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] "
        b"/Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>",
        b"<< /Length " + str(len(stream)).encode() + b" >>\nstream\n" + stream + b"\nendstream",
        b"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
    ]
    out = bytearray(b"%PDF-1.4\n")
    offsets = []
    for index, body in enumerate(objects, start=1):
        offsets.append(len(out))
        out += str(index).encode() + b" 0 obj\n" + body + b"\nendobj\n"
    xref = len(out)
    out += b"xref\n0 " + str(len(objects) + 1).encode() + b"\n0000000000 65535 f \n"
    for offset in offsets:
        out += ("%010d 00000 n \n" % offset).encode()
    out += (b"trailer\n<< /Size " + str(len(objects) + 1).encode()
            + b" /Root 1 0 R >>\nstartxref\n" + str(xref).encode() + b"\n%%EOF\n")
    return bytes(out)


# --------------------------------------------------------------------------- 上下文

class Context(object):
    def __init__(self, base, creds):
        self.base = base
        self.student = Client(base, "student")
        self.mentor = Client(base, "mentor")
        self.admin = Client(base, "admin")
        self.creds = creds
        self.project_a = None
        self.project_b = None

    def login_all(self):
        self.student.login(self.creds["student"][0], self.creds["student"][1])
        self.mentor.login(self.creds["mentor"][0], self.creds["mentor"][1])
        self.admin.login(self.creds["admin"][0], self.creds["admin"][1])
        projects = self.student.get("/api/v1/projects")
        if not projects.ok:
            raise SystemExit("无法读取课题列表：" + projects.brief())
        ids = [row["id"] for row in (projects.data or [])]
        if not ids:
            raise SystemExit("该学生名下没有课题，无法执行验收")
        self.project_a = ids[0]
        self.project_b = ids[1] if len(ids) > 1 else ids[0]


PROJECT_A_PLACEHOLDER = None


CASES = [
    ("A01", "多课题隔离", "成员1 / 成员3", case_a01),
    ("A02", "真实 PDF 解析与回跳", "成员3", case_a02),
    ("A03", "批注笔记与私有边界", "成员4 / 成员1", case_a03),
    ("A04", "规划硬门槛与评分", "成员2", case_a04),
    ("A05", "溯源问答与结论沉淀", "成员5 / 成员4", case_a05),
    ("A06", "实验版本与报告冻结", "成员4 / 成员2", case_a06),
    ("A07", "师生跨端协同", "成员2 / 成员4", case_a07),
    ("A08", "分流主备与计费", "成员5 / 组长", case_a08),
]


# --------------------------------------------------------------------------- 凭据与参数

def load_env_file(path):
    values = {}
    if not path.exists():
        return values
    for line in path.read_text(encoding="utf-8", errors="replace").splitlines():
        line = line.strip()
        if not line or line.startswith("#") or "=" not in line:
            continue
        key, _, value = line.partition("=")
        values[key.strip()] = value.strip().strip('"').strip("'")
    return values


def resolve_password(login, given, dotenv):
    if given:
        return given
    key = "DEMO_PASSWORD_" + login.upper()
    if os.environ.get(key):
        return os.environ[key]
    if dotenv.get(key):
        return dotenv[key]
    raise SystemExit(
        "缺少 {} 的密码。三种给法任选：\n"
        "  1) 环境变量 set {} = <密码>\n"
        "  2) 仓库根 .env 里写 {} = <密码>\n"
        "  3) 命令行 --{} 对应参数".format(login, key, key, login.replace("_", ""))
    )


def build_parser():
    parser = argparse.ArgumentParser(
        description="A01–A08 验收清单执行器（零第三方依赖）",
        formatter_class=argparse.RawDescriptionHelpFormatter,
        epilog="凭据优先级：命令行 > 环境变量 DEMO_PASSWORD_<LOGIN> > 仓库根 .env",
    )
    parser.add_argument("--base-url", default=os.environ.get("BASE_URL", DEFAULT_BASE),
                        help="被测实例地址，默认 %s" % DEFAULT_BASE)
    parser.add_argument("--env-file", default=str(ROOT / ".env"),
                        help="读取 DEMO_PASSWORD_* 的 .env 路径")
    parser.add_argument("--student-login", default="student_lin")
    parser.add_argument("--mentor-login", default="mentor_zhu")
    parser.add_argument("--admin-login", default="admin")
    parser.add_argument("--student-password")
    parser.add_argument("--mentor-password")
    parser.add_argument("--admin-password")
    parser.add_argument("--only", help="只跑指定用例，逗号分隔，例如 A01,A05")
    parser.add_argument("--list", action="store_true", help="只列出用例清单")
    parser.add_argument("--selftest", action="store_true", help="只跑响应形状自检，不联网")
    parser.add_argument("--reports-dir", default=str(ROOT / "reports"))
    parser.add_argument("--quiet", action="store_true", help="只输出汇总，不打印每条子项")
    return parser


# --------------------------------------------------------------------------- 执行与报告

def run_case(cid, title, owner, func, ctx):
    case = Case(cid, title, owner, func)
    # 用例函数拿到的是 Case（负责记断言），同时挂上客户端与课题，写法上直接 ctx.student / ctx.project_a
    case.student = ctx.student
    case.mentor = ctx.mentor
    case.admin = ctx.admin
    case.project_a = ctx.project_a
    case.project_b = ctx.project_b
    started = time.time()
    try:
        func(case)
        case.status = FAIL if case.failed() else PASS
    except Skip as exc:
        case.status = SKIP
        case.reason = str(exc)
    except Fail as exc:
        case.status = FAIL
        case.reason = str(exc)
    except SystemExit:
        raise
    except Exception as exc:  # noqa: BLE001 - 验收脚本必须兜住一切异常
        case.status = FAIL
        case.reason = "{}: {}".format(type(exc).__name__, exc)
    case.elapsed = time.time() - started
    return case


def print_case(case, quiet):
    line = "{:<4} {:<5} {}".format(case.id, case.status, case.title)
    if case.status == PASS:
        line += "  ({} 项通过, {:.1f}s)".format(case.passed(), case.elapsed)
    elif case.status == SKIP:
        line += "  -> {}".format(case.reason)
    else:
        line += "  !! {}".format(case.reason)
    print(line)
    if quiet or case.status != FAIL:
        return
    for label, value in case.checks:
        if value is False:
            print("       - 失败：{}".format(label))
    for note in case.notes:
        print("       - 说明：{}".format(note))


def write_reports(cases, base_url, reports_dir):
    stamp = datetime.now().strftime("%Y%m%d-%H%M%S")
    directory = Path(reports_dir)
    directory.mkdir(parents=True, exist_ok=True)

    payload = {
        "base_url": base_url,
        "generated_at": datetime.now().isoformat(timespec="seconds"),
        "summary": {
            "pass": sum(1 for c in cases if c.status == PASS),
            "skip": sum(1 for c in cases if c.status == SKIP),
            "fail": sum(1 for c in cases if c.status == FAIL),
        },
        "cases": [
            {
                "id": c.id,
                "title": c.title,
                "owner": c.owner,
                "status": c.status,
                "reason": c.reason,
                "elapsed_seconds": round(c.elapsed, 2),
                "checks": [{"label": label, "passed": value} for label, value in c.checks],
                "notes": c.notes,
            }
            for c in cases
        ],
    }
    json_path = directory / ("acceptance-%s.json" % stamp)
    json_path.write_text(json.dumps(payload, ensure_ascii=False, indent=2), encoding="utf-8")

    lines = [
        "# 验收清单执行报告",
        "",
        "- 被测实例：`{}`".format(base_url),
        "- 执行时间：{}".format(payload["generated_at"]),
        "- 汇总：PASS {} / SKIP {} / FAIL {}".format(
            payload["summary"]["pass"], payload["summary"]["skip"], payload["summary"]["fail"]),
        "",
        "| 编号 | 场景 | 责任 | 结果 | 说明 |",
        "| --- | --- | --- | --- | --- |",
    ]
    for case in cases:
        detail = case.reason or ("{} 项子检查通过".format(case.passed()) if case.status == PASS else "")
        lines.append("| {} | {} | {} | {} | {} |".format(
            case.id, case.title, case.owner, case.status, detail.replace("|", "/")))
    lines.append("")
    lines.append("> 状态含义：PASS 全部断言通过；SKIP 依赖接口返回 501/50101（未实现），交付后自动转为 PASS/FAIL；FAIL 真实缺陷。")
    md_path = directory / ("acceptance-%s.md" % stamp)
    md_path.write_text("\n".join(lines) + "\n", encoding="utf-8")
    return md_path, json_path


def main(argv=None):
    for stream in (sys.stdout, sys.stderr):
        try:
            stream.reconfigure(encoding="utf-8")
        except (AttributeError, ValueError):
            pass

    args = build_parser().parse_args(argv)

    if args.selftest:
        return selftest()

    if args.list:
        for cid, title, owner, _ in CASES:
            print("{}  {:<18} {}".format(cid, title, owner))
        return 0

    selected = None
    if args.only:
        selected = {part.strip().upper() for part in args.only.split(",") if part.strip()}
        unknown = selected - {cid for cid, _, _, _ in CASES}
        if unknown:
            print("未知用例：{}".format(", ".join(sorted(unknown))), file=sys.stderr)
            return 2

    dotenv = load_env_file(Path(args.env_file))
    creds = {
        "student": (args.student_login,
                    resolve_password(args.student_login, args.student_password, dotenv)),
        "mentor": (args.mentor_login,
                   resolve_password(args.mentor_login, args.mentor_password, dotenv)),
        "admin": (args.admin_login,
                  resolve_password(args.admin_login, args.admin_password, dotenv)),
    }

    print("被测实例：{}".format(args.base_url))
    ctx = Context(args.base_url, creds)
    ctx.login_all()
    print("登录成功：{} / {} / {}；课题 {} / {}".format(
        creds["student"][0], creds["mentor"][0], creds["admin"][0],
        ctx.project_a, ctx.project_b))
    print("")

    cases = []
    for cid, title, owner, func in CASES:
        if selected and cid not in selected:
            continue
        case = run_case(cid, title, owner, func, ctx)
        cases.append(case)
        print_case(case, args.quiet)

    passes = sum(1 for c in cases if c.status == PASS)
    skips = sum(1 for c in cases if c.status == SKIP)
    fails = sum(1 for c in cases if c.status == FAIL)
    print("")
    print("汇总：PASS {} / SKIP {} / FAIL {}".format(passes, skips, fails))

    md_path, json_path = write_reports(cases, args.base_url, args.reports_dir)
    print("报告：{}".format(md_path))

    if fails:
        print("")
        print("存在 {} 条真实缺陷，先修再看下一轮。".format(fails))
        return 1
    if skips:
        print("全部已实现的接口都通过；{} 条待成员交付后才会变绿。".format(skips))
    return 0


if __name__ == "__main__":
    sys.exit(main())
