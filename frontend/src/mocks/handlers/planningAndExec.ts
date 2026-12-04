import { http } from 'msw';
import { getMockDb, recomputeProjectStats } from '@/mocks/state';
import { API_ERROR_CODES } from '@/types/api';
import type {
  CandidateTopic,
  ExperimentItem,
  MentorMode,
  PlanStageItem,
  PlanWeightMode,
  StageReport,
} from '@/types/domain';
import { fail, ok, resolveProjectOrError } from './common';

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
    const nextMinor = existingVersions.length + 1;
    const versionTag = existingVersions.length === 0 ? 'v1.0' : `v2.${nextMinor}`;
    const id = `exp-${body.exp_code.toLowerCase()}-${versionTag.replace('.', '')}-${Date.now().toString(36)}`;

    const exp: ExperimentItem = {
      id,
      project_id: project.overview.id,
      exp_code: body.exp_code,
      version_tag: versionTag,
      title: body.title,
      env_params: body.env_params,
      dataset_version: body.dataset_version,
      dataset_verified: true,
      summary: body.summary,
      design_alert: body.design_alert,
      synced_to_mentor: false,
      created_at: '刚刚',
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
    exp.synced_to_mentor = true;
    exp.synced_at = '刚刚';
    return ok(exp);
  }),

  http.get('/api/v1/projects/:id/reports', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    return ok(resolved.project.reports);
  }),

  http.post('/api/v1/projects/:id/reports/generate', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const project = resolved.project;
    const expRefs = project.experiments.map((e) => `${e.exp_code} ${e.version_tag}`);
    const report: StageReport = {
      id: `rep-${Date.now().toString(36)}`,
      project_id: project.overview.id,
      title: `${project.overview.name}阶段研究报告草稿`,
      background_md: `围绕 ${project.overview.research_question} 开展文献调研与基线对比。`,
      results_md:
        project.experiments.length > 0
          ? `已完成 ${expRefs.join('、')} 实验记录归档，具体指标见对应版本对照表 [[exp:${project.experiments[0]?.id}:${project.experiments[0]?.version_tag}|实验 ${project.experiments[0]?.exp_code} ${project.experiments[0]?.version_tag}]]。`
          : '暂无已完成实验记录。',
      next_plan_md: '补充下一阶段单变量消融实验与统计显著性检验。',
      bound_paper_ids: project.papers.slice(0, 2).map((p) => p.id),
      bound_paper_labels: project.papers.slice(0, 2).map((p) => p.code),
      bound_exp_versions: expRefs,
      review_status: 'draft',
      citations: [],
    };
    project.reports.unshift(report);
    return ok(report, 201);
  }),

  http.put('/api/v1/projects/:id/reports/:rid', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const rep = resolved.project.reports.find((r) => r.id === params.rid);
    if (!rep) return fail(404, API_ERROR_CODES.NOT_FOUND, '报告不存在');
    if (rep.review_status !== 'draft') {
      return fail(409, API_ERROR_CODES.CONFLICT, '已提交的报告处于冻结只读状态');
    }
    const body = (await request.json()) as Partial<StageReport>;
    Object.assign(rep, body);
    return ok(rep);
  }),

  http.post('/api/v1/projects/:id/reports/:rid/submit', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const rep = resolved.project.reports.find((r) => r.id === params.rid);
    if (!rep) return fail(404, API_ERROR_CODES.NOT_FOUND, '报告不存在');
    rep.review_status = 'submitted';
    rep.submitted_at = '刚刚';
    return ok(rep);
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
