import { http } from 'msw';
import { PROJECT_B_SEED } from '@/mocks/fixtures/projectB';
import {
  DEMO_USERS,
  getMockDb,
  recomputeProjectStats,
  recordMockTopicChange,
} from '@/mocks/state';
import { API_ERROR_CODES } from '@/types/api';
import type { ProjectSummary } from '@/types/domain';
import { fail, isMentorRequest, ok, resolveProjectOrError } from './common';

const registeredMentors = new Map<string, { id: string; login_name: string; name: string }>();
const registeredUsers = new Map<
  string,
  {
    id: string;
    login_name: string;
    password: string;
    name: string;
    role: 'student' | 'mentor';
    grade?: string;
    major?: string;
    onboarded: boolean;
  }
>();

function findMockMentor(raw: string | undefined) {
  const key = (raw || '').trim();
  if (!key) return null;
  if (key === 'mentor-zhu' || key === 'mentor_zhu') {
    return { id: 'mentor-zhu', login_name: 'mentor_zhu', name: '朱芳' };
  }
  for (const m of registeredMentors.values()) {
    if (m.id === key || m.login_name === key) return m;
  }
  return null;
}

export const authAndProjectHandlers = [
  http.post('/api/v1/auth/login', async ({ request }) => {
    const body = (await request.json().catch(() => ({}))) as {
      login_name?: string;
      password?: string;
      portal_role?: 'student' | 'mentor';
    };
    const db = getMockDb();
    const account = (body.login_name || '').trim();
    const portal = body.portal_role;

    const knownDemo =
      account === 'mentor_zhu' || account === 'mentor-zhu'
        ? { user: DEMO_USERS.mentor_zhu, expectedPwd: 'demo123' }
        : account === 'admin' || account === 'admin-1'
          ? { user: DEMO_USERS.admin, expectedPwd: 'demo123' }
          : account === 'student_lin' || account === 'stu-lin'
            ? { user: DEMO_USERS.student_lin, expectedPwd: 'demo123' }
            : null;
    const regUser = registeredUsers.get(account);

    if (!knownDemo && !regUser) {
      return fail(
        404,
        API_ERROR_CODES.NOT_FOUND,
        portal === 'mentor'
          ? '该导师账号不存在，请检查输入的账号或点击上方「注册导师账号」'
          : '该学生账号不存在，请检查输入的账号或点击上方「注册学生账号」',
      );
    }

    const targetRole = knownDemo ? knownDemo.user.role : regUser!.role;
    if (portal === 'student' && targetRole !== 'student') {
      return fail(403, 40302, '该账号为导师/管理账号，请切换至顶部「导师端入口」登录');
    }
    if (portal === 'mentor' && targetRole !== 'mentor' && targetRole !== 'admin') {
      return fail(403, 40302, '该账号为学生账号，请切换至顶部「学生端入口」登录');
    }

    if (regUser && body.password !== regUser.password) {
      return fail(401, 40102, '账号与密码不匹配（登录密码不正确），请核对后重新输入');
    }
    if (knownDemo && body.password === 'wrong_password') {
      return fail(401, 40102, '账号与密码不匹配（登录密码不正确），请核对后重新输入');
    }

    db.current_user = knownDemo
      ? { ...knownDemo.user }
      : {
          id: regUser!.id,
          login_name: regUser!.login_name,
          name: regUser!.name,
          role: regUser!.role,
          grade: regUser!.grade,
          major: regUser!.major,
          onboarded: regUser!.onboarded,
        };
    return ok({
      token: `mock-jwt-${db.current_user.login_name}-${Date.now()}`,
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
      llm_mode: 'mock',
      deepseek_ready: false,
      chat_model: 'deepseek-chat',
      reasoner_model: 'deepseek-reasoner',
    });
  }),

  http.post('/api/v1/auth/register', async ({ request }) => {
    const body = (await request.json().catch(() => ({}))) as {
      login_name?: string;
      password?: string;
      name?: string;
      role?: 'student' | 'mentor';
      grade?: string;
      major?: string;
      mentor_id?: string;
    };
    const db = getMockDb();
    const loginName = (body.login_name || '').trim();
    if (
      loginName === 'student_lin' ||
      loginName === 'mentor_zhu' ||
      loginName === 'admin' ||
      registeredUsers.has(loginName)
    ) {
      return fail(409, API_ERROR_CODES.CONFLICT, '该登录账号已被注册，请直接登录或更换账号名');
    }
    const role: 'student' | 'mentor' = body.role === 'mentor' ? 'mentor' : 'student';
    if (role === 'student' && body.mentor_id && body.mentor_id.trim()) {
      const matched = findMockMentor(body.mentor_id);
      if (!matched) {
        return fail(
          404,
          API_ERROR_CODES.NOT_FOUND,
          '未找到该指导老师账户 ID，请核对导师账户 ID 或登录账号（也可留空暂不绑定）',
        );
      }
    }
    const id = `${role}-${Date.now().toString(36)}`;
    const userObj = {
      id,
      login_name: loginName || 'new_user',
      password: body.password || 'secret123',
      name: body.name || loginName || '新注册用户',
      role,
      grade: body.grade,
      major: body.major,
      onboarded: role !== 'student',
    };
    registeredUsers.set(userObj.login_name, userObj);
    if (role === 'mentor') {
      registeredMentors.set(userObj.login_name, {
        id: userObj.id,
        login_name: userObj.login_name,
        name: userObj.name,
      });
    }
    db.current_user = {
      id: userObj.id,
      login_name: userObj.login_name,
      name: userObj.name,
      role: userObj.role,
      grade: userObj.grade,
      major: userObj.major,
      onboarded: userObj.onboarded,
    };
    return ok(
      {
        token: `mock-jwt-${db.current_user.login_name}`,
        user: db.current_user,
        demo_quick_switch: true,
      },
      201,
    );
  }),

  http.get('/api/v1/mentors', () => {
    return ok([{ id: 'mentor-zhu', login_name: 'mentor_zhu', name: '朱芳' }]);
  }),

  http.put('/api/v1/me/mentor', async ({ request }) => {
    const body = (await request.json().catch(() => ({}))) as { mentor_id?: string };
    const mid = body.mentor_id?.trim() || '';
    return ok({ mentor_id: mid, mentor_name: mid ? '朱芳' : '' });
  }),

  http.post('/api/v1/me/onboard', () => {
    const db = getMockDb();
    db.current_user.onboarded = true;
    return ok({ onboarded: true });
  }),

  http.get('/api/v1/ai/models', () => {
    return ok([
      {
        id: 'deepseek-chat',
        label: 'DeepSeek-V3 · 通用综合',
        provider: 'deepseek',
        tier: 'light',
        specialty: '均衡高效，适合课题构思、方向对比与常规阶段规划',
        mode: 'simulated',
        endpoint: '/api/v1/ai/mock-chat/completions',
        is_default: true,
      },
      {
        id: 'deepseek-reasoner',
        label: 'DeepSeek-R1 · 逻辑推理',
        provider: 'deepseek',
        tier: 'reasoning',
        specialty: '侧重因果假设推导、单变量控制与消融论证严谨性',
        mode: 'simulated',
        endpoint: '/api/v1/ai/mock-chat/completions',
        is_default: false,
      },
      {
        id: 'qwen-long',
        label: '通义千问 Long · 文献综述',
        provider: 'qwen',
        tier: 'long_context',
        specialty: '擅长串联多篇文献局限、数据集口径与长上下文条件',
        mode: 'simulated',
        endpoint: '/api/v1/ai/mock-chat/completions',
        is_default: false,
      },
      {
        id: 'qwen-coder-plus',
        label: '通义千问 Coder · 实验脚本',
        provider: 'qwen',
        tier: 'code',
        specialty: '侧重基线代码复现、延迟压测、评测脚本与工程部署',
        mode: 'simulated',
        endpoint: '/api/v1/ai/mock-chat/completions',
        is_default: false,
      },
    ]);
  }),

  http.post('/api/v1/ai/mock-chat/completions', async ({ request }) => {
    const body = (await request.json().catch(() => ({}))) as {
      model?: string;
      messages?: Array<{ role: string; content: string }>;
    };
    const model = body.model || 'deepseek-chat';
    const userMsg = body.messages?.[body.messages.length - 1]?.content || '';
    const reply = `【模拟模型 ${model} 响应】已收到输入（${userMsg.slice(0, 40)}），建议先锁定基线数据集并拆分单变量对照实验。`;
    return ok({
      id: `chatcmpl-mock-${Date.now()}`,
      object: 'chat.completion',
      created: Math.floor(Date.now() / 1000),
      model,
      simulated: true,
      choices: [
        {
          index: 0,
          message: { role: 'assistant', content: reply },
          finish_reason: 'stop',
        },
      ],
      usage: {
        prompt_tokens: Math.max(24, Math.floor(userMsg.length / 2)),
        completion_tokens: Math.max(28, Math.floor(reply.length / 2)),
        total_tokens: Math.max(52, Math.floor((userMsg.length + reply.length) / 2)),
      },
    });
  }),

  http.post('/api/v1/projects/ideate', async ({ request }) => {
    const body = (await request.json().catch(() => ({}))) as {
      prompt?: string;
      field?: string;
      gpu_spec?: string;
      career_goal?: string;
      mentor_mode?: 'fixed' | 'multiple' | 'scoped' | 'open';
      count?: number;
      model?: string;
      model_preference?: 'chat' | 'reasoner';
    };
    const prompt = body.prompt?.trim() || '';
    if (!prompt) {
      return fail(400, API_ERROR_CODES.BAD_REQUEST, '请描述你的研究兴趣、方向想法或现有背景资料');
    }
    const shortTopic = prompt.length > 26 ? `${prompt.slice(0, 26)}…` : prompt;
    const gpu = body.gpu_spec?.trim() || 'RTX 4090 (24GB) × 1';
    const field = body.field?.trim() || '人工智能 · 应用研究';
    const goal = body.career_goal?.trim() || '算法工程就业';
    const mode = body.mentor_mode || 'open';
    const chosenModel = body.model || 'deepseek-chat';
    const proposals = [
      {
        name: `面向「${shortTopic}」的低资源高效方法研究`,
        field,
        research_question: `在 ${gpu} 条件下，如何围绕「${shortTopic}」兼顾准确率与响应延迟？`,
        mentor_mode: mode,
        gpu_spec: gpu,
        career_goal: goal,
        degree_req: '学位论文与可复现消融实验基准',
        skill_focus: '基线复现、效率优化、单变量消融',
        rationale: `[${chosenModel}] 紧扣描述「${shortTopic}」与算力预算，便于快速跑通基线并产出对照实验。`,
        suggested_datasets: [{ name: '公开标准评测集', status: 'ready' as const }],
        initial_candidates: [
          {
            title: `面向「${shortTopic}」的轻量化推理加速方案`,
            source_tag: `${chosenModel} · 工程落地向`,
            reason: `适配 ${gpu} 单卡环境，实验周期可控。`,
          },
        ],
      },
      {
        name: `「${shortTopic}」中的跨场景泛化与鲁棒性机制研究`,
        field,
        research_question: `分布偏移条件下，自适应约束能否显著缓解「${shortTopic}」的性能退化？`,
        mentor_mode: mode,
        gpu_spec: gpu,
        career_goal: '学术深造',
        degree_req: '学术论文初稿与开源评测代码',
        skill_focus: '理论建模、跨数据集泛化、显著性检验',
        rationale: `[${chosenModel}] 创新切口清晰，适合进一步拓展为小论文与学位论文核心章节。`,
        suggested_datasets: [{ name: '跨场景公开基准集', status: 'ready' as const }],
        initial_candidates: [
          {
            title: `基于不确定性估计的「${shortTopic}」自适应框架`,
            source_tag: `${chosenModel} · 学术创新向`,
            reason: '理论动机明确，适合做系统消融实验。',
          },
        ],
      },
    ];
    return ok({
      proposals: proposals.slice(0, body.count ?? 3),
      meta: {
        source: 'simulated',
        model_name: chosenModel,
        endpoint: '/api/v1/ai/mock-chat/completions',
        latency_ms: 85,
        tokens_in: 120,
        tokens_out: 210,
        context_summary: '已通过本地模拟 AI 模型接口结合你的研究构想生成',
      },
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
      mentor_mode?: 'fixed' | 'multiple' | 'scoped' | 'open';
      degree_req?: string;
      skill_focus?: string;
      datasets?: Array<{ name: string; status: 'ready' | 'pending' }>;
      initial_candidates?: Array<{ title: string; source_tag: string; reason: string }>;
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
    clone.overview.mentor_mode = body.mentor_mode || 'open';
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
    clone.stages = [];
    clone.plan_versions = [];
    clone.planning_config.project_id = id;
    clone.planning_config.mentor_mode = clone.overview.mentor_mode;
    clone.planning_config.gpu_spec = clone.overview.gpu_spec;
    clone.planning_config.career_goal = clone.overview.career_goal;
    if (body.degree_req) clone.planning_config.degree_req = body.degree_req;
    if (body.skill_focus) clone.planning_config.skill_focus = body.skill_focus;
    if (body.datasets && body.datasets.length > 0) {
      clone.planning_config.datasets = body.datasets;
    }
    if (clone.planning_config.mentor_mode !== 'scoped' && body.initial_candidates && body.initial_candidates.length > 0) {
      clone.candidates = body.initial_candidates.map((c, idx) => ({
        id: `c-init-${idx + 1}`,
        code: `候选 ${String(idx + 1).padStart(2, '0')}`,
        title: c.title,
        source_tag: c.source_tag || 'AI 课题构思',
        reason: c.reason || '课题初始化自动生成的候选研究方向',
        gate_status: 'ready' as const,
        selectable: true,
        score_meaning: 4.5,
        score_innovation: 4.4,
        score_feasibility: 4.5,
        composite_score: 4.48,
        study_fit: 4.5,
        job_fit: 4.5,
        is_selected: false,
      }));
    } else {
      clone.candidates = [];
    }
    recomputeProjectStats(clone);
    db.projects[id] = clone;
    recordMockTopicChange(id, {
      id: `tc-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 6)}`,
      project_id: id,
      project_name: clone.overview.name,
      action: 'project_created',
      current_title: clone.overview.name,
      detail: '学生新建课题空间，已自动同步至导师端',
      changed_at: '刚刚',
    });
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

  http.delete('/api/v1/projects/:id', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    if (isMentorRequest(request)) return fail(403, 40302, '当前身份无权执行此操作');
    const db = getMockDb();
    const id = params.id as string;
    const target = db.projects[id];
    if (!target) {
      return fail(404, API_ERROR_CODES.NOT_FOUND, '课题不存在或已删除');
    }
    const deletedName = target.overview.name;
    delete db.projects[id];
    delete db.topic_history[id];

    const remainingIds = Object.keys(db.projects);
    const nextProjectId = remainingIds[0] ?? '';
    if (nextProjectId && db.projects[nextProjectId]) {
      recordMockTopicChange(nextProjectId, {
        id: `tc-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 6)}`,
        project_id: nextProjectId,
        project_name: db.projects[nextProjectId]!.overview.name,
        action: 'project_deleted',
        previous_title: deletedName,
        current_title: `已移除课题《${deletedName}》`,
        detail: '学生删除了课题空间，导师端关联课题列表已同步减少',
        changed_at: '刚刚',
      });
    }
    return ok({
      deleted_project_id: id,
      deleted_project_name: deletedName,
      remaining_project_ids: remainingIds,
      next_project_id: nextProjectId,
    });
  }),

  http.patch('/api/v1/projects/:id', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const body = (await request.json().catch(() => ({}))) as {
      name?: string;
      field?: string;
      mentor_id?: string;
    };
    const p = resolved.project;
    if (body.name?.trim()) p.overview.name = body.name.trim();
    if (body.field !== undefined) p.overview.field = body.field.trim();
    if (body.mentor_id !== undefined) {
      p.overview.mentor_name = body.mentor_id ? '朱芳' : '';
    }
    recomputeProjectStats(p);
    return ok({
      id: p.overview.id,
      code: p.overview.code,
      name: p.overview.name,
      field: p.overview.field,
      mentor_id: body.mentor_id ?? 'mentor-zhu',
      mentor_name: p.overview.mentor_name,
      mentor_mode: p.overview.mentor_mode,
      completion_pct: p.overview.completion_pct,
      paper_count: p.overview.stats.paper_count,
      experiment_count: p.overview.stats.experiment_count,
    });
  }),

  http.get('/api/v1/projects/:id/overview', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    recomputeProjectStats(resolved.project);
    return ok(resolved.project.overview);
  }),
];
