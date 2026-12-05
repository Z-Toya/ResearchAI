import { HttpResponse, http } from 'msw';
import { parseCitationSegments } from '@/components/common/CitationText';
import type { ProjectSeed } from '@/mocks/fixtures/projectA';
import { getMockDb, recomputeProjectStats } from '@/mocks/state';
import { computeNextExperimentVersion } from '@/services/m4CrossModule';
import { API_ERROR_CODES } from '@/types/api';
import type {
  CandidateTopic,
  CitationRef,
  ExperimentItem,
  MentorMode,
  PlanStageItem,
  PlanWeightMode,
  StageFileItem,
  StageReport,
} from '@/types/domain';
import { fail, ok, resolveProjectOrError } from './common';

function hydrateMockReport(project: ProjectSeed, report: StageReport): StageReport {
  const texts = [report.background_md, report.results_md, report.next_plan_md];
  const citations: CitationRef[] = [];
  const seen = new Set<string>();
  const paperIds = new Set<string>(report.bound_paper_ids ?? []);
  const expVersions = new Set<string>(report.bound_exp_versions ?? []);

  for (const text of texts) {
    for (const seg of parseCitationSegments(text)) {
      if (seg.type !== 'citation') continue;
      const { anchor } = seg;
      const key = `${anchor.kind}:${anchor.target_id}:${anchor.locator ?? ''}`;
      if (seen.has(key)) continue;
      seen.add(key);

      if (anchor.kind === 'paper') {
        const pageNo = Number(anchor.locator ?? '0');
        const paper = project.papers.find((p) => p.id === anchor.target_id);
        const removed = !paper || paper.parse_status === 'deleted' || paper.parse_status === 'deleting';
        const validPage =
          Boolean(paper) &&
          !removed &&
          paper!.parse_status === 'ready' &&
          pageNo > 0 &&
          pageNo <= (paper!.page_count ?? 99);
        if (validPage && paper) {
          paperIds.add(paper.id);
        }
        citations.push({
          kind: 'paper',
          target_id: anchor.target_id,
          label: anchor.label,
          page_no: pageNo > 0 ? pageNo : undefined,
          excerpt: removed
            ? '来源已移除'
            : (project.paper_pages[anchor.target_id]?.find((pg) => pg.page_no === pageNo)?.content.slice(0, 72) ??
              paper?.focus ??
              ''),
          verified: validPage,
          source_removed: removed || undefined,
        });
      } else if (anchor.kind === 'experiment') {
        const exp = project.experiments.find(
          (e) =>
            (e.id === anchor.target_id || e.exp_code === anchor.target_id) &&
            (!anchor.locator || e.version_tag === anchor.locator),
        );
        if (exp) {
          expVersions.add(`${exp.exp_code} ${exp.version_tag}`);
        }
        citations.push({
          kind: 'experiment',
          target_id: exp?.id ?? anchor.target_id,
          label: anchor.label,
          version_tag: exp?.version_tag ?? anchor.locator,
          excerpt: exp?.summary ?? '',
          verified: Boolean(exp),
        });
      } else {
        const note = project.notes.find((n) => n.id === anchor.target_id);
        citations.push({
          kind: 'note',
          target_id: anchor.target_id,
          label: anchor.label,
          excerpt: note?.observation.slice(0, 72) ?? '',
          verified: Boolean(note),
        });
      }
    }
  }

  const boundPaperIds = Array.from(paperIds);
  const boundPaperLabels = boundPaperIds.map((pid) => {
    const p = project.papers.find((item) => item.id === pid);
    if (!p || p.parse_status === 'deleted' || p.parse_status === 'deleting') {
      return `${p?.code ?? pid}（来源已移除）`;
    }
    return p.code;
  });

  const boundExpVersions = Array.from(expVersions);
  const unsynced = project.experiments
    .filter((e) => {
      const tag = `${e.exp_code} ${e.version_tag}`;
      return (boundExpVersions.length === 0 || boundExpVersions.includes(tag)) && !e.synced_to_mentor;
    })
    .map((e) => `${e.exp_code} ${e.version_tag}`);

  return {
    ...report,
    bound_paper_ids: boundPaperIds,
    bound_paper_labels: boundPaperLabels,
    bound_exp_versions: boundExpVersions,
    pending_exp_note:
      unsynced.length > 0
        ? `关联实验 ${unsynced.join('、')} 尚未同步至导师端（提交报告不会自动同步实验记录）`
        : report.pending_exp_note,
    citations,
  };
}

