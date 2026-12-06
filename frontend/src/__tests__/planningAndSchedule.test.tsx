import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { setupServer } from 'msw/node';
import type { ReactNode } from 'react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { Sidebar } from '@/components/layout/Sidebar';
import { Topbar } from '@/components/layout/Topbar';
import { AiStudioPage } from '@/features/ai-studio/AiStudioPage';
import { ExperimentArchivesPage } from '@/features/experiments/ExperimentArchivesPage';
import { ExperimentSchedulePage } from '@/features/experiments/ExperimentSchedulePage';
import { ExperimentsLayout } from '@/features/experiments/ExperimentsLayout';
import { StageFileArchivesPage } from '@/features/experiments/StageFileArchivesPage';
import { MentorGuidancePage } from '@/features/mentor/MentorGuidancePage';
import { MentorInspectPage } from '@/features/mentor/MentorInspectPage';
import { MentorOverviewPage } from '@/features/mentor/MentorOverviewPage';
import { PlanningCandidatesPage } from '@/features/planning/PlanningCandidatesPage';
import { PlanningConditionsPage } from '@/features/planning/PlanningConditionsPage';
import { PlanningLayout } from '@/features/planning/PlanningLayout';
import { PlanningStagesPage } from '@/features/planning/PlanningStagesPage';
import { QaPage } from '@/features/qa/QaPage';
import { authAndProjectHandlers } from '@/mocks/handlers/authAndProjects';
import { literatureAndNotesHandlers } from '@/mocks/handlers/literatureAndNotes';
import { mentorAndRouterHandlers } from '@/mocks/handlers/mentorAndRouter';
import { planningAndExecHandlers } from '@/mocks/handlers/planningAndExec';
import { qaHandlers } from '@/mocks/handlers/qa';
import { getMockDb, resetMockDb, saveMockScheduleVersion } from '@/mocks/state';
import { confirmPlanningStages, generatePlanningStages, importQaIdeaToPlanning } from '@/services/api/planning';
import { getMentorOverview } from '@/services/api/mentor';
import { createProject, deleteProject } from '@/services/api/projects';
import { convertQaMessage } from '@/services/api/qa';
import { adoptRecommendation } from '@/services/api/recommendations';
import {
  fetchScheduleSlotsForArchive,
  getSchedule,
  syncProgressToMentor,
  uploadArchiveFileToScheduleStage,
} from '@/services/api/schedule';
import { useMentorNoticeStore } from '@/stores/useMentorNoticeStore';
import { useUiStore } from '@/stores/useUiStore';

const server = setupServer(
  ...authAndProjectHandlers,
  ...planningAndExecHandlers,
  ...mentorAndRouterHandlers,
  ...literatureAndNotesHandlers,
  ...qaHandlers,
);

