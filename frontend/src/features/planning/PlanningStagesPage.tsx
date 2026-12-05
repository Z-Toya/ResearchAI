import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  ArrowDown,
  ArrowUp,
  Cpu,
  FolderSync,
  ListOrdered,
  Lock,
  Plus,
  RefreshCw,
  Sparkles,
  Trash2,
  Unlock,
} from 'lucide-react';
import { useEffect, useRef, useState, type FormEvent } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { ErrorState } from '@/components/common/ErrorState';
import { NotImplemented } from '@/components/common/NotImplemented';
import { StatusTag } from '@/components/common/StatusTag';
import { Dialog, DialogContent } from '@/components/ui/Dialog';
import {
  cnStageNum,
  formatWeekBounds,
  MAX_SELECTABLE_WEEK,
  parseWeekBounds,
  resequenceStageDrafts,
  updateDraftStageWeekBounds,
} from '@/features/experiments/stageOrderUtils';
import {
  aiSourceLabel,
  DEFAULT_AI_MODEL,
  FALLBACK_AI_MODELS,
} from '@/features/planning/modelCatalog';
import { useProjectId } from '@/hooks/useProjectId';
import { listAIModels } from '@/services/api/ai';
import {
  confirmPlanningStages,
  generatePlanningStages,
  getPlanningConfig,
  listCandidates,
} from '@/services/api/planning';
import { getProjectOverview } from '@/services/api/projects';
import { getSchedule, syncScheduleFromArchives } from '@/services/api/schedule';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';
import type {
  PlanningStageDraft,
  SelectableAIModel,
  TaskStatus,
} from '@/types/domain';

type StageInsertMode = 'replace' | 'append';

