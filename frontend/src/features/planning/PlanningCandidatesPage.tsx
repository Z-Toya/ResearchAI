import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  AlertCircle,
  ArrowRight,
  BookOpen,
  CheckCircle2,
  Cpu,
  Download,
  FolderSearch,
  Layers,
  PenLine,
  Plus,
  Save,
  Sparkles,
  Square,
  Trash2,
} from 'lucide-react';
import { useEffect, useRef, useState, type FormEvent } from 'react';
import { useNavigate } from 'react-router-dom';
import { ErrorState } from '@/components/common/ErrorState';
import { NotImplemented } from '@/components/common/NotImplemented';
import { StatusTag } from '@/components/common/StatusTag';
import { Dialog, DialogContent } from '@/components/ui/Dialog';
import { CandidateScoreDialog } from '@/features/planning/CandidateScoreDialog';
import { EvidenceLinksPanel } from '@/components/common/EvidenceLinksPanel';
import { HiddenPlanningArchiveDialog } from '@/features/planning/LiteratureGuardCard';
import { ScopedCandidateReview } from '@/features/planning/ScopedCandidateReview';
import {
  aiSourceLabel,
  inferDefaultFocusMode,
} from '@/features/planning/modelCatalog';
import { useProjectId } from '@/hooks/useProjectId';
import { useAIModelSelection } from '@/hooks/useAIModelSelection';
import {
  createCandidate,
  deleteCandidate,
  getPlanningConfig,
  importPlanningPaperToLibrary,
  inferDirectPdfUrl,
  listCandidates,
  selectCandidate,
  unselectCandidate,
  updatePlanningConfig,
} from '@/services/api/planning';
import { getProjectOverview } from '@/services/api/projects';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { usePlanningGenerationStore } from '@/stores/usePlanningGenerationStore';
import { useUiStore } from '@/stores/useUiStore';
import type {
  CandidateTopic,
  PlanWeightMode,
} from '@/types/domain';