function normalizeUniqueStrings(list: string[] | undefined): string[] {
  if (!list) return [];
  const out: string[] = [];
  const seen = new Set<string>();
  for (const raw of list) {
    const trimmed = raw.trim();
    if (!trimmed || seen.has(trimmed)) continue;
    seen.add(trimmed);
    out.push(trimmed);
  }
  return out;
}

function matchesMockExpectedDraft(
  current: StageReport,
  expected: {
    expected_stage_id?: string;
    expected_title?: string;
    expected_background_md?: string;
    expected_results_md?: string;
    expected_next_plan_md?: string;
    expected_bound_paper_ids?: string[];
    expected_bound_exp_versions?: string[];
  },
): boolean {
  if (expected.expected_stage_id !== undefined && expected.expected_stage_id !== (current.stage_id ?? '')) {
    return false;
  }
  if (expected.expected_title !== undefined && expected.expected_title !== current.title) {
    return false;
  }
  if (
    expected.expected_background_md !== undefined &&
    expected.expected_background_md !== current.background_md
  ) {
    return false;
  }
  if (
    expected.expected_results_md !== undefined &&
    expected.expected_results_md !== current.results_md
  ) {
    return false;
  }
  if (
    expected.expected_next_plan_md !== undefined &&
    expected.expected_next_plan_md !== current.next_plan_md
  ) {
    return false;
  }
  if (expected.expected_bound_paper_ids !== undefined) {
    const actualPapers = normalizeUniqueStrings(current.bound_paper_ids);
    const wantPapers = normalizeUniqueStrings(expected.expected_bound_paper_ids);
    if (
      actualPapers.length !== wantPapers.length ||
      actualPapers.some((v, idx) => v !== wantPapers[idx])
    ) {
      return false;
    }
  }
  if (expected.expected_bound_exp_versions !== undefined) {
    const actualExps = normalizeUniqueStrings(current.bound_exp_versions);
    const wantExps = normalizeUniqueStrings(expected.expected_bound_exp_versions);
    if (
      actualExps.length !== wantExps.length ||
      actualExps.some((v, idx) => v !== wantExps[idx])
    ) {
      return false;
    }
  }
  return true;
}

function computeCompositeScore(
  meaning: number,
  innovation: number,
  feasibility: number | null,
  mode: PlanWeightMode,
): number | null {
  if (feasibility === null) return null;
  const raw =
    mode === 'job'
      ? 0.25 * meaning + 0.25 * innovation + 0.5 * feasibility
      : 0.35 * meaning + 0.4 * innovation + 0.25 * feasibility;
  return Number(raw.toFixed(2));
}

// 阶段成果文件的内存存储，键为「课题 ID:阶段 ID」
const mockStageFiles = new Map<string, StageFileItem[]>();