export function PlanningStagesPage() {
  const projectId = useProjectId();
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);

  const [editableDrafts, setEditableDrafts] = useState<PlanningStageDraft[]>([]);
  const [selectedModel, setSelectedModel] = useState('');
  const [stagePrompt, setStagePrompt] = useState('');
  const [totalWeeks, setTotalWeeks] = useState(10);
  const [stageCount, setStageCount] = useState(4);
  const [includePapers, setIncludePapers] = useState(true);
  const [includeNotes, setIncludeNotes] = useState(true);
  const [includeQuickValPhase, setIncludeQuickValPhase] = useState(true);
  const [resetLocked, setResetLocked] = useState(false);
  const [autoResequence, setAutoResequence] = useState(true);
  const [hasStructureChanges, setHasStructureChanges] = useState(false);

  // Add / Insert-Replace Stage Dialog State
  const [addStageOpen, setAddStageOpen] = useState(false);
  const [insertMode, setInsertMode] = useState<StageInsertMode>('replace');
  const [insertPos, setInsertPos] = useState(1);
  const [newTaskCode, setNewTaskCode] = useState('E01');
  const [newTitle, setNewTitle] = useState('');
  const [newWeekRange, setNewWeekRange] = useState('第1—2周');
  const [newDeliverable, setNewDeliverable] = useState('');
  const [newDesc, setNewDesc] = useState('');

  const autoTriggeredRef = useRef(false);

  useEffect(() => {
    autoTriggeredRef.current = false;
    setResetLocked(false);
    setHasStructureChanges(false);
  }, [projectId]);

  const { data: modelsData } = useQuery({
    queryKey: qk.aiModels(),
    queryFn: listAIModels,
  });
  const models = modelsData && modelsData.length > 0 ? modelsData : FALLBACK_AI_MODELS;
  const activeModel: SelectableAIModel =
    models.find((m) => m.id === selectedModel) ??
    models.find((m) => m.is_default) ??
    models[0] ??
    DEFAULT_AI_MODEL;

  const { data: overview } = useQuery({
    queryKey: qk.projectOverview(projectId),
    queryFn: () => getProjectOverview(projectId),
  });

  const { data: config } = useQuery({
    queryKey: qk.planningConfig(projectId),
    queryFn: () => getPlanningConfig(projectId),
  });

  const { data: jobCandidates } = useQuery({
    queryKey: qk.candidates(projectId, 'job'),
    queryFn: () => listCandidates(projectId, 'job'),
  });
  const { data: acadCandidates } = useQuery({
    queryKey: qk.candidates(projectId, 'academic'),
    queryFn: () => listCandidates(projectId, 'academic'),
  });
  const selectedMethodCandidate = [...(jobCandidates ?? []), ...(acadCandidates ?? [])].find(
    (c) => c.is_selected && c.candidate_kind === 'method',
  );
  const selectedAnyCandidate = [...(jobCandidates ?? []), ...(acadCandidates ?? [])].find(
    (c) => c.is_selected,
  );

  const { data: scheduleData } = useQuery({
    queryKey: qk.schedule(projectId),
    queryFn: () => getSchedule(projectId),
  });

  const {
    data: drafts,
    isLoading,
    error,
    refetch,
  } = useQuery({
    queryKey: qk.planningStagesDraft(projectId),
    queryFn: () => generatePlanningStages(projectId),
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });

  useEffect(() => {
    if (drafts) {
      setEditableDrafts(drafts.map((d) => ({ ...d, deliverable: d.deliverable ?? '' })));
      setHasStructureChanges(false);
    }
  }, [drafts]);

  const aiGenerateMut = useMutation({
    mutationFn: (opts?: { resetLockedOverride?: boolean }) =>
      generatePlanningStages(projectId, {
        prompt: stagePrompt.trim() || undefined,
        total_weeks: totalWeeks,
        stage_count: stageCount,
        include_papers: includePapers,
        include_notes: includeNotes,
        include_quick_validation_phase: includeQuickValPhase,
        model: activeModel.id,
        force_regenerate: true,
        reset_locked: opts?.resetLockedOverride ?? resetLocked,
      }),
    onSuccess: (nextDrafts, vars) => {
      const unlocked = vars?.resetLockedOverride ?? resetLocked;
      if (unlocked) {
        setResetLocked(true);
        setHasStructureChanges(true);
      }
      setEditableDrafts(nextDrafts.map((d) => ({ ...d, deliverable: d.deliverable ?? '' })));
      const usedModel = nextDrafts[0]?.ai_model || activeModel.id;
      pushToast(
        `AI 智能体 (${usedModel}) 已结合课题方向自动生成 ${nextDrafts.length} 个阶段计划，可直接修改或确认写入排期`,
        'success',
      );
    },
    onError: (err) => {
      const action = classifyApiError(err, { scene: 'planning' });
      pushToast(
        action.kind === 'toast' || action.kind === 'error_state'
          ? action.message
          : 'AI 生成阶段计划失败',
        'error',
      );
    },
  });

  useEffect(() => {
    if (!drafts || autoTriggeredRef.current || aiGenerateMut.isPending) {
      return;
    }
    const wantAutogen = searchParams.get('autogen') === '1';
    const wantManual = searchParams.get('manual') === '1';
    if (wantManual) {
      autoTriggeredRef.current = true;
      return;
    }
    const customScope = (config?.mentor_topic_detail || '').trim();
    const isStaleTopicStages =
      drafts.length > 0 &&
      drafts[0]?.ai_source === 'existing' &&
      Boolean(customScope) &&
      !customScope.includes('检索') &&
      !drafts.some(
        (d) =>
          d.title.includes(customScope.slice(0, 4)) ||
          d.description.includes(customScope.slice(0, 4)),
      );

    if (wantAutogen || isStaleTopicStages) {
      autoTriggeredRef.current = true;
      if (wantAutogen) {
        const nextParams = new URLSearchParams(searchParams);
        nextParams.delete('autogen');
        setSearchParams(nextParams, { replace: true });
      }
      aiGenerateMut.mutate({ resetLockedOverride: isStaleTopicStages || resetLocked });
    }
  }, [drafts, config, searchParams, setSearchParams, aiGenerateMut, resetLocked]);

  const confirmMut = useMutation({
    mutationFn: () =>
      confirmPlanningStages(projectId, editableDrafts, {
        reset_locked: resetLocked,
        replace_stages: hasStructureChanges || resetLocked,
      }),
    onSuccess: (res) => {
      setHasStructureChanges(false);
      void queryClient.invalidateQueries({ queryKey: qk.schedule(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.scheduleVersions(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.scheduleArchiveMaterials(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.mentorInspect(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.mentorOverview() });
      void refetch();
      pushToast(
        `已确认阶段计划并写入排期（${res.version_tag}），可在实验档案中按阶段提交成果文件，导师端已同步更新`,
        'success',
      );
    },
    onError: (err) => {
      const action = classifyApiError(err, { scene: 'planning' });
      pushToast(
        action.kind === 'toast' || action.kind === 'error_state'
          ? action.message
          : '确认阶段计划失败',
        'error',
      );
    },
  });

  const syncArchivesMut = useMutation({
    mutationFn: () => syncScheduleFromArchives(projectId),
    onSuccess: (res) => {
      void queryClient.invalidateQueries({ queryKey: qk.schedule(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.scheduleVersions(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.scheduleArchiveMaterials(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.mentorInspect(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.mentorOverview() });
      if (res.synced_count > 0) void refetch();
      pushToast(
        res.synced_count > 0
          ? `已将 ${res.synced_count} 项实验档案材料加入排期`
          : `本次没有新增归档材料，当前排期版本为 ${res.schedule.current_version}`,
        'success',
      );
    },
    onError: (err) => {
      const action = classifyApiError(err);
      pushToast(
        action.kind === 'toast' || action.kind === 'error_state'
          ? action.message
          : '读取实验档案同步失败',
        'error',
      );
    },
  });

  if (isLoading) {
    return <div className="py-8 text-[13px] text-[var(--muted)]">正在生成四阶段计划草案…</div>;
  }

  if (error) {
    const action = classifyApiError(error);
    if (action.kind === 'not_implemented') {
      return <NotImplemented description={action.message} />;
    }
    return (
      <ErrorState
        message={action.kind === 'error_state' ? action.message : '生成阶段计划失败'}
        traceId={action.kind === 'error_state' ? action.traceId : undefined}
        onRetry={() => void refetch()}
      />
    );
  }

  const baseVersion =
    editableDrafts.find((d) => Boolean(d.base_version))?.base_version ||
    drafts?.[0]?.base_version ||
    scheduleData?.current_version;

  const hasSelectedTopic =
    Boolean(selectedAnyCandidate) ||
    config?.mentor_mode === 'fixed' ||
    Boolean(overview?.research_question?.trim());

  const updateDraft = (id: string, patch: Partial<PlanningStageDraft>) => {
    setEditableDrafts((prev) =>
      prev.map((item) => {
        if (item.id !== id) return item;
        if (item.status === 'done' && !resetLocked) return item;
        return { ...item, ...patch };
      }),
    );
  };

  const openAddStageDialog = () => {
    if (editableDrafts.length > 0) {
      setInsertMode('replace');
      setInsertPos(1);
      setNewTaskCode('E01');
      setNewWeekRange('第1—2周');
    } else {
      setInsertMode('append');
      setInsertPos(1);
      setNewTaskCode('E01');
      setNewWeekRange('第1—2周');
    }
    setNewTitle('');
    setNewDeliverable('');
    setNewDesc('');
    setAddStageOpen(true);
  };

  const handleSelectStageInsertMode = (mode: StageInsertMode) => {
    setInsertMode(mode);
    if (mode === 'append') {
      const pos = editableDrafts.length + 1;
      setNewTaskCode(`E${String(pos).padStart(2, '0')}`);
      setNewWeekRange(`第${(pos - 1) * 2 + 1}—${pos * 2}周`);
    } else {
      const pos = Math.min(Math.max(1, insertPos), Math.max(1, editableDrafts.length));
      setInsertPos(pos);
      setNewTaskCode(`E${String(pos).padStart(2, '0')}`);
      setNewWeekRange(`第${(pos - 1) * 2 + 1}—${pos * 2}周`);
    }
  };

  const handleSelectStageInsertPos = (pos: number) => {
    setInsertPos(pos);
    setNewTaskCode(`E${String(pos).padStart(2, '0')}`);
    setNewWeekRange(`第${(pos - 1) * 2 + 1}—${pos * 2}周`);
  };

  const handleConfirmAddStage = (e: FormEvent) => {
    e.preventDefault();
    const code = newTaskCode.trim() || 'E01';
    const rawTitle = newTitle.trim() || '阶段验证与成果整理';
    const weekStr = newWeekRange.trim() || '第1—2周';
    const targetIdx =
      insertMode === 'replace' && editableDrafts.length > 0
        ? Math.min(Math.max(0, insertPos - 1), editableDrafts.length)
        : editableDrafts.length;

    const added: PlanningStageDraft = {
      id: `sd-manual-${Date.now().toString(36)}`,
      base_version: baseVersion,
      stage_label: `第${cnStageNum(targetIdx)}阶段：${rawTitle}（${weekStr}）`,
      task_code: code,
      title: rawTitle.startsWith(code) ? rawTitle : `${code} ${rawTitle}`,
      week_range: weekStr,
      deliverable: newDeliverable.trim() || '阶段验证记录与成果报告',
      description:
        newDesc.trim() ||
        '围绕当前课题方向补充阶段验证实验、整理核心指标并提交阶段成果文件。',
      status: 'pending',
      deliverables: [],
    };

    const willDisplaceDone =
      insertMode === 'replace' &&
      editableDrafts.slice(targetIdx).some((item) => item.status === 'done');
    const nextResetLocked = resetLocked || willDisplaceDone;
    if (willDisplaceDone) {
      setResetLocked(true);
    }

    setEditableDrafts((prev) => {
      const next = [...prev];
      next.splice(targetIdx, 0, added);
      return insertMode === 'replace' || autoResequence
        ? resequenceStageDrafts(next, nextResetLocked)
        : next;
    });
    setHasStructureChanges(true);
    setAddStageOpen(false);
    pushToast(
      insertMode === 'replace'
        ? `已在第 ${targetIdx + 1} 阶段顺位插入新阶段，原阶段及后续阶段已自动下移顺延`
        : '已在末尾新增研究阶段',
      'success',
    );
  };

  const handleRemoveStage = (id: string) => {
    if (editableDrafts.length <= 1) {
      pushToast('请至少保留 1 个研究阶段', 'default');
      return;
    }
    setEditableDrafts((prev) => {
      const filtered = prev.filter((item) => item.id !== id);
      const next = autoResequence ? resequenceStageDrafts(filtered, resetLocked) : filtered;
      if (next.length > 0 && !next[0]?.base_version && baseVersion) {
        next[0] = { ...next[0]!, base_version: baseVersion };
      }
      return next;
    });
    setHasStructureChanges(true);
    if (autoResequence) {
      pushToast('已删除阶段并自动将后续阶段顺延前移（第二阶段自动变为第一阶段）', 'default');
    }
  };

  const handleMoveStage = (index: number, direction: 'up' | 'down') => {
    const targetIdx = direction === 'up' ? index - 1 : index + 1;
    if (targetIdx < 0 || targetIdx >= editableDrafts.length) return;
    const involvesDone =
      editableDrafts[index]?.status === 'done' || editableDrafts[targetIdx]?.status === 'done';
    const nextResetLocked = resetLocked || involvesDone;
    if (involvesDone) {
      setResetLocked(true);
    }
    setEditableDrafts((prev) => {
      const next = [...prev];
      const temp = next[index]!;
      next[index] = next[targetIdx]!;
      next[targetIdx] = temp;
      return autoResequence ? resequenceStageDrafts(next, nextResetLocked) : next;
    });
    setHasStructureChanges(true);
  };

  const handleManualResequence = () => {
    const nextResetLocked = resetLocked || editableDrafts.some((d) => d.status === 'done');
    if (nextResetLocked) setResetLocked(true);
    setEditableDrafts((prev) => resequenceStageDrafts(prev, nextResetLocked));
    setHasStructureChanges(true);
    pushToast('已按当前卡片顺序重新顺延全部阶段编号与周次', 'success');
  };

  const firstDraft = editableDrafts[0];
  const hasDoneStage = editableDrafts.some((d) => d.status === 'done');
  const currentDirection =
    overview?.research_question ||
    config?.fixed_analysis?.specified_topic ||
    config?.mentor_topic_detail ||
    '待选定课题研究方向';

  return (
    <div className="space-y-4">
      {/* Integrated AI Topic Completion Stage Planner */}
      <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-4 shadow-[var(--shadow-sm)]">
        <div className="mb-2.5 flex flex-wrap items-center justify-between gap-2">
          <div>
            <div className="flex items-center gap-2">
              <Sparkles className="h-4 w-4 text-[var(--primary-navy)]" />
              <h3 className="text-[14.5px] font-bold text-[var(--navy-dark)]">
                围绕选定方向分析如何完成课题 · AI 智能体自动生成阶段计划
              </h3>
              {config?.fixed_analysis && (
                <StatusTag tone="blue">
                  已融合既定课题 {config.fixed_analysis.implementation_steps.length} 步实现方案
                </StatusTag>
              )}
              {selectedMethodCandidate && (
                <StatusTag tone="teal">
                  围绕选定实现方法建立排期
                </StatusTag>
              )}
            </div>
            <p className="mt-1 text-[12px] text-[var(--ink-secondary)]">
              当前目标课题方向：<strong>{currentDirection}</strong>
            </p>
            {selectedMethodCandidate && (
              <div className="mt-1.5 rounded-[7px] border border-[#b7e4dc] bg-[#f3fbf9] px-3 py-1.5 text-[11.5px] text-[var(--ink)]">
                <strong className="text-[var(--teal)]">已锁定采用实现方法：</strong>
                {selectedMethodCandidate.title}
                {selectedMethodCandidate.composite_score !== null
                  ? `（方法适配度 ${selectedMethodCandidate.composite_score.toFixed(2)} 分）`
                  : ''}
                {' · 各阶段排期均围绕该实现方法的搭建、基线对比与消融验证展开'}
              </div>
            )}
          </div>

          <div className="flex items-center gap-2 text-[12px]">
            <Cpu className="h-3.5 w-3.5 text-[var(--primary-navy)]" />
            <span className="text-[var(--ink-secondary)]">规划模型：</span>
            <select
              aria-label="选择阶段计划生成模型"
              value={activeModel.id}
              onChange={(e) => setSelectedModel(e.target.value)}
              className="rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[12px] font-medium text-[var(--navy-dark)]"
            >
              {models.map((m) => (
                <option key={m.id} value={m.id}>
                  {m.label}（{m.mode === 'live' ? '实时' : '模拟'}）
                </option>
              ))}
            </select>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2.5 text-[12px]">
          <input
            value={stagePrompt}
            onChange={(e) => setStagePrompt(e.target.value)}
            placeholder="补充如何完成课题的阶段要求（选填）：如前3周复现基线，中期完成单变量消融与显著性检验…"
            className="min-w-[260px] flex-1 rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
          />
          <select
            aria-label="规划总周数"
            value={totalWeeks}
            onChange={(e) => setTotalWeeks(Number(e.target.value))}
            className="rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1.5"
          >
            <option value={8}>总周期 8 周</option>
            <option value={10}>总周期 10 周</option>
            <option value={12}>总周期 12 周</option>
            <option value={16}>总周期 16 周</option>
          </select>
          <select
            aria-label="规划阶段数"
            value={stageCount}
            onChange={(e) => setStageCount(Number(e.target.value))}
            className="rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1.5"
          >
            <option value={3}>3 个阶段</option>
            <option value={4}>4 个阶段</option>
            <option value={5}>5 个阶段</option>
            <option value={6}>6 个阶段</option>
          </select>
          <label className="inline-flex items-center gap-1 text-[var(--ink-secondary)]">
            <input
              type="checkbox"
              checked={includePapers}
              onChange={(e) => setIncludePapers(e.target.checked)}
            />
            结合文献
          </label>
          <label className="inline-flex items-center gap-1 text-[var(--ink-secondary)]">
            <input
              type="checkbox"
              checked={includeNotes}
              onChange={(e) => setIncludeNotes(e.target.checked)}
            />
            结合笔记
          </label>
          <label
            className="inline-flex items-center gap-1.5 rounded-[6px] border border-[#b7e4dc] bg-[#f3fbf9] px-2.5 py-1 font-medium text-[var(--teal)]"
            title="勾选后第一阶段仅安排低成本简单可行性验证（不代表完整研究），第二阶段起正式进入详细研究并对首轮验证做完善与补充；取消勾选则从第一阶段起直接给详细科研排期"
          >
            <input
              type="checkbox"
              aria-label="第一阶段设为简单可行性快速验证"
              checked={includeQuickValPhase}
              onChange={(e) => setIncludeQuickValPhase(e.target.checked)}
            />
            第一阶段先做简单可行性验证（仅试错验证，不代表完整研究）
          </label>
          {hasDoneStage && (
            <label className="inline-flex items-center gap-1 rounded-[6px] border border-[#f3d19e] bg-[var(--amber-soft)] px-2.5 py-1 font-medium text-[var(--amber)]">
              <input
                type="checkbox"
                checked={resetLocked}
                onChange={(e) => setResetLocked(e.target.checked)}
              />
              重置并解锁已完成旧阶段（适配新选题）
            </label>
          )}
          <button
            type="button"
            disabled={aiGenerateMut.isPending}
            onClick={() => aiGenerateMut.mutate(undefined)}
            className="inline-flex items-center gap-1.5 rounded-[7px] bg-[var(--primary-navy)] px-3.5 py-1.5 text-[12px] font-semibold text-white hover:bg-[#163a69] disabled:opacity-50"
          >
            <Sparkles className="h-3.5 w-3.5" />
            {aiGenerateMut.isPending
              ? 'AI 智能体生成中…'
              : `AI 生成阶段计划 (${activeModel.id})`}
          </button>
        </div>

        <div className="mt-2.5 rounded-[7px] border border-[#dce6f2] bg-[#f8fbff] px-3 py-1.5 text-[11.5px] text-[var(--ink-secondary)]">
          {includeQuickValPhase ? (
            <span>
              <strong className="text-[var(--teal)]">已启用首阶段简单验证：</strong>
              第一阶段（E01）仅安排低成本小样本快速可行性试错（不代表完整研究）；第二阶段起正式进入详细研究与实验，并对首轮验证结论进行完善与补充。
            </span>
          ) : (
            <span>
              <strong className="text-[var(--primary-navy)]">已选择直接进入正式研究：</strong>
              不设单独的首轮简单快检阶段，从第一阶段（E01）起直接给出完整详细的科研排期与实验推进过程。
            </span>
          )}
        </div>

        {firstDraft?.ai_source && firstDraft.ai_source !== 'existing' && (
          <div className="mt-2.5 text-[11.5px] text-[var(--muted)]">
            来源：{aiSourceLabel(firstDraft.ai_source)} · 模型 {firstDraft.ai_model || activeModel.id}
            {firstDraft.context_summary ? ` · ${firstDraft.context_summary}` : ''}
          </div>
        )}
      </div>

      {/* Editable Stage Drafts & Deliverable Submission Card */}
      <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
        <div className="mb-3.5 flex flex-wrap items-center justify-between gap-3">
          <div>
            <div className="flex flex-wrap items-center gap-2">
              <h2 className="text-[14.5px] font-bold text-[var(--navy-dark)]">阶段研究计划草案</h2>
              <label className="inline-flex items-center gap-1 rounded-[6px] border border-[#d7e3f4] bg-[#f8fbff] px-2.5 py-0.5 text-[11.5px] font-medium text-[var(--primary-navy)]">
                <input
                  type="checkbox"
                  checked={autoResequence}
                  onChange={(e) => setAutoResequence(e.target.checked)}
                />
                删除/移动自动顺延编号与周次
              </label>
            </div>
            <div className="mt-0.5 text-[12px] text-[var(--muted)]">
              支持调整阶段顺位、删除后自动顺延和指定位置新增阶段。确认后可在实验档案中按阶段提交成果。
            </div>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              onClick={handleManualResequence}
              className="inline-flex items-center gap-1 rounded-[7px] border border-[#93b4dc] bg-[#f4f8fe] px-2.5 py-1.5 text-[12px] font-medium text-[var(--primary-navy)] hover:bg-[#e8f1fd]"
            >
              <ListOrdered className="h-3.5 w-3.5" />
              一键顺延重排
            </button>
            <button
              type="button"
              onClick={openAddStageDialog}
              className="inline-flex items-center gap-1 rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12px] font-medium hover:bg-[var(--surface-hover)]"
            >
              <Plus className="h-3.5 w-3.5" />
              新增阶段
            </button>
            <button
              type="button"
              disabled={aiGenerateMut.isPending}
              onClick={() => aiGenerateMut.mutate(undefined)}
              className="inline-flex items-center gap-1 rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12.5px] font-medium hover:bg-[var(--surface-hover)] disabled:opacity-50"
            >
              <RefreshCw className={`h-3.5 w-3.5 ${aiGenerateMut.isPending ? 'animate-spin' : ''}`} />
              重新生成
            </button>
            <button
              type="button"
              disabled={
                confirmMut.isPending ||
                aiGenerateMut.isPending ||
                editableDrafts.length === 0 ||
                !baseVersion
              }
              onClick={() => {
                if (!editableDrafts[0]?.base_version && baseVersion) {
                  editableDrafts[0] = { ...editableDrafts[0]!, base_version: baseVersion };
                }
                confirmMut.mutate();
              }}
              className="rounded-[7px] bg-[var(--primary-navy)] px-3.5 py-1.5 text-[12.5px] font-medium text-white hover:bg-[#163a69] disabled:opacity-50"
            >
              {confirmMut.isPending ? '写入中…' : '确认并写入排期'}
            </button>
            <button
              type="button"
              disabled={syncArchivesMut.isPending}
              onClick={() => syncArchivesMut.mutate()}
              className="inline-flex items-center gap-1 rounded-[7px] border border-[#93b4dc] bg-[#f4f8fe] px-3 py-1.5 text-[12px] font-semibold text-[var(--primary-navy)] hover:bg-[#e8f1fd] disabled:opacity-50"
            >
              <FolderSync className="h-3.5 w-3.5" />
              {syncArchivesMut.isPending ? '读取中…' : '读取实验档案入排期'}
            </button>
            <button
              type="button"
              onClick={() => navigate(`/student/${projectId}/experiments/schedule`)}
              className="rounded-[7px] bg-[var(--teal)] px-3.5 py-1.5 text-[12.5px] font-medium text-white hover:bg-[#0d635c]"
            >
              查看执行进度
            </button>
          </div>
        </div>

        {editableDrafts.length === 0 ? (
          <div className="rounded-[10px] border border-dashed border-[#c9dbf3] bg-[#f8fbff] px-5 py-7 text-center text-[12.5px] text-[var(--ink-secondary)]">
            {hasSelectedTopic ? (
              <div className="space-y-2.5">
                <p>当前选定课题尚未生成阶段排期，请点击上方「AI 生成阶段计划」重新生成，或点击「新增阶段」手动编排。</p>
                <button
                  type="button"
                  disabled={aiGenerateMut.isPending}
                  onClick={() => aiGenerateMut.mutate(undefined)}
                  className="inline-flex items-center gap-1.5 rounded-[7px] bg-[var(--primary-navy)] px-4 py-1.5 text-[12.5px] font-medium text-white hover:bg-[#163a69] disabled:opacity-50"
                >
                  <Sparkles className="h-3.5 w-3.5" />
                  立即重新生成阶段计划
                </button>
              </div>
            ) : (
              <div className="space-y-2.5">
                <p>当前已取消选题且原课题排期已全部清空。请先返回「候选方向」重新选定研究课题，再围绕新课题重新生成阶段排期。</p>
                <button
                  type="button"
                  onClick={() => navigate(`/student/${projectId}/planning/candidates`)}
                  className="inline-flex items-center gap-1.5 rounded-[7px] bg-[var(--primary-navy)] px-4 py-1.5 text-[12.5px] font-medium text-white hover:bg-[#163a69]"
                >
                  前往候选方向选定新课题
                </button>
              </div>
            )}
          </div>
        ) : (
        <div className="grid grid-cols-2 gap-3.5">
          {editableDrafts.map((d, idx) => {
            const locked = d.status === 'done' && !resetLocked;
            return (
              <div
                key={d.id}
                className="flex flex-col justify-between rounded-[10px] border border-[var(--line)] bg-[var(--surface-subtle)] p-4"
              >
                <div>
                  <div className="flex items-center justify-between gap-2">
                    {locked ? (
                      <strong className="flex min-w-0 items-center gap-1 text-[13.5px] text-[var(--navy-dark)]">
                        <span className="truncate">{d.stage_label}</span>
                        <Lock className="h-3 w-3 shrink-0 text-[var(--muted)]" />
                      </strong>
                    ) : (
                      <input
                        aria-label={`${d.task_code} 阶段名称`}
                        value={d.stage_label}
                        onChange={(e) => updateDraft(d.id, { stage_label: e.target.value })}
                        className="min-w-0 flex-1 rounded-[6px] border border-[var(--line)] bg-white px-2.5 py-1 text-[13px] font-bold text-[var(--navy-dark)] outline-none focus:border-[var(--primary-navy)]"
                      />
                    )}

                    <div className="flex shrink-0 items-center gap-1">
                      <button
                        type="button"
                        aria-label={`上移阶段 ${d.task_code}`}
                        title="上移此阶段"
                        disabled={idx === 0}
                        onClick={() => handleMoveStage(idx, 'up')}
                        className="rounded border border-[var(--line)] bg-white p-1 text-[var(--muted)] hover:bg-[var(--surface-hover)] hover:text-[var(--primary-navy)] disabled:opacity-35"
                      >
                        <ArrowUp className="h-3.5 w-3.5" />
                      </button>
                      <button
                        type="button"
                        aria-label={`下移阶段 ${d.task_code}`}
                        title="下移此阶段"
                        disabled={idx === editableDrafts.length - 1}
                        onClick={() => handleMoveStage(idx, 'down')}
                        className="rounded border border-[var(--line)] bg-white p-1 text-[var(--muted)] hover:bg-[var(--surface-hover)] hover:text-[var(--primary-navy)] disabled:opacity-35"
                      >
                        <ArrowDown className="h-3.5 w-3.5" />
                      </button>

                      {locked ? (
                        <>
                          <StatusTag tone="green">已完成</StatusTag>
                          <button
                            type="button"
                            onClick={() => {
                              setResetLocked(true);
                              setHasStructureChanges(true);
                            }}
                            className="inline-flex items-center gap-1 rounded-[5px] border border-[var(--line-strong)] bg-white px-2 py-0.5 text-[11px] font-medium text-[var(--primary-navy)] hover:bg-[var(--surface-hover)]"
                          >
                            <Unlock className="h-3 w-3" />
                            解锁修改
                          </button>
                        </>
                      ) : (
                        <>
                          <select
                            aria-label={`${d.stage_label} 状态`}
                            value={d.status}
                            onChange={(e) =>
                              updateDraft(d.id, { status: e.target.value as TaskStatus })
                            }
                            className="rounded-[5px] border border-[var(--line-strong)] bg-white px-2 py-0.5 text-[11.5px] font-medium text-[var(--navy-dark)]"
                          >
                            <option value="pending">待开展</option>
                            <option value="in_progress">进行中</option>
                            <option value="refining">细化中</option>
                            <option value="done">已完成</option>
                          </select>
                          {editableDrafts.length > 1 && (
                            <button
                              type="button"
                              aria-label={`删除阶段 ${d.task_code}`}
                              title="删除此阶段并自动顺延后续阶段"
                              onClick={() => handleRemoveStage(d.id)}
                              className="rounded p-1 text-[var(--muted)] hover:bg-[#fdecec] hover:text-[var(--crimson)]"
                            >
                              <Trash2 className="h-3.5 w-3.5" />
                            </button>
                          )}
                        </>
                      )}
                    </div>
                  </div>

                  {locked ? (
                    <div className="mt-2 space-y-2 text-[12px] text-[var(--ink-secondary)]">
                      {d.deliverable && (
                        <div className="font-medium text-[var(--primary-navy)]">
                          预期交付物：{d.deliverable}
                        </div>
                      )}
                      {d.planning_basis && (
                        <div className="rounded-[6px] bg-white px-2.5 py-1.5 text-[11.5px]">
                          <strong className="text-[var(--navy-dark)]">规划承接：</strong>
                          {d.planning_basis}
                        </div>
                      )}
                      {d.quick_validation && (
                        <div className="rounded-[6px] border border-[#b7e4dc] bg-[#f3fbf9] px-2.5 py-1.5 text-[11.5px] text-[var(--ink)]">
                          <strong className="text-[var(--teal)]">⚡ 快速可行性验证：</strong>
                          {d.quick_validation}
                        </div>
                      )}
                      {d.work_milestones && d.work_milestones.length > 0 && (
                        <div className="rounded-[6px] border border-[var(--line)] bg-white px-2.5 py-1.5 text-[11.5px]">
                          <div className="mb-1 font-semibold text-[var(--navy-dark)]">细致工作进程：</div>
                          <ul className="space-y-0.5">
                            {d.work_milestones.map((m, mIdx) => (
                              <li key={mIdx}>
                                {mIdx + 1}. {m}
                              </li>
                            ))}
                          </ul>
                        </div>
                      )}
                      <p>{d.detailed_work || d.description}</p>
                    </div>
                  ) : (
                    <div className="mt-2.5 space-y-2 text-[12px]">
                      <div className="grid grid-cols-[90px_minmax(0,1fr)_auto] gap-2">
                        <input
                          aria-label={`${d.stage_label} 任务编号`}
                          value={d.task_code}
                          onChange={(e) => updateDraft(d.id, { task_code: e.target.value })}
                          className="rounded-[6px] border border-[var(--line)] bg-white px-2 py-1 font-mono text-[11.5px]"
                        />
                        <input
                          aria-label={`${d.stage_label} 任务标题`}
                          value={d.title}
                          onChange={(e) => updateDraft(d.id, { title: e.target.value })}
                          className="rounded-[6px] border border-[var(--line)] bg-white px-2 py-1 text-[12px]"
                        />
                        {(() => {
                          const db = parseWeekBounds(d.week_range, idx * 2 + 1);
                          const prevEnd =
                            idx > 0
                              ? parseWeekBounds(editableDrafts[idx - 1]!.week_range, (idx - 1) * 2 + 1).end
                              : 0;
                          const minStart = idx > 0 ? prevEnd + 1 : 1;
                          const maxOpt = Math.max(MAX_SELECTABLE_WEEK, db.end + 4);
                          const startOpts = Array.from(
                            { length: Math.max(1, maxOpt - Math.min(minStart, db.start) + 1) },
                            (_, k) => Math.min(minStart, db.start) + k,
                          );
                          const endOpts = Array.from(
                            { length: Math.max(1, maxOpt - db.start + 1) },
                            (_, k) => db.start + k,
                          );
                          return (
                            <div className="flex items-center gap-1">
                              <select
                                aria-label={`${d.stage_label} 开始周`}
                                value={String(db.start)}
                                onChange={(e) => {
                                  const ns = Number(e.target.value);
                                  const span = Math.max(0, db.end - db.start);
                                  setEditableDrafts((prev) =>
                                    updateDraftStageWeekBounds(prev, d.id, ns, ns + span, resetLocked),
                                  );
                                }}
                                className="rounded-[6px] border border-[var(--line)] bg-white px-1.5 py-1 text-[11.5px]"
                              >
                                {startOpts.map((w) => (
                                  <option key={w} value={String(w)}>
                                    第{w}周起
                                  </option>
                                ))}
                              </select>
                              <span className="text-[11px] text-[var(--muted)]">至</span>
                              <select
                                aria-label={`${d.stage_label} 结束周`}
                                value={String(db.end)}
                                onChange={(e) => {
                                  const ne = Number(e.target.value);
                                  setEditableDrafts((prev) =>
                                    updateDraftStageWeekBounds(prev, d.id, db.start, ne, resetLocked),
                                  );
                                }}
                                className="rounded-[6px] border border-[var(--line)] bg-white px-1.5 py-1 text-[11.5px]"
                              >
                                {endOpts.map((w) => (
                                  <option key={w} value={String(w)}>
                                    第{w}周止
                                  </option>
                                ))}
                              </select>
                            </div>
                          );
                        })()}
                      </div>
                      <input
                        aria-label={`${d.stage_label} 阶段交付物`}
                        value={d.deliverable ?? ''}
                        onChange={(e) => updateDraft(d.id, { deliverable: e.target.value })}
                        placeholder="阶段验收交付物（如：基线评测脚本与指标表）…"
                        className="w-full rounded-[6px] border border-[var(--line)] bg-white px-2.5 py-1 text-[11.5px] text-[var(--primary-navy)]"
                      />
                      {d.planning_basis && (
                        <div className="rounded-[6px] border border-[#dce6f2] bg-[#f8fbff] px-2.5 py-1 text-[11px] text-[var(--ink-secondary)]">
                          <strong className="text-[var(--primary-navy)]">紧扣科研规划目标：</strong>
                          {d.planning_basis}
                        </div>
                      )}
                      <label className="block rounded-[6px] border border-[#b7e4dc] bg-[#f3fbf9] p-2">
                        <span className="mb-1 block text-[11px] font-bold text-[var(--teal)]">
                          ⚡ 快速验证可行性方法（1~3天小样本低成本快检与通过阈值）
                        </span>
                        <textarea
                          rows={2}
                          aria-label={`${d.task_code} 快速可行性验证`}
                          value={d.quick_validation ?? ''}
                          onChange={(e) => updateDraft(d.id, { quick_validation: e.target.value })}
                          placeholder="如：抽取 50~100 条样本跑通脚本，确认显存不溢出且指标偏差 < 2%…"
                          className="w-full rounded border border-[#cdebe5] bg-white px-2 py-1 text-[11.5px] text-[var(--ink)] outline-none focus:border-[var(--teal)]"
                        />
                      </label>
                      <label className="block rounded-[6px] border border-[var(--line)] bg-white p-2">
                        <span className="mb-1 block text-[11px] font-bold text-[var(--navy-dark)]">
                          📋 细致工作进程（每行一个推进节点）
                        </span>
                        <textarea
                          rows={3}
                          aria-label={`${d.task_code} 细致工作进程`}
                          value={(d.work_milestones ?? []).join('\n')}
                          onChange={(e) =>
                            updateDraft(d.id, {
                              work_milestones: e.target.value
                                .split('\n')
                                .map((line) => line.trim())
                                .filter(Boolean),
                            })
                          }
                          placeholder="每行填写一步推进进程（如：第1周前半：完成数据集切片与快检脚本）…"
                          className="w-full rounded border border-[var(--line)] bg-[var(--surface-subtle)] px-2 py-1 text-[11.5px] text-[var(--ink-secondary)] outline-none focus:border-[var(--primary-navy)]"
                        />
                      </label>
                      <label className="block">
                        <span className="mb-1 block text-[11px] font-bold text-[var(--navy-dark)]">
                          🔬 详细工作内容（方法、实验变量与交付标准）
                        </span>
                        <textarea
                          rows={2}
                          aria-label={`${d.stage_label} 说明`}
                          value={d.detailed_work ?? d.description}
                          onChange={(e) =>
                            updateDraft(d.id, {
                              description: e.target.value,
                              detailed_work: e.target.value,
                            })
                          }
                          className="w-full rounded-[6px] border border-[var(--line)] bg-white px-2.5 py-1.5 text-[12px] text-[var(--ink-secondary)] outline-none focus:border-[var(--primary-navy)]"
                        />
                      </label>
                    </div>
                  )}
                </div>
              </div>
            );
          })}
        </div>
        )}
      </div>

      {/* Add / Insert-Replace Stage Dialog with Position Tabs */}
      <Dialog open={addStageOpen} onOpenChange={setAddStageOpen}>
        <DialogContent
          title="新增研究阶段"
          description="可选择顶替任意现有阶段位置（原阶段及后续阶段自动下移顺延），或追加到末尾"
        >
          <form onSubmit={handleConfirmAddStage} className="space-y-3 text-[12.5px]">
            {editableDrafts.length > 0 && (
              <div className="space-y-2 rounded-[9px] border border-[#dce6f2] bg-[#f8fbff] p-3">
                <div className="flex gap-1.5 rounded-[7px] bg-[#e8eef6] p-1">
                  <button
                    type="button"
                    onClick={() => handleSelectStageInsertMode('replace')}
                    className={`flex-1 rounded-[5px] px-2.5 py-1.5 text-[12px] font-semibold transition-colors ${
                      insertMode === 'replace'
                        ? 'bg-white text-[var(--primary-navy)] shadow-[var(--shadow-sm)]'
                        : 'text-[var(--ink-secondary)] hover:text-[var(--navy-dark)]'
                    }`}
                  >
                    顶替指定位置（原阶段自动下移）
                  </button>
                  <button
                    type="button"
                    onClick={() => handleSelectStageInsertMode('append')}
                    className={`flex-1 rounded-[5px] px-2.5 py-1.5 text-[12px] font-semibold transition-colors ${
                      insertMode === 'append'
                        ? 'bg-white text-[var(--primary-navy)] shadow-[var(--shadow-sm)]'
                        : 'text-[var(--ink-secondary)] hover:text-[var(--navy-dark)]'
                    }`}
                  >
                    追加到阶段末尾
                  </button>
                </div>

                {insertMode === 'replace' ? (
                  <div className="max-h-[150px] space-y-1 overflow-y-auto pr-1">
                    {editableDrafts.map((st, idx) => {
                      const pos = idx + 1;
                      const active = insertPos === pos;
                      return (
                        <button
                          key={st.id}
                          type="button"
                          onClick={() => handleSelectStageInsertPos(pos)}
                          className={`flex w-full items-center justify-between gap-2 rounded-[6px] border px-2.5 py-1.5 text-left text-[11.5px] transition-colors ${
                            active
                              ? 'border-[var(--primary-navy)] bg-white font-semibold text-[var(--primary-navy)] shadow-[var(--shadow-sm)]'
                              : 'border-[var(--line)] bg-white/70 text-[var(--ink-secondary)] hover:bg-white'
                          }`}
                        >
                          <span className="min-w-0 truncate">
                            第 {pos} 顺位 · 顶替「{st.title}」
                          </span>
                          <span className="shrink-0 text-[10.5px] text-[var(--teal)]">
                            原阶段下移至第 {pos + 1} 顺位
                          </span>
                        </button>
                      );
                    })}
                  </div>
                ) : (
                  <div className="text-[11.5px] text-[var(--ink-secondary)]">
                    新阶段将排在第 {editableDrafts.length + 1} 顺位。
                  </div>
                )}
              </div>
            )}

            <div className="grid grid-cols-[110px_minmax(0,1fr)] gap-2.5">
              <label className="block">
                <span className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                  阶段编号
                </span>
                <input
                  required
                  value={newTaskCode}
                  onChange={(e) => setNewTaskCode(e.target.value)}
                  className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5 font-mono"
                />
              </label>
              <label className="block">
                <span className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                  阶段标题
                </span>
                <input
                  required
                  value={newTitle}
                  onChange={(e) => setNewTitle(e.target.value)}
                  placeholder="例如：环境搭建与初始基线标定"
                  className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
                />
              </label>
            </div>

            <div className="grid grid-cols-2 gap-2.5">
              <div>
                <span className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                  起止周次
                </span>
                {(() => {
                  const nb = parseWeekBounds(newWeekRange, 1);
                  const weekOpts = Array.from({ length: MAX_SELECTABLE_WEEK }, (_, i) => i + 1);
                  return (
                    <div className="flex items-center gap-1">
                      <select
                        aria-label="新增阶段开始周"
                        value={String(nb.start)}
                        onChange={(e) => {
                          const ns = Number(e.target.value);
                          const span = Math.max(0, nb.end - nb.start);
                          setNewWeekRange(formatWeekBounds(ns, ns + span));
                        }}
                        className="min-w-0 flex-1 rounded-[7px] border border-[var(--line-strong)] bg-white px-2 py-1.5"
                      >
                        {weekOpts.map((w) => (
                          <option key={w} value={String(w)}>
                            第{w}周起
                          </option>
                        ))}
                      </select>
                      <span className="text-[11.5px] text-[var(--muted)]">至</span>
                      <select
                        aria-label="新增阶段结束周"
                        value={String(nb.end)}
                        onChange={(e) => {
                          const ne = Number(e.target.value);
                          setNewWeekRange(formatWeekBounds(nb.start, ne));
                        }}
                        className="min-w-0 flex-1 rounded-[7px] border border-[var(--line-strong)] bg-white px-2 py-1.5"
                      >
                        {weekOpts
                          .filter((w) => w >= nb.start)
                          .map((w) => (
                            <option key={w} value={String(w)}>
                              第{w}周止
                            </option>
                          ))}
                      </select>
                    </div>
                  );
                })()}
              </div>
              <label className="block">
                <span className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                  阶段交付物
                </span>
                <input
                  value={newDeliverable}
                  onChange={(e) => setNewDeliverable(e.target.value)}
                  placeholder="阶段验收产出…"
                  className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
                />
              </label>
            </div>

            <label className="block">
              <span className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                详细研究内容说明
              </span>
              <textarea
                rows={2}
                value={newDesc}
                onChange={(e) => setNewDesc(e.target.value)}
                placeholder="具体研究方法、控制变量与验收标准…"
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
              />
            </label>

            <div className="flex justify-end gap-2 pt-1">
              <button
                type="button"
                onClick={() => setAddStageOpen(false)}
                className="rounded-[6px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12px] font-medium hover:bg-[var(--surface-hover)]"
              >
                取消
              </button>
              <button
                type="submit"
                className="rounded-[6px] bg-[var(--primary-navy)] px-3.5 py-1.5 text-[12px] font-medium text-white hover:bg-[#163a69]"
              >
                确认插入阶段
              </button>
            </div>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  );
}