export function PlanningCandidatesPage() {
  const projectId = useProjectId();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);

  const [mode, setMode] = useState<PlanWeightMode>('job');
  const manualModeSwitchRef = useRef(false);
  const [scoring, setScoring] = useState<CandidateTopic>();

  // Dynamic missing/supplementary inputs
  const [topicInput, setTopicInput] = useState('');
  const [keywordsInput, setKeywordsInput] = useState('');
  const [promptInput, setPromptInput] = useState('');
  const [includePapers, setIncludePapers] = useState(true);
  const [includeNotes, setIncludeNotes] = useState(true);
  const [forceResetAll, setForceResetAll] = useState(false);
  const [genCount, setGenCount] = useState(3);

  // Fixed-topic refined sub-question & persistent background generation state
  const [subQuestionInput, setSubQuestionInput] = useState('');
  const isPlanningGenerating = usePlanningGenerationStore(
    (s) => Boolean(s.candidateRunning[projectId]),
  );
  const fixedResult = usePlanningGenerationStore(
    (s) => s.lastFixedResult[projectId] ?? null,
  );
  const candGenMeta = usePlanningGenerationStore(
    (s) => s.lastCandMeta[projectId] ?? null,
  );
  const startCandidateGeneration = usePlanningGenerationStore(
    (s) => s.startCandidateGeneration,
  );
  const startFixedTopicAnalysis = usePlanningGenerationStore(
    (s) => s.startFixedTopicAnalysis,
  );
  const stopCandidateGeneration = usePlanningGenerationStore(
    (s) => s.stopCandidateGeneration,
  );

  // Manual candidate modal state
  const [createOpen, setCreateOpen] = useState(false);
  const [newTitle, setNewTitle] = useState('');
  const [newSourceTag, setNewSourceTag] = useState('学生自拟候选');
  const [newReason, setNewReason] = useState('');

  // Student-only hidden background archive drawer/dialog + manual decided-topic editor
  const [archiveOpen, setArchiveOpen] = useState(false);
  const [manualTopicOpen, setManualTopicOpen] = useState(false);
  const [manualTitle, setManualTitle] = useState('');
  const [manualWhat, setManualWhat] = useState('');
  const [manualHow, setManualHow] = useState('');
  const [manualInnovation, setManualInnovation] = useState('');
  const [manualFeasibility, setManualFeasibility] = useState('');
  const [manualBaselines, setManualBaselines] = useState('');
  const [manualMetrics, setManualMetrics] = useState('');
  const [manualQuickCheck, setManualQuickCheck] = useState('');

  const { models, activeModel, setSelectedModel, modelStatus } = useAIModelSelection();

  const { data: overview } = useQuery({
    queryKey: qk.projectOverview(projectId),
    queryFn: () => getProjectOverview(projectId),
  });

  const { data: config } = useQuery({
    queryKey: qk.planningConfig(projectId),
    queryFn: () => getPlanningConfig(projectId),
  });

  const {
    data: candidates = [],
    isLoading,
    error,
    refetch,
  } = useQuery({
    queryKey: qk.candidates(projectId, mode),
    queryFn: () => listCandidates(projectId, mode),
    placeholderData: keepPreviousData,
  });

  useEffect(() => {
    manualModeSwitchRef.current = false;
    setPromptInput('');
  }, [projectId]);

  useEffect(() => {
    const careerGoal = config?.career_goal || overview?.career_goal;
    if (careerGoal && !manualModeSwitchRef.current) {
      setMode(inferDefaultFocusMode(careerGoal));
    }
  }, [config?.career_goal, overview?.career_goal]);

  useEffect(() => {
    if (config) {
      setTopicInput(config.mentor_topic_detail || '');
      setKeywordsInput(config.keywords || '');
      if (config.fixed_analysis?.refined_question) {
        setSubQuestionInput(config.fixed_analysis.refined_question);
      }
    }
  }, [config]);

  const saveSupplementMut = useMutation({
    mutationFn: () => {
      const fixed = config?.mentor_mode === 'fixed';
      const nextDetail = topicInput.trim();
      const prevDetail = (config?.mentor_topic_detail || '').trim();
      const scopeChanged = nextDetail.length > 0 && nextDetail !== prevDetail;
      const shouldClearOld = !fixed && (scopeChanged || forceResetAll);
      return updatePlanningConfig(projectId, {
        mentor_topic_detail: nextDetail,
        keywords: keywordsInput.trim(),
        clear_old_candidates: shouldClearOld,
      });
    },
    onSuccess: (updated) => {
      const fixed = updated.mentor_mode === 'fixed';
      const prevDetail = (config?.mentor_topic_detail || '').trim();
      const cleared =
        !fixed &&
        (forceResetAll ||
          (Boolean(updated.mentor_topic_detail?.trim()) &&
            (updated.mentor_topic_detail || '').trim() !== prevDetail));
      setForceResetAll(false);
      setTopicInput(updated.mentor_topic_detail || '');
      setKeywordsInput(updated.keywords || '');
      void queryClient.invalidateQueries({ queryKey: qk.planningConfig(projectId) });
      void queryClient.invalidateQueries({ queryKey: ['p', projectId, 'candidates'] });
      pushToast(
        cleared
          ? '已更新范围并清空旧范围候选方向，请点击「AI 分析推荐研究方向」生成新方案'
          : '已保存补充的课题/范围说明与关键词（保留现有候选卡片）',
        'success',
      );
    },
    onError: (err) => {
      const action = classifyApiError(err, { scene: 'planning' });
      pushToast(
        action.kind === 'toast' || action.kind === 'error_state' ? action.message : '保存补充内容失败',
        'error',
      );
    },
  });

  const [addedRetrievedTitles, setAddedRetrievedTitles] = useState<Record<string, boolean>>({});

  const stopPlanningGeneration = () => {
    stopCandidateGeneration(projectId);
  };

  const importRetrievedPaperMut = useMutation({
    mutationFn: (payload: {
      title: string;
      authors?: string;
      year?: string;
      venue?: string;
      doi?: string;
      external_url?: string;
      summary?: string;
      limitation?: string;
    }) => importPlanningPaperToLibrary(projectId, payload),
    onSuccess: (res, vars) => {
      setAddedRetrievedTitles((prev) => ({ ...prev, [vars.title]: true }));
      void queryClient.invalidateQueries({ queryKey: qk.papers(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      pushToast(
        res.already_existed
          ? `《${vars.title}》已在当前课题文献库中`
          : res.downloaded_pdf
            ? `已自动下载《${vars.title}》PDF 原件并加入课题文献库（${res.paper.code}）`
            : `已将《${vars.title}》加入课题文献库（${res.paper.code}）；无法直接下载 PDF，已在文献库附上网址供下载后上传`,
        'success',
      );
    },
    onError: (err) => {
      pushToast(classifyApiError(err).message || '加入文献库失败', 'error');
    },
  });

  const triggerAnalyzeFixed = () => {
    void startFixedTopicAnalysis({
      projectId,
      queryClient,
      payload: {
        mentor_topic_detail: topicInput.trim() || undefined,
        keywords: keywordsInput.trim() || undefined,
        prompt: promptInput.trim() || undefined,
        include_papers: includePapers,
        include_notes: includeNotes,
        model: activeModel?.id,
      },
    });
  };

  const triggerGenerateCandidates = () => {
    const nextDetail = topicInput.trim();
    const prevDetail = (config?.mentor_topic_detail || '').trim();
    const isFixed = config?.mentor_mode === 'fixed';
    const scopeChanged = !isFixed && nextDetail.length > 0 && nextDetail !== prevDetail;
    const shouldReplace = scopeChanged || forceResetAll;
    setForceResetAll(false);
    void startCandidateGeneration({
      projectId,
      queryClient,
      mode,
      payload: {
        mentor_topic_detail: nextDetail || undefined,
        keywords: keywordsInput.trim() || undefined,
        prompt: promptInput.trim() || undefined,
        count: genCount,
        include_papers: includePapers,
        include_notes: includeNotes,
        replace_existing: shouldReplace,
        mode,
        model: activeModel?.id,
      },
    });
  };

  const selectMut = useMutation({
    mutationFn: ({
      candidateId,
      subQ,
      selectAsMethod,
    }: {
      candidateId: string;
      subQ?: string;
      selectAsMethod?: boolean;
    }) => selectCandidate(projectId, candidateId, subQ, { select_as_method: selectAsMethod }),
    onSuccess: (_res, vars) => {
      usePlanningGenerationStore.getState().clearGeneratedStageDrafts(projectId);
      void queryClient.invalidateQueries({ queryKey: ['p', projectId, 'candidates'] });
      void queryClient.invalidateQueries({ queryKey: qk.planningStagesDraft(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.schedule(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      pushToast(
        vars.selectAsMethod
          ? '已选定该项目实现方法方案，正在进入阶段计划页面'
          : '已选定当前研究方向，正在进入阶段计划页面',
        'success',
      );
      navigate(`/student/${projectId}/planning/stages`);
    },
    onError: (err) => {
      const action = classifyApiError(err, { scene: 'planning' });
      pushToast(
        action.kind === 'toast' || action.kind === 'error_state' ? action.message : '选定方向失败',
        'warning',
      );
    },
  });

  const unselectMut = useMutation({
    mutationFn: (candidateId: string) => unselectCandidate(projectId, candidateId),
    onSuccess: (res) => {
      usePlanningGenerationStore.getState().clearGeneratedStageDrafts(projectId);
      queryClient.setQueryData(qk.planningStagesDraft(projectId), []);
      void queryClient.invalidateQueries({ queryKey: ['p', projectId, 'candidates'] });
      void queryClient.invalidateQueries({ queryKey: qk.planningStagesDraft(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.schedule(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.scheduleVersions(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.scheduleArchiveMaterials(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.mentorInspect(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.mentorOverview() });
      pushToast(
        res.cleared_stage_count > 0
          ? `已取消当前选题，并同步清空原课题的 ${res.cleared_stage_count} 个阶段排期；现在可选择其他课题并重新生成排期`
          : '已取消当前选题，现在可重新选择其他课题并生成排期',
        'success',
      );
    },
    onError: (err) => {
      const action = classifyApiError(err, { scene: 'planning' });
      pushToast(
        action.kind === 'toast' || action.kind === 'error_state' ? action.message : '取消选题失败',
        'error',
      );
    },
  });

  const createMut = useMutation({
    mutationFn: () =>
      createCandidate(projectId, {
        title: newTitle.trim(),
        source_tag: newSourceTag.trim() || '学生自拟候选',
        reason: newReason.trim(),
        focus_mode: mode,
      }),
    onSuccess: (created) => {
      setCreateOpen(false);
      setNewTitle('');
      setNewSourceTag('学生自拟候选');
      setNewReason('');
      void queryClient.invalidateQueries({ queryKey: ['p', projectId, 'candidates'] });
      pushToast(`已新增 ${created.code} 并完成硬门槛与三维评分`, 'success');
    },
    onError: (err) => {
      const action = classifyApiError(err, { scene: 'planning' });
      pushToast(
        action.kind === 'toast' || action.kind === 'error_state' ? action.message : '新增候选失败',
        'error',
      );
    },
  });

  const deleteCandMut = useMutation({
    mutationFn: (candidateId: string) => deleteCandidate(projectId, candidateId),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['p', projectId, 'candidates'] });
      pushToast('已移除该候选方向', 'success');
    },
    onError: (err) => {
      const action = classifyApiError(err, { scene: 'planning' });
      pushToast(
        action.kind === 'toast' || action.kind === 'error_state' ? action.message : '移除候选失败',
        'error',
      );
    },
  });

  const handleCreateSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (!newTitle.trim()) return;
    createMut.mutate();
  };

  const splitListInput = (val: string): string[] =>
    val
      .split(/[、,，;\n]+/)
      .map((item) => item.trim())
      .filter(Boolean);

  const saveManualTopicMut = useMutation({
    mutationFn: () => {
      const title = manualTitle.trim();
      const fixed = config?.mentor_mode === 'fixed';
      const baselines = splitListInput(manualBaselines);
      const metrics = splitListInput(manualMetrics);
      const selCand = candidates.find((c) => c.is_selected);
      return updatePlanningConfig(projectId, {
        ...(fixed
          ? {
              mentor_topic_detail: title,
              keywords: keywordsInput.trim(),
              fixed_analysis: {
                specified_topic: title,
                refined_question: title,
                what_to_research: manualWhat.trim() || '围绕已选定课题开展方法设计与实验验证。',
                how_to_research: manualHow.trim() || '分步推进数据标定、基线复现与对照实验。',
                academic_significance:
                  manualWhat.trim() || '针对课题核心问题建立可复现的方法分析与对比验证。',
                practical_significance:
                  manualInnovation.trim() || '在当前硬件与数据条件下形成可落地的实验方案。',
                feasibility_rationale:
                  manualFeasibility.trim() ||
                  '数据与基线公开可复现，计算开销适配现有单卡环境，且支持分步回退验证，不会中途失败。',
                literature_connection: '结合课题已有资料与人工确认的技术路线进行衔接。',
                implementation_steps: [
                  {
                    step_title: '阶段一：基线标定与快速可行性验证',
                    method:
                      manualQuickCheck.trim() ||
                      manualHow.trim() ||
                      '搭建最小闭环验证管线并复现核心对照基线。',
                    dataset_plan:
                      config?.datasets.map((d) => d.name).join('、') || '当前课题注册数据集',
                    metrics: metrics.join('、') || '课题核心主指标',
                  },
                  {
                    step_title: '阶段二：核心方法实现与对照消融',
                    method: manualHow.trim() || '围绕核心改进模块完成主实验与单变量消融对比。',
                    dataset_plan:
                      config?.datasets.map((d) => d.name).join('、') || '全量划分评测集',
                    metrics: metrics.join('、') || '主指标与资源开销对比',
                  },
                ],
                key_challenges_and_fixes:
                  manualQuickCheck.trim() || '先小样本验证流程通畅，再推进全量对比实验。',
                updated_at: '刚刚',
                model_used: '人工录入',
              },
            }
          : {}),
        manual_selected_topic: {
          candidate_id: selCand?.id,
          title,
          research_question: title,
          what_to_research: manualWhat.trim(),
          how_to_research: manualHow.trim(),
          innovation_point: manualInnovation.trim(),
          feasibility_rationale: manualFeasibility.trim() || undefined,
          baseline_methods: baselines.length > 0 ? baselines : undefined,
          primary_metrics: metrics.length > 0 ? metrics : undefined,
          required_compute: config?.gpu_spec,
          quick_check_pass_criteria: manualQuickCheck.trim() || undefined,
          focus_mode: mode,
        },
      });
    },
    onSuccess: (updated) => {
      setManualTopicOpen(false);
      if (updated.fixed_analysis?.refined_question) {
        setSubQuestionInput(updated.fixed_analysis.refined_question);
      }
      void queryClient.invalidateQueries({ queryKey: qk.planningConfig(projectId) });
      void queryClient.invalidateQueries({ queryKey: ['p', projectId, 'candidates'] });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.mentorInspect(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.mentorOverview() });
      pushToast('已手动保存并锁定当前选定课题方案，正在跳转至阶段计划…', 'success');
      navigate(`/student/${projectId}/planning/stages`);
    },
    onError: (err) => {
      const action = classifyApiError(err, { scene: 'planning' });
      pushToast(
        action.kind === 'toast' || action.kind === 'error_state'
          ? action.message
          : '保存手动课题方案失败',
        'error',
      );
    },
  });

  const handleSaveManualTopic = (e: FormEvent) => {
    e.preventDefault();
    if (!manualTitle.trim()) return;
    saveManualTopicMut.mutate();
  };

  if (isLoading && candidates.length === 0) {
    return <div className="py-8 text-[13px] text-[var(--muted)]">正在加载方向分析与比选结果…</div>;
  }

  if (error) {
    const action = classifyApiError(error);
    if (action.kind === 'not_implemented') {
      return <NotImplemented description={action.message} />;
    }
    return (
      <ErrorState
        message={action.kind === 'error_state' ? action.message : '加载候选比选失败'}
        traceId={action.kind === 'error_state' ? action.traceId : undefined}
        onRetry={() => void refetch()}
      />
    );
  }

  const isFixedMode = config?.mentor_mode === 'fixed';
  const isScopedMode = config?.mentor_mode === 'scoped';
  const selectedCandidate = candidates.find((c) => c.is_selected);
  const activeCandidate = selectedCandidate || candidates.find((c) => c.selectable);
  const currentFixedAnalysis = fixedResult?.analysis ?? config?.fixed_analysis;
  const missingFields = config?.missing_fields ?? [];
  const activeGuard =
    fixedResult?.meta.literature_guard ??
    candGenMeta?.literature_guard ??
    currentFixedAnalysis?.literature_guard ??
    config?.literature_guard;
  const hasHiddenArchive = Boolean(
    activeGuard &&
      ((activeGuard.paper_syntheses && activeGuard.paper_syntheses.length > 0) ||
        (activeGuard.research_gaps && activeGuard.research_gaps.length > 0)),
  );

  const openManualTopicDialog = () => {
    if (isFixedMode && currentFixedAnalysis) {
      setManualTitle(currentFixedAnalysis.specified_topic || topicInput || '');
      setManualWhat(
        currentFixedAnalysis.what_to_research || currentFixedAnalysis.academic_significance || '',
      );
      setManualHow(
        currentFixedAnalysis.how_to_research ||
          currentFixedAnalysis.implementation_steps.map((s) => `${s.step_title}：${s.method}`).join('；'),
      );
      setManualInnovation(currentFixedAnalysis.practical_significance || '');
      setManualFeasibility(currentFixedAnalysis.feasibility_rationale || '');
      setManualBaselines(selectedCandidate?.baseline_methods?.join('、') || '');
      setManualMetrics(
        selectedCandidate?.primary_metrics?.join('、') ||
          currentFixedAnalysis.implementation_steps[0]?.metrics ||
          '',
      );
      setManualQuickCheck(
        selectedCandidate?.quick_check_pass_criteria ||
          currentFixedAnalysis.key_challenges_and_fixes ||
          '',
      );
    } else if (selectedCandidate) {
      setManualTitle(selectedCandidate.title);
      setManualWhat(selectedCandidate.what_to_research || selectedCandidate.reason || '');
      setManualHow(selectedCandidate.how_to_research || '');
      setManualInnovation(selectedCandidate.innovation_point || '');
      setManualFeasibility(selectedCandidate.feasibility_rationale || '');
      setManualBaselines((selectedCandidate.baseline_methods ?? []).join('、'));
      setManualMetrics((selectedCandidate.primary_metrics ?? []).join('、'));
      setManualQuickCheck(
        selectedCandidate.quick_check_pass_criteria || selectedCandidate.quick_check_hint || '',
      );
    } else {
      setManualTitle(topicInput.trim() || overview?.research_question || '');
      setManualWhat('');
      setManualHow('');
      setManualInnovation('');
      setManualFeasibility('');
      setManualBaselines('');
      setManualMetrics('');
      setManualQuickCheck('');
    }
    setManualTopicOpen(true);
  };

  const manualTopicDialogNode = (
    <Dialog open={manualTopicOpen} onOpenChange={setManualTopicOpen}>
      <DialogContent
        title="手动录入 / 编辑已选定课题方案（免 AI）"
        description="适用于已有明确选题或需要人工微调已定课题内容的场景，直接保存即可锁定课题并进入阶段排期。"
        maxWidth="max-w-[640px]"
      >
        <form onSubmit={handleSaveManualTopic} className="space-y-3 text-[12.5px]">
          <div>
            <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
              已选定课题名称 / 核心研究问题（必填）
            </label>
            <input
              required
              aria-label="已选定课题名称"
              value={manualTitle}
              onChange={(e) => setManualTitle(e.target.value)}
              placeholder="输入确定的研究课题全称或核心研究问题…"
              className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 outline-none focus:border-[var(--primary-navy)]"
            />
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                做什么研究（问题界定与意义）
              </label>
              <textarea
                rows={3}
                aria-label="手动填写做什么研究"
                value={manualWhat}
                onChange={(e) => setManualWhat(e.target.value)}
                placeholder="简述研究背景、要解决的具体问题与预期价值…"
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 outline-none focus:border-[var(--primary-navy)]"
              />
            </div>
            <div>
              <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                怎么做研究（技术路线与实验步骤）
              </label>
              <textarea
                rows={3}
                aria-label="手动填写怎么做研究"
                value={manualHow}
                onChange={(e) => setManualHow(e.target.value)}
                placeholder="简述拟采用的方法架构、对比设置与落地步骤…"
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 outline-none focus:border-[var(--primary-navy)]"
              />
            </div>
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                对照基线（选填，用顿号或逗号分隔）
              </label>
              <input
                aria-label="手动填写对照基线"
                value={manualBaselines}
                onChange={(e) => setManualBaselines(e.target.value)}
                placeholder="如：BM25 + CrossEncoder、ColPali 全量基线"
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 outline-none focus:border-[var(--primary-navy)]"
              />
            </div>
            <div>
              <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                核心评测指标（选填，用顿号或逗号分隔）
              </label>
              <input
                aria-label="手动填写核心指标"
                value={manualMetrics}
                onChange={(e) => setManualMetrics(e.target.value)}
                placeholder="如：Recall@10、NDCG@5、P99 延迟"
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 outline-none focus:border-[var(--primary-navy)]"
              />
            </div>
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                拟提创新点 / 关键突破（选填）
              </label>
              <input
                aria-label="手动填写创新点"
                value={manualInnovation}
                onChange={(e) => setManualInnovation(e.target.value)}
                placeholder="如：自适应分差门控裁剪降低单卡延迟"
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 outline-none focus:border-[var(--primary-navy)]"
              />
            </div>
            <div>
              <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                首轮可行性快检条件（选填，随阶段入排期）
              </label>
              <input
                aria-label="手动填写快检条件"
                value={manualQuickCheck}
                onChange={(e) => setManualQuickCheck(e.target.value)}
                placeholder="如：100 条小样本跑通脚本且峰值显存 ≤20GB"
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 outline-none focus:border-[var(--primary-navy)]"
              />
            </div>
          </div>
          <div>
            <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
              可行性分析（为什么该研究能够顺利推进、不会失败）
            </label>
            <input
              aria-label="手动填写可行性分析"
              value={manualFeasibility}
              onChange={(e) => setManualFeasibility(e.target.value)}
              placeholder="如：公开数据集与基线代码齐全，单卡显存够用，且有阈值回退保底方案…"
              className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 outline-none focus:border-[var(--primary-navy)]"
            />
          </div>
          <div className="flex justify-end gap-2 pt-1">
            <button
              type="button"
              onClick={() => setManualTopicOpen(false)}
              className="rounded-[6px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12px] font-medium hover:bg-[var(--surface-hover)]"
            >
              取消
            </button>
            <button
              type="submit"
              disabled={saveManualTopicMut.isPending || !manualTitle.trim()}
              className="rounded-[6px] bg-[var(--teal)] px-4 py-1.5 text-[12px] font-semibold text-white hover:bg-[#0d635c] disabled:opacity-50"
            >
              {saveManualTopicMut.isPending ? '保存中…' : '保存并锁定为当前课题'}
            </button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );

  const hiddenArchiveDialogNode = activeGuard ? (
    <HiddenPlanningArchiveDialog
      open={archiveOpen}
      onOpenChange={setArchiveOpen}
      guard={activeGuard}
      projectId={projectId}
      selectedTopicTitle={
        selectedCandidate?.title || currentFixedAnalysis?.specified_topic || overview?.research_question
      }
    />
  ) : null;

  const paperCount = overview?.stats.paper_count ?? 0;
  const noteCount = overview?.stats.note_count ?? 0;
  const annotationCount = overview?.stats.annotation_count ?? 0;

  // =========================================================================
  // BRANCH A: Mentor Fixed Topic Mode -> Direct Implementation & Significance Analysis
  // =========================================================================
  if (isFixedMode) {
    const missingFixedTopic = !topicInput.trim();
    return (
      <div className="space-y-4">
        <div className="rounded-[12px] border border-[var(--line)] bg-white p-5 shadow-[var(--shadow-sm)]">
          <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
            <div>
              <div className="flex items-center gap-2">
                <h2 className="text-[15px] font-bold text-[var(--navy-dark)]">
                  老师已指定课题 · 实现方法与研究意义分析
                </h2>
                <StatusTag tone="amber">无需额外风险比选</StatusTag>
              </div>
              <p className="mt-1 text-[12px] text-[var(--muted)]">
                当前老师已规定课题内容，无需进行多方向风险筛选；补充完善老师指定的课题后，直接由 AI 分析具体实现方法与研究意义。
              </p>
            </div>
            <div className="flex items-center gap-2 text-[12px]">
              <Cpu className="h-3.5 w-3.5 text-[var(--primary-navy)]" />
              <span className="text-[var(--ink-secondary)]">分析模型：</span>
              <select
                aria-label="选择固定课题分析模型"
                value={activeModel?.id ?? ''}
                disabled={!activeModel}
                onChange={(e) => setSelectedModel(e.target.value)}
                className="rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[12px] font-medium text-[var(--navy-dark)]"
              >
                {!activeModel && <option value="">{modelStatus}</option>}
                {models.map((m) => (
                  <option key={m.id} value={m.id}>
                    {m.label}（{m.mode === 'live' ? '实时' : '模拟'}）
                  </option>
                ))}
              </select>
            </div>
          </div>

          {missingFixedTopic && (
            <div className="mb-3 flex items-center gap-2 rounded-[8px] border border-[#f3d19e] bg-[var(--amber-soft)] px-3.5 py-2.5 text-[12px] text-[var(--amber)]">
              <AlertCircle className="h-4 w-4 shrink-0" />
              <span>
                检测到<strong>老师指定的课题内容</strong>尚未填写，请先在下方补全题目与要求，再点击「AI 分析实现方法与研究意义」。
              </span>
            </div>
          )}

          <div className="grid grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)] gap-3 text-[12.5px]">
            <label className="block">
              <span className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                老师指定的课题名称与具体要求（必填，缺失请补全）
              </span>
              <textarea
                rows={2}
                value={topicInput}
                onChange={(e) => setTopicInput(e.target.value)}
                placeholder="请填写老师指定的课题全称、给定方法路线或必须达成的实验目标…"
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 outline-none focus:border-[var(--primary-navy)]"
              />
            </label>

            <label className="block">
              <span className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                研究关键词（选填补充）
              </span>
              <textarea
                rows={2}
                value={keywordsInput}
                onChange={(e) => setKeywordsInput(e.target.value)}
                placeholder="例如：单卡低延迟重排, 分差门控, 跨模态特征对齐…"
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 outline-none focus:border-[var(--primary-navy)]"
              />
            </label>
          </div>

          <div className="mt-2.5">
            <input
              value={promptInput}
              onChange={(e) => setPromptInput(e.target.value)}
              placeholder="补充分析关注点（选填）：例如重点拆解基于现有单卡算力的数据预处理、基线复现与消融方案…"
              className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
            />
          </div>

          <div className="mt-3 flex flex-wrap items-center justify-between gap-3">
            <div className="flex flex-wrap items-center gap-3 text-[12px] text-[var(--ink-secondary)]">
              <label className="inline-flex items-center gap-1.5">
                <input
                  type="checkbox"
                  checked={includePapers}
                  onChange={(e) => setIncludePapers(e.target.checked)}
                />
                结合已放入文献（{paperCount} 篇）
              </label>
              <label className="inline-flex items-center gap-1.5">
                <input
                  type="checkbox"
                  checked={includeNotes}
                  onChange={(e) => setIncludeNotes(e.target.checked)}
                />
                结合研究笔记与批注（{noteCount + annotationCount} 条）
              </label>
            </div>

            <div className="flex flex-wrap items-center gap-2">
              <button
                type="button"
                disabled={saveSupplementMut.isPending}
                onClick={() => saveSupplementMut.mutate()}
                className="inline-flex items-center gap-1 rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12px] font-medium hover:bg-[var(--surface-hover)]"
              >
                <Save className="h-3.5 w-3.5" />
                保存课题信息
              </button>
              <button
                type="button"
                onClick={openManualTopicDialog}
                className="inline-flex items-center gap-1 rounded-[7px] border border-[#93b4dc] bg-[#f4f8fe] px-3 py-1.5 text-[12px] font-semibold text-[var(--primary-navy)] hover:bg-[#e8f1fd]"
              >
                <PenLine className="h-3.5 w-3.5" />
                {currentFixedAnalysis ? '手动编辑课题方案' : '手动填写课题方案（免 AI）'}
              </button>
              <button
                type="button"
                aria-label="AI 推荐具体课题实现方法并评适配度"
                disabled={
                  isPlanningGenerating ||
                  (!topicInput.trim() && !overview?.research_question)
                }
                onClick={triggerGenerateCandidates}
                className="inline-flex items-center gap-1.5 rounded-[7px] border border-[var(--teal)] bg-[#f3fbf9] px-3.5 py-1.5 text-[12px] font-semibold text-[var(--teal)] hover:bg-[#e5f7f3] disabled:opacity-50"
              >
                <Sparkles className="h-3.5 w-3.5" />
                {isPlanningGenerating
                  ? '后台持续生成中（切页不中断）…'
                  : 'AI 检索文献推荐实现方法并评适配度'}
              </button>
              <button
                type="button"
                disabled={!activeModel || isPlanningGenerating || (!topicInput.trim() && !overview?.research_question)}
                onClick={triggerAnalyzeFixed}
                className="inline-flex items-center gap-1.5 rounded-[7px] bg-[var(--primary-navy)] px-4 py-1.5 text-[12.5px] font-semibold text-white hover:bg-[#163a69] disabled:opacity-50"
              >
                <Sparkles className="h-3.5 w-3.5" />
                {isPlanningGenerating
                  ? '后台持续分析中…'
                  : `AI 分析实现方法与研究意义 (${activeModel?.id ?? ''})`}
              </button>
              {isPlanningGenerating && (
                <button
                  type="button"
                  onClick={stopPlanningGeneration}
                  className="inline-flex items-center gap-1 rounded-[7px] border border-[#e3a8a5] bg-[#fff5f5] px-3 py-1.5 text-[12px] font-semibold text-[var(--crimson)] hover:bg-[#fde8e8]"
                >
                  <Square className="h-3 w-3 fill-current" />
                  停止生成
                </button>
              )}
            </div>
          </div>
        </div>

        {currentFixedAnalysis ? (
          <div className="space-y-4">
            {/* Significance Card */}
            <div className="rounded-[12px] border border-[var(--line)] bg-white p-5 shadow-[var(--shadow-sm)]">
              <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <BookOpen className="h-4 w-4 text-[var(--primary-navy)]" />
                  <h3 className="text-[14.5px] font-bold text-[var(--navy-dark)]">
                    一、研究意义分析（{currentFixedAnalysis.specified_topic}）
                  </h3>
                </div>
                <span className="text-[11.5px] text-[var(--muted)]">
                  分析模型：{currentFixedAnalysis.model_used || activeModel?.id}
                  {fixedResult?.meta ? ` · ${aiSourceLabel(fixedResult.meta.source)}` : ''}
                  {currentFixedAnalysis.updated_at ? ` · 更新于 ${currentFixedAnalysis.updated_at}` : ''}
                </span>
              </div>

              <div className="grid grid-cols-3 gap-3.5 text-[12.5px]">
                <div className="rounded-[9px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3.5">
                  <div className="mb-1.5 font-bold text-[var(--navy-dark)]">学术理论意义</div>
                  <p className="leading-relaxed text-[var(--ink-secondary)]">
                    {currentFixedAnalysis.academic_significance}
                  </p>
                </div>
                <div className="rounded-[9px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3.5">
                  <div className="mb-1.5 font-bold text-[var(--navy-dark)]">实际应用价值</div>
                  <p className="leading-relaxed text-[var(--ink-secondary)]">
                    {currentFixedAnalysis.practical_significance}
                  </p>
                </div>
                <div className="rounded-[9px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3.5">
                  <div className="mb-1.5 font-bold text-[var(--navy-dark)]">文献与笔记衔接依据</div>
                  <p className="leading-relaxed text-[var(--ink-secondary)]">
                    {currentFixedAnalysis.literature_connection}
                  </p>
                </div>
              </div>
              {currentFixedAnalysis.feasibility_rationale && (
                <div className="mt-3 rounded-[9px] border border-[#b7e4dc] bg-[#f3fbf9] px-4 py-2.5 text-[12px] text-[var(--ink)]">
                  <strong className="text-[var(--teal)]">
                    🛡️ 可行性分析（为什么该研究可推进且不易失败）：
                  </strong>
                  {currentFixedAnalysis.feasibility_rationale}
                </div>
              )}
            </div>

            {/* Implementation Method Steps Card */}
            <div className="rounded-[12px] border border-[var(--line)] bg-white p-5 shadow-[var(--shadow-sm)]">
              <div className="mb-3 flex items-center gap-2">
                <Layers className="h-4 w-4 text-[var(--teal)]" />
                <h3 className="text-[14.5px] font-bold text-[var(--navy-dark)]">
                  二、具体实现方法与实验落地步骤
                </h3>
              </div>

              <div className="grid grid-cols-2 gap-3.5">
                {currentFixedAnalysis.implementation_steps.map((step, idx) => (
                  <div
                    key={`${step.step_title}-${idx}`}
                    className="rounded-[10px] border border-[var(--line)] bg-[var(--surface-subtle)] p-4 text-[12.5px]"
                  >
                    <div className="flex items-center justify-between gap-2">
                      <strong className="text-[13.5px] text-[var(--navy-dark)]">
                        {step.step_title}
                      </strong>
                      <StatusTag tone="blue">步骤 {idx + 1}</StatusTag>
                    </div>
                    <p className="mt-2 leading-relaxed text-[var(--ink)]">{step.method}</p>
                    <div className="mt-2.5 space-y-1 border-t border-[var(--line)] pt-2 text-[11.5px] text-[var(--ink-secondary)]">
                      <div>
                        <strong>数据与实验配置：</strong>
                        {step.dataset_plan}
                      </div>
                      <div>
                        <strong>核心评测指标：</strong>
                        {step.metrics}
                      </div>
                    </div>
                  </div>
                ))}
              </div>

              {currentFixedAnalysis.key_challenges_and_fixes && (
                <div className="mt-3.5 rounded-[9px] border border-[#d7e3f4] bg-[#f8fbff] px-4 py-3 text-[12.5px] text-[var(--ink-secondary)]">
                  <strong className="text-[var(--navy-dark)]">关键难点与应对策略：</strong>
                  {currentFixedAnalysis.key_challenges_and_fixes}
                </div>
              )}
            </div>

            {/* Refined Research Question & Next Stage Action */}
            <div className="rounded-[12px] border border-[#b7e4dc] bg-[#f3fbf9] p-4">
              <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
                <strong className="text-[13.5px] text-[var(--navy-dark)]">
                  三、收敛核心研究问题并生成阶段完成计划
                </strong>
                <StatusTag tone="green">已同步为当前课题研究问题</StatusTag>
              </div>
              <div className="flex flex-wrap items-center gap-2">
                <input
                  value={subQuestionInput}
                  onChange={(e) => setSubQuestionInput(e.target.value)}
                  placeholder="可微调细化后的核心研究问题…"
                  className="min-w-[260px] flex-1 rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12.5px] text-[var(--ink)] outline-none"
                />
                {activeCandidate && (
                  <button
                    type="button"
                    disabled={!subQuestionInput.trim() || selectMut.isPending}
                    onClick={() =>
                      selectMut.mutate({
                        candidateId: activeCandidate.id,
                        subQ: subQuestionInput.trim(),
                      })
                    }
                    className="rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12px] font-medium hover:bg-[var(--surface-hover)] disabled:opacity-50"
                  >
                    保存子问题微调
                  </button>
                )}
                {hasHiddenArchive && (
                  <button
                    type="button"
                    onClick={() => setArchiveOpen(true)}
                    className="inline-flex items-center gap-1 rounded-[7px] border border-[#c9dbf3] bg-white px-3 py-1.5 text-[12px] font-medium text-[var(--primary-navy)] hover:bg-[#f4f8fe]"
                  >
                    <FolderSearch className="h-3.5 w-3.5" />
                    调取隐藏背景分析档案
                  </button>
                )}
                <button
                  type="button"
                  onClick={() => navigate(`/student/${projectId}/planning/stages?manual=1`)}
                  className="inline-flex items-center gap-1 rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12px] font-medium hover:bg-[var(--surface-hover)]"
                >
                  手动编排阶段计划
                </button>
                <button
                  type="button"
                  onClick={() => navigate(`/student/${projectId}/planning/stages`)}
                  className="inline-flex items-center gap-1.5 rounded-[7px] bg-[var(--teal)] px-4 py-1.5 text-[12.5px] font-semibold text-white hover:bg-[#0d635c]"
                >
                  进入阶段计划
                  <ArrowRight className="h-3.5 w-3.5" />
                </button>
              </div>
            </div>
          </div>
        ) : (
          <div className="rounded-[12px] border border-dashed border-[var(--line-strong)] bg-white px-6 py-10 text-center text-[13px] text-[var(--muted)]">
            填写或确认上方「老师指定的课题名称与具体要求」，可点击<strong>「AI 检索文献推荐实现方法并评适配度」</strong>对比用什么具体方法实现该项目最合适，或点击<strong>「AI 分析实现方法与研究意义」</strong>辅助生成路线并衔接阶段计划。
          </div>
        )}

        {/* Concrete-Topic Implementation Method Pool & Fit-Score Comparison */}
        {(() => {
          const methodCards = candidates.filter((c) => c.candidate_kind === 'method');
          const selectedMethod = methodCards.find((c) => c.is_selected);
          return (
            <div
              role="region"
              aria-label="具体课题实现方法方案与适配度比选"
              className="rounded-[12px] border border-[var(--line)] bg-white p-5 shadow-[var(--shadow-sm)]"
            >
              <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
                <div>
                  <div className="flex flex-wrap items-center gap-2">
                    <Layers className="h-4 w-4 text-[var(--teal)]" />
                    <h3 className="text-[14.5px] font-bold text-[var(--navy-dark)]">
                      围绕既定课题的实现方法方案比选 · 方法适配度评分（锁定原题目不变）
                    </h3>
                    <StatusTag tone="teal">仅推荐实现方法 · 不改课题题目</StatusTag>
                  </div>
                  <p className="mt-1 text-[12px] text-[var(--ink-secondary)]">
                    优先分析已确定题目与关键词，结合上传文献与外部检索相关文献，推荐「用什么方法实现该项目」，围绕<strong>目标契合度 / 文献匹配度 / 算力数据适配度</strong>打分，选定后直接围绕该方法建立阶段排期。
                  </p>
                </div>
                <div className="flex items-center gap-1.5 text-[12px]">
                  <button
                    type="button"
                    onClick={() => setMode('job')}
                    className={`rounded-[6px] border px-2.5 py-1 font-medium ${
                      mode === 'job'
                        ? 'border-[var(--primary-navy)] bg-[var(--primary-navy)] text-white'
                        : 'border-[var(--line-strong)] bg-white text-[var(--ink-secondary)]'
                    }`}
                  >
                    工程落地方案
                  </button>
                  <button
                    type="button"
                    onClick={() => setMode('academic')}
                    className={`rounded-[6px] border px-2.5 py-1 font-medium ${
                      mode === 'academic'
                        ? 'border-[var(--teal)] bg-[var(--teal)] text-white'
                        : 'border-[var(--line-strong)] bg-white text-[var(--ink-secondary)]'
                    }`}
                  >
                    学术机理方案
                  </button>
                </div>
              </div>

              {selectedMethod && (
                <div className="mb-3 flex flex-wrap items-center justify-between gap-2 rounded-[9px] border border-[#b7e4dc] bg-[#f3fbf9] px-3.5 py-2.5 text-[12px]">
                  <span>
                    已选定实现方法：<strong>{selectedMethod.title}</strong>
                    {selectedMethod.composite_score !== null
                      ? `（方法适配度 ${selectedMethod.composite_score.toFixed(2)} 分）`
                      : ''}
                  </span>
                  <button
                    type="button"
                    onClick={() => navigate(`/student/${projectId}/planning/stages`)}
                    className="inline-flex items-center gap-1 rounded-[6px] bg-[var(--teal)] px-3 py-1 text-[11.5px] font-semibold text-white hover:bg-[#0d635c]"
                  >
                    围绕该选定方法建立阶段排期
                    <ArrowRight className="h-3.5 w-3.5" />
                  </button>
                </div>
              )}

              {methodCards.length === 0 ? (
                <div className="rounded-[9px] border border-dashed border-[var(--line-strong)] bg-[var(--surface-subtle)] px-4 py-6 text-center text-[12.5px] text-[var(--muted)]">
                  点击上方<strong>「AI 检索文献推荐实现方法并评适配度」</strong>，系统将不改动你的具体题目，直接检索文献给出 2~4 套具体实现方法方案及方法适配度评分供你选定。
                </div>
              ) : (
                <div className="grid grid-cols-2 gap-3.5">
                  {methodCards.map((c) => (
                    <div
                      key={c.id}
                      className={`rounded-[11px] border p-4 ${
                        c.is_selected
                          ? 'border-[var(--teal)] bg-[#f4fcfa]'
                          : 'border-[var(--line)] bg-white'
                      }`}
                    >
                      <div className="flex items-center justify-between gap-2 text-[11.5px]">
                        <span className="font-medium text-[var(--muted)]">
                          {c.code} · {c.source_tag}
                        </span>
                        <StatusTag tone={c.gate_status === 'ready' ? 'green' : 'amber'}>
                          {c.gate_status === 'ready' ? '资源适配就绪' : '条件待核实'}
                        </StatusTag>
                      </div>
                      <h4 className="mt-1.5 text-[14px] font-bold text-[var(--navy-dark)]">
                        {c.title}
                      </h4>
                      <p className="mt-1 text-[12px] text-[var(--ink-secondary)]">{c.reason}</p>
                      <div className="mt-2 space-y-1 rounded-[7px] border border-[#dce6f2] bg-[#f8fbff] p-2.5 text-[11.5px] text-[var(--ink-secondary)]">
                        {c.how_to_research && (
                          <div>
                            <strong className="text-[var(--navy-dark)]">用什么方法实现项目：</strong>
                            {c.how_to_research}
                          </div>
                        )}
                        {c.derived_from_gap && (
                          <div>
                            <strong className="text-[var(--primary-navy)]">文献支撑依据：</strong>
                            {c.derived_from_gap}
                          </div>
                        )}
                        {c.feasibility_rationale && (
                          <div className="text-[var(--teal)]">
                            <strong>方法防失败保障：</strong>
                            {c.feasibility_rationale}
                          </div>
                        )}
                      </div>

                      <div className="mt-2.5 grid grid-cols-3 gap-2 rounded-[7px] bg-[var(--surface-subtle)] px-2.5 py-2 text-[11.5px]">
                        <div>
                          目标契合度：<strong>{c.score_meaning ?? '—'}</strong>
                        </div>
                        <div>
                          文献匹配度：<strong>{c.score_innovation ?? '—'}</strong>
                        </div>
                        <div>
                          资源适配度：<strong>{c.score_feasibility ?? '待核实'}</strong>
                        </div>
                      </div>

                      <div className="mt-2.5 flex items-center justify-between border-t border-[var(--line)] pt-2">
                        <span className="text-[12px]">
                          方法综合适配度：
                          <strong className="tabular-nums ml-1 text-[16px] text-[var(--teal)]">
                            {c.composite_score !== null ? c.composite_score.toFixed(2) : '—'}
                          </strong>
                        </span>
                        {c.is_selected ? (
                          <button
                            type="button"
                            disabled={unselectMut.isPending || selectMut.isPending}
                            onClick={() => unselectMut.mutate(c.id)}
                            className="rounded-[6px] border border-[#e3a8a5] bg-[#fff5f5] px-3 py-1 text-[12px] font-semibold text-[var(--crimson)] hover:bg-[#fde8e8] disabled:opacity-50"
                          >
                            取消选题
                          </button>
                        ) : c.selectable ? (
                          <button
                            type="button"
                            disabled={selectMut.isPending || unselectMut.isPending}
                            onClick={() =>
                              selectMut.mutate({ candidateId: c.id, selectAsMethod: true })
                            }
                            className="rounded-[6px] border border-[var(--primary-navy)] bg-white px-3 py-1 text-[12px] font-semibold text-[var(--primary-navy)] hover:bg-[#f4f8fe] disabled:opacity-50"
                          >
                            选定该实现方法
                          </button>
                        ) : (
                          <span className="text-[11.5px] text-[var(--amber)]">资源条件未就绪</span>
                        )}
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </div>
          );
        })()}
        {manualTopicDialogNode}
        {hiddenArchiveDialogNode}
      </div>
    );
  }

  // =========================================================================
  // BRANCH B: Scoped / Multiple / Open Mode -> AI Synthesis + 3D Score Comparison
  // =========================================================================
  const scopeMissing = isScopedMode && !topicInput.trim();
  const keywordsMissing = !keywordsInput.trim();
  const prevSavedDetail = (config?.mentor_topic_detail || '').trim();
  const isScopeDirty = Boolean(topicInput.trim()) && topicInput.trim() !== prevSavedDetail;
  const activeTrackLabel = mode === 'academic' ? '学术深造向' : '工程就业向';

  return (
    <div className="space-y-4">
      {/* Integrated AI Direction Recommendation & Missing-Info Supplement Card */}
      <div className="rounded-[12px] border border-[var(--line)] bg-white p-5 shadow-[var(--shadow-sm)]">
        <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
          <div>
            <div className="flex items-center gap-2">
              <Sparkles className="h-4 w-4 text-[var(--primary-navy)]" />
              <h2 className="text-[14.5px] font-bold text-[var(--navy-dark)]">
                AI 结合文献、关键词与研究笔记推荐方向并评分
              </h2>
            </div>
            <p className="mt-0.5 text-[12px] text-[var(--muted)]">
              已关联文献 <strong>{paperCount}</strong> 篇 · 研究笔记 <strong>{noteCount}</strong> 条 · 批注{' '}
              <strong>{annotationCount}</strong> 条 · 先选择目标侧重方向，再由 AI 针对性分析生成独立候选池
            </p>
          </div>

          <div className="flex flex-wrap items-center gap-2 text-[12px]">
            <Cpu className="h-3.5 w-3.5 text-[var(--primary-navy)]" />
            <span className="text-[var(--ink-secondary)]">推荐模型：</span>
            <select
              aria-label="选择候选方向推荐模型"
              value={activeModel?.id ?? ''}
              disabled={!activeModel}
              onChange={(e) => setSelectedModel(e.target.value)}
              className="rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[12px] font-medium text-[var(--navy-dark)]"
            >
              {!activeModel && <option value="">{modelStatus}</option>}
              {models.map((m) => (
                <option key={m.id} value={m.id}>
                  {m.label}（{m.mode === 'live' ? '实时' : '模拟'}）
                </option>
              ))}
            </select>
          </div>
        </div>

        {/* Explicit Search & Pool Track Orientation Selector */}
        <div className="mb-3.5 flex flex-wrap items-center justify-between gap-3 rounded-[9px] border border-[#d7e3f4] bg-[#f8fbff] px-3.5 py-2.5">
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-[12.5px] font-semibold text-[var(--navy-dark)]">
              分析与查看侧重：
            </span>
            <button
              type="button"
              onClick={() => {
                manualModeSwitchRef.current = true;
                setMode('job');
              }}
              className={`rounded-[6px] border px-3 py-1 text-[12px] font-semibold transition-colors ${
                mode === 'job'
                  ? 'border-[var(--primary-navy)] bg-[var(--primary-navy)] text-white shadow-[var(--shadow-sm)]'
                  : 'border-[var(--line-strong)] bg-white text-[var(--ink-secondary)] hover:bg-[var(--surface-hover)]'
              }`}
            >
              工程就业侧重
            </button>
            <button
              type="button"
              onClick={() => {
                manualModeSwitchRef.current = true;
                setMode('academic');
              }}
              className={`rounded-[6px] border px-3 py-1 text-[12px] font-semibold transition-colors ${
                mode === 'academic'
                  ? 'border-[var(--teal)] bg-[var(--teal)] text-white shadow-[var(--shadow-sm)]'
                  : 'border-[var(--line-strong)] bg-white text-[var(--ink-secondary)] hover:bg-[var(--surface-hover)]'
              }`}
            >
              学术深造侧重
            </button>
            {config?.career_goal && (
              <span className="rounded border border-[#cfe0f5] bg-white px-2 py-0.5 text-[11px] text-[var(--primary-navy)]">
                个人发展方向：{config.career_goal}（默认匹配
                {inferDefaultFocusMode(config.career_goal) === 'academic'
                  ? '学术深造侧重'
                  : '工程就业侧重'}
                ）
              </span>
            )}
          </div>
          <span className="text-[11.5px] text-[var(--ink-secondary)]">
            {mode === 'academic'
              ? '当前侧重：生成并按「学术深造向」动态评估（优先选题信息→资源条件→文献分析，严守理论机制与消融要求）'
              : '当前侧重：生成并按「工程就业向」动态评估（优先选题信息→资源条件→文献分析，严守低延迟与工程落地要求）'}
          </span>
        </div>

        {(scopeMissing || keywordsMissing || missingFields.length > 0) && (
          <div className="mb-3 flex flex-wrap items-center gap-2 rounded-[8px] border border-[#f3d19e] bg-[var(--amber-soft)] px-3.5 py-2 text-[12px] text-[var(--amber)]">
            <AlertCircle className="h-4 w-4 shrink-0" />
            <span>
              {scopeMissing
                ? '当前为「限定研究方向」模式，建议先补充老师划定的研究范围与边界；'
                : '为使推荐方向更贴合你的课题，可补充'}
              {keywordsMissing ? '研究关键词与导师范围说明后再生成推荐方向。' : '下方待完善信息。'}
            </span>
          </div>
        )}

        <div className="grid grid-cols-3 gap-3 text-[12.5px]">
          <label className="block">
            <span className="mb-1 block font-semibold text-[var(--ink-secondary)]">
              {isScopedMode
                ? '老师划定的范围与边界（建议补充）'
                : config?.mentor_mode === 'multiple'
                  ? '老师提供的备选说明（可补充）'
                  : '选题背景说明（可补充）'}
            </span>
            <input
              value={topicInput}
              onChange={(e) => setTopicInput(e.target.value)}
              placeholder={
                isScopedMode
                  ? '填写老师限定的研究领域、技术路线或场景边界…'
                  : '补充导师要求或个人关注的应用场景…'
              }
              className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 outline-none focus:border-[var(--primary-navy)]"
            />
          </label>

          <label className="block">
            <span className="mb-1 block font-semibold text-[var(--ink-secondary)]">
              研究关键词（结合文献与笔记匹配）
            </span>
            <input
              value={keywordsInput}
              onChange={(e) => setKeywordsInput(e.target.value)}
              placeholder="如：检索增强, 分差门控, 低延迟重排…"
              className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 outline-none focus:border-[var(--primary-navy)]"
            />
          </label>

          <label className="block">
            <span className="mb-1 block font-semibold text-[var(--ink-secondary)]">
              补充推荐侧重（选填）
            </span>
            <input
              value={promptInput}
              onChange={(e) => setPromptInput(e.target.value)}
              placeholder="如：优先考虑单卡可复现实验与明确消融切口…"
              className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 outline-none focus:border-[var(--primary-navy)]"
            />
          </label>
        </div>

        <div className="mt-3 flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-3 text-[12px] text-[var(--ink-secondary)]">
            <label className="inline-flex items-center gap-1">
              <input
                type="checkbox"
                checked={includePapers}
                onChange={(e) => setIncludePapers(e.target.checked)}
              />
              结合课题文献
            </label>
            <label className="inline-flex items-center gap-1">
              <input
                type="checkbox"
                checked={includeNotes}
                onChange={(e) => setIncludeNotes(e.target.checked)}
              />
              结合研究笔记与批注
            </label>
            <label
              className="inline-flex items-center gap-1 text-[var(--ink-secondary)]"
              title="默认不勾选：再次点击 AI 分析会保留已有候选卡片并补充新方向；仅当修改了限定范围或勾选此项时才清空重来"
            >
              <input
                type="checkbox"
                checked={forceResetAll}
                onChange={(e) => setForceResetAll(e.target.checked)}
              />
              清空全部旧卡重来
            </label>
            <select
              aria-label="推荐方向数量"
              value={genCount}
              onChange={(e) => setGenCount(Number(e.target.value))}
              className="rounded-[6px] border border-[var(--line-strong)] bg-white px-2 py-1 text-[12px]"
            >
              <option value={2}>推荐 2 个方向</option>
              <option value={3}>推荐 3 个方向</option>
              <option value={4}>推荐 4 个方向</option>
            </select>
            {isScopeDirty && (
              <span className="rounded bg-[#eef5ff] px-2 py-0.5 text-[11px] font-medium text-[var(--primary-navy)]">
                检测到新范围：本次将自动清理旧范围候选
              </span>
            )}
          </div>

          <div className="flex flex-wrap items-center gap-2">
            {hasHiddenArchive && !selectedCandidate && (
              <button
                type="button"
                onClick={() => setArchiveOpen(true)}
                className="inline-flex items-center gap-1 rounded-[7px] border border-[#c9dbf3] bg-white px-3 py-1.5 text-[12px] font-medium text-[var(--primary-navy)] hover:bg-[#f4f8fe]"
              >
                <FolderSearch className="h-3.5 w-3.5" />
                调取隐藏背景分析档案
              </button>
            )}
            <button
              type="button"
              disabled={saveSupplementMut.isPending}
              onClick={() => saveSupplementMut.mutate()}
              className="inline-flex items-center gap-1 rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12px] font-medium hover:bg-[var(--surface-hover)]"
            >
              <Save className="h-3.5 w-3.5" />
              保存补充信息
            </button>
            <button
              type="button"
              onClick={openManualTopicDialog}
              className="inline-flex items-center gap-1 rounded-[7px] border border-[#93b4dc] bg-[#f4f8fe] px-3 py-1.5 text-[12px] font-semibold text-[var(--primary-navy)] hover:bg-[#e8f1fd]"
            >
              <PenLine className="h-3.5 w-3.5" />
              {selectedCandidate ? '手动编辑已选课题' : '已有确定课题 · 手动录入'}
            </button>
            <button
              type="button"
              disabled={!activeModel || isPlanningGenerating || scopeMissing}
              onClick={triggerGenerateCandidates}
              className="inline-flex items-center gap-1.5 rounded-[7px] bg-[var(--primary-navy)] px-3.5 py-1.5 text-[12px] font-semibold text-white hover:bg-[#163a69] disabled:opacity-50"
            >
              <Sparkles className="h-3.5 w-3.5" />
                {isPlanningGenerating
                  ? `后台持续生成${activeTrackLabel}方向（切页不中断）…`
                  : `AI 分析推荐研究方向 · ${activeTrackLabel} (${activeModel?.id ?? ''})`}
              </button>
              {isPlanningGenerating && (
                <button
                  type="button"
                  onClick={stopPlanningGeneration}
                  className="inline-flex items-center gap-1 rounded-[7px] border border-[#e3a8a5] bg-[#fff5f5] px-3 py-1.5 text-[12px] font-semibold text-[var(--crimson)] hover:bg-[#fde8e8]"
                >
                  <Square className="h-3 w-3 fill-current" />
                  停止生成
                </button>
              )}
            </div>
          </div>

          {(() => {
            const retrievedPapers = (config?.literature_guard?.verified_papers ?? []).filter(
              (vp) => vp.source_type === 'keyword_search',
            );
            if (retrievedPapers.length === 0) return null;
            return (
              <div className="mt-3 rounded-[8px] border border-[#dce6f2] bg-[#f8fbff] px-3.5 py-2.5 text-[11.5px]">
                <div className="mb-1.5 flex items-center gap-1.5 font-semibold text-[var(--navy-dark)]">
                  <BookOpen className="h-3.5 w-3.5 text-[var(--primary-navy)]" />
                  规划检索外部参考论文（可直接下载开放 PDF 或移入文献库附网址上传）
                </div>
                <div className="flex flex-wrap gap-1.5">
                  {retrievedPapers.map((vp) => {
                    const added = Boolean(addedRetrievedTitles[vp.title]);
                    const directPdf = inferDirectPdfUrl(vp.external_url, vp.doi);
                    return (
                      <span
                        key={`${vp.ref_id}-${vp.title}`}
                        className="inline-flex items-center gap-1.5 rounded-[6px] border border-[#c9dbf3] bg-white px-2.5 py-1 text-[11px] text-[var(--ink)]"
                      >
                        <span className="max-w-[260px] truncate">
                          《{vp.title}》({vp.year})
                        </span>
                        {directPdf && (
                          <a
                            href={directPdf}
                            target="_blank"
                            rel="noopener noreferrer"
                            className="inline-flex items-center gap-0.5 rounded border border-[#b7e4dc] bg-[#f3fbf9] px-1.5 py-0.5 font-semibold text-[var(--teal)] hover:bg-[#e6f7f4]"
                          >
                            <Download className="h-2.5 w-2.5" />
                            下载PDF
                          </a>
                        )}
                        <button
                          type="button"
                          disabled={importRetrievedPaperMut.isPending || added}
                          onClick={() =>
                            importRetrievedPaperMut.mutate({
                              title: vp.title,
                              authors: vp.authors,
                              year: vp.year,
                              venue: vp.venue,
                              doi: vp.doi,
                              external_url: vp.external_url,
                              summary: vp.limitation || '科研规划检索核实文献',
                              limitation: vp.limitation,
                            })
                          }
                          className="inline-flex items-center gap-0.5 rounded bg-[var(--primary-soft)] px-1.5 py-0.5 font-semibold text-[var(--primary-navy)] hover:bg-[#dce8f8] disabled:opacity-55"
                        >
                          <Plus className="h-3 w-3" />
                          {added ? '已加入文献库' : '添加至文献库'}
                        </button>
                      </span>
                    );
                  })}
                </div>
              </div>
            );
          })()}

        {candGenMeta && (
          <div className="mt-3 rounded-[8px] border border-[#c9dbf3] bg-[#f4f8fe] px-3.5 py-2 text-[12px] text-[var(--ink-secondary)]">
            <strong className="text-[var(--navy-dark)]">
              {aiSourceLabel(candGenMeta.source)}（{candGenMeta.model_name}）
            </strong>
            {candGenMeta.context_summary ? ` · ${candGenMeta.context_summary}` : ''}
            {isScopedMode ? ' · 请审阅范围依据并确认入池。' : ' · 已按课题实况分析，已完成三维评分并合入下方候选比选池。'}
          </div>
        )}
      </div>

      {isScopedMode && (
        <ScopedCandidateReview projectId={projectId} mode={mode} scope={config?.mentor_topic_detail ?? ''} />
      )}

      {/* Selected Direction -> Next Step Stage Plan Callout */}
      {selectedCandidate && (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-[10px] border border-[#b7e4dc] bg-[#f3fbf9] px-4 py-3 text-[12.5px]">
          <div className="flex items-center gap-2 text-[var(--ink)]">
            <CheckCircle2 className="h-4 w-4 shrink-0 text-[var(--teal)]" />
            <span>
              当前已选定方向：<strong>{selectedCandidate.title}</strong>
              {selectedCandidate.composite_score !== null
                ? `（综合参考分 ${selectedCandidate.composite_score.toFixed(2)}）`
                : ''}
            </span>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              onClick={openManualTopicDialog}
              className="inline-flex items-center gap-1 rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12px] font-medium text-[var(--ink)] hover:bg-[var(--surface-hover)]"
            >
              <PenLine className="h-3.5 w-3.5" />
              手动编辑课题内容
            </button>
            {hasHiddenArchive && (
              <button
                type="button"
                onClick={() => setArchiveOpen(true)}
                className="inline-flex items-center gap-1 rounded-[7px] border border-[#c9dbf3] bg-white px-3 py-1.5 text-[12px] font-medium text-[var(--primary-navy)] hover:bg-[#f4f8fe]"
              >
                <FolderSearch className="h-3.5 w-3.5" />
                调取隐藏背景分析档案
              </button>
            )}
            <button
              type="button"
              onClick={() => navigate(`/student/${projectId}/planning/stages?manual=1`)}
              className="inline-flex items-center gap-1 rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12px] font-medium text-[var(--ink)] hover:bg-[var(--surface-hover)]"
            >
              手动编排阶段计划
            </button>
            <button
              type="button"
              onClick={() => navigate(`/student/${projectId}/planning/stages`)}
              className="inline-flex items-center gap-1 rounded-[7px] bg-[var(--teal)] px-3.5 py-1.5 text-[12px] font-semibold text-white hover:bg-[#0d635c]"
            >
              分析如何完成课题 · 进入阶段计划
              <ArrowRight className="h-3.5 w-3.5" />
            </button>
          </div>
        </div>
      )}

      {/* Pool Header & Manual Add */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2 text-[12.5px]">
          <strong className="text-[var(--navy-dark)]">
            {mode === 'academic' ? '学术深造侧重候选池' : '工程就业侧重候选池'}
          </strong>
          <StatusTag tone={mode === 'academic' ? 'blue' : 'green'}>{activeTrackLabel}</StatusTag>
          <span className="text-[12px] text-[var(--muted)]">
            {mode === 'academic'
              ? '权重：研究意义 35% · 改进空间 40% · 完成条件 25%（与工程就业向候选池相互独立）'
              : '权重：研究意义 25% · 改进空间 25% · 完成条件 50%（与学术深造向候选池相互独立）'}
          </span>
        </div>

        <div className="flex items-center gap-3">
          <span className="text-[12px] text-[var(--muted)]">
            再次点击 AI 分析将保留现有卡片并追加新方向
          </span>
          <button
            type="button"
            onClick={() => setCreateOpen(true)}
            className="inline-flex items-center gap-1 rounded-[6px] border border-[var(--line-strong)] bg-white px-3 py-1 text-[12px] font-medium hover:bg-[var(--surface-hover)]"
          >
            <Plus className="h-3.5 w-3.5" />
            新增候选方向
          </button>
        </div>
      </div>

      {/* Candidate Comparison Grid */}
      {candidates.length === 0 ? (
        <div className="rounded-[12px] border border-dashed border-[var(--line-strong)] bg-white px-6 py-10 text-center text-[13px] text-[var(--muted)]">
          {isScopedMode
            ? `当前「${activeTrackLabel}」候选池暂无已确认卡片。若上方已有「待确认的 AI 候选」，请点击「确认符合范围并入池」；或点击上方「AI 分析推荐研究方向 · ${activeTrackLabel}」生成该侧重下的候选方案。`
            : `当前「${activeTrackLabel}」候选池暂无卡片，请点击上方「AI 分析推荐研究方向 · ${activeTrackLabel}」生成该侧重下的研究方向，或点击右上角手动新增。`}
        </div>
      ) : (
      <div className="grid grid-cols-2 gap-3.5">
        {candidates.map((c) => {
          const gateBadge =
            c.gate_status === 'ready' ? (
              <StatusTag tone="green">条件满足</StatusTag>
            ) : c.gate_status === 'data_pending' ? (
              <StatusTag tone="amber">数据授权待核实</StatusTag>
            ) : (
              <StatusTag tone="red">超出算力预算</StatusTag>
            );

          return (
            <div
              key={c.id}
              className={`rounded-[12px] border px-5 py-[18px] shadow-[var(--shadow-sm)] ${
                c.is_selected ? 'border-[#93b4dc] bg-[#f8fbff]' : 'border-[var(--line)] bg-white'
              }`}
            >
              <div className="flex items-center justify-between gap-2">
                <div className="flex flex-wrap items-center gap-1.5">
                  <span className="text-[11.5px] text-[var(--muted)]">
                    {c.code} · {c.source_tag}
                  </span>
                  {c.focus_mode === 'academic' && <StatusTag tone="blue">学术深造向</StatusTag>}
                  {c.focus_mode === 'job' && <StatusTag tone="green">工程就业向</StatusTag>}
                  {c.candidate_kind === 'method' && (
                    <StatusTag tone="teal">实现方法方案 · 不改原题目</StatusTag>
                  )}
                </div>
                <div className="flex items-center gap-1.5">
                  {gateBadge}
                  <button
                    type="button"
                    aria-label={`移除 ${c.code}`}
                    title="移除该候选方向"
                    disabled={deleteCandMut.isPending}
                    onClick={() => deleteCandMut.mutate(c.id)}
                    className="rounded p-1 text-[var(--muted)] hover:bg-[var(--surface-subtle)] hover:text-[var(--crimson)]"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>

              <h3 className="mt-2 text-[15px] font-bold text-[var(--navy-dark)]">{c.title}</h3>
              <p className="mt-1 text-[12px] text-[var(--ink-secondary)]">{c.reason}</p>
              {c.scope_basis && <p className="mt-1 text-[12px] text-[var(--ink-secondary)]">范围依据：{c.scope_basis}</p>}

              {(c.derived_from_gap ||
                c.what_to_research ||
                c.how_to_research ||
                c.innovation_point ||
                c.feasibility_rationale ||
                c.quick_check_hint) && (
                <div className="mt-2.5 space-y-1.5 rounded-[8px] border border-[#dce6f2] bg-[#f8fbff] px-3 py-2 text-[11.5px] leading-relaxed text-[var(--ink-secondary)]">
                  {c.derived_from_gap && (
                    <div>
                      <strong className="text-[var(--primary-navy)]">
                        {c.candidate_kind === 'method' ? '方法文献依据：' : '源自研究空白：'}
                      </strong>
                      {c.derived_from_gap}
                    </div>
                  )}
                  {c.what_to_research && (
                    <div>
                      <strong className="text-[var(--navy-dark)]">
                        {c.candidate_kind === 'method' ? '解决课题难点：' : '做什么研究：'}
                      </strong>
                      {c.what_to_research}
                    </div>
                  )}
                  {c.how_to_research && (
                    <div>
                      <strong className="text-[var(--navy-dark)]">
                        {c.candidate_kind === 'method' ? '用什么方法实现项目：' : '怎么做研究：'}
                      </strong>
                      {c.how_to_research}
                    </div>
                  )}
                  {c.innovation_point && (
                    <div>
                      <strong className="text-[var(--teal)]">拟提创新点：</strong>
                      {c.innovation_point}
                    </div>
                  )}
                  {c.feasibility_rationale && (
                    <div className="rounded border border-[#cdebe5] bg-[#f4fcfa] px-2.5 py-1.5 text-[11px] text-[var(--ink)]">
                      <strong className="text-[var(--teal)]">
                        🛡️ 可行性分析（为什么可顺利推进不易失败）：
                      </strong>
                      {c.feasibility_rationale}
                    </div>
                  )}
                  {c.quick_check_hint && (
                    <div className="rounded bg-[#f3fbf9] px-2 py-1 text-[11px] text-[var(--teal)]">
                      <strong>⚡ 快速验证试错：</strong>
                      {c.quick_check_hint}
                    </div>
                  )}
                  {(c.baseline_methods?.length ||
                    c.primary_metrics?.length ||
                    c.required_datasets?.length ||
                    c.required_compute ||
                    c.quick_check_pass_criteria) && (
                    <div className="space-y-1 rounded border border-[#dce6f2] bg-white px-2.5 py-2 text-[11px]">
                      <div className="font-semibold text-[var(--navy-dark)]">
                        选题阶段实验条件与验收标准：
                      </div>
                      {c.baseline_methods && c.baseline_methods.length > 0 && (
                        <div>
                          <strong className="text-[var(--ink)]">对照基线：</strong>
                          {c.baseline_methods.join('、')}
                        </div>
                      )}
                      {c.primary_metrics && c.primary_metrics.length > 0 && (
                        <div>
                          <strong className="text-[var(--ink)]">核心指标：</strong>
                          {c.primary_metrics.join('、')}
                        </div>
                      )}
                      {(c.required_datasets?.length || c.required_compute) && (
                        <div>
                          <strong className="text-[var(--ink)]">数据与算力：</strong>
                          {[...(c.required_datasets ?? []), c.required_compute]
                            .filter(Boolean)
                            .join(' · ')}
                        </div>
                      )}
                      {c.quick_check_pass_criteria && (
                        <div className="text-[var(--teal)]">
                          <strong>首轮快检通过阈值：</strong>
                          {c.quick_check_pass_criteria}
                        </div>
                      )}
                    </div>
                  )}
                  {c.evidence_links && c.evidence_links.length > 0 && (
                    <EvidenceLinksPanel
                      projectId={projectId}
                      links={c.evidence_links}
                      mode="student"
                      title="支撑文献与原文直达"
                    />
                  )}
                  {c.verified_refs && c.verified_refs.length > 0 && (
                    <div className="flex flex-wrap items-center gap-1 border-t border-[#e4ecf7] pt-1.5 text-[10.5px]">
                      <span className="font-semibold text-[var(--navy-dark)]">已复核文献依据：</span>
                      {c.verified_refs.map((ref) => (
                        <span
                          key={ref}
                          className="rounded border border-[#cfe0f5] bg-white px-1.5 py-0.5 text-[var(--primary-navy)]"
                        >
                          {ref}
                        </span>
                      ))}
                    </div>
                  )}
                </div>
              )}

              <div className="mt-3 grid grid-cols-3 gap-2 rounded-[7px] bg-[var(--surface-subtle)] px-2.5 py-2 text-[12px]">
                <div>
                  {c.candidate_kind === 'method' ? '目标契合度：' : '研究意义：'}
                  <strong>{c.score_meaning ?? '—'}</strong>
                </div>
                <div>
                  {c.candidate_kind === 'method' ? '文献匹配度：' : '改进空间：'}
                  <strong>{c.score_innovation ?? '—'}</strong>
                </div>
                <div>
                  {c.candidate_kind === 'method' ? '资源适配度：' : '完成条件：'}
                  <strong>{c.score_feasibility ?? '待核实'}</strong>
                </div>
              </div>

              {(c.score_meaning !== null || c.score_innovation !== null) && (
                <button type="button" onClick={() => setScoring(c)}
                  aria-label={`调整 ${c.code} 评分`}
                  className="mt-2 text-[12px] font-medium text-[var(--primary-navy)] hover:underline">
                  调整评分{Boolean(c.score_adjustments?.length) && `（${c.score_adjustments?.length} 条记录）`}
                </button>
              )}

              {!c.selectable && c.gate_reason && (
                <div className="mt-2 text-[11.5px] text-[var(--amber)]">{c.gate_reason}</div>
              )}

              <div className="mt-3 flex items-center justify-between border-t border-[var(--line)] pt-2.5">
                <span className="text-[12.5px]">
                  {c.candidate_kind === 'method' ? '方法适配度评分：' : '综合参考分：'}
                  <strong className="tabular-nums ml-1 text-[17px] text-[var(--primary-navy)]">
                    {c.composite_score !== null ? c.composite_score.toFixed(2) : '—'}
                  </strong>
                </span>

                {c.is_selected ? (
                  <button
                    type="button"
                    disabled={unselectMut.isPending || selectMut.isPending}
                    onClick={() => unselectMut.mutate(c.id)}
                    className="rounded-[6px] border border-[#e3a8a5] bg-[#fff5f5] px-3 py-1 text-[12px] font-semibold text-[var(--crimson)] hover:bg-[#fde8e8] disabled:opacity-50"
                  >
                    取消选题
                  </button>
                ) : c.selectable ? (
                  <button
                    type="button"
                    disabled={selectMut.isPending || unselectMut.isPending}
                    onClick={() =>
                      selectMut.mutate({
                        candidateId: c.id,
                        selectAsMethod: c.candidate_kind === 'method',
                      })
                    }
                    className="rounded-[6px] border border-[var(--line-strong)] bg-white px-3 py-1 text-[12px] font-medium hover:bg-[var(--surface-hover)] disabled:opacity-50"
                  >
                    {c.candidate_kind === 'method' ? '选定该实现方法' : '选为此方向'}
                  </button>
                ) : (
                  <button
                    type="button"
                    disabled
                    className="rounded-[6px] border border-[var(--line-strong)] bg-white px-3 py-1 text-[12px] font-medium"
                  >
                    条件未就绪
                  </button>
                )}
              </div>
            </div>
          );
        })}
      </div>
      )}

      {scoring && (
        <CandidateScoreDialog candidate={scoring} projectId={projectId} close={() => setScoring(undefined)} />
      )}

      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent
          title="新增候选研究方向"
          description="提交后后端将依据当前算力与数据集条件自动评估硬门槛与三维评分"
        >
          <form onSubmit={handleCreateSubmit} className="space-y-3 text-[12.5px]">
            <div>
              <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                候选方向标题（必填）
              </label>
              <input
                required
                value={newTitle}
                onChange={(e) => setNewTitle(e.target.value)}
                placeholder="例如：基于分差门控的动态候选裁剪重排优化"
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 outline-none focus:border-[var(--primary-navy)]"
              />
            </div>
            <div>
              <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">来源标签</label>
              <input
                value={newSourceTag}
                onChange={(e) => setNewSourceTag(e.target.value)}
                placeholder="如 导师候选 / 文献对比衍生 / 学生自拟候选"
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 outline-none focus:border-[var(--primary-navy)]"
              />
            </div>
            <div>
              <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                评估说明与资源需求
              </label>
              <textarea
                rows={3}
                value={newReason}
                onChange={(e) => setNewReason(e.target.value)}
                placeholder="简述研究切入点、所需算力及数据集条件…"
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 outline-none focus:border-[var(--primary-navy)]"
              />
            </div>
            <div className="flex justify-end gap-2 pt-1">
              <button
                type="button"
                onClick={() => setCreateOpen(false)}
                className="rounded-[6px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12px] font-medium hover:bg-[var(--surface-hover)]"
              >
                取消
              </button>
              <button
                type="submit"
                disabled={createMut.isPending || !newTitle.trim()}
                className="rounded-[6px] bg-[var(--primary-navy)] px-3.5 py-1.5 text-[12px] font-medium text-white hover:bg-[#163a69] disabled:opacity-50"
              >
                {createMut.isPending ? '评估并添加中…' : '确认添加'}
              </button>
            </div>
          </form>
        </DialogContent>
      </Dialog>
      {manualTopicDialogNode}
      {hiddenArchiveDialogNode}
    </div>
  );
}
