import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  ArrowRight,
  Check,
  Cpu,
  Lock,
  Play,
  Sparkles,
  Terminal,
} from 'lucide-react';
import { useEffect, useState, type FormEvent } from 'react';
import { useNavigate } from 'react-router-dom';
import { StatusTag } from '@/components/common/StatusTag';
import { ScopedCandidateReview } from '@/features/planning/ScopedCandidateReview';
import {
  aiSourceLabel as sourceLabel,
  DEFAULT_AI_MODEL as DEFAULT_MODEL,
  FALLBACK_AI_MODELS as FALLBACK_MODELS,
} from '@/features/planning/modelCatalog';
import { useProjectId } from '@/hooks/useProjectId';
import { invokeMockChat, listAIModels } from '@/services/api/ai';
import {
  confirmPlanningStages,
  generateCandidates,
  generatePlanningStages,
  getPlanningConfig,
} from '@/services/api/planning';
import { createProject, getProjectOverview, ideateProjects } from '@/services/api/projects';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';
import type {
  AIGenerationMeta,
  CandidateTopic,
  IdeatedProjectProposal,
  MentorMode,
  MockChatCompletionResponse,
  PlanningStageDraft,
  PlanWeightMode,
  SelectableAIModel,
} from '@/types/domain';

type StudioTab = 'ideate' | 'candidates' | 'stages' | 'mock_api';

const IDEATE_EXAMPLES = [
  '单卡 RTX 4090 上研究低延迟中文 RAG 检索重排序，偏工程落地与消融实验',
  '医学影像小样本器官分割，重点解决边缘断裂与跨医院域偏移，偏学术深造',
  '代码大模型结合静态分析做自动化单元测试生成与缺陷修复，开源数据集评测',
];

const CANDIDATE_CHIPS = [
  '结合当前课题文献局限与实验笔记观察，生成 3 个可落地的改进方向',
  '围绕现有单卡算力与公开数据集，侧重低延迟工程落地与消融对照',
  '偏学术创新与顶会投稿，聚焦复杂难例归因与跨场景泛化机制',
];

const STAGE_CHIPS = [
  '强化单变量消融实验与统计显著性检验，确保开题前产出可复现图表',
  '按 12 周安排，前 4 周基线与复现，中间 6 周做对比优化，最后 2 周整理开题材料',
  '侧重工程性能压测与显存分析，增加自动化评测脚本与原型验收节点',
];

