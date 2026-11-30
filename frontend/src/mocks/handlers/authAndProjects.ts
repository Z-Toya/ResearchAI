import { http } from 'msw';
import { PROJECT_B_SEED } from '@/mocks/fixtures/projectB';
import { DEMO_USERS, getMockDb, recomputeProjectStats } from '@/mocks/state';
import { API_ERROR_CODES } from '@/types/api';
import type { ProjectSummary } from '@/types/domain';
import { fail, ok, resolveProjectOrError } from './common';

export const authAndProjectHandlers = [
  http.post('/api/v1/auth/login', async ({ request }) => {
    const body = (await request.json().catch(() => ({}))) as {
      login_name?: string;
    };
    const db = getMockDb();
    const user =
      body.login_name === 'mentor_zhu'
        ? DEMO_USERS.mentor_zhu
        : body.login_name === 'admin'
          ? DEMO_USERS.admin
          : DEMO_USERS.student_lin;
    db.current_user = { ...user };
    return ok({
      token: `mock-jwt-${user.login_name}-${Date.now()}`,
      user: db.current_user,
      demo_quick_switch: true,
    });
  }),

  http.post('/api/v1/auth/demo-switch', async ({ request }) => {
    const body = (await request.json().catch(() => ({}))) as {
      preset?: 'student_lin' | 'mentor_zhu' | 'admin';
    };
    const db = getMockDb();
    const preset = body.preset && body.preset in DEMO_USERS ? body.preset : 'student_lin';
    db.current_user = { ...DEMO_USERS[preset] };
    return ok({
      token: `mock-jwt-${preset}-${Date.now()}`,
      user: db.current_user,
      demo_quick_switch: true,
    });
  }),

  http.get('/api/v1/me', () => {
    const db = getMockDb();
    return ok({
      user: db.current_user,
      demo_quick_switch: true,
      app_profile: 'demo',
    });
  }),

  http.get('/api/v1/projects', () => {
    const db = getMockDb();
    const summaries: ProjectSummary[] = Object.values(db.projects).map((p) => {
      recomputeProjectStats(p);
      return {
        id: p.overview.id,
        code: p.overview.code,
        name: p.overview.name,
        field: p.overview.field,
        mentor_name: p.overview.mentor_name,
        mentor_mode: p.overview.mentor_mode,
        completion_pct: p.overview.completion_pct,
        paper_count: p.overview.stats.paper_count,
        experiment_count: p.overview.stats.experiment_count,
      };
    });
    return ok(summaries);
  }),

  http.post('/api/v1/projects', async ({ request }) => {
    const body = (await request.json().catch(() => ({}))) as {
      name?: string;
      field?: string;
      gpu_spec?: string;
      career_goal?: string;
      research_question?: string;
    };
    if (!body.name?.trim()) {
      return fail(400, API_ERROR_CODES.BAD_REQUEST, '课题名称不能为空');
    }
    const db = getMockDb();
    const id = `proj-${Date.now().toString(36)}`;
    const code = `课题 ${String.fromCharCode(65 + Object.keys(db.projects).length)}`;
    const clone = JSON.parse(JSON.stringify(PROJECT_B_SEED)) as typeof PROJECT_B_SEED;
    clone.overview.id = id;
    clone.overview.code = code;
    clone.overview.name = body.name.trim();
    clone.overview.field = body.field?.trim() || '智能信息处理';
    clone.overview.gpu_spec = body.gpu_spec?.trim() || 'RTX 4090 × 1';
    clone.overview.career_goal = body.career_goal?.trim() || '算法工程就业';
    clone.overview.research_question = body.research_question?.trim() || '待拟定核心研究问题';
    clone.overview.completion_pct = 0;
    clone.overview.current_stage_idx = 0;
    clone.overview.recent_tasks = [];
    clone.papers = [];
    clone.annotations = [];
    clone.notes = [];
    clone.experiments = [];
    clone.reports = [];
    clone.feedbacks = [];
    clone.recommendations = [];
    clone.planning_config.project_id = id;
    recomputeProjectStats(clone);
    db.projects[id] = clone;
    return ok(
      {
        id,
        code,
        name: clone.overview.name,
        field: clone.overview.field,
        mentor_name: clone.overview.mentor_name,
        mentor_mode: clone.overview.mentor_mode,
        completion_pct: 0,
        paper_count: 0,
        experiment_count: 0,
      },
      201,
    );
  }),

  http.get('/api/v1/projects/:id/overview', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    recomputeProjectStats(resolved.project);
    return ok(resolved.project.overview);
  }),
];