export const planningAndExecHandlers = [
  http.get('/api/v1/projects/:id/planning/config', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    return ok(resolved.project.planning_config);
  }),

  http.put('/api/v1/projects/:id/planning/config', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const body = (await request.json()) as Partial<{ mentor_mode: MentorMode; weekly_hours: number; career_goal: string }>;
    Object.assign(resolved.project.planning_config, body);
    if (body.mentor_mode) {
      resolved.project.overview.mentor_mode = body.mentor_mode;
    }
    if (body.career_goal) {
      resolved.project.overview.career_goal = body.career_goal;
    }
    return ok(resolved.project.planning_config);
  }),

  http.get('/api/v1/projects/:id/planning/candidates', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const url = new URL(request.url);
    const mode = (url.searchParams.get('mode') === 'academic' ? 'academic' : 'job') as PlanWeightMode;

    const list: CandidateTopic[] = resolved.project.candidates.map((c) => {
      const composite = c.selectable
        ? computeCompositeScore(c.score_meaning, c.score_innovation, c.score_feasibility, mode)
        : null;
      return {
        id: c.id,
        code: c.code,
        title: c.title,
        source_tag: c.source_tag,
        reason: c.reason,
        gate_status: c.gate_status,
        gate_reason: c.gate_reason,
        selectable: c.selectable,
        score_meaning: c.score_meaning,
        score_innovation: c.score_innovation,
        score_feasibility: c.score_feasibility,
        composite_score: composite,
        is_selected: c.is_selected,
      };
    });

    list.sort((a, b) => (b.composite_score ?? -1) - (a.composite_score ?? -1));
    return ok(list);
  }),

  http.post('/api/v1/projects/:id/planning/candidates', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const body = (await request.json()) as { title: string; source_tag?: string; reason?: string };
    const code = `候选 0${resolved.project.candidates.length + 1}`;
    const candidate = {
      id: `c-${Date.now().toString(36)}`,
      code,
      title: body.title,
      source_tag: body.source_tag || '多篇文献对比衍生',
      reason: body.reason || '基于当前文献条件差异生成，待评估后纳入主线。',
      gate_status: 'ready' as const,
      selectable: true,
      score_meaning: 4.4,
      score_innovation: 4.3,
      score_feasibility: 4.5,
      composite_score: 4.43,
      study_fit: 4.4,
      job_fit: 4.5,
      is_selected: false,
    };
    resolved.project.candidates.push(candidate);
    return ok(candidate, 201);
  }),

  http.post('/api/v1/projects/:id/planning/candidates/:cid/select', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const project = resolved.project;
    const candidate = project.candidates.find((c) => c.id === params.cid);
    if (!candidate) return fail(404, API_ERROR_CODES.NOT_FOUND, '候选不存在');

    if (!candidate.selectable || candidate.gate_status !== 'ready') {
      return fail(400, API_ERROR_CODES.PLANNING_NOT_READY, '该候选尚未满足前置条件，不能选定');
    }

    const body = (await request.json().catch(() => ({}))) as { sub_question?: string };
    if (project.planning_config.mentor_mode === 'fixed') {
      if (body.sub_question?.trim()) {
        project.overview.research_question = body.sub_question.trim();
      }
      return ok({
        selected_candidate_id: candidate.id,
        research_question: project.overview.research_question,
      });
    }

    for (const c of project.candidates) {
      c.is_selected = c.id === candidate.id;
    }
    project.overview.research_question = body.sub_question?.trim() || candidate.title;
    return ok({
      selected_candidate_id: candidate.id,
      research_question: project.overview.research_question,
    });
  }),

  http.post('/api/v1/projects/:id/planning/stages/generate', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    return ok(resolved.project.stage_drafts);
  }),

  http.post('/api/v1/projects/:id/planning/stages/confirm', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const project = resolved.project;
    const nextNum = project.plan_versions.length + 1;
    const versionTag = `v${nextNum}.0`;
    project.schedule_version = versionTag;
    project.plan_versions.unshift({
      id: `pv-${Date.now().toString(36)}`,
      version_tag: versionTag,
      change_summary: '由科研规划阶段草案确认并同步至进度排期',
      created_at: '刚刚',
      snapshot_tasks: project.stages.map((s) => ({
        task_code: s.task_code,
        title: s.title,
        status: s.status,
      })),
    });
    return ok({ version_tag: versionTag, count: project.stages.length });
  }),

  http.get('/api/v1/projects/:id/schedule', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    return ok({
      project_id: resolved.project.overview.id,
      current_version: resolved.project.schedule_version,
      stages: resolved.project.stages,
    });
  }),

  http.put('/api/v1/projects/:id/schedule', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const project = resolved.project;
    const body = (await request.json()) as {
      base_version: string;
      change_summary: string;
      stages: PlanStageItem[];
    };

    if (body.base_version !== project.schedule_version) {
      return fail(409, API_ERROR_CODES.CONFLICT, '计划已被更新，请刷新后再改');
    }

    // Preserve done tasks immutably
    const doneTasksMap = new Map(
      project.stages.filter((s) => s.status === 'done').map((s) => [s.id, s]),
    );
    const nextVersionNum = Number(project.schedule_version.replace(/[^0-9.]/g, '') || '1') + 1;
    const nextVersion = `v${Math.floor(nextVersionNum)}.0`;

    const nextStages = body.stages.map((s) => {
      const locked = doneTasksMap.get(s.id);
      if (locked) {
        return { ...locked, plan_version: nextVersion };
      }
      return { ...s, plan_version: nextVersion };
    });

    project.schedule_version = nextVersion;
    project.stages = nextStages;
    project.plan_versions.unshift({
      id: `pv-${Date.now().toString(36)}`,
      version_tag: nextVersion,
      change_summary: body.change_summary || '调整阶段任务排期',
      created_at: '刚刚',
      snapshot_tasks: nextStages.map((s) => ({
        task_code: s.task_code,
        title: s.title,
        status: s.status,
      })),
    });

    return ok({
      project_id: project.overview.id,
      current_version: project.schedule_version,
      stages: project.stages,
    });
  }),

  http.get('/api/v1/projects/:id/schedule/versions', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    return ok(resolved.project.plan_versions);
  }),

  // 阶段文件归档：按「课题:阶段」在内存中保存，与真实接口的行为保持一致
  http.get('/api/v1/projects/:id/schedule/stages/:sid/files', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    if (!resolved.project.stages.some((s) => s.id === params.sid)) {
      return fail(404, API_ERROR_CODES.NOT_FOUND, '找不到已授权的资源');
    }
    return ok(mockStageFiles.get(`${params.id}:${params.sid}`) ?? []);
  }),

  http.post('/api/v1/projects/:id/schedule/stages/:sid/files', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const stage = resolved.project.stages.find((s) => s.id === params.sid);
    if (!stage) {
      return fail(404, API_ERROR_CODES.NOT_FOUND, '找不到已授权的资源');
    }
    const form = await request.formData();
    const file = form.get('file');
    if (!(file instanceof File)) {
      return fail(400, API_ERROR_CODES.BAD_REQUEST, '请选择不超过 32MB 的成果文件');
    }
    const record = {
      id: `sf-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 6)}`,
      project_id: resolved.project.overview.id,
      stage_id: stage.id,
      file_name: file.name,
      size_bytes: file.size,
      mime_type: file.type,
      note: String(form.get('note') ?? ''),
      uploaded_by: 'student_lin',
      created_at: new Date().toISOString(),
    };
    const key = `${params.id}:${params.sid}`;
    mockStageFiles.set(key, [...(mockStageFiles.get(key) ?? []), record]);
    return HttpResponse.json(
      { code: 0, message: 'ok', trace_id: 'mock', data: record },
      { status: 201 },
    );
  }),

  http.delete('/api/v1/projects/:id/schedule/stages/:sid/files/:fid', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const key = `${params.id}:${params.sid}`;
    const list = mockStageFiles.get(key) ?? [];
    if (!list.some((f) => f.id === params.fid)) {
      return fail(404, API_ERROR_CODES.NOT_FOUND, '找不到已授权的资源');
    }
    mockStageFiles.set(key, list.filter((f) => f.id !== params.fid));
    return new HttpResponse(null, { status: 204 });
  }),

  http.get('/api/v1/projects/:id/experiments', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    return ok(resolved.project.experiments);
  }),

  http.post('/api/v1/projects/:id/experiments', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const project = resolved.project;
    const body = (await request.json()) as {
      exp_code: string;
      title: string;
      env_params: string;
      dataset_version: string;
      summary: string;
      design_alert?: string;
      metrics: ExperimentItem['metrics'];
    };

    const existingVersions = project.experiments.filter((e) => e.exp_code === body.exp_code);
    const versionTag = computeNextExperimentVersion(existingVersions.map((e) => e.version_tag));
    const id = `exp-${body.exp_code.toLowerCase()}-${versionTag.replace('.', '')}-${Date.now().toString(36)}`;

    const exp: ExperimentItem = {
      id,
      project_id: project.overview.id,
      exp_code: body.exp_code,
      version_tag: versionTag,
      title: body.title,
      env_params: body.env_params,
      dataset_version: body.dataset_version,
      dataset_verified: Boolean(body.dataset_version?.trim()),
      summary: body.summary,
      design_alert: body.design_alert,
      synced_to_mentor: false,
      created_at: `版本 ${versionTag}`,
      metrics: (body.metrics || []).map((m, idx) => ({
        ...m,
        id: `m-${id}-${idx}`,
      })),
    };
    project.experiments.push(exp);
    recomputeProjectStats(project);
    return ok(exp, 201);
  }),

  http.get('/api/v1/projects/:id/experiments/:eid', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const exp = resolved.project.experiments.find((e) => e.id === params.eid);
    if (!exp) return fail(404, API_ERROR_CODES.NOT_FOUND, '实验版本不存在');
    return ok(exp);
  }),

  http.post('/api/v1/projects/:id/experiments/:eid/sync', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const exp = resolved.project.experiments.find((e) => e.id === params.eid);
    if (!exp) return fail(404, API_ERROR_CODES.NOT_FOUND, '实验版本不存在');
    if (!exp.synced_to_mentor) {
      exp.synced_to_mentor = true;
      exp.synced_at = '刚刚';
    }
    return ok(exp);
  }),

  http.get('/api/v1/projects/:id/reports', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    return ok(resolved.project.reports.map((r) => hydrateMockReport(resolved.project, r)));
  }),

  http.post('/api/v1/projects/:id/reports', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const project = resolved.project;
    const body = (await request.json()) as {
      title?: string;
      background_md?: string;
      results_md?: string;
      next_plan_md?: string;
      bound_paper_ids?: string[];
      bound_exp_versions?: string[];
    };
    const title = (body.title ?? '').trim();
    if (!title) {
      return fail(400, API_ERROR_CODES.BAD_REQUEST, '报告标题不能为空');
    }
    const baseReport: StageReport = {
      id: `rep-${Date.now().toString(36)}`,
      project_id: project.overview.id,
      title,
      background_md: body.background_md ?? '',
      results_md: body.results_md ?? '',
      next_plan_md: body.next_plan_md ?? '',
      bound_paper_ids: body.bound_paper_ids ?? [],
      bound_paper_labels: [],
      bound_exp_versions: body.bound_exp_versions ?? [],
      review_status: 'draft',
      citations: [],
    };
    const hydrated = hydrateMockReport(project, baseReport);
    project.reports.unshift(hydrated);
    return ok(hydrated, 201);
  }),

  http.post('/api/v1/projects/:id/reports/generate', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const project = resolved.project;
    const body = (await request.json().catch(() => ({}))) as {
      paper_ids?: string[];
      experiment_ids?: string[];
    };

    const readyPapers = project.papers.filter((p) => p.parse_status === 'ready');
    const selectedPapers =
      body.paper_ids && body.paper_ids.length > 0
        ? readyPapers.filter((p) => body.paper_ids!.includes(p.id))
        : readyPapers.slice(0, 3);

    const selectedExps =
      body.experiment_ids && body.experiment_ids.length > 0
        ? project.experiments.filter((e) => body.experiment_ids!.includes(e.id))
        : project.experiments;

    const paperAnchorParts = selectedPapers.map((p) => {
      const firstPage = project.paper_pages[p.id]?.[0]?.page_no ?? 1;
      return `${p.code} 关注「${p.focus}」 [[paper:${p.id}:${firstPage}|${p.code} p.${firstPage}]]`;
    });

    const expRefs = selectedExps.map((e) => `${e.exp_code} ${e.version_tag}`);
    const expAnchorParts = selectedExps.map(
      (e) =>
        `完成 ${e.title}（${e.dataset_version || '标准评测集'}），${e.summary || '已记录对照指标'} [[exp:${e.id}:${e.version_tag}|实验 ${e.exp_code} ${e.version_tag}]]。`,
    );

    const baseReport: StageReport = {
      id: `rep-${Date.now().toString(36)}`,
      project_id: project.overview.id,
      title: `${project.overview.name}阶段研究报告草稿`,
      background_md: `围绕课题核心研究问题「${project.overview.research_question}」开展文献调研与基线对比。${
        paperAnchorParts.length > 0 ? ` ${paperAnchorParts.join('；')}。` : ''
      }`,
      results_md:
        expAnchorParts.length > 0
          ? expAnchorParts.join(' ')
          : '当前所选范围暂无已归档实验版本，待完成基线复现后补充定量对比指标。',
      next_plan_md: '下一阶段将补齐单变量消融实验与统计显著性检验，并更新阶段文档。',
      bound_paper_ids: selectedPapers.map((p) => p.id),
      bound_paper_labels: selectedPapers.map((p) => p.code),
      bound_exp_versions: expRefs,
      review_status: 'draft',
      citations: [],
    };
    const hydrated = hydrateMockReport(project, baseReport);
    project.reports.unshift(hydrated);
    return ok(hydrated, 201);
  }),

  http.put('/api/v1/projects/:id/reports/:rid', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const idx = resolved.project.reports.findIndex((r) => r.id === params.rid);
    if (idx === -1) return fail(404, API_ERROR_CODES.NOT_FOUND, '报告不存在');
    const current = hydrateMockReport(resolved.project, resolved.project.reports[idx]!);
    if (current.review_status !== 'draft') {
      return fail(409, API_ERROR_CODES.CONFLICT, '已提交的报告处于冻结只读状态');
    }
    const body = (await request.json()) as Partial<StageReport> & {
      expected_stage_id?: string;
      expected_title?: string;
      expected_background_md?: string;
      expected_results_md?: string;
      expected_next_plan_md?: string;
      expected_bound_paper_ids?: string[];
      expected_bound_exp_versions?: string[];
    };
    if (!matchesMockExpectedDraft(current, body)) {
      return fail(
        409,
        API_ERROR_CODES.CONFLICT,
        '报告草稿已被其他窗口更新，请刷新核对最新内容后再保存',
      );
    }
    const nextDraft: StageReport = {
      ...current,
      ...(body.stage_id !== undefined ? { stage_id: body.stage_id } : {}),
      ...(body.title !== undefined ? { title: body.title.trim() } : {}),
      ...(body.background_md !== undefined ? { background_md: body.background_md } : {}),
      ...(body.results_md !== undefined ? { results_md: body.results_md } : {}),
      ...(body.next_plan_md !== undefined ? { next_plan_md: body.next_plan_md } : {}),
      ...(body.bound_paper_ids !== undefined ? { bound_paper_ids: body.bound_paper_ids } : {}),
      ...(body.bound_exp_versions !== undefined
        ? { bound_exp_versions: body.bound_exp_versions }
        : {}),
    };
    const updated = hydrateMockReport(resolved.project, nextDraft);
    resolved.project.reports[idx] = updated;
    return ok(updated);
  }),

  http.post('/api/v1/projects/:id/reports/:rid/submit', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const idx = resolved.project.reports.findIndex((r) => r.id === params.rid);
    if (idx === -1) return fail(404, API_ERROR_CODES.NOT_FOUND, '报告不存在');
    const current = hydrateMockReport(resolved.project, resolved.project.reports[idx]!);
    const body = (await request.json().catch(() => ({}))) as {
      expected_stage_id?: string;
      expected_title?: string;
      expected_background_md?: string;
      expected_results_md?: string;
      expected_next_plan_md?: string;
      expected_bound_paper_ids?: string[];
      expected_bound_exp_versions?: string[];
    };
    if (!matchesMockExpectedDraft(current, body)) {
      return fail(
        409,
        API_ERROR_CODES.CONFLICT,
        '报告草稿已被其他窗口更新，请刷新核对最新内容后再提交',
      );
    }
    const nextReport: StageReport =
      current.review_status === 'draft'
        ? { ...current, review_status: 'submitted', submitted_at: '刚刚' }
        : current;
    const hydrated = hydrateMockReport(resolved.project, nextReport);
    resolved.project.reports[idx] = hydrated;
    return ok(hydrated);
  }),

  http.get('/api/v1/projects/:id/recommendations', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    return ok(resolved.project.recommendations);
  }),

  http.post('/api/v1/projects/:id/recommendations/:rid/adopt', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const project = resolved.project;
    const rec = project.recommendations.find((r) => r.id === params.rid);
    if (!rec) return fail(404, API_ERROR_CODES.NOT_FOUND, '推荐条目不存在');

    const db = getMockDb();
    const sourceKey = `rec:${project.overview.id}:${rec.id}`;
    if (!rec.adopted && !db.converted_sources.has(sourceKey)) {
      db.converted_sources.add(sourceKey);
      rec.adopted = true;
      rec.adopted_at = '刚刚';

      if (rec.adopt_target === 'literature') {
        const letter = String.fromCharCode(65 + project.papers.length);
        project.papers.push({
          id: `p-rec-${rec.id}`,
          code: `论文${letter}`,
          title: rec.title,
          authors: '推荐加入（待上传原件）',
          year: rec.pub_date.slice(0, 4) || '2026',
          venue: rec.source_venue,
          category: '推荐拓展',
          parse_status: 'pending',
          page_count: null,
          has_file: false,
          dataset_info: '待上传 PDF 原件',
          compute_info: '待确认',
          focus: rec.reason,
          limitation: '待解析',
        });
      } else if (rec.adopt_target === 'schedule') {
        project.stages.push({
          id: `st-rec-${rec.id}`,
          project_id: project.overview.id,
          task_code: 'S01',
          title: rec.title,
          week_range: '第7周',
          start_slot: 3,
          span_slots: 1,
          deliverable: rec.reason,
          status: 'pending',
          progress_note: '来自相关推荐采纳',
          plan_version: project.schedule_version,
        });
      }
      recomputeProjectStats(project);
    }

    return ok(rec);
  }),

  http.delete('/api/v1/projects/:id/recommendations/:rid', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const project = resolved.project;
    const idx = project.recommendations.findIndex((r) => r.id === params.rid);
    if (idx === -1) return fail(404, API_ERROR_CODES.NOT_FOUND, '推荐条目不存在');
    project.recommendations.splice(idx, 1);
    return ok({ id: params.rid as string, deleted: true });
  }),
];