if (!('ResizeObserver' in globalThis)) {
  class ResizeObserverStub {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
  vi.stubGlobal('ResizeObserver', ResizeObserverStub);
}
if (!('createObjectURL' in URL)) {
  Object.defineProperty(URL, 'createObjectURL', { value: () => 'blob:mock', writable: true });
  Object.defineProperty(URL, 'revokeObjectURL', { value: () => undefined, writable: true });
}

beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
beforeEach(() => {
  resetMockDb();
  useMentorNoticeStore.getState().resetNotices();
});
afterEach(() => {
  cleanup();
  server.resetHandlers();
  vi.unstubAllEnvs();
});
afterAll(() => server.close());

function renderWithProject(path: string, element: ReactNode) {
  const client = new QueryClient({
    defaultOptions: {
      queries: { retry: false },
      mutations: { retry: false },
    },
  });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/student/:projectId/planning/conditions" element={element} />
          <Route path="/student/:projectId/planning/candidates" element={element} />
          <Route path="/student/:projectId/planning/stages" element={element} />
          <Route path="/student/:projectId/experiments/schedule" element={<ExperimentSchedulePage />} />
          <Route path="/student/:projectId/experiments/archives" element={<StageFileArchivesPage />} />
          <Route
            path="/student/:projectId/experiments/archives/:experimentId"
            element={<ExperimentArchivesPage />}
          />
          <Route path="/student/:projectId/planning/studio" element={element} />
          <Route path="/student/:projectId/qa" element={<QaPage />} />
          <Route path="/mentor/overview" element={<MentorOverviewPage />} />
          <Route path="/mentor/projects/:projectId/experiments" element={<MentorInspectPage />} />
          <Route
            path="/mentor/projects/:projectId/experiments/:experimentId"
            element={<MentorInspectPage />}
          />
          <Route path="/mentor/projects/:projectId/guidance" element={<MentorGuidancePage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe('Planning, Schedule, Fixed-Topic Analysis & Mentor Supervision', () => {
  it('edits planning conditions, supplements scope/keywords, and persists dataset & career goal updates', async () => {
    renderWithProject('/student/proj-a/planning/conditions', <PlanningConditionsPage />);
    expect(await screen.findByText('导师对选题的要求范围')).toBeInTheDocument();

    const kwInput = screen.getByPlaceholderText(/检索增强生成, 分差门控/);
    fireEvent.change(kwInput, { target: { value: '分差门控, 低延迟重排' } });
    fireEvent.click(screen.getByRole('button', { name: '保存课题范围与关键词' }));

    fireEvent.click(screen.getByRole('button', { name: '编辑条件' }));
    const careerInput = screen.getByDisplayValue('算法工程就业');
    fireEvent.change(careerInput, { target: { value: '系统优化与算法研发' } });
    fireEvent.click(screen.getByRole('button', { name: '保存条件' }));

    expect(await screen.findByText(/系统优化与算法研发/)).toBeInTheDocument();
  });

  it('switches candidate weights (4.53 -> 4.38), blocks non-ready gates, recommends AI candidates, and creates a candidate', async () => {
    renderWithProject('/student/proj-a/planning/candidates', <PlanningCandidatesPage />);
    expect(await screen.findByText('4.53')).toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: '条件未就绪' })).toHaveLength(2);

    fireEvent.click(screen.getByRole('button', { name: '学术深造侧重' }));
    expect(await screen.findByText('4.38')).toBeInTheDocument();

    // AI synthesis from papers + keywords + notes
    fireEvent.change(screen.getByPlaceholderText(/检索增强, 分差门控/), {
      target: { value: '动态候选裁剪' },
    });
    fireEvent.click(screen.getByRole('button', { name: /AI 分析推荐研究方向/ }));
    expect(await screen.findByText(/已完成三维评分并合入下方候选比选池/)).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: '新增候选方向' }));
    fireEvent.change(screen.getByPlaceholderText(/基于分差门控的动态候选裁剪/), {
      target: { value: '单卡轻量查询改写与早停重排序' },
    });
    fireEvent.click(screen.getByRole('button', { name: '确认添加' }));

    expect(await screen.findByText('单卡轻量查询改写与早停重排序')).toBeInTheDocument();
  });

  it('analyzes implementation methods and significance directly when mentor_mode is fixed (no multi-candidate risk comparison)', async () => {
    const db = getMockDb();
    db.projects['proj-a']!.planning_config.mentor_mode = 'fixed';
    db.projects['proj-a']!.planning_config.mentor_topic_detail = '';

    renderWithProject('/student/proj-a/planning/candidates', <PlanningCandidatesPage />);
    expect(await screen.findByText(/老师已指定课题 · 实现方法与研究意义分析/)).toBeInTheDocument();
    expect(screen.getByText(/检测到/)).toBeInTheDocument();

    const topicBox = screen.getByPlaceholderText(/填写老师指定的课题全称/);
    fireEvent.change(topicBox, {
      target: { value: '单卡环境下基于分差门控的轻量重排序低延迟问答方法' },
    });
    fireEvent.click(screen.getByRole('button', { name: /AI 分析实现方法与研究意义/ }));

    expect(await screen.findByText(/一、研究意义分析/)).toBeInTheDocument();
    expect(screen.getByText(/二、具体实现方法与实验落地步骤/)).toBeInTheDocument();
  });

  it('shows the original suggested score and records the reason for each adjustment', async () => {
    renderWithProject('/student/proj-a/planning/candidates', <PlanningCandidatesPage />);
    fireEvent.click(await screen.findByRole('button', { name: '调整 候选 01 评分' }));
    const dialog = screen.getByRole('dialog', { name: '调整候选评分' });
    const meaning = within(dialog).getByRole('spinbutton', { name: '研究意义' });
    expect(meaning).toHaveAttribute('min', '3.5');
    expect(meaning).toHaveAttribute('max', '5');
    fireEvent.change(meaning, { target: { value: '4.2' } });
    fireEvent.change(within(dialog).getByLabelText('调整理由'), { target: { value: '补充两组对照结果' } });
    fireEvent.click(within(dialog).getByRole('button', { name: '保存评分调整' }));
    const updated = await screen.findByText('调整评分（1 条记录）');
    fireEvent.click(updated);
    const history = screen.getByRole('region', { name: '评分调整记录' });
    expect(within(history).getByText('补充两组对照结果')).toBeInTheDocument();
    expect(screen.getByText('原始建议分 4.5 · 可调整 ±1 分')).toBeInTheDocument();
  });

  it('shows scoped AI suggestions with evidence, clears old scope when scope changes, separates job vs academic pools, and preserves existing cards on repeat AI analysis', async () => {
    const project = getMockDb().projects['proj-a']!;
    project.planning_config.mentor_mode = 'scoped';
    project.planning_config.mentor_topic_detail = '旧的检索范围';
    renderWithProject('/student/proj-a/planning/candidates', <PlanningCandidatesPage />);
    expect(await screen.findByText('合作医院私有病历语料下的领域检索适配')).toBeInTheDocument();

    // Enter a NEW scope -> automatically clears old-scope cards and generates job-focused scoped items
    const scopeInput = screen.getByPlaceholderText(/填写老师限定的研究领域/);
    fireEvent.change(scopeInput, { target: { value: '限定单卡中文检索评测' } });
    fireEvent.click(await screen.findByRole('button', { name: /AI 分析推荐研究方向/ }));
    const review = await screen.findByRole('region', { name: '待确认的 AI 候选' });
    expect(screen.queryByText('合作医院私有病历语料下的领域检索适配')).toBeNull();
    const items = within(review).getAllByRole('listitem');
    const first = items[0]!;
    const firstJobTitle = within(first).getByRole('heading').textContent ?? '';
    expect(within(first).getByText(/模型提供的范围依据.*限定单卡中文检索评测/)).toBeInTheDocument();
    expect(screen.getAllByText(firstJobTitle, { exact: true })).toHaveLength(1);
    fireEvent.click(within(first).getByRole('button', { name: '确认符合范围并入池' }));
    await waitFor(() => {
      expect(within(review).queryByText(firstJobTitle, { exact: true })).toBeNull();
      expect(screen.getByText(firstJobTitle, { exact: true })).toBeInTheDocument();
    });

    // Click AI analysis AGAIN under the SAME scope -> existing approved card MUST remain preserved!
    fireEvent.click(screen.getByRole('button', { name: /AI 分析推荐研究方向/ }));
    await waitFor(() => {
      expect(screen.getByRole('button', { name: /AI 分析推荐研究方向/ })).not.toBeDisabled();
    });
    expect(screen.getByText(firstJobTitle, { exact: true })).toBeInTheDocument();

    // Switch to 学术深造侧重 -> job-only card must NOT appear in academic pool, and generating academic keeps job card intact!
    fireEvent.click(screen.getByRole('button', { name: '学术深造侧重' }));
    await waitFor(() => {
      expect(screen.queryByText(firstJobTitle, { exact: true })).toBeNull();
    });
    fireEvent.click(screen.getByRole('button', { name: /AI 分析推荐研究方向/ }));
    const acadReview = await screen.findByRole('region', { name: '待确认的 AI 候选' });
    const firstAcad = within(acadReview).getAllByRole('listitem')[0]!;
    const firstAcadTitle = within(firstAcad).getByRole('heading').textContent ?? '';
    fireEvent.click(within(firstAcad).getByRole('button', { name: '确认符合范围并入池' }));
    await waitFor(() => {
      expect(within(acadReview).queryByText(firstAcadTitle, { exact: true })).toBeNull();
      expect(screen.getByText(firstAcadTitle, { exact: true })).toBeInTheDocument();
    });

    // Switch back to 工程就业侧重 -> original job card is still preserved!
    fireEvent.click(screen.getByRole('button', { name: '工程就业侧重' }));
    expect(await screen.findByText(firstJobTitle, { exact: true })).toBeInTheDocument();
    expect(screen.queryByText(firstAcadTitle, { exact: true })).toBeNull();
  });

  it('adds one schedule revision per question or recommendation source in Mock mode', async () => {
    const project = getMockDb().projects['proj-a']!;
    const answer = Object.values(project.qa_messages).flat()
      .find((message) => message.role === 'assistant' && message.status === 'completed')!;
    const first = await convertQaMessage('proj-a', answer.id, 'task');
    expect((await convertQaMessage('proj-a', answer.id, 'task')).created_id).toBe(first.created_id);
    const rec = project.recommendations.find((item) => item.adopt_target === 'schedule')!;
    await adoptRecommendation('proj-a', rec.id, 'schedule');
    expect((await adoptRecommendation('proj-a', rec.id, 'schedule')).adopted).toBe(true);
    expect(project.schedule_version).toBe('v4.0');
    expect(project.stages).toHaveLength(6);
    expect(project.plan_versions[0]?.snapshot_tasks).toHaveLength(6);
  });

  it('edits stage drafts, supports AI completion path generation, and confirms into a new schedule version', async () => {
    renderWithProject('/student/proj-a/planning/stages', <PlanningStagesPage />);
    expect(await screen.findByText('阶段研究计划草案')).toBeInTheDocument();

    await waitFor(() => {
      expect(screen.getByRole('button', { name: /AI 生成阶段计划/ })).not.toBeDisabled();
    });
    fireEvent.click(screen.getByRole('button', { name: /AI 生成阶段计划/ }));

    const draftInput = await screen.findByDisplayValue('查询重写与缩减候选数单变量对照实验');
    fireEvent.change(draftInput, { target: { value: '单变量消融与统计显著性对照' } });
    fireEvent.click(screen.getByRole('button', { name: '确认并写入排期' }));

    await waitFor(() => {
      const project = getMockDb().projects['proj-a']!;
      expect(project.schedule_version).toBe('v3.0');
      expect(project.stages.find((stage) => stage.task_code === 'E03')?.title).toContain(
        '单变量消融与统计显著性对照',
      );
    });
  });

  it('shows a conflict when a stage draft is older than the current schedule', async () => {
    renderWithProject('/student/proj-a/planning/stages', <PlanningStagesPage />);
    const confirm = await screen.findByRole('button', { name: '确认并写入排期' });
    await waitFor(() => expect(confirm).toBeEnabled());
    const project = getMockDb().projects['proj-a']!;
    saveMockScheduleVersion(project, project.stages, '导师回执更新了当前排期');

    fireEvent.click(confirm);
    await waitFor(() => {
      expect(useUiStore.getState().toasts).toEqual(
        expect.arrayContaining([
          expect.objectContaining({ message: '排期已更新，请重新生成阶段草案后再确认' }),
        ]),
      );
    });
    expect(project.schedule_version).toBe('v3.0');
  });

  it('keeps unsaved done selection reversible, persists revisions, and shows version history', async () => {
    renderWithProject('/student/proj-a/experiments/schedule', <ExperimentSchedulePage />);
    expect(await screen.findByText(/计划版本 v2\.0/)).toBeInTheDocument();

    const e02Select = screen.getByLabelText('E02 状态') as HTMLSelectElement;
    fireEvent.change(e02Select, { target: { value: 'done' } });
    expect(screen.getByText('保存排期修订后将永久锁定')).toBeInTheDocument();

    fireEvent.change(e02Select, { target: { value: 'in_progress' } });
    expect(e02Select.value).toBe('in_progress');

    const e03Note = screen.getByLabelText('E03 进展说明');
    fireEvent.change(e03Note, { target: { value: '已拆分为单变量对照' } });
    fireEvent.click(screen.getByRole('button', { name: '保存排期修订' }));

    expect(await screen.findByText(/计划版本 v3\.0/)).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: '版本历史' }));
    expect(await screen.findByText('计划版本历史')).toBeInTheDocument();
    expect(await screen.findByText('v3.0')).toBeInTheDocument();
    expect(screen.getByText('v2.0')).toBeInTheDocument();
  });

  it('lets mentors inspect student topic selection & stage work progress and send targeted guidance', async () => {
    renderWithProject('/mentor/overview', <MentorOverviewPage />);
    expect(await screen.findByText('学生选题与进度总览')).toBeInTheDocument();
    expect(screen.getByText(/查询重写与轻量重排序的低算力组合优化/)).toBeInTheDocument();

    // Jump to student topic & stage progress tab
    fireEvent.click(screen.getAllByRole('button', { name: '选题与进度' })[0]!);
    expect(await screen.findByText('学生选题与方向定位')).toBeInTheDocument();
    expect(screen.getByText(/阶段工作计划与执行进度/)).toBeInTheDocument();

    // Click "针对选题给建议" to navigate to MentorGuidancePage with prefilled target & category
    fireEvent.click(screen.getByRole('button', { name: '针对选题给建议' }));
    expect(await screen.findByText('指导意见与选题进度建议')).toBeInTheDocument();

    const guidanceBox = screen.getByLabelText('具体指导建议');
    fireEvent.change(guidanceBox, {
      target: { value: '建议进一步明确分差门控阈值在多跳复杂问题上的消融指标。' },
    });
    fireEvent.click(screen.getByRole('button', { name: '发送意见' }));

    expect(
      await screen.findByText('建议进一步明确分差门控阈值在多跳复杂问题上的消融指标。'),
    ).toBeInTheDocument();
  });

  it('runs AI Studio ideation and candidate/stage generation in real HTTP mode with a simulated model catalog', async () => {
    vi.stubEnv('VITE_API_MODE', 'real');
    vi.stubEnv('VITE_AI_REQUIRE_LIVE', 'false');
    renderWithProject('/student/proj-a/planning/studio', <AiStudioPage />);
    expect(await screen.findByText('选择 AI 模型')).toBeInTheDocument();

    fireEvent.click(await screen.findByText('通义千问 Long · 文献综述'));

    fireEvent.change(screen.getByPlaceholderText(/输入研究兴趣/), { target: { value: '面向中文论文的低延迟证据检索' } });
    fireEvent.click(screen.getByRole('button', { name: /使用 qwen-long 生成课题方案/ }));
    expect(await screen.findByText('已选用')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: '智能生成候选方向' }));
    fireEvent.change(screen.getByPlaceholderText(/输入你的研究想法/), { target: { value: '根据文献发现选择可验证的方向' } });
    fireEvent.click(screen.getByRole('button', { name: /使用 qwen-long 生成候选方向/ }));
    expect(await screen.findByText(/本地模拟 AI 模型接口（qwen-long）/)).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: '定制阶段内容规划' }));
    fireEvent.change(screen.getByPlaceholderText(/输入你的个性化规划要求/), { target: { value: '先完成数据准备，再执行基线实验' } });
    fireEvent.click(screen.getByRole('button', { name: /使用 qwen-long 生成阶段规划/ }));
    expect(await screen.findByText(/生成结果预览与微调/)).toBeInTheDocument();

    expect(screen.queryByRole('button', { name: '模拟 AI 接口测试台' })).not.toBeInTheDocument();
  });

  it('starts a new schedule without mentor feedback or finished work', async () => {
    const project = await createProject({
      name: '空白课题',
      field: '',
      gpu_spec: '',
      career_goal: '',
      research_question: '',
    });
    const stored = getMockDb().projects[project.id]!;
    expect(stored.feedbacks).toEqual([]);
    expect(stored.experiments).toEqual([]);
    expect(stored.stages).toEqual([]);

    const drafts = await generatePlanningStages(project.id);
    const expected = ['in_progress', 'pending', 'pending', 'pending'];
    expect(drafts.map((stage) => stage.status)).toEqual(expected);
    await confirmPlanningStages(project.id, drafts);
    expect((await getSchedule(project.id)).stages.map((stage) => stage.status)).toEqual(expected);
  });

  it('shows the revised schedule in archives, accepts stage files there and exposes them to the mentor while keeping unsynced archive experiments private', async () => {
    // Seed an unsynced experiment for E03 to verify "入排期不等于分享"
    getMockDb().projects['proj-a']!.experiments.push({
      id: 'exp-e03-local',
      project_id: 'proj-a',
      exp_code: 'E03',
      version_tag: 'v1.0',
      title: 'E03 · 私有消融草稿批次',
      env_params: '单卡 4090',
      dataset_version: '评测集 v1.2',
      dataset_verified: true,
      summary: '尚未分享给导师的本地消融记录',
      created_at: '2026-11-28',
      synced_to_mentor: false,
      metrics: [
        {
          id: 'm-e03-1',
          group_name: '消融组 A',
          recall_at_10: 84.5,
          rank_acc: 76.2,
          latency_ms: 48,
          remark_tag: '本方案',
          is_ours: true,
        },
      ],
    });

    renderWithProject('/student/proj-a/experiments/schedule', <ExperimentSchedulePage />);
    expect(await screen.findByText('实验档案材料读取与自动进入排期接口')).toBeInTheDocument();
    expect(await screen.findByText(/已检测到实验档案材料/)).toBeInTheDocument();

    // Auto-read Experiment Archives into schedule -> auto-determines completion & imports result files without auto-sharing unsynced experiments
    fireEvent.click(screen.getByRole('button', { name: '读取实验档案并自动入排期' }));
    await waitFor(() => {
      expect(getMockDb().projects['proj-a']!.stages[0]?.deliverables?.length).toBeGreaterThan(0);
    });
    expect(
      getMockDb().projects['proj-a']!.experiments.find((e) => e.id === 'exp-e03-local')?.synced_to_mentor,
    ).toBe(false);
    fireEvent.click(screen.getByRole('button', { name: 'E01 详情' }));
    expect(await screen.findByRole('link', { name: '前往实验档案提交成果' })).toBeInTheDocument();
    expect(screen.queryByText(/阶段实验成果与结果文件/)).not.toBeInTheDocument();
    expect(screen.queryByLabelText('上传 E01 成果文件')).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: '收起细则' }));

    // Student also unlocks completed schedule rows and edits E01 deliverable description
    fireEvent.click(screen.getByRole('button', { name: '解锁已完成阶段' }));
    const e01DelivInput = screen.getByLabelText('E01 交付物');
    fireEvent.change(e01DelivInput, { target: { value: 'E01 基线结果归档报告（已修订）' } });
    fireEvent.click(screen.getAllByRole('button', { name: '保存排期修订' })[0]!);
    await waitFor(() => {
      expect(getMockDb().projects['proj-a']!.stages[0]?.deliverable).toBe(
        'E01 基线结果归档报告（已修订）',
      );
    });

    const savedVersion = getMockDb().projects['proj-a']!.schedule_version;
    fireEvent.click(screen.getByRole('button', { name: '读取实验档案并自动入排期' }));
    await waitFor(() => {
      expect(useUiStore.getState().toasts).toEqual(expect.arrayContaining([
        expect.objectContaining({ message: `本次没有新增归档材料，当前排期版本为 ${savedVersion}` }),
      ]));
    });
    expect(getMockDb().projects['proj-a']!.schedule_version).toBe(savedVersion);

    fireEvent.click(screen.getByRole('button', { name: 'E01 详情' }));
    fireEvent.click(screen.getByRole('link', { name: '前往实验档案提交成果' }));
    const archiveStage = await screen.findByLabelText('E01 阶段文件归档');
    expect(archiveStage).toHaveTextContent('预期排期交付：E01 基线结果归档报告（已修订）');
    expect(screen.getByText(new RegExp(`读取排期 ${savedVersion}`))).toBeInTheDocument();

    const file = new File(['实验结果'], 'baseline-result.pdf', { type: 'application/pdf' });
    fireEvent.change(within(archiveStage).getByLabelText('为 E01 选择成果文件'), {
      target: { files: [file] },
    });
    fireEvent.change(within(archiveStage).getByLabelText('E01 成果说明'), {
      target: { value: '基线评测指标已人工核对确认（召回率 78.4% · 31ms）' },
    });
    fireEvent.click(within(archiveStage).getByRole('button', { name: '提交成果' }));
    expect(
      await within(archiveStage).findByText(/基线评测指标已人工核对确认（召回率 78\.4% · 31ms）/),
    ).toBeInTheDocument();
    const e01Id = getMockDb().projects['proj-a']!.stages[0]!.id;
    const sfList = getMockDb().stage_files[`proj-a:${e01Id}`] ?? [];
    expect(sfList).toEqual(
      expect.arrayContaining([expect.objectContaining({ file_name: file.name })]),
    );

    // Before student explicitly selects and uploads stage_file to mentor, baseline-result.pdf stays student-private!
    cleanup();
    renderWithProject('/mentor/projects/proj-a/experiments?tab=progress', <MentorInspectPage />);
    expect(await screen.findByText(/已提交：E01_v1\.0_实验档案结果\.md/)).toBeInTheDocument();
    expect(screen.queryByText(/baseline-result\.pdf/)).toBeNull();
    expect(screen.queryByText(/E03_v1\.0_实验档案结果\.md/)).toBeNull();

    // Student explicitly selects & uploads baseline-result.pdf to mentor -> MentorInspectPage now displays it!
    await syncProgressToMentor('proj-a', {
      sync_schedule: true,
      stage_file_ids: sfList.map((f) => f.id),
    });
    cleanup();
    renderWithProject('/mentor/projects/proj-a/experiments?tab=progress', <MentorInspectPage />);
    expect(await screen.findByText(/已提交：E01_v1\.0_实验档案结果\.md.*baseline-result\.pdf/)).toBeInTheDocument();
    expect(screen.queryByText(/E03_v1\.0_实验档案结果\.md/)).toBeNull();
    expect(screen.queryByText(/基线评测指标已人工核对确认/)).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'E01 详情' }));
    expect(
      await screen.findByText(/基线评测指标已人工核对确认（召回率 78\.4% · 31ms）/),
    ).toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: '针对成果给建议' }).length).toBeGreaterThanOrEqual(
      1,
    );
  });

  it('auto-resequences stage numbers & weeks on delete, supports insert-replace position tabs, and moves tasks up/down', async () => {
    renderWithProject('/student/proj-a/experiments/schedule', <ExperimentSchedulePage />);
    expect(await screen.findByText(/计划版本 v2\.0/)).toBeInTheDocument();

    // 1. Unlock completed E01 and delete it -> E02 must automatically become E01 starting at 第1—2周!
    fireEvent.click(screen.getByRole('button', { name: '解锁已完成阶段' }));
    fireEvent.click(screen.getByRole('button', { name: '删除 E01' }));

    const newFirstTitle = screen.getByLabelText('E01 标题') as HTMLInputElement;
    expect(newFirstTitle.value).toContain('E01 ');
    expect(newFirstTitle.value).toContain('轻量重排复现测试');
    expect((screen.getByLabelText('E01 开始周') as HTMLSelectElement).value).toBe('1');
    expect((screen.getByLabelText('E01 结束周') as HTMLSelectElement).value).toBe('2');
    expect(screen.queryByText('开题节点')).toBeNull();
    expect(screen.getByText('第20周')).toBeInTheDocument();

    // 2. Open "+ 新增任务" -> choose "顶替指定位置（原任务自动下移）" at Position 1 -> inserts new E01 and shifts old E01 down to E02!
    fireEvent.click(screen.getByRole('button', { name: '新增任务' }));
    const dialog = screen.getByRole('dialog', { name: '新增排期任务' });
    fireEvent.click(within(dialog).getByRole('button', { name: /第 1 顺位 · 顶替/ }));
    fireEvent.change(within(dialog).getByPlaceholderText(/仿真环境搭建与基线标定实验/), {
      target: { value: '全新首阶段环境标定' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: '加入草案' }));

    expect((screen.getByLabelText('E01 标题') as HTMLInputElement).value).toBe(
      'E01 全新首阶段环境标定',
    );
    expect((screen.getByLabelText('E02 标题') as HTMLInputElement).value).toContain(
      'E02 ',
    );
    expect((screen.getByLabelText('E02 标题') as HTMLInputElement).value).toContain(
      '轻量重排复现测试',
    );
    expect((screen.getByLabelText('E02 开始周') as HTMLSelectElement).value).toBe('3');
    expect((screen.getByLabelText('E02 结束周') as HTMLSelectElement).value).toBe('4');

    // Changing E01 end week via dropdown cascades E02 sequentially without overlap
    fireEvent.change(screen.getByLabelText('E01 结束周'), { target: { value: '4' } });
    expect((screen.getByLabelText('E02 开始周') as HTMLSelectElement).value).toBe('5');
    expect((screen.getByLabelText('E02 结束周') as HTMLSelectElement).value).toBe('6');

    // 3. Move E02 up -> swaps with E01 and re-numbers automatically!
    fireEvent.click(screen.getByRole('button', { name: '上移 E02' }));
    expect((screen.getByLabelText('E01 标题') as HTMLInputElement).value).toContain(
      '轻量重排复现测试',
    );
    expect((screen.getByLabelText('E02 标题') as HTMLInputElement).value).toBe(
      'E02 全新首阶段环境标定',
    );

    fireEvent.click(screen.getByRole('button', { name: '保存排期修订' }));
    expect(await screen.findByText(/计划版本 v3\.0/)).toBeInTheDocument();
  });

  it('hides Step 1 & Step 2 into student on-demand background archive and opens schedule stage details on clicking 详情 tag', async () => {
    renderWithProject('/student/proj-a/planning/candidates', <PlanningCandidatesPage />);
    expect(await screen.findByText(/AI 结合文献、关键词与研究笔记推荐方向并评分/)).toBeInTheDocument();

    fireEvent.click(
      screen.getByRole('button', { name: /AI 分析推荐研究方向 · 工程就业向/ }),
    );
    const archiveBtn = await screen.findByRole('button', { name: '调取隐藏背景分析档案' });
    // Literature guard summary card is removed from main UI; Step 1 & Step 2 stay in hidden archive
    expect(screen.queryByText('文献二次复搜防幻觉核验与方向综合摘要')).toBeNull();
    expect(screen.queryByLabelText('锁定具体课题仅推荐实现方法')).toBeNull();
    expect(screen.queryByText(/文献精读要点拆解汇总/)).toBeNull();
    expect(screen.queryByText(/多篇横向对比提炼的研究空白/)).toBeNull();

    fireEvent.click(archiveBtn);
    expect(await screen.findByText(/文献精读要点拆解汇总/)).toBeInTheDocument();
    expect(screen.getByText(/多篇横向对比提炼的研究空白/)).toBeInTheDocument();
    expect(within(screen.getByRole('group', { name: 'GAP-02' })).getByText('待核实')).toBeInTheDocument();
    expect(within(screen.getByRole('group', { name: 'GAP-01' })).getByText('[论文A, p.4]')).toBeInTheDocument();

    cleanup();
    renderWithProject('/student/proj-a/experiments/schedule', <ExperimentSchedulePage />);
    expect(
      await screen.findByText('紧扣科研规划生成细致排期 · 快速可行性验证与详细工作内容'),
    ).toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: '结合科研规划 AI 细化排期与快检' }),
    ).toBeInTheDocument();

    fireEvent.click(
      screen.getByRole('button', { name: '结合科研规划 AI 细化排期与快检' }),
    );
    await waitFor(() => {
      expect(
        screen.getByRole('button', { name: '结合科研规划 AI 细化排期与快检' }),
      ).not.toBeDisabled();
    });
    // Detailed breakdown is NOT stacked below table until clicking E02 详情
    expect(screen.queryByLabelText('E02 快速验证可行性方法')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'E02 详情' }));
    const e02QuickVal = (await screen.findByLabelText(
      'E02 快速验证可行性方法',
    )) as HTMLTextAreaElement;
    expect(e02QuickVal.value).toContain('小样本快检');

    fireEvent.change(e02QuickVal, {
      target: { value: '1天100条难例样本快速验证分差门控召回不降且耗时减半' },
    });
    fireEvent.click(screen.getAllByRole('button', { name: '保存排期修订' })[0]!);
    expect(await screen.findByText(/计划版本 v3\.0/)).toBeInTheDocument();
  });

  it('supports manual input and saving of an already-decided topic without calling AI', async () => {
    renderWithProject('/student/proj-a/planning/candidates', <PlanningCandidatesPage />);
    expect(await screen.findByText(/当前已选定方向：/)).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: '手动编辑已选课题' }));
    const titleInput = await screen.findByLabelText('已选定课题名称');
    fireEvent.change(titleInput, {
      target: { value: '人工确认：单卡低显存长文档自适应重排实验研究' },
    });
    fireEvent.change(screen.getByLabelText('手动填写做什么研究'), {
      target: { value: '针对长文档密集表格与跨页段落开展单卡低延迟重排精度保持研究。' },
    });
    fireEvent.change(screen.getByLabelText('手动填写怎么做研究'), {
      target: { value: '对比全量基线与分差门控裁剪，完成 3 组随机种子消融实验。' },
    });
    fireEvent.change(screen.getByLabelText('手动填写快检条件'), {
      target: { value: '100 条难例样本跑通评测且峰值显存 ≤18GB' },
    });
    fireEvent.click(screen.getByRole('button', { name: '保存并锁定为当前课题' }));

    expect(
      (await screen.findAllByText('人工确认：单卡低显存长文档自适应重排实验研究')).length,
    ).toBeGreaterThanOrEqual(1);
    expect(getMockDb().projects['proj-a']!.overview.research_question).toBe(
      '人工确认：单卡低显存长文档自适应重排实验研究',
    );
  });

  it('collapses mentor topic rationale by default and displays student submission notifications with top-left red dot and click navigation', async () => {
    renderWithProject('/mentor/overview', <MentorOverviewPage />);
    expect(await screen.findByText('学生选题与进度总览')).toBeInTheDocument();

    // Unread submission notification banner and top-left red dots on student tags
    const banner = screen.getByRole('region', { name: '学生新提交提醒栏' });
    expect(within(banner).getByText(/收到 .* 条学生新上传\/提交内容/)).toBeInTheDocument();
    expect(screen.getByLabelText('林同学标签新提交红点')).toBeInTheDocument();
    expect(screen.getByLabelText('林同学新提交红点')).toBeInTheDocument();

    // Click notification item -> navigates directly into MentorInspectPage
    const firstNoticeBtn = within(banner).getAllByRole('button', { name: /林同学 ·/ })[0]!;
    fireEvent.click(firstNoticeBtn);
    expect(await screen.findByText(/选题进度与实验核查 · 林同学/)).toBeInTheDocument();

    // Switch to progress tab -> rationale is collapsed by default until clicked
    fireEvent.click(screen.getByRole('button', { name: /选题与工作进度/ }));
    expect(await screen.findByText('学生选题与方向定位')).toBeInTheDocument();
    expect(screen.queryByText(/为什么选该方向 · 选题依据/)).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: '展开选题依据' }));
    expect(await screen.findByText(/为什么选该方向 · 选题依据/)).toBeInTheDocument();
  });

  it('displays topic feasibility rationale and toggles Stage 1 quick feasibility validation checkbox in PlanningStagesPage', async () => {
    renderWithProject('/student/proj-a/planning/candidates', <PlanningCandidatesPage />);
    expect(
      (await screen.findAllByText(/可行性分析（为什么可顺利推进不易失败）：/)).length,
    ).toBeGreaterThanOrEqual(1);

    cleanup();
    renderWithProject('/student/proj-a/planning/stages', <PlanningStagesPage />);
    expect(
      await screen.findByText('围绕选定方向分析如何完成课题 · AI 智能体自动生成阶段计划'),
    ).toBeInTheDocument();

    // Unlock done E01 so Stage 1 blueprint adapts to the quick-validation checkbox
    fireEvent.click(screen.getByLabelText(/重置并解锁已完成旧阶段/));

    const quickCheckToggle = screen.getByLabelText(
      '第一阶段设为简单可行性快速验证',
    ) as HTMLInputElement;
    expect(quickCheckToggle.checked).toBe(true);

    // Generate with quick validation checked -> Stage 1 is simple quick feasibility validation
    fireEvent.click(screen.getByRole('button', { name: /AI 生成阶段计划/ }));
    expect(
      await screen.findByDisplayValue('E01 最小闭环简单可行性快速验证'),
    ).toBeInTheDocument();

    // Uncheck quick validation -> Stage 1 directly enters detailed full baseline research
    fireEvent.click(quickCheckToggle);
    expect(quickCheckToggle.checked).toBe(false);
    fireEvent.click(screen.getByRole('button', { name: /AI 生成阶段计划/ }));
    expect(
      await screen.findByDisplayValue('E01 统一评测管线构建与全量基线完整复现'),
    ).toBeInTheDocument();
  });

  it('shows unread mentor feedback as a 10s top-right popup and inside stage detail without inline table banner or pre-generating stages, and lets student choose schedule position on confirm', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const client = new QueryClient({
        defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
      });
      render(
        <QueryClientProvider client={client}>
          <MemoryRouter initialEntries={['/student/proj-a/experiments/schedule']}>
            <Routes>
              <Route
                path="/student/:projectId/experiments/schedule"
                element={<Topbar viewMode="student" projectId="proj-a" />}
              />
            </Routes>
          </MemoryRouter>
        </QueryClientProvider>,
      );
      const studentPopup = await screen.findByRole('alert');
      expect(within(studentPopup).getByText(/收到 1 条导师新下发意见/)).toBeInTheDocument();

      // Auto-dismisses after 10 seconds
      await vi.advanceTimersByTimeAsync(10_100);
      await waitFor(() => {
        expect(screen.queryByRole('alert')).toBeNull();
      });
    } finally {
      vi.useRealTimers();
    }
    cleanup();

    renderWithProject('/student/proj-a/experiments/schedule', <ExperimentSchedulePage />);
    expect(await screen.findByText(/计划版本 v2\.0/)).toBeInTheDocument();
    // Inline table banner is removed; stage row shows top-right red dot + compact 导师意见 (1) tag instead
    expect(screen.queryByRole('region', { name: '排期页导师意见待确认提示' })).toBeNull();
    expect(screen.getByLabelText('E02 导师意见未读红点')).toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: /导师意见 \(1\)/ }).length).toBeGreaterThanOrEqual(1);
    // Before confirmation, still 4 stages (no extra F01 pre-generated)
    expect(screen.queryByText('F01')).toBeNull();

    // Open E02 detail -> mentor feedback is inside the stage detail drawer
    fireEvent.click(screen.getByRole('button', { name: 'E02 详情' }));
    expect(
      await screen.findByText(/本阶段关联导师指导意见（阅读理解后点击确认选择排期落位）/),
    ).toBeInTheDocument();
    expect(
      screen.getAllByText(/已看 E02 v2\.1 数据，召回率 86\.1%/).length,
    ).toBeGreaterThanOrEqual(1);

    fireEvent.click(
      screen.getAllByRole('button', { name: '已看懂 · 确认并选择排期位置' })[0]!,
    );
    expect(
      await screen.findByText('确认导师指导意见 · 选择在排期中的位置'),
    ).toBeInTheDocument();

    // Choose to insert as a new task at position 2
    fireEvent.click(screen.getByRole('button', { name: '插入排期指定位置' }));
    fireEvent.click(screen.getByRole('button', { name: /第 2 顺位/ }));
    fireEvent.change(screen.getByLabelText('导师建议任务标题'), {
      target: { value: '补充 Top-30 与 Top-100 双档对比实验' },
    });
    fireEvent.click(screen.getByRole('button', { name: '确认并应用至排期' }));

    const f01Input = (await screen.findByLabelText('F01 标题')) as HTMLInputElement;
    expect(f01Input.value).toContain('补充 Top-30 与 Top-100 双档对比实验');
    expect(screen.queryByLabelText('E02 导师意见未读红点')).toBeNull();
  });

  it('exposes bidirectional schedule-archive interfaces to read schedule slots and upload Word/PDF/Image/Excel by task_code', async () => {
    const summary = await fetchScheduleSlotsForArchive('proj-a');
    expect(summary.schedule_version).toBe('v2.0');
    expect(summary.accepted_formats.some((fmt) => fmt.includes('.docx'))).toBe(true);
    expect(summary.accepted_formats.some((fmt) => fmt.includes('.pdf'))).toBe(true);
    expect(summary.accepted_formats.some((fmt) => fmt.includes('.png'))).toBe(true);
    expect(summary.accepted_formats.some((fmt) => fmt.includes('.xlsx'))).toBe(true);
    expect(summary.stages.some((s) => s.task_code === 'E01')).toBe(true);

    for (const [name, mime] of [
      ['stage1_report.docx', 'application/vnd.openxmlformats-officedocument.wordprocessingml.document'],
      ['stage1_summary.pdf', 'application/pdf'],
      ['latency_curve.png', 'image/png'],
      ['ablation_metrics.xlsx', 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet'],
    ] as const) {
      const file = new File(['mock-binary-content'], name, { type: mime });
      const uploaded = await uploadArchiveFileToScheduleStage('proj-a', 'E01', file, {
        note: `档案同步 ${name}`,
        source_exp_id: 'exp-01',
        version_tag: 'v1.1',
        update_status: 'in_progress',
      });
      expect(uploaded.deliverable.filename).toBe(name);
      expect(uploaded.deliverable.source_type).toBe('archive');
    }

    const refreshed = await fetchScheduleSlotsForArchive('proj-a');
    const e01 = refreshed.stages?.find((s) => s.task_code === 'E01');
    expect(e01?.deliverables.length).toBeGreaterThanOrEqual(4);
  });

  it('recommends implementation methods instead of new topic titles when a concrete topic exists, scores method fit, and builds stages around the chosen method', async () => {
    const db = getMockDb();
    db.projects['proj-a']!.planning_config.mentor_mode = 'fixed';
    db.projects['proj-a']!.planning_config.mentor_topic_detail =
      '单卡环境下密集表格感知的低延迟多模态重排研究';
    db.projects['proj-a']!.planning_config.keywords = '表格布局感知, 轻量蒸馏, 动态窗口裁剪';

    renderWithProject('/student/proj-a/planning/candidates', <PlanningCandidatesPage />);
    const methodRegion = await screen.findByRole('region', {
      name: '具体课题实现方法方案与适配度比选',
    });
    expect(
      within(methodRegion).getByText(/仅推荐实现方法 · 不改课题题目/),
    ).toBeInTheDocument();

    fireEvent.click(
      screen.getByRole('button', { name: 'AI 推荐具体课题实现方法并评适配度' }),
    );
    expect(
      await within(methodRegion).findByText(/方法方案一：轻量门控预筛 \+ 动态候选窗口裁剪/),
    ).toBeInTheDocument();
    expect(within(methodRegion).getAllByText(/目标契合度：/).length).toBeGreaterThanOrEqual(1);
    expect(within(methodRegion).getAllByText(/方法综合适配度：/).length).toBeGreaterThanOrEqual(1);

    fireEvent.click(
      within(methodRegion).getAllByRole('button', { name: '选定该实现方法' })[0]!,
    );
    expect(
      await within(methodRegion).findByRole('button', { name: '取消选题' }),
    ).toBeInTheDocument();

    cleanup();
    renderWithProject('/student/proj-a/planning/stages', <PlanningStagesPage />);
    expect(await screen.findByText(/围绕选定实现方法建立排期/)).toBeInTheDocument();
    expect(screen.getByText(/已锁定采用实现方法：/)).toBeInTheDocument();
  });

  it('defaults candidate track from career_goal (PhD -> academic, employment -> job), computes dynamic non-fixed scores, and auto-generates archive file sections from schedule', async () => {
    const db = getMockDb();
    db.projects['proj-a']!.planning_config.career_goal = '攻读博士学位与高校学术深造';
    db.projects['proj-a']!.overview.career_goal = '攻读博士学位与高校学术深造';

    renderWithProject('/student/proj-a/planning/candidates', <PlanningCandidatesPage />);
    // Automatically defaults to academic focus when career_goal is PhD/academic
    expect(await screen.findByText('学术深造侧重候选池')).toBeInTheDocument();

    fireEvent.click(
      screen.getByRole('button', { name: /AI 分析推荐研究方向 · 学术深造向/ }),
    );
    await waitFor(() => {
      expect(
        screen.getByRole('button', { name: /AI 分析推荐研究方向 · 学术深造向/ }),
      ).not.toBeDisabled();
    });
    const acadCands = db.projects['proj-a']!.candidates.filter((c) => c.focus_mode === 'academic');
    expect(acadCands.length).toBeGreaterThanOrEqual(2);
    // Feasibility & composite scores vary dynamically per candidate rather than being one fixed constant
    const feasSet = new Set(acadCands.map((c) => c.score_feasibility));
    expect(feasSet.size).toBeGreaterThanOrEqual(2);

    // User can still manually override to job track
    fireEvent.click(screen.getByRole('button', { name: '工程就业侧重' }));
    expect(await screen.findByText('工程就业侧重候选池')).toBeInTheDocument();

    // Add a new schedule stage E05 -> ExperimentArchivesPage automatically generates a new file section for E05
    saveMockScheduleVersion(
      db.projects['proj-a']!,
      [
        ...db.projects['proj-a']!.stages,
        {
          id: 'st-e05-new',
          project_id: 'proj-a',
          task_code: 'E05',
          title: 'E05 跨分布泛化补充验证',
          week_range: '第11—12周',
          deliverable: '跨分布泛化指标Excel与分析PDF',
          status: 'pending',
          progress_note: '待开展',
          plan_version: 'v3.0',
        },
      ],
      '新增 E05 验证排期自动生成档案文件板块',
    );

    cleanup();
    renderWithProject('/student/proj-a/experiments/archives', <StageFileArchivesPage />);
    expect(
      await screen.findByText(/读取排期 v3\.0 · 自动生成 5 个阶段文件归档板块/),
    ).toBeInTheDocument();
    expect(screen.getByLabelText('E05 阶段文件归档')).toBeInTheDocument();
  });

  it('inputs good ideas from Research QA directly into Research Planning via UI dialog and dedicated QA-to-Planning API', async () => {
    renderWithProject('/student/proj-a/qa', <PlanningCandidatesPage />);
    expect(await screen.findByText('科研问答')).toBeInTheDocument();

    // Wait for completed assistant answers to render with "输入科研规划" action
    const pushBtns = await screen.findAllByRole('button', { name: '输入科研规划' });
    expect(pushBtns.length).toBeGreaterThanOrEqual(1);
    fireEvent.click(pushBtns[0]!);

    expect(await screen.findByText('将科研问答好想法输入科研规划')).toBeInTheDocument();
    const titleInput = screen.getByLabelText('研究想法 / 候选课题名称') as HTMLInputElement;
    expect(titleInput.value.length).toBeGreaterThan(0);

    fireEvent.change(titleInput, {
      target: { value: '问答灵感：基于查询分差门控的低延迟两阶段重排研究' },
    });
    fireEvent.change(
      screen.getByLabelText('补充规划关键词（可选，自动合并至选题分析信息）'),
      { target: { value: '查询分差门控，两阶段重排' } },
    );
    fireEvent.click(screen.getByRole('button', { name: '确认输入科研规划' }));

    expect(await screen.findByRole('button', { name: '前往科研规划查看' })).toBeInTheDocument();
    expect(getMockDb().projects['proj-a']!.planning_config.keywords).toContain('查询分差门控');

    // Navigate directly from QA confirmation banner into Research Planning candidates page
    fireEvent.click(screen.getByRole('button', { name: '前往科研规划查看' }));
    expect(
      (await screen.findAllByText('问答灵感：基于查询分差门控的低延迟两阶段重排研究')).length,
    ).toBeGreaterThanOrEqual(1);

    // Verify dedicated POST /planning/qa-ideas interface in fixed-topic mode creates an implementation method candidate
    const db = getMockDb();
    db.projects['proj-a']!.planning_config.mentor_mode = 'fixed';
    db.projects['proj-a']!.planning_config.mentor_topic_detail =
      '老师指定课题：工业文档高精度低延迟检索问答';

    const methodRes = await importQaIdeaToPlanning('proj-a', {
      title: '按表格版面密度自适应分配视觉 Token 方法',
      idea_summary: '先用轻量版面检测区分纯文本页与密集表格页，动态分配视觉 Token 预算',
      auto_select: true,
    });
    expect(methodRes.target).toBe('planning');
    expect(methodRes.candidate_kind).toBe('method');
    expect(methodRes.is_selected).toBe(true);
    expect(methodRes.candidate.locked_topic_title).toBe(
      '老师指定课题：工业文档高精度低延迟检索问答',
    );
    expect(db.projects['proj-a']!.overview.research_question).toContain(
      '老师指定课题：工业文档高精度低延迟检索问答',
    );
  });

  it('replaces 当前已选定 with 取消选题, clears topic and all schedule stages upon unselect, and regenerates fresh schedule after choosing another topic', async () => {
    const db = getMockDb();
    expect(db.projects['proj-a']!.stages.length).toBeGreaterThan(0);

    renderWithProject('/student/proj-a/planning/candidates', <PlanningCandidatesPage />);
    expect(await screen.findByRole('button', { name: '取消选题' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: '当前已选定' })).toBeNull();

    // Click 取消选题 -> unselects current topic AND clears all schedule stages of the old topic
    fireEvent.click(screen.getByRole('button', { name: '取消选题' }));
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: '取消选题' })).toBeNull();
    });
    expect(db.projects['proj-a']!.stages).toHaveLength(0);
    expect(db.projects['proj-a']!.overview.research_question).toBe('');
    expect(db.projects['proj-a']!.candidates.every((c) => !c.is_selected)).toBe(true);

    // Select another candidate topic -> then regenerate fresh stages in PlanningStagesPage
    const selectBtns = screen.getAllByRole('button', { name: '选为此方向' });
    expect(selectBtns.length).toBeGreaterThanOrEqual(2);
    fireEvent.click(selectBtns[1]!);
    expect(await screen.findByRole('button', { name: '取消选题' })).toBeInTheDocument();
    const newlySelectedTitle = db.projects['proj-a']!.overview.research_question;
    expect(newlySelectedTitle.length).toBeGreaterThan(0);

    cleanup();
    renderWithProject('/student/proj-a/planning/stages', <PlanningStagesPage />);
    // Entering PlanningStagesPage does NOT auto-generate stages until user clicks AI 生成阶段计划
    expect(
      await screen.findByText(/当前选定课题尚未生成阶段排期，请点击上方「AI 生成阶段计划」/),
    ).toBeInTheDocument();
    await waitFor(() =>
      expect(screen.getByRole('button', { name: /AI 生成阶段计划/ })).not.toBeDisabled(),
    );
    fireEvent.click(screen.getByRole('button', { name: /AI 生成阶段计划/ }));
    expect(
      await screen.findByDisplayValue('E01 最小闭环简单可行性快速验证'),
    ).toBeInTheDocument();
    // E01 is NOT locked as done anymore because old topic's schedule was cleared
    expect(screen.queryByRole('button', { name: '解锁修改' })).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: '确认并写入排期' }));
    await waitFor(() => {
      expect(db.projects['proj-a']!.stages.length).toBeGreaterThanOrEqual(3);
    });
    expect(db.projects['proj-a']!.stages[0]!.status).toBe('in_progress');
  });

  it('removes AI 规划工坊 tab, shows student red dots on 实验与进度 & 进度排期, binds 1 student tag with topic history, and auto-dismisses popup after 10s while clearing all badges on view', async () => {
    const renderCustom = (initialPath: string, routePattern: string, node: ReactNode) => {
      const client = new QueryClient({
        defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
      });
      return render(
        <QueryClientProvider client={client}>
          <MemoryRouter initialEntries={[initialPath]}>
            <Routes>
              <Route path={routePattern} element={node} />
              <Route path="*" element={node} />
            </Routes>
          </MemoryRouter>
        </QueryClientProvider>,
      );
    };

    // 1. PlanningLayout no longer renders AI 规划工坊
    renderCustom(
      '/student/proj-a/planning/candidates',
      '/student/:projectId/planning/candidates',
      <PlanningLayout />,
    );
    expect(screen.getByRole('button', { name: '选题条件' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '候选比选' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '阶段计划' })).toBeInTheDocument();
    expect(screen.queryByText('AI 规划工坊')).toBeNull();
    cleanup();

    // 2. Student Sidebar & ExperimentsLayout show red dots when unread mentor feedback exists
    renderCustom(
      '/student/proj-a/experiments/archives',
      '/student/:projectId/experiments/archives',
      <Sidebar viewMode="student" projectId="proj-a" />,
    );
    expect(await screen.findByLabelText('实验与进度未读红点')).toBeInTheDocument();
    cleanup();

    renderCustom(
      '/student/proj-a/experiments/archives',
      '/student/:projectId/experiments/archives',
      <ExperimentsLayout />,
    );
    expect(await screen.findByLabelText('进度排期未读红点')).toBeInTheDocument();
    cleanup();

    // 3. Student selects another topic -> emits topic notification & records topic history; Mentor has 1 bound tag for 林同学
    renderWithProject('/student/proj-a/planning/candidates', <PlanningCandidatesPage />);
    fireEvent.click(await screen.findByRole('button', { name: '取消选题' }));
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: '取消选题' })).toBeNull();
    });
    const selectBtns = screen.getAllByRole('button', { name: '选为此方向' });
    fireEvent.click(selectBtns[1]!);
    expect(await screen.findByRole('button', { name: '取消选题' })).toBeInTheDocument();
    cleanup();

    // 4. Mentor Topbar popup auto-dismisses after 10 seconds; viewing student clears ALL red dots & number badges
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      useUiStore.getState().setViewMode('mentor');
      renderCustom(
        '/mentor/overview',
        '/mentor/overview',
        <>
          <Topbar viewMode="mentor" projectId="proj-a" />
          <Sidebar viewMode="mentor" projectId="proj-a" />
          <MentorOverviewPage />
        </>,
      );

      expect(await screen.findByRole('alert')).toBeInTheDocument();
      const filterGroup = screen.getByRole('group', { name: '学生筛选标签' });
      const linFilterButtons = within(filterGroup).getAllByRole('button', { name: /林同学/ });
      expect(linFilterButtons).toHaveLength(1);

      // Advance 10 seconds -> top-right popup auto-dismisses
      await vi.advanceTimersByTimeAsync(10_100);
      await waitFor(() => {
        expect(screen.queryByRole('alert')).toBeNull();
      });
    } finally {
      vi.useRealTimers();
    }
    cleanup();

    // 5. Mentor opens 林同学 guidance/inspect page -> shows 课题修改与切换记录 and clears ALL red dots & number badges
    renderCustom(
      '/mentor/projects/proj-a/guidance',
      '/mentor/projects/:projectId/guidance',
      <>
        <Topbar viewMode="mentor" projectId="proj-a" />
        <Sidebar viewMode="mentor" projectId="proj-a" />
        <MentorGuidancePage />
      </>,
    );
    expect(await screen.findByText(/课题修改与切换记录（林同学）/)).toBeInTheDocument();
    const studentSelect = screen.getByLabelText('学生与课题') as HTMLSelectElement;
    const linOptions = Array.from(studentSelect.options).filter((o) =>
      o.textContent?.includes('林同学'),
    );
    expect(linOptions).toHaveLength(1);

    await waitFor(() => {
      const mentorTab = screen.getByRole('tab', { name: '导师端' });
      expect(mentorTab.textContent?.trim()).toBe('导师端');
      expect(screen.queryByText(/条新提醒/)).toBeNull();
    });
    useUiStore.getState().setViewMode('student');
  });

  it('syncs student project additions and deletions to mentor overview in real time without creating duplicate student tags', async () => {
    const created = await createProject({
      name: '实时同步测试新增课题',
      field: '自然语言处理',
      gpu_spec: 'RTX 4090 × 1',
      career_goal: '算法工程就业',
      research_question: '测试新增课题对导师端实时联动',
    });

    const ovAfterCreate = await getMentorOverview();
    const linRowsAfterCreate = ovAfterCreate.students.filter((s) => s.student_id === 'stu-lin');
    expect(linRowsAfterCreate).toHaveLength(1);
    expect(
      linRowsAfterCreate[0]!.related_projects?.some((rp) => rp.project_id === created.id),
    ).toBe(true);
    expect(
      ovAfterCreate.notifications?.some(
        (n) => n.kind === 'topic' && n.title.includes('新增了课题《实时同步测试新增课题》'),
      ),
    ).toBe(true);

    const delRes = await deleteProject(created.id);
    expect(delRes.deleted_project_id).toBe(created.id);
    expect(delRes.remaining_project_ids).not.toContain(created.id);

    const ovAfterDelete = await getMentorOverview();
    const linRowsAfterDelete = ovAfterDelete.students.filter((s) => s.student_id === 'stu-lin');
    expect(linRowsAfterDelete).toHaveLength(1);
    expect(
      linRowsAfterDelete[0]!.related_projects?.some((rp) => rp.project_id === created.id),
    ).toBe(false);
    expect(
      ovAfterDelete.notifications?.some(
        (n) => n.kind === 'topic' && n.title.includes('移除了课题《实时同步测试新增课题》'),
      ),
    ).toBe(true);
  });
});
