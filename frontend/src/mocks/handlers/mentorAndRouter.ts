import { http } from 'msw';
import { ROUTER_SIMULATION_PRESETS } from '@/mocks/fixtures/router';
import { getMockDb, recomputeProjectStats } from '@/mocks/state';
import { API_ERROR_CODES } from '@/types/api';
import type { MentorFeedback, RouterSimulateRequest } from '@/types/domain';
import { fail, ok, resolveProjectOrError } from './common';

export const mentorAndRouterHandlers = [
  http.get('/api/v1/mentor/overview', () => {
    const db = getMockDb();
    return ok(db.mentor_overview);
  }),

  http.get('/api/v1/projects/:id/mentor/experiments', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const project = resolved.project;
    const url = new URL(request.url);
    const syncedExps = project.experiments.filter((e) => e.synced_to_mentor);

    if (url.searchParams.get('raw') === '1') {
      return ok(syncedExps);
    }

    const syncedReports = project.reports.filter((r) => r.review_status !== 'draft');
    return ok({
      project_id: project.overview.id,
      project_name: project.overview.name,
      student_name: '林同学',
      last_synced_at: syncedExps[syncedExps.length - 1]?.synced_at || '暂无同步记录',
      selected_question: project.overview.research_question,
      paper_count: project.papers.filter((p) => p.parse_status !== 'deleted').length,
      proposal_deadline: project.planning_config.proposal_deadline,
      days_remaining: 92,
      experiments: syncedExps,
      reports: syncedReports,
    });
  }),

  http.get('/api/v1/projects/:id/mentor/reports', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    return ok(resolved.project.reports.filter((r) => r.review_status !== 'draft'));
  }),

  http.get('/api/v1/projects/:id/feedbacks', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    return ok(resolved.project.feedbacks);
  }),

  http.post('/api/v1/projects/:id/feedbacks', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const body = (await request.json()) as {
      target_ref: string;
      category: string;
      content: string;
    };
    if (!body.target_ref || !body.content?.trim()) {
      return fail(400, API_ERROR_CODES.BAD_REQUEST, '请填写关联对象与指导意见内容');
    }

    const fb: MentorFeedback = {
      id: `fb-${Date.now().toString(36)}`,
      project_id: resolved.project.overview.id,
      mentor_name: '朱芳',
      target_ref: body.target_ref,
      category: body.category || '实验设计',
      content: body.content.trim(),
      status: 'unread',
      created_at: '刚刚',
    };
    resolved.project.feedbacks.unshift(fb);
    recomputeProjectStats(resolved.project);
    return ok(fb, 201);
  }),

  http.post('/api/v1/projects/:id/feedbacks/:fid/confirm', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const project = resolved.project;
    const fb = project.feedbacks.find((f) => f.id === params.fid);
    if (!fb) return fail(404, API_ERROR_CODES.NOT_FOUND, '指导意见不存在');

    if (fb.status !== 'confirmed') {
      fb.status = 'confirmed';
      fb.confirmed_at = '刚刚';
      const e03 = project.stages.find((s) => s.task_code === 'E03');
      if (e03) {
        e03.status = 'refining';
        e03.progress_note = '已确认导师意见并同步至 E03 计划';
      }
      recomputeProjectStats(project);
    }

    return ok(fb);
  }),

  http.post('/api/v1/router/simulate', async ({ request }) => {
    const body = (await request.json().catch(() => ({}))) as Partial<RouterSimulateRequest>;
    const scenario = body.scenario || 'case-reasoning';
    const preset = ROUTER_SIMULATION_PRESETS[scenario] || ROUTER_SIMULATION_PRESETS['case-reasoning'];
    const dryRun = body.dry_run !== false;

    if (!dryRun) {
      const db = getMockDb();
      db.router_metrics.mock_calls += 1;
    }

    return ok({
      ...preset,
      dry_run: dryRun,
      is_mock: true,
    });
  }),

  http.get('/api/v1/router/metrics', () => {
    return ok(getMockDb().router_metrics);
  }),
];