export function AiStudioPage() {
  const projectId = useProjectId();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);

  const [tab, setTab] = useState<StudioTab>('ideate');
  const [selectedModel, setSelectedModel] = useState('');

  const { data: modelsData } = useQuery({
    queryKey: qk.aiModels(),
    queryFn: listAIModels,
  });
  const models = modelsData && modelsData.length > 0 ? modelsData : FALLBACK_MODELS;
  const activeModel: SelectableAIModel =
    models.find((m) => m.id === selectedModel) ?? models.find((m) => m.is_default) ?? models[0] ?? DEFAULT_MODEL;

  const { data: overview } = useQuery({
    queryKey: qk.projectOverview(projectId),
    queryFn: () => getProjectOverview(projectId),
  });

  const { data: planningConfig } = useQuery({
    queryKey: qk.planningConfig(projectId),
    queryFn: () => getPlanningConfig(projectId),
  });
  const scopedMode = planningConfig?.mentor_mode === 'scoped';
  const mentorScope = planningConfig?.mentor_topic_detail?.trim() ?? '';

  // --- Tab 1: Project Ideation ---
  const [ideaPrompt, setIdeaPrompt] = useState('');
  const [ideaField, setIdeaField] = useState('自然语言处理 · 信息检索');
  const [ideaGpu, setIdeaGpu] = useState('RTX 4090 (24GB) × 1');
  const [ideaGoal, setIdeaGoal] = useState('算法工程就业');
  const [ideaMentorMode, setIdeaMentorMode] = useState<MentorMode>('open');
  const [ideaCount, setIdeaCount] = useState(3);
  const [proposals, setProposals] = useState<IdeatedProjectProposal[]>([]);
  const [ideateMeta, setIdeateMeta] = useState<AIGenerationMeta | null>(null);
  const [pickedProposalIdx, setPickedProposalIdx] = useState<number | null>(null);

  const [createName, setCreateName] = useState('');
  const [createField, setCreateField] = useState('自然语言处理 · 信息检索');
  const [createQuestion, setCreateQuestion] = useState('');
  const [createGpu, setCreateGpu] = useState('RTX 4090 (24GB) × 1');
  const [createGoal, setCreateGoal] = useState('算法工程就业');
  const [createMode, setCreateMode] = useState<MentorMode>('open');
  const [createDegree, setCreateDegree] = useState('学位论文与可复现实验');
  const [createSkill, setCreateSkill] = useState('');
  const [createDatasets, setCreateDatasets] = useState<
    Array<{ name: string; status: 'ready' | 'pending' }>
  >([]);
  const [createCandidates, setCreateCandidates] = useState<
    Array<{ title: string; source_tag: string; reason: string }>
  >([]);

  const applyProposal = (pr: IdeatedProjectProposal, idx: number) => {
    setPickedProposalIdx(idx);
    setCreateName(pr.name);
    setCreateField(pr.field || ideaField);
    setCreateQuestion(pr.research_question || '');
    setCreateGpu(pr.gpu_spec || ideaGpu);
    setCreateGoal(pr.career_goal || ideaGoal);
    setCreateMode(pr.mentor_mode || ideaMentorMode);
    setCreateDegree(pr.degree_req || '学位论文与可复现实验');
    setCreateSkill(pr.skill_focus || '');
    setCreateDatasets(pr.suggested_datasets ?? []);
    setCreateCandidates(pr.initial_candidates ?? []);
  };

  const ideateMut = useMutation({
    mutationFn: () =>
      ideateProjects({
        prompt: ideaPrompt.trim(),
        field: ideaField.trim() || undefined,
        gpu_spec: ideaGpu.trim() || undefined,
        career_goal: ideaGoal.trim() || undefined,
        mentor_mode: ideaMentorMode,
        count: ideaCount,
        model: activeModel.id,
      }),
    onSuccess: (res) => {
      setProposals(res.proposals);
      setIdeateMeta(res.meta);
      if (res.proposals[0]) {
        applyProposal(res.proposals[0], 0);
      }
      pushToast(`模型 ${res.meta.model_name} 已生成 ${res.proposals.length} 套课题方案`, 'success');
    },
    onError: (err) => {
      const action = classifyApiError(err, { scene: 'planning' });
      pushToast(
        action.kind === 'toast' || action.kind === 'error_state' ? action.message : '课题构思失败',
        'error',
      );
    },
  });

  const createProjectMut = useMutation({
    mutationFn: createProject,
    onSuccess: (created) => {
      void queryClient.invalidateQueries({ queryKey: qk.projects() });
      pushToast(`已创建课题空间「${created.name}」`, 'success');
      navigate(`/student/${created.id}/planning/candidates`);
    },
    onError: (err) => {
      const action = classifyApiError(err);
      pushToast(action.kind === 'error_state' ? action.message : '创建课题失败', 'error');
    },
  });

  const handleCreateProject = (e: FormEvent) => {
    e.preventDefault();
    if (!createName.trim()) return;
    createProjectMut.mutate({
      name: createName.trim(),
      field: createField.trim(),
      gpu_spec: createGpu.trim(),
      career_goal: createGoal.trim(),
      research_question: createQuestion.trim() || '待拟定核心研究问题',
      mentor_mode: createMode,
      degree_req: createDegree.trim(),
      skill_focus: createSkill.trim(),
      datasets: createDatasets,
      initial_candidates: createMode === 'scoped' ? [] : createCandidates,
    });
  };

  // --- Tab 2: Candidate Generation ---
  const [candPrompt, setCandPrompt] = useState('');
  const [candCount, setCandCount] = useState(3);
  const [candIncludePapers, setCandIncludePapers] = useState(true);
  const [candIncludeNotes, setCandIncludeNotes] = useState(true);
  const [candMode, setCandMode] = useState<PlanWeightMode>('job');
  const [generatedCandidates, setGeneratedCandidates] = useState<CandidateTopic[]>([]);
  const [candMeta, setCandMeta] = useState<AIGenerationMeta | null>(null);

  const genCandMut = useMutation({
    mutationFn: () =>
      generateCandidates(projectId, {
        prompt: candPrompt.trim() || undefined,
        count: candCount,
        include_papers: candIncludePapers,
        include_notes: candIncludeNotes,
        mode: candMode,
        model: activeModel.id,
      }),
    onSuccess: (res) => {
      setGeneratedCandidates(res.items.filter((candidate) => !candidate.pending_review));
      setCandMeta(res.meta);
      void queryClient.invalidateQueries({ queryKey: ['p', projectId, 'candidates'] });
      pushToast(
        scopedMode
          ? `已生成 ${res.items.length} 个待确认的候选方向`
          : `模型 ${res.meta.model_name} 已生成 ${res.items.length} 个候选方向并写入当前课题`,
        'success',
      );
    },
    onError: (err) => {
      const action = classifyApiError(err, { scene: 'planning' });
      pushToast(
        action.kind === 'toast' || action.kind === 'error_state' ? action.message : '生成候选失败',
        'error',
      );
    },
  });

  // --- Tab 3: Custom Stage Planning ---
  const [stagePrompt, setStagePrompt] = useState('');
  const [stageWeeks, setStageWeeks] = useState(10);
  const [stageCount, setStageCount] = useState(4);
  const [stageIncludePapers, setStageIncludePapers] = useState(true);
  const [stageIncludeNotes, setStageIncludeNotes] = useState(true);
  const [stageDrafts, setStageDrafts] = useState<PlanningStageDraft[]>([]);

  useEffect(() => {
    setGeneratedCandidates([]);
    setCandMeta(null);
    setStageDrafts([]);
  }, [projectId]);

  const genStageMut = useMutation({
    mutationFn: () =>
      generatePlanningStages(projectId, {
        prompt: stagePrompt.trim() || undefined,
        total_weeks: stageWeeks,
        stage_count: stageCount,
        include_papers: stageIncludePapers,
        include_notes: stageIncludeNotes,
        model: activeModel.id,
        force_regenerate: true,
      }),
    onSuccess: (drafts) => {
      setStageDrafts(drafts.map((d) => ({ ...d })));
      const first = drafts[0];
      pushToast(
        `模型 ${first?.ai_model || activeModel.id} 已生成 ${drafts.length} 个定制阶段规划`,
        'success',
      );
    },
    onError: (err) => {
      const action = classifyApiError(err, { scene: 'planning' });
      pushToast(
        action.kind === 'toast' || action.kind === 'error_state' ? action.message : '生成阶段规划失败',
        'error',
      );
    },
  });

  const confirmStageMut = useMutation({
    mutationFn: () => confirmPlanningStages(projectId, stageDrafts),
    onSuccess: (res) => {
      void queryClient.invalidateQueries({ queryKey: qk.schedule(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.scheduleVersions(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.planningStagesDraft(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      pushToast(`已确认规划并写入进度排期（新版本 ${res.version_tag}）`, 'success');
    },
    onError: (err) => {
      const action = classifyApiError(err, { scene: 'planning' });
      pushToast(
        action.kind === 'toast' || action.kind === 'error_state' ? action.message : '写入排期失败',
        'error',
      );
    },
  });

  const updateStageDraft = (id: string, patch: Partial<PlanningStageDraft>) => {
    setStageDrafts((prev) =>
      prev.map((item) => (item.id === id && item.status !== 'done' ? { ...item, ...patch } : item)),
    );
  };

  // --- Tab 4: Mock AI Model Micro-Endpoint Playground ---
  const [mockPrompt, setMockPrompt] = useState(
    '请结合单卡 RTX 4090 算力限制，为低资源检索增强问答课题提出一个可复现的单变量消融实验建议。',
  );
  const [mockResult, setMockResult] = useState<MockChatCompletionResponse | null>(null);

  const mockChatMut = useMutation({
    mutationFn: () =>
      invokeMockChat({
        model: activeModel.id,
        messages: [
          { role: 'system', content: '你是研究生科研规划助手。' },
          { role: 'user', content: mockPrompt.trim() },
        ],
      }),
    onSuccess: (res) => {
      setMockResult(res);
      pushToast(`模拟模型接口已返回 ${res.model} 的响应`, 'success');
    },
    onError: (err) => {
      const action = classifyApiError(err);
      pushToast(action.kind === 'error_state' ? action.message : '调用模拟模型接口失败', 'error');
    },
  });

  return (
    <div className="space-y-4">
      {/* Unified Multi-Model Selector */}
      <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-4 shadow-[var(--shadow-sm)]">
        <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <Cpu className="h-4 w-4 text-[var(--primary-navy)]" />
            <h2 className="text-[14px] font-bold text-[var(--navy-dark)]">选择 AI 模型</h2>
            <StatusTag tone={activeModel.mode === 'live' ? 'green' : 'blue'}>
              {activeModel.mode === 'live' ? '实时外部 API' : '本地模拟 AI 模型接口'}
            </StatusTag>
          </div>
          <div className="flex items-center gap-3">
            <span className="font-mono text-[11.5px] text-[var(--muted)]">
              {activeModel.endpoint || '由后端模型路由调用'}
            </span>
            <button
              type="button"
              onClick={() => navigate(`/student/${projectId}/experiments/schedule`)}
              className="inline-flex items-center gap-1 rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[11.5px] font-medium hover:bg-[var(--surface-hover)]"
            >
              查看进度排期
              <ArrowRight className="h-3 w-3" />
            </button>
          </div>
        </div>

        <div className="grid grid-cols-3 gap-2.5">
          {models.map((m) => {
            const active = m.id === activeModel.id;
            return (
              <button
                key={m.id}
                type="button"
                onClick={() => setSelectedModel(m.id)}
                className={`rounded-[9px] border px-3 py-2.5 text-left transition-colors ${
                  active
                    ? 'border-[var(--primary-navy)] bg-[#f4f8fe] shadow-[var(--shadow-sm)]'
                    : 'border-[var(--line)] bg-[var(--surface-subtle)] hover:border-[#cbd5e1] hover:bg-white'
                }`}
              >
                <div className="flex items-center justify-between gap-2">
                  <strong className="text-[12.5px] text-[var(--navy-dark)]">{m.label}</strong>
                  <StatusTag tone={m.mode === 'live' ? 'green' : 'neutral'}>
                    {m.mode === 'live' ? '实时' : '模拟'}
                  </StatusTag>
                </div>
                <div className="mt-1 text-[11.5px] leading-snug text-[var(--muted)]">
                  {m.specialty}
                </div>
              </button>
            );
          })}
        </div>
      </div>

      {/* Studio Tabs */}
      <div className="inline-flex flex-wrap gap-[3px] rounded-[8px] bg-[#eaeff5] p-[3px]">
        {(
          [
            ['ideate', '自主构思新课题'],
            ['candidates', '智能生成候选方向'],
            ['stages', '定制阶段内容规划'],
            ['mock_api', '模拟 AI 接口测试台'],
          ] as Array<[StudioTab, string]>
        ).map(([key, label]) => (
          <button
            key={key}
            type="button"
            onClick={() => setTab(key)}
            className={`rounded-[6px] px-3.5 py-1.5 text-[12.5px] font-semibold ${
              tab === key
                ? 'bg-white text-[var(--primary-navy)] shadow-[var(--shadow-sm)]'
                : 'text-[var(--ink-secondary)] hover:text-[var(--navy-dark)]'
            }`}
          >
            {label}
          </button>
        ))}
      </div>

      {/* TAB 1: Project Ideation */}
      {tab === 'ideate' && (
        <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,1.2fr)] items-start gap-4">
          <div className="rounded-[12px] border border-[var(--line)] bg-white p-5 shadow-[var(--shadow-sm)]">
            <h3 className="text-[14.5px] font-bold text-[var(--navy-dark)]">
              1. 描述研究构想与资源约束
            </h3>
            <p className="mt-1 text-[12px] text-[var(--muted)]">
              当前将通过所选模型 <strong>{activeModel.label}</strong> 生成差异化课题方案
            </p>

            <div className="mt-3 space-y-3 text-[12.5px]">
              <div>
                <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                  你想研究什么方向 / 解决什么问题？
                </label>
                <textarea
                  rows={4}
                  value={ideaPrompt}
                  onChange={(e) => setIdeaPrompt(e.target.value)}
                  placeholder="输入研究兴趣、课程项目背景、论文痛点或目标应用场景…"
                  className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-2 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
                />
                <div className="mt-1.5 flex flex-wrap gap-1.5">
                  {IDEATE_EXAMPLES.map((ex, i) => (
                    <button
                      key={ex}
                      type="button"
                      onClick={() => setIdeaPrompt(ex)}
                      className="rounded-full border border-[var(--line-strong)] bg-[var(--surface-subtle)] px-2.5 py-0.5 text-[11px] text-[var(--ink-secondary)] hover:border-[var(--primary-navy)] hover:text-[var(--primary-navy)]"
                    >
                      示例 {i + 1}
                    </button>
                  ))}
                </div>
              </div>

              <div className="grid grid-cols-2 gap-2.5">
                <div>
                  <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                    学科领域
                  </label>
                  <input
                    value={ideaField}
                    onChange={(e) => setIdeaField(e.target.value)}
                    className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
                  />
                </div>
                <div>
                  <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                    算力条件
                  </label>
                  <input
                    value={ideaGpu}
                    onChange={(e) => setIdeaGpu(e.target.value)}
                    className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
                  />
                </div>
              </div>

              <div className="grid grid-cols-3 gap-2.5">
                <div>
                  <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                    毕业去向
                  </label>
                  <input
                    value={ideaGoal}
                    onChange={(e) => setIdeaGoal(e.target.value)}
                    className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
                  />
                </div>
                <div>
                  <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                    导师模式
                  </label>
                  <select
                    value={ideaMentorMode}
                    onChange={(e) => setIdeaMentorMode(e.target.value as MentorMode)}
                    className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-2 py-1.5"
                  >
                    <option value="open">允许自主选题</option>
                    <option value="scoped">限定研究方向</option>
                    <option value="multiple">提供多个候选</option>
                    <option value="fixed">已指定课题</option>
                  </select>
                </div>
                <div>
                  <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                    方案数量
                  </label>
                  <select
                    value={ideaCount}
                    onChange={(e) => setIdeaCount(Number(e.target.value))}
                    className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-2 py-1.5"
                  >
                    <option value={2}>2 套</option>
                    <option value={3}>3 套</option>
                    <option value={4}>4 套</option>
                  </select>
                </div>
              </div>

              <button
                type="button"
                disabled={!ideaPrompt.trim() || ideateMut.isPending}
                onClick={() => ideateMut.mutate()}
                className="inline-flex w-full items-center justify-center gap-1.5 rounded-[7px] bg-[var(--primary-navy)] py-2 text-[13px] font-semibold text-white hover:bg-[#163a69] disabled:opacity-50"
              >
                <Sparkles className="h-4 w-4" />
                {ideateMut.isPending ? '模型构思生成中…' : `使用 ${activeModel.id} 生成课题方案`}
              </button>
            </div>
          </div>

          <div className="space-y-4">
            <div className="rounded-[12px] border border-[var(--line)] bg-white p-5 shadow-[var(--shadow-sm)]">
              <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
                <h3 className="text-[14.5px] font-bold text-[var(--navy-dark)]">
                  2. 生成的课题方案
                </h3>
                {ideateMeta && (
                  <span className="text-[11.5px] text-[var(--muted)]">
                    {sourceLabel(ideateMeta.source)} · {ideateMeta.model_name}
                    {ideateMeta.tokens_in !== undefined && ideateMeta.tokens_out !== undefined
                      ? ` · Tokens ${ideateMeta.tokens_in}/${ideateMeta.tokens_out}`
                      : ''}
                  </span>
                )}
              </div>

              {proposals.length === 0 ? (
                <div className="rounded-[8px] border border-dashed border-[var(--line-strong)] bg-[var(--surface-subtle)] px-4 py-8 text-center text-[12.5px] text-[var(--muted)]">
                  在左侧输入研究方向并点击生成，模型将产出多套具体课题方案与初始候选方向。
                </div>
              ) : (
                <div className="space-y-2.5">
                  {proposals.map((pr, idx) => {
                    const active = pickedProposalIdx === idx;
                    return (
                      <button
                        key={`${pr.name}-${idx}`}
                        type="button"
                        onClick={() => applyProposal(pr, idx)}
                        className={`w-full rounded-[9px] border p-3.5 text-left transition-colors ${
                          active
                            ? 'border-[var(--primary-navy)] bg-[#f4f8fe]'
                            : 'border-[var(--line)] bg-[var(--surface-subtle)] hover:bg-white'
                        }`}
                      >
                        <div className="flex items-start justify-between gap-2">
                          <strong className="text-[13.5px] text-[var(--navy-dark)]">
                            {pr.name}
                          </strong>
                          <StatusTag tone={active ? 'green' : 'neutral'}>
                            {active ? (
                              <span className="inline-flex items-center gap-0.5">
                                <Check className="h-3 w-3" /> 已选用
                              </span>
                            ) : (
                              '选用此方案'
                            )}
                          </StatusTag>
                        </div>
                        <div className="mt-1 text-[12px] text-[var(--primary-navy)]">
                          研究问题：{pr.research_question}
                        </div>
                        <div className="mt-1 text-[12px] text-[var(--ink-secondary)]">
                          {pr.rationale}
                        </div>
                        <div className="mt-1.5 text-[11px] text-[var(--muted)]">
                          建议数据集 {pr.suggested_datasets.length} 个 · 初始候选方向{' '}
                          {pr.initial_candidates.length} 个 · 能力侧重：{pr.skill_focus}
                        </div>
                      </button>
                    );
                  })}
                </div>
              )}
            </div>

            {createName && (
              <form
                onSubmit={handleCreateProject}
                className="rounded-[12px] border border-[var(--line)] bg-white p-5 shadow-[var(--shadow-sm)]"
              >
                <h3 className="mb-3 text-[14.5px] font-bold text-[var(--navy-dark)]">
                  3. 微调并一键创建新课题空间
                </h3>
                <div className="space-y-2.5 text-[12.5px]">
                  <input
                    required
                    aria-label="新课题名称"
                    value={createName}
                    onChange={(e) => setCreateName(e.target.value)}
                    className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 font-semibold"
                  />
                  <input
                    aria-label="核心研究问题"
                    value={createQuestion}
                    onChange={(e) => setCreateQuestion(e.target.value)}
                    className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5"
                  />
                  <div className="flex items-center justify-between gap-2 pt-1">
                    <span className="text-[11.5px] text-[var(--muted)]">
                      将同步初始化 {createDatasets.length} 项数据集条件与 {createCandidates.length}{' '}
                      个候选方向
                    </span>
                    <button
                      type="submit"
                      disabled={createProjectMut.isPending}
                      className="rounded-[7px] bg-[var(--teal)] px-4 py-1.5 text-[12.5px] font-semibold text-white hover:bg-[#0d635c] disabled:opacity-50"
                    >
                      {createProjectMut.isPending ? '创建中…' : '一键创建新课题空间'}
                    </button>
                  </div>
                </div>
              </form>
            )}
          </div>
        </div>
      )}

      {/* TAB 2: Autonomous Candidate Generation */}
      {tab === 'candidates' && (
        <div className="space-y-4">
          <div className="rounded-[12px] border border-[var(--line)] bg-white p-5 shadow-[var(--shadow-sm)]">
            <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
              <div>
                <h3 className="text-[14.5px] font-bold text-[var(--navy-dark)]">
                  为当前课题智能生成候选研究方向
                </h3>
                <p className="mt-0.5 text-[12px] text-[var(--muted)]">
                  当前课题：<strong>{overview?.name || projectId}</strong> · 算力：
                  {planningConfig?.gpu_spec || '默认'} · 导师模式：
                  {planningConfig?.mentor_mode || 'open'}
                </p>
              </div>
              <div className="flex flex-wrap items-center gap-2.5 text-[12px]">
                <label className="inline-flex items-center gap-1">
                  <input
                    type="checkbox"
                    checked={candIncludePapers}
                    onChange={(e) => setCandIncludePapers(e.target.checked)}
                  />
                  结合课题文献
                </label>
                <label className="inline-flex items-center gap-1">
                  <input
                    type="checkbox"
                    checked={candIncludeNotes}
                    onChange={(e) => setCandIncludeNotes(e.target.checked)}
                  />
                  结合笔记批注
                </label>
                <select
                  aria-label="候选生成数量"
                  value={candCount}
                  onChange={(e) => setCandCount(Number(e.target.value))}
                  className="rounded-[6px] border border-[var(--line-strong)] bg-white px-2 py-1 text-[12px]"
                >
                  <option value={2}>生成 2 个</option>
                  <option value={3}>生成 3 个</option>
                  <option value={4}>生成 4 个</option>
                </select>
                <select
                  aria-label="综合分权重侧重"
                  value={candMode}
                  onChange={(e) => setCandMode(e.target.value as PlanWeightMode)}
                  className="rounded-[6px] border border-[var(--line-strong)] bg-white px-2 py-1 text-[12px]"
                >
                  <option value="job">工程就业侧重</option>
                  <option value="academic">学术深造侧重</option>
                </select>
              </div>
            </div>

            <textarea
              rows={3}
              value={candPrompt}
              onChange={(e) => setCandPrompt(e.target.value)}
              placeholder="输入你的研究想法、痛点、关注技术路线或约束条件（留空则由模型自动结合当前课题文献与条件发散）…"
              className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-2 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
            />

            <div className="mt-2.5 flex flex-wrap items-center justify-between gap-2">
              <div className="flex flex-wrap gap-1.5">
                {CANDIDATE_CHIPS.map((chip, idx) => (
                  <button
                    key={chip}
                    type="button"
                    onClick={() => setCandPrompt(chip)}
                    className="rounded-full border border-[var(--line-strong)] bg-[var(--surface-subtle)] px-2.5 py-0.5 text-[11px] text-[var(--ink-secondary)] hover:border-[var(--primary-navy)] hover:text-[var(--primary-navy)]"
                  >
                    {idx === 0 ? '从文献局限切入' : idx === 1 ? '偏单卡工程落地' : '偏学术创新深造'}
                  </button>
                ))}
              </div>
              <button
                type="button"
                disabled={genCandMut.isPending || (scopedMode && !mentorScope)}
                onClick={() => genCandMut.mutate()}
                className="inline-flex items-center gap-1.5 rounded-[7px] bg-[var(--primary-navy)] px-4 py-1.5 text-[12.5px] font-semibold text-white hover:bg-[#163a69] disabled:opacity-50"
              >
                <Sparkles className="h-3.5 w-3.5" />
                {genCandMut.isPending
                  ? '模型生成与门槛评估中…'
                  : `使用 ${activeModel.id} 生成候选方向`}
              </button>
            </div>
          </div>

          {candMeta && (
            <div className="rounded-[10px] border border-[#c9dbf3] bg-[#f4f8fe] px-4 py-2.5 text-[12px] text-[var(--ink-secondary)]">
              <strong className="text-[var(--navy-dark)]">
                {sourceLabel(candMeta.source)}（{candMeta.model_name}）
              </strong>
              {candMeta.context_summary && ` · ${candMeta.context_summary}`}
              {candMeta.tokens_in !== undefined && candMeta.tokens_out !== undefined
                ? ` · Tokens ${candMeta.tokens_in}/${candMeta.tokens_out}`
                : ''}
              {scopedMode ? ' · 请审阅范围依据并确认入池。' : ' · 已写入当前课题候选池，可在「候选比选」中排序与选定。'}
            </div>
          )}

          {scopedMode && (mentorScope ? (
            <ScopedCandidateReview projectId={projectId} mode={candMode} scope={mentorScope} />
          ) : (
            <button type="button" onClick={() => navigate(`/student/${projectId}/planning/conditions`)}
              className="text-[12px] font-medium text-[var(--primary-navy)] hover:underline">
              前往选题条件补充导师划定范围
            </button>
          ))}

          {generatedCandidates.length > 0 && (
            <div className="grid grid-cols-2 gap-3.5">
              {generatedCandidates.map((c) => (
                <div
                  key={c.id}
                  className="rounded-[12px] border border-[var(--line)] bg-white p-4 shadow-[var(--shadow-sm)]"
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-[11.5px] text-[var(--muted)]">
                      {c.code} · {c.source_tag}
                    </span>
                    <StatusTag
                      tone={
                        c.gate_status === 'ready'
                          ? 'green'
                          : c.gate_status === 'data_pending'
                            ? 'amber'
                            : 'red'
                      }
                    >
                      {c.gate_status === 'ready'
                        ? '条件满足'
                        : c.gate_status === 'data_pending'
                          ? '数据待核实'
                          : '超出预算'}
                    </StatusTag>
                  </div>
                  <h4 className="mt-1.5 text-[14.5px] font-bold text-[var(--navy-dark)]">
                    {c.title}
                  </h4>
                  <p className="mt-1 text-[12px] text-[var(--ink-secondary)]">{c.reason}</p>
                  <div className="mt-2.5 flex items-center justify-between border-t border-[var(--line)] pt-2 text-[12px]">
                    <span>
                      意义 {c.score_meaning ?? '—'} · 改进 {c.score_innovation ?? '—'} · 条件{' '}
                      {c.score_feasibility ?? '待核实'}
                    </span>
                    <strong className="tabular-nums text-[15px] text-[var(--primary-navy)]">
                      综合分 {c.composite_score !== null ? c.composite_score.toFixed(2) : '—'}
                    </strong>
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      )}

      {/* TAB 3: Customized Stage Content Planning */}
      {tab === 'stages' && (
        <div className="space-y-4">
          <div className="rounded-[12px] border border-[var(--line)] bg-white p-5 shadow-[var(--shadow-sm)]">
            <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
              <div>
                <h3 className="text-[14.5px] font-bold text-[var(--navy-dark)]">
                  定制阶段研究内容与交付物规划
                </h3>
                <p className="mt-0.5 text-[12px] text-[var(--muted)]">
                  结合当前课题 <strong>{overview?.name || projectId}</strong> 生成可编辑规划；已完成（done）阶段自动锁定
                </p>
              </div>
              <div className="flex flex-wrap items-center gap-2 text-[12px]">
                <label className="inline-flex items-center gap-1">
                  <input
                    type="checkbox"
                    checked={stageIncludePapers}
                    onChange={(e) => setStageIncludePapers(e.target.checked)}
                  />
                  结合课题文献
                </label>
                <label className="inline-flex items-center gap-1">
                  <input
                    type="checkbox"
                    checked={stageIncludeNotes}
                    onChange={(e) => setStageIncludeNotes(e.target.checked)}
                  />
                  结合笔记批注
                </label>
                <select
                  aria-label="规划总周期"
                  value={stageWeeks}
                  onChange={(e) => setStageWeeks(Number(e.target.value))}
                  className="rounded-[6px] border border-[var(--line-strong)] bg-white px-2 py-1 text-[12px]"
                >
                  <option value={8}>总周期 8 周</option>
                  <option value={10}>总周期 10 周</option>
                  <option value={12}>总周期 12 周</option>
                  <option value={16}>总周期 16 周</option>
                </select>
                <select
                  aria-label="规划阶段数量"
                  value={stageCount}
                  onChange={(e) => setStageCount(Number(e.target.value))}
                  className="rounded-[6px] border border-[var(--line-strong)] bg-white px-2 py-1 text-[12px]"
                >
                  <option value={3}>3 个阶段</option>
                  <option value={4}>4 个阶段</option>
                  <option value={5}>5 个阶段</option>
                  <option value={6}>6 个阶段</option>
                </select>
              </div>
            </div>

            <textarea
              rows={3}
              value={stagePrompt}
              onChange={(e) => setStagePrompt(e.target.value)}
              placeholder="输入你的个性化规划要求：如重点实验设计、必须包含的验证步骤、开题或投稿节点要求…"
              className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-2 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
            />

            <div className="mt-2.5 flex flex-wrap items-center justify-between gap-2">
              <div className="flex flex-wrap gap-1.5">
                {STAGE_CHIPS.map((chip, idx) => (
                  <button
                    key={chip}
                    type="button"
                    onClick={() => setStagePrompt(chip)}
                    className="rounded-full border border-[var(--line-strong)] bg-[var(--surface-subtle)] px-2.5 py-0.5 text-[11px] text-[var(--ink-secondary)] hover:border-[var(--primary-navy)] hover:text-[var(--primary-navy)]"
                  >
                    {idx === 0 ? '强化消融与显著性' : idx === 1 ? '12周开题全流程' : '工程压测原型向'}
                  </button>
                ))}
              </div>
              <button
                type="button"
                disabled={genStageMut.isPending}
                onClick={() => genStageMut.mutate()}
                className="inline-flex items-center gap-1.5 rounded-[7px] bg-[var(--primary-navy)] px-4 py-1.5 text-[12.5px] font-semibold text-white hover:bg-[#163a69] disabled:opacity-50"
              >
                <Sparkles className="h-3.5 w-3.5" />
                {genStageMut.isPending ? '生成规划中…' : `使用 ${activeModel.id} 生成阶段规划`}
              </button>
            </div>
          </div>

          {stageDrafts.length > 0 && (
            <div className="rounded-[12px] border border-[var(--line)] bg-white p-5 shadow-[var(--shadow-sm)]">
              <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
                <div>
                  <h4 className="text-[14px] font-bold text-[var(--navy-dark)]">
                    生成结果预览与微调（共 {stageDrafts.length} 个阶段）
                  </h4>
                  <div className="text-[11.5px] text-[var(--muted)]">
                    {sourceLabel(stageDrafts[0]?.ai_source)} · 模型{' '}
                    {stageDrafts[0]?.ai_model || activeModel.id}
                    {stageDrafts[0]?.context_summary ? ` · ${stageDrafts[0].context_summary}` : ''}
                  </div>
                </div>
                <button
                  type="button"
                  disabled={confirmStageMut.isPending || genStageMut.isPending || !stageDrafts[0]?.base_version}
                  onClick={() => confirmStageMut.mutate()}
                  className="rounded-[7px] bg-[var(--teal)] px-4 py-1.5 text-[12.5px] font-semibold text-white hover:bg-[#0d635c] disabled:opacity-50"
                >
                  {confirmStageMut.isPending ? '写入中…' : '确认并写入进度排期'}
                </button>
              </div>

              <div className="grid grid-cols-2 gap-3.5">
                {stageDrafts.map((d) => {
                  const locked = d.status === 'done';
                  return (
                    <div
                      key={d.id}
                      className="rounded-[10px] border border-[var(--line)] bg-[var(--surface-subtle)] p-4"
                    >
                      <div className="flex items-center justify-between gap-2">
                        <strong className="flex items-center gap-1 text-[13px] text-[var(--navy-dark)]">
                          <span>{d.stage_label}</span>
                          {locked && <Lock className="h-3 w-3 text-[var(--muted)]" />}
                        </strong>
                        <StatusTag tone={locked ? 'green' : d.status === 'in_progress' ? 'blue' : 'neutral'}>
                          {locked ? '已完成（锁定）' : d.status === 'in_progress' ? '进行中' : '待开展'}
                        </StatusTag>
                      </div>
                      {locked ? (
                        <p className="mt-2 text-[12px] text-[var(--ink-secondary)]">
                          {d.description}
                        </p>
                      ) : (
                        <div className="mt-2 space-y-2 text-[12px]">
                          <div className="grid grid-cols-[72px_minmax(0,1fr)_96px] gap-1.5">
                            <input
                              value={d.task_code}
                              onChange={(e) => updateStageDraft(d.id, { task_code: e.target.value })}
                              className="rounded-[6px] border border-[var(--line)] bg-white px-2 py-1 font-mono text-[11.5px]"
                            />
                            <input
                              value={d.title}
                              onChange={(e) => updateStageDraft(d.id, { title: e.target.value })}
                              className="rounded-[6px] border border-[var(--line)] bg-white px-2 py-1"
                            />
                            <input
                              value={d.week_range}
                              onChange={(e) => updateStageDraft(d.id, { week_range: e.target.value })}
                              className="rounded-[6px] border border-[var(--line)] bg-white px-2 py-1 text-[11.5px]"
                            />
                          </div>
                          {d.deliverable !== undefined && (
                            <input
                              value={d.deliverable}
                              onChange={(e) => updateStageDraft(d.id, { deliverable: e.target.value })}
                              placeholder="阶段可验收交付物…"
                              className="w-full rounded-[6px] border border-[var(--line)] bg-white px-2.5 py-1 text-[11.5px] text-[var(--primary-navy)]"
                            />
                          )}
                          <textarea
                            rows={3}
                            value={d.description}
                            onChange={(e) => updateStageDraft(d.id, { description: e.target.value })}
                            className="w-full rounded-[6px] border border-[var(--line)] bg-white px-2.5 py-1.5 text-[12px] text-[var(--ink-secondary)]"
                          />
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            </div>
          )}
        </div>
      )}

      {/* TAB 4: Simulated AI Model Micro-Endpoint Playground */}
      {tab === 'mock_api' && (
        <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)] items-start gap-4">
          <div className="rounded-[12px] border border-[var(--line)] bg-white p-5 shadow-[var(--shadow-sm)]">
            <div className="mb-2 flex items-center gap-2">
              <Terminal className="h-4 w-4 text-[var(--primary-navy)]" />
              <h3 className="text-[14.5px] font-bold text-[var(--navy-dark)]">
                模拟 AI 模型小接口测试
              </h3>
            </div>
            <p className="text-[12px] text-[var(--muted)]">
              直接向后端 OpenAI 兼容模拟端点{' '}
              <code className="rounded bg-[var(--surface-subtle)] px-1.5 py-0.5">
                POST /api/v1/ai/mock-chat/completions
              </code>{' '}
              发送请求，验证所选模型（<strong>{activeModel.id}</strong>）的响应格式与 Token 统计。
            </p>

            <textarea
              rows={5}
              value={mockPrompt}
              onChange={(e) => setMockPrompt(e.target.value)}
              className="mt-3 w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-2 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
            />

            <button
              type="button"
              disabled={!mockPrompt.trim() || mockChatMut.isPending}
              onClick={() => mockChatMut.mutate()}
              className="mt-3 inline-flex items-center gap-1.5 rounded-[7px] bg-[var(--primary-navy)] px-4 py-1.5 text-[12.5px] font-semibold text-white hover:bg-[#163a69] disabled:opacity-50"
            >
              <Play className="h-3.5 w-3.5" />
              {mockChatMut.isPending ? '请求中…' : `发送至模拟接口 (${activeModel.id})`}
            </button>
          </div>

          <div className="rounded-[12px] border border-[var(--line)] bg-white p-5 shadow-[var(--shadow-sm)]">
            <h3 className="mb-2 text-[14.5px] font-bold text-[var(--navy-dark)]">
              模拟模型响应结果
            </h3>
            {!mockResult ? (
              <div className="rounded-[8px] border border-dashed border-[var(--line-strong)] bg-[var(--surface-subtle)] px-4 py-8 text-center text-[12.5px] text-[var(--muted)]">
                点击左侧发送按钮，即可查看 OpenAI 兼容模拟接口的回复正文与标准 JSON 报文。
              </div>
            ) : (
              <div className="space-y-3">
                <div className="rounded-[8px] border border-[#c9dbf3] bg-[#f4f8fe] p-3 text-[12.5px] whitespace-pre-wrap leading-relaxed text-[var(--ink)]">
                  {mockResult.choices[0]?.message.content}
                </div>
                <div className="flex flex-wrap gap-2 text-[11.5px] text-[var(--muted)]">
                  <StatusTag tone="blue">model: {mockResult.model}</StatusTag>
                  <StatusTag tone="neutral">
                    tokens: {mockResult.usage.prompt_tokens} in /{' '}
                    {mockResult.usage.completion_tokens} out
                  </StatusTag>
                  <StatusTag tone="green">simulated: {String(mockResult.simulated)}</StatusTag>
                </div>
                <pre className="max-h-[220px] overflow-auto rounded-[8px] bg-[#0f172a] p-3 font-mono text-[11px] text-[#e2e8f0]">
                  {JSON.stringify(mockResult, null, 2)}
                </pre>
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
