import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  AlertCircle,
  ArrowDown,
  ArrowUp,
  CalendarDays,
  ChevronLeft,
  ChevronRight,
  Cpu,
  FileText,
  FolderSync,
  ListOrdered,
  Lock,
  Plus,
  RefreshCw,
  Sparkles,
  Square,
  Trash2,
  Unlock,
  Zap,
} from 'lucide-react';
import { useEffect, useMemo, useState, type FormEvent } from 'react';
import { useNavigate } from 'react-router-dom';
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
import { aiSourceLabel } from '@/features/planning/modelCatalog';
import { useAIModelSelection } from '@/hooks/useAIModelSelection';
import { useProjectId } from '@/hooks/useProjectId';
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
import { usePlanningGenerationStore } from '@/stores/usePlanningGenerationStore';
import { useUiStore } from '@/stores/useUiStore';
import type { PlanningStageDraft, TaskStatus } from '@/types/domain';

type StageInsertMode = 'replace' | 'append';

const YEAR_OPTIONS = [2025, 2026, 2027, 2028, 2029, 2030];
const MONTH_OPTIONS = Array.from({ length: 12 }, (_, i) => i + 1);

function daysInYearMonth(year: number, month: number): number {
  if (!year || !month) return 31;
  return new Date(year, month, 0).getDate();
}

function statusPillClass(status: TaskStatus): string {
  switch (status) {
    case 'done':
      return 'border-[#9ed5c5] bg-[var(--green-soft)] text-[var(--green)]';
    case 'in_progress':
      return 'border-[#b9d3f5] bg-[var(--primary-soft)] text-[var(--primary-navy)]';
    case 'refining':
      return 'border-[#f1c8c6] bg-[var(--crimson-soft)] text-[var(--crimson)]';
    default:
      return 'border-[#f3d19e] bg-[var(--amber-soft)] text-[var(--amber)]';
  }
}

interface YmdDatePickerProps {
  label: string;
  ariaLabel: string;
  value: string;
  onChange: (next: string) => void;
}

function YmdDatePicker({ label, ariaLabel, value, onChange }: YmdDatePickerProps) {
  const parts = useMemo(() => {
    const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value.trim());
    if (!m) return { y: '', mo: '', d: '' };
    return { y: m[1]!, mo: String(Number(m[2])), d: String(Number(m[3])) };
  }, [value]);

  const maxDay = daysInYearMonth(Number(parts.y) || 2026, Number(parts.mo) || 1);
  const dayOptions = Array.from({ length: maxDay }, (_, i) => i + 1);

  const applyPart = (nextY: string, nextM: string, nextD: string) => {
    if (!nextY && !nextM && !nextD) {
      onChange('');
      return;
    }
    const now = new Date();
    const yNum = Number(nextY) || now.getFullYear();
    const mNum = Number(nextM) || now.getMonth() + 1;
    const cap = daysInYearMonth(yNum, mNum);
    const dNum = Math.min(cap, Math.max(1, Number(nextD) || 1));
    onChange(
      `${String(yNum).padStart(4, '0')}-${String(mNum).padStart(2, '0')}-${String(dNum).padStart(2, '0')}`,
    );
  };

  return (
    <div className="space-y-1">
      <div className="flex items-center justify-between text-[11.5px] font-medium text-[var(--ink-secondary)]">
        <span className="inline-flex items-center gap-1">
          <CalendarDays className="h-3 w-3 text-[var(--primary-navy)]" />
          {label}
        </span>
        <div className="flex items-center gap-1.5 text-[10.5px]">
          <button
            type="button"
            onClick={() => {
              const t = new Date();
              onChange(
                `${t.getFullYear()}-${String(t.getMonth() + 1).padStart(2, '0')}-${String(t.getDate()).padStart(2, '0')}`,
              );
            }}
            className="text-[var(--primary-navy)] hover:underline"
          >
            今天
          </button>
          {value && (
            <button
              type="button"
              onClick={() => onChange('')}
              className="text-[var(--muted)] hover:text-[var(--crimson)]"
            >
              清空
            </button>
          )}
        </div>
      </div>

      {/* Explicit Year / Month / Day dropdowns so selecting Y/M/D works reliably across all browsers & webviews */}
      <div className="grid grid-cols-[1.25fr_1fr_1fr] gap-1">
        <select
          aria-label={`${ariaLabel}-年`}
          value={parts.y}
          onChange={(e) => applyPart(e.target.value, parts.mo, parts.d)}
          className="rounded-[6px] border border-[var(--line-strong)] bg-white px-1.5 py-1 text-[11.5px] text-[var(--navy-dark)]"
        >
          <option value="">年</option>
          {YEAR_OPTIONS.map((y) => (
            <option key={y} value={String(y)}>
              {y}年
            </option>
          ))}
        </select>
        <select
          aria-label={`${ariaLabel}-月`}
          value={parts.mo}
          onChange={(e) => applyPart(parts.y, e.target.value, parts.d)}
          className="rounded-[6px] border border-[var(--line-strong)] bg-white px-1.5 py-1 text-[11.5px] text-[var(--navy-dark)]"
        >
          <option value="">月</option>
          {MONTH_OPTIONS.map((m) => (
            <option key={m} value={String(m)}>
              {m}月
            </option>
          ))}
        </select>
        <select
          aria-label={`${ariaLabel}-日`}
          value={parts.d}
          onChange={(e) => applyPart(parts.y, parts.mo, e.target.value)}
          className="rounded-[6px] border border-[var(--line-strong)] bg-white px-1.5 py-1 text-[11.5px] text-[var(--navy-dark)]"
        >
          <option value="">日</option>
          {dayOptions.map((d) => (
            <option key={d} value={String(d)}>
              {d}日
            </option>
          ))}
        </select>
      </div>

      <input
        type="date"
        aria-label={ariaLabel}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        className="sr-only"
        tabIndex={-1}
      />
    </div>
  );
}

export function PlanningStagesPage() {
  const projectId = useProjectId();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);

  const [editableDrafts, setEditableDrafts] = useState<PlanningStageDraft[]>([]);
  const [detailStageId, setDetailStageId] = useState<string | null>(null);
  const [stagePrompt, setStagePrompt] = useState('');
  const [totalWeeks, setTotalWeeks] = useState(10);
  const [stageCount, setStageCount] = useState(4);
  const [startDate, setStartDate] = useState('');
  const [targetDeadline, setTargetDeadline] = useState('');
  const [weeklyHours, setWeeklyHours] = useState<number>(20);
  const [timePlanNote, setTimePlanNote] = useState('');
  const [includePapers, setIncludePapers] = useState(true);
  const [includeNotes, setIncludeNotes] = useState(true);
  const [includeQuickValPhase, setIncludeQuickValPhase] = useState(true);
  const [resetLocked, setResetLocked] = useState(false);
  const [autoResequence, setAutoResequence] = useState(true);
  const [hasStructureChanges, setHasStructureChanges] = useState(false);

  const isStageGenerating = usePlanningGenerationStore(
    (s) => Boolean(s.stageRunning[projectId]),
  );
  const storeGeneratedDrafts = usePlanningGenerationStore(
    (s) => s.generatedStageDrafts[projectId],
  );
  const storeUnlockedFlag = usePlanningGenerationStore(
    (s) => Boolean(s.stageUnlockedFlag[projectId]),
  );
  const startStageGeneration = usePlanningGenerationStore(
    (s) => s.startStageGeneration,
  );
  const stopStageGenerationInStore = usePlanningGenerationStore(
    (s) => s.stopStageGeneration,
  );

  // Add / Insert-Replace Stage Dialog State
  const [addStageOpen, setAddStageOpen] = useState(false);
  const [insertMode, setInsertMode] = useState<StageInsertMode>('replace');
  const [insertPos, setInsertPos] = useState(1);
  const [newTaskCode, setNewTaskCode] = useState('E01');
  const [newTitle, setNewTitle] = useState('');
  const [newWeekRange, setNewWeekRange] = useState('第1—2周');
  const [newDeliverable, setNewDeliverable] = useState('');
  const [newDesc, setNewDesc] = useState('');

  useEffect(() => {
    setResetLocked(false);
    setHasStructureChanges(false);
    setDetailStageId(null);
  }, [projectId]);

  const { models, activeModel, setSelectedModel, modelStatus } = useAIModelSelection();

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
    queryFn: () => generatePlanningStages(projectId, { only_existing: true }),
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });

  useEffect(() => {
    if (config) {
      if (!targetDeadline && config.proposal_deadline && /^\d{4}-\d{2}-\d{2}$/.test(config.proposal_deadline)) {
        setTargetDeadline(config.proposal_deadline);
      }
      if (config.weekly_hours && config.weekly_hours > 0) {
        setWeeklyHours(config.weekly_hours);
      }
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [config]);

  useEffect(() => {
    if (storeGeneratedDrafts && storeGeneratedDrafts.length > 0) {
      setEditableDrafts(storeGeneratedDrafts.map((d) => ({ ...d, deliverable: d.deliverable ?? '' })));
      if (storeUnlockedFlag) {
        setResetLocked(true);
        setHasStructureChanges(true);
      }
      return;
    }
    if (drafts) {
      setEditableDrafts(drafts.map((d) => ({ ...d, deliverable: d.deliverable ?? '' })));
      setHasStructureChanges(false);
    }
  }, [drafts, storeGeneratedDrafts, storeUnlockedFlag]);

  const dateRangeInfo = useMemo(() => {
    if (!startDate || !targetDeadline) {
      return { invalid: false, derivedWeeks: null as number | null };
    }
    const st = new Date(`${startDate}T00:00:00`);
    const ed = new Date(`${targetDeadline}T00:00:00`);
    if (Number.isNaN(st.getTime()) || Number.isNaN(ed.getTime())) {
      return { invalid: false, derivedWeeks: null as number | null };
    }
    if (ed.getTime() < st.getTime()) {
      return { invalid: true, derivedWeeks: null as number | null };
    }
    const days = Math.floor((ed.getTime() - st.getTime()) / 86_400_000) + 1;
    const weeks = Math.min(52, Math.max(2, Math.ceil(days / 7)));
    return { invalid: false, derivedWeeks: weeks };
  }, [startDate, targetDeadline]);

  const triggerStageGeneration = (opts?: { resetLockedOverride?: boolean }) => {
    if (dateRangeInfo.invalid) {
      pushToast('目标节点/截止日期不能早于计划开始日期，请先调整年月日', 'error');
      return;
    }
    const unlocked = opts?.resetLockedOverride ?? resetLocked;
    const effectiveWeeks = dateRangeInfo.derivedWeeks ?? totalWeeks;
    void startStageGeneration({
      projectId,
      queryClient,
      fallbackModelLabel: activeModel?.model_name || activeModel?.id,
      unlocked,
      payload: {
        prompt: stagePrompt.trim() || undefined,
        total_weeks: effectiveWeeks,
        stage_count: stageCount,
        start_date: startDate || undefined,
        target_deadline: targetDeadline || undefined,
        weekly_hours: weeklyHours > 0 ? weeklyHours : undefined,
        time_plan_note: timePlanNote.trim() || undefined,
        include_papers: includePapers,
        include_notes: includeNotes,
        include_quick_validation_phase: includeQuickValPhase,
        model: activeModel?.id,
        force_regenerate: true,
        reset_locked: unlocked,
      },
    });
  };

  const confirmMut = useMutation({
    mutationFn: () =>
      confirmPlanningStages(projectId, editableDrafts, {
        reset_locked: resetLocked,
        replace_stages: hasStructureChanges || resetLocked,
      }),
    onSuccess: (res) => {
      setHasStructureChanges(false);
      usePlanningGenerationStore.getState().clearGeneratedStageDrafts(projectId);
      void queryClient.invalidateQueries({ queryKey: qk.schedule(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.scheduleVersions(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.scheduleArchiveMaterials(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.mentorInspect(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.mentorOverview() });
      void refetch();
      pushToast(
        `已确认阶段计划并写入排期（${res.version_tag}），可在「实验与进度」中按需选择上传至导师端`,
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
    return <div className="py-8 text-[13px] text-[var(--muted)]">正在读取当前阶段计划草案…</div>;
  }

  if (error) {
    const action = classifyApiError(error);
    if (action.kind === 'not_implemented') {
      return <NotImplemented description={action.message} />;
    }
    return (
      <ErrorState
        message={action.kind === 'error_state' ? action.message : '读取阶段计划失败'}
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
      detailed_work:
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
    if (detailStageId === id) setDetailStageId(null);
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
      pushToast('已删除阶段并自动将后续阶段顺延前移', 'default');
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

  const detailIdx = detailStageId
    ? editableDrafts.findIndex((d) => d.id === detailStageId || d.task_code === detailStageId)
    : -1;
  const detailDraft = detailIdx >= 0 ? editableDrafts[detailIdx] ?? null : null;

  return (
    <div className="space-y-4">
      <div className="grid items-start gap-4 xl:grid-cols-[360px_minmax(0,1fr)]">
        {/* Left Sidebar: Model, Cycle, Year/Month/Day Time Constraints & Stage Requirements */}
        <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-4 shadow-[var(--shadow-sm)]">
          <div className="mb-2.5">
            <div className="flex flex-wrap items-center gap-2">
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
                <StatusTag tone="teal">围绕选定实现方法建立排期</StatusTag>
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

          <div className="space-y-3 text-[12px]">
            <div>
              <label className="mb-1 flex items-center gap-1.5 font-semibold text-[var(--ink-secondary)]">
                <Cpu className="h-3.5 w-3.5 text-[var(--primary-navy)]" />
                <span>规划模型</span>
              </label>
              <select
                aria-label="选择阶段计划生成模型"
                value={activeModel?.id ?? ''}
                disabled={!activeModel}
                onChange={(e) => setSelectedModel(e.target.value)}
                className="w-full rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1.5 text-[12px] font-medium text-[var(--navy-dark)]"
              >
                {!activeModel && <option value="">{modelStatus}</option>}
                {models.map((m) => (
                  <option key={m.id} value={m.id}>
                    {m.model_name || m.id}（{m.mode === 'live' ? '实时' : '模拟'}）
                  </option>
                ))}
              </select>
            </div>

            <div className="grid grid-cols-2 gap-2.5">
              <div>
                <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                  总周期规划
                </label>
                <select
                  aria-label="规划总周数"
                  value={totalWeeks}
                  onChange={(e) => setTotalWeeks(Number(e.target.value))}
                  className="w-full rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1.5"
                >
                  <option value={8}>总周期 8 周</option>
                  <option value={10}>总周期 10 周</option>
                  <option value={12}>总周期 12 周</option>
                  <option value={16}>总周期 16 周</option>
                  <option value={20}>总周期 20 周</option>
                  <option value={24}>总周期 24 周</option>
                </select>
              </div>
              <div>
                <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                  阶段拆分数量
                </label>
                <select
                  aria-label="规划阶段数"
                  value={stageCount}
                  onChange={(e) => setStageCount(Number(e.target.value))}
                  className="w-full rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1.5"
                >
                  <option value={3}>3 个阶段</option>
                  <option value={4}>4 个阶段</option>
                  <option value={5}>5 个阶段</option>
                  <option value={6}>6 个阶段</option>
                </select>
              </div>
            </div>

            <div className="space-y-2.5 rounded-[9px] border border-[#dce6f2] bg-[#f8fbff] p-3">
              <div className="flex items-center justify-between">
                <span className="font-semibold text-[var(--navy-dark)]">
                  时间与节奏细化规划（可选 · 纳入排期约束）
                </span>
                {dateRangeInfo.derivedWeeks !== null && (
                  <span className="rounded bg-[#e6f7f4] px-1.5 py-0.5 text-[10.5px] font-semibold text-[var(--teal)]">
                    约 {dateRangeInfo.derivedWeeks} 周区间
                  </span>
                )}
              </div>

              <YmdDatePicker
                label="计划开始日期"
                ariaLabel="计划开始日期"
                value={startDate}
                onChange={setStartDate}
              />

              <YmdDatePicker
                label="目标节点 / 截止日期"
                ariaLabel="目标节点日期"
                value={targetDeadline}
                onChange={setTargetDeadline}
              />

              {dateRangeInfo.invalid && (
                <div className="flex items-center gap-1.5 rounded-[6px] border border-[#f5b5b5] bg-[#fff5f5] px-2.5 py-1.5 text-[11.5px] font-medium text-[#c92a2a]">
                  <AlertCircle className="h-3.5 w-3.5 shrink-0" />
                  <span>目标截止日期不能早于计划开始日期，请重新选择年/月/日</span>
                </div>
              )}

              <label className="block text-[11.5px] text-[var(--ink-secondary)]">
                每周可投入科研时长（小时/周）
                <input
                  type="number"
                  min={0}
                  max={80}
                  aria-label="每周可投入科研时长"
                  value={weeklyHours}
                  onChange={(e) => setWeeklyHours(Math.max(0, Number(e.target.value) || 0))}
                  className="mt-1 w-full rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[12px]"
                />
              </label>

              <label className="block text-[11.5px] text-[var(--ink-secondary)]">
                额外时间节点与分配规划
                <input
                  value={timePlanNote}
                  onChange={(e) => setTimePlanNote(e.target.value)}
                  aria-label="额外时间节点与分配规划"
                  placeholder="如：第4周组会汇报、寒暑假集中实验、预留1周缓冲…"
                  className="mt-1 w-full rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[12px]"
                />
              </label>
            </div>

            <div>
              <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                阶段任务具体要求（填写真实要求后将作为 AI 排期硬性约束）
              </label>
              <textarea
                rows={2}
                value={stagePrompt}
                onChange={(e) => setStagePrompt(e.target.value)}
                placeholder="补充阶段要求（选填）：如前3周复现基线，中期完成单变量消融与显著性检验…"
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 text-[12px] outline-none focus:border-[var(--primary-navy)]"
              />
            </div>

            <div className="flex flex-wrap items-center gap-3">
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
            </div>

            <label
              className="flex items-start gap-1.5 rounded-[6px] border border-[#b7e4dc] bg-[#f3fbf9] px-2.5 py-1.5 font-medium text-[var(--teal)]"
              title="勾选后第一阶段仅安排低成本简单可行性验证（不代表完整研究），第二阶段起正式进入详细研究"
            >
              <input
                type="checkbox"
                aria-label="第一阶段设为简单可行性快速验证"
                checked={includeQuickValPhase}
                onChange={(e) => setIncludeQuickValPhase(e.target.checked)}
                className="mt-0.5"
              />
              <span>第一阶段先做简单可行性验证（仅试错验证，不代表完整研究）</span>
            </label>

            {hasDoneStage && (
              <label className="flex items-start gap-1.5 rounded-[6px] border border-[#f3d19e] bg-[var(--amber-soft)] px-2.5 py-1.5 font-medium text-[var(--amber)]">
                <input
                  type="checkbox"
                  checked={resetLocked}
                  onChange={(e) => setResetLocked(e.target.checked)}
                  className="mt-0.5"
                />
                <span>重置并解锁已完成旧阶段（适配新选题）</span>
              </label>
            )}

            <div className="flex flex-wrap items-center gap-2 pt-1">
              <button
                type="button"
                disabled={!activeModel || isStageGenerating || dateRangeInfo.invalid}
                onClick={() => triggerStageGeneration()}
                className="inline-flex flex-1 items-center justify-center gap-1.5 rounded-[7px] bg-[var(--primary-navy)] px-3.5 py-2 text-[12.5px] font-semibold text-white hover:bg-[#163a69] disabled:opacity-50"
              >
                <Sparkles className="h-3.5 w-3.5" />
                {isStageGenerating
                  ? 'AI 后台持续生成中（切页不中断）…'
                  : `AI 生成阶段计划 (${activeModel?.model_name || activeModel?.id || ''})`}
              </button>
              {isStageGenerating && (
                <button
                  type="button"
                  onClick={() => stopStageGenerationInStore(projectId)}
                  className="inline-flex items-center gap-1 rounded-[7px] border border-[#e3a8a5] bg-[#fff5f5] px-3 py-2 text-[12px] font-semibold text-[var(--crimson)] hover:bg-[#fde8e8]"
                >
                  <Square className="h-3 w-3 fill-current" />
                  停止生成
                </button>
              )}
            </div>
            <p className="text-[11px] text-[var(--muted)]">
              进入页面不会自动触发 AI 生成；点击生成后即便切换至文献库或问答界面也会在后台继续完成，除非点击「停止生成」。
            </p>
          </div>

          {firstDraft?.ai_source && firstDraft.ai_source !== 'existing' && (
            <div className="mt-2.5 text-[11.5px] text-[var(--muted)]">
              来源：{aiSourceLabel(firstDraft.ai_source)} · 模型 {firstDraft.ai_model || activeModel?.id}
              {firstDraft.context_summary ? ` · ${firstDraft.context_summary}` : ''}
            </div>
          )}
        </div>

        {/* Right Side: Clean Summary Cards (aligned with 进度排期) + Bottom-Left 详细 Modal Trigger */}
        <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
          <div className="mb-3.5 flex flex-wrap items-center justify-between gap-3">
            <div>
              <div className="flex flex-wrap items-center gap-2">
                <h2 className="text-[15px] font-bold text-[var(--navy-dark)]">阶段研究计划草案</h2>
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
                每张阶段卡片概览核心任务与周次，点击卡片左下角「详细」可在大窗口中舒适阅读与修改完整方案。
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
                disabled={!activeModel || isStageGenerating || dateRangeInfo.invalid}
                onClick={() => triggerStageGeneration()}
                className="inline-flex items-center gap-1 rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12.5px] font-medium hover:bg-[var(--surface-hover)] disabled:opacity-50"
              >
                <RefreshCw className={`h-3.5 w-3.5 ${isStageGenerating ? 'animate-spin' : ''}`} />
                重新生成
              </button>
              <button
                type="button"
                disabled={
                  confirmMut.isPending ||
                  isStageGenerating ||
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
            <div className="rounded-[10px] border border-dashed border-[#c9dbf3] bg-[#f8fbff] px-5 py-8 text-center text-[13px] text-[var(--ink-secondary)]">
              {hasSelectedTopic ? (
                <div className="space-y-2.5">
                  <p>
                    当前选定课题尚未生成阶段排期，请点击上方「AI 生成阶段计划」重新生成，或点击「新增阶段」手动编排。
                  </p>
                  <button
                    type="button"
                    disabled={!activeModel || isStageGenerating || dateRangeInfo.invalid}
                    onClick={() => triggerStageGeneration()}
                    className="inline-flex items-center gap-1.5 rounded-[7px] bg-[var(--primary-navy)] px-4 py-1.5 text-[12.5px] font-medium text-white hover:bg-[#163a69] disabled:opacity-50"
                  >
                    <Sparkles className="h-3.5 w-3.5" />
                    {isStageGenerating ? 'AI 正在后台生成阶段计划…' : '立即重新生成阶段计划'}
                  </button>
                </div>
              ) : (
                <div className="space-y-2.5">
                  <p>
                    当前已取消选题且原课题排期已全部清空。请先返回「候选方向」重新选定研究课题，再围绕新课题重新生成阶段排期。
                  </p>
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
            <div className="grid grid-cols-1 gap-3.5 lg:grid-cols-2">
              {editableDrafts.map((d, idx) => {
                const locked = d.status === 'done' && !resetLocked;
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
                const overviewSummary =
                  d.planning_basis ||
                  d.detailed_work ||
                  d.description ||
                  '点击左下角「详细」查看或编辑本阶段完整研究方案。';
                const milestoneCount = d.work_milestones?.length ?? 0;

                return (
                  <div
                    key={d.id}
                    className="flex flex-col justify-between rounded-[11px] border border-[var(--line)] bg-white p-4 shadow-[0_1px_2px_rgba(15,23,42,0.04)] transition hover:border-[#93b4dc]"
                  >
                    <div>
                      {/* Top Header: Stage Index + Task Code + Status + Move/Delete */}
                      <div className="flex items-center justify-between gap-2">
                        <div className="flex min-w-0 items-center gap-1.5">
                          <span className="rounded-[5px] bg-[#edf3fb] px-2 py-0.5 text-[11.5px] font-bold text-[var(--primary-navy)]">
                            第{cnStageNum(idx)}阶段
                          </span>
                          <span className="rounded-[5px] border border-[var(--line)] bg-[var(--surface-subtle)] px-1.5 py-0.5 font-mono text-[11.5px] font-semibold text-[var(--navy-dark)]">
                            {d.task_code}
                          </span>
                          <span className="truncate text-[11.5px] text-[var(--muted)]">
                            {d.week_range}
                          </span>
                        </div>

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
                                className={`rounded-[5px] border px-2 py-0.5 text-[11.5px] font-semibold ${statusPillClass(d.status)}`}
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

                      {/* Stage Title */}
                      <div className="mt-2.5">
                        {locked ? (
                          <strong className="flex items-center gap-1.5 text-[14.5px] text-[var(--navy-dark)]">
                            <span className="truncate">{d.title}</span>
                            <Lock className="h-3.5 w-3.5 shrink-0 text-[var(--muted)]" />
                          </strong>
                        ) : (
                          <input
                            aria-label={`${d.stage_label} 任务标题`}
                            value={d.title}
                            onChange={(e) => updateDraft(d.id, { title: e.target.value })}
                            className="w-full rounded-[6px] border border-transparent bg-[var(--surface-subtle)] px-2.5 py-1.5 text-[14px] font-bold text-[var(--navy-dark)] outline-none hover:border-[var(--line)] focus:border-[var(--primary-navy)] focus:bg-white"
                          />
                        )}
                      </div>

                      {/* Core Deliverable + Brief 2-line Summary */}
                      <div className="mt-2 space-y-1.5">
                        <div className="truncate text-[12.5px] font-medium text-[var(--primary-navy)]">
                          预期产出：{d.deliverable || '阶段实验记录与验证报告'}
                        </div>
                        <p className="line-clamp-2 text-[12.5px] leading-[1.6] text-[var(--ink-secondary)]">
                          {overviewSummary}
                        </p>
                      </div>
                    </div>

                    {/* Bottom Action Bar: Bottom-Left 详细 Button (matching 进度排期) + Week Bounds */}
                    <div className="mt-3.5 flex flex-wrap items-center justify-between gap-2 border-t border-[#edf1f7] pt-2.5">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <button
                          type="button"
                          aria-label={`${d.task_code} 详细`}
                          onClick={() => setDetailStageId(d.task_code || d.id)}
                          className="inline-flex items-center gap-1 rounded-[6px] border border-[#93b4dc] bg-[#f4f8fe] px-2.5 py-1 text-[12px] font-semibold text-[var(--primary-navy)] transition hover:bg-[#e4effd]"
                        >
                          <FileText className="h-3.5 w-3.5" />
                          <span>详细</span>
                        </button>
                        {d.quick_validation && (
                          <span className="inline-flex items-center gap-0.5 rounded bg-[#e6f7f4] px-1.5 py-0.5 text-[11px] font-medium text-[var(--teal)]">
                            <Zap className="h-3 w-3" />
                            含快检
                          </span>
                        )}
                        {milestoneCount > 0 && (
                          <span className="rounded bg-[var(--surface-subtle)] px-1.5 py-0.5 text-[11px] text-[var(--muted)]">
                            {milestoneCount} 步进程
                          </span>
                        )}
                      </div>

                      {!locked && (
                        <div className="flex items-center gap-1 text-[11.5px]">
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
                            className="rounded border border-[var(--line)] bg-white px-1.5 py-0.5 text-[11.5px]"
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
                            className="rounded border border-[var(--line)] bg-white px-1.5 py-0.5 text-[11.5px]"
                          >
                            {endOpts.map((w) => (
                              <option key={w} value={String(w)}>
                                第{w}周止
                              </option>
                            ))}
                          </select>
                        </div>
                      )}
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </div>
      </div>

      {/* Spacious Large-Typography Stage Detail Modal (opened via bottom-left 详细 button) */}
      <Dialog
        open={Boolean(detailDraft)}
        onOpenChange={(open) => {
          if (!open) setDetailStageId(null);
        }}
      >
        <DialogContent
          title={
            detailDraft
              ? `第${cnStageNum(detailIdx)}阶段详情 · ${detailDraft.title}`
              : '阶段计划详情'
          }
          description={
            detailDraft
              ? `${detailDraft.stage_label} · 可在此大窗口中舒适阅读并直接修改本阶段的完整任务安排`
              : undefined
          }
          maxWidth="max-w-[860px]"
        >
          {detailDraft && (() => {
            const detailLocked = detailDraft.status === 'done' && !resetLocked;
            return (
              <div className="max-h-[76vh] space-y-4 overflow-y-auto pr-1 text-[14px] leading-[1.7] text-[var(--ink)]">
                {/* Basic Meta Row */}
                <div className="grid grid-cols-1 gap-3 rounded-[10px] border border-[var(--line)] bg-[var(--surface-subtle)] p-4 md:grid-cols-[120px_minmax(0,1fr)_160px]">
                  <label className="block">
                    <span className="mb-1 block text-[12.5px] font-semibold text-[var(--ink-secondary)]">
                      任务编号
                    </span>
                    <input
                      disabled={detailLocked}
                      aria-label={`${detailDraft.stage_label} 任务编号`}
                      value={detailDraft.task_code}
                      onChange={(e) => updateDraft(detailDraft.id, { task_code: e.target.value })}
                      className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-2 font-mono text-[14px] font-semibold disabled:opacity-65"
                    />
                  </label>
                  <label className="block">
                    <span className="mb-1 block text-[12.5px] font-semibold text-[var(--ink-secondary)]">
                      阶段任务名称
                    </span>
                    <input
                      disabled={detailLocked}
                      value={detailDraft.title}
                      onChange={(e) => updateDraft(detailDraft.id, { title: e.target.value })}
                      className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-2 text-[14.5px] font-semibold text-[var(--navy-dark)] disabled:opacity-65"
                    />
                  </label>
                  <label className="block">
                    <span className="mb-1 block text-[12.5px] font-semibold text-[var(--ink-secondary)]">
                      阶段状态
                    </span>
                    <select
                      disabled={detailLocked}
                      value={detailDraft.status}
                      onChange={(e) =>
                        updateDraft(detailDraft.id, { status: e.target.value as TaskStatus })
                      }
                      className={`w-full rounded-[7px] border px-3 py-2 text-[13.5px] font-semibold ${statusPillClass(detailDraft.status)}`}
                    >
                      <option value="pending">待开展</option>
                      <option value="in_progress">进行中</option>
                      <option value="refining">细化中</option>
                      <option value="done">已完成</option>
                    </select>
                  </label>
                </div>

                <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
                  <label className="block">
                    <span className="mb-1 block text-[13px] font-semibold text-[var(--navy-dark)]">
                      阶段显示标题（含周次/日期范围）
                    </span>
                    <input
                      disabled={detailLocked}
                      aria-label={`${detailDraft.task_code} 阶段名称`}
                      value={detailDraft.stage_label}
                      onChange={(e) => updateDraft(detailDraft.id, { stage_label: e.target.value })}
                      className="w-full rounded-[8px] border border-[var(--line-strong)] bg-white px-3.5 py-2 text-[14px] disabled:opacity-65"
                    />
                  </label>
                  <label className="block">
                    <span className="mb-1 block text-[13px] font-semibold text-[var(--navy-dark)]">
                      本阶段预期交付物
                    </span>
                    <input
                      disabled={detailLocked}
                      aria-label={`${detailDraft.stage_label} 阶段交付物`}
                      value={detailDraft.deliverable ?? ''}
                      onChange={(e) => updateDraft(detailDraft.id, { deliverable: e.target.value })}
                      placeholder="如：基线复现脚本、指标对比表与阶段总结报告"
                      className="w-full rounded-[8px] border border-[var(--line-strong)] bg-white px-3.5 py-2 text-[14px] font-medium text-[var(--primary-navy)] disabled:opacity-65"
                    />
                  </label>
                </div>

                {/* Planning Basis */}
                <div className="rounded-[10px] border border-[#d6e4f7] bg-[#f7faff] p-4">
                  <label className="block">
                    <span className="mb-1.5 block text-[13.5px] font-bold text-[var(--primary-navy)]">
                      🎯 紧扣科研规划目标（本阶段解决的核心问题与时间约束承接）
                    </span>
                    <textarea
                      rows={2}
                      disabled={detailLocked}
                      value={detailDraft.planning_basis ?? ''}
                      onChange={(e) =>
                        updateDraft(detailDraft.id, { planning_basis: e.target.value })
                      }
                      placeholder="说明本阶段对应课题哪项创新验证目标或时间节点…"
                      className="w-full rounded-[8px] border border-[#c9dbf3] bg-white px-3.5 py-2.5 text-[14px] leading-[1.7] text-[var(--ink)] outline-none focus:border-[var(--primary-navy)] disabled:opacity-70"
                    />
                  </label>
                </div>

                {/* Quick Validation */}
                <div className="rounded-[10px] border border-[#b7e4dc] bg-[#f3fbf9] p-4">
                  <label className="block">
                    <span className="mb-1.5 block text-[13.5px] font-bold text-[var(--teal)]">
                      ⚡ 快速验证可行性方法（1~3天小样本低成本快检与通过阈值）
                    </span>
                    <textarea
                      rows={3}
                      disabled={detailLocked}
                      aria-label={`${detailDraft.task_code} 快速可行性验证`}
                      value={detailDraft.quick_validation ?? ''}
                      onChange={(e) =>
                        updateDraft(detailDraft.id, { quick_validation: e.target.value })
                      }
                      placeholder="如：抽取 50~100 条样本快速跑通管线，确认显存不溢出且核心指标合理后再跑全量…"
                      className="w-full rounded-[8px] border border-[#bce3dc] bg-white px-3.5 py-2.5 text-[14px] leading-[1.7] text-[var(--ink)] outline-none focus:border-[var(--teal)] disabled:opacity-70"
                    />
                  </label>
                </div>

                {/* Work Milestones */}
                <div className="rounded-[10px] border border-[var(--line)] bg-white p-4">
                  <label className="block">
                    <span className="mb-1.5 block text-[13.5px] font-bold text-[var(--navy-dark)]">
                      📋 细致工作进程（每行一个推进节点，字号放大便于逐条核对与修改）
                    </span>
                    <textarea
                      rows={4}
                      disabled={detailLocked}
                      aria-label={`${detailDraft.task_code} 细致工作进程`}
                      value={(detailDraft.work_milestones ?? []).join('\n')}
                      onChange={(e) =>
                        updateDraft(detailDraft.id, {
                          work_milestones: e.target.value
                            .split('\n')
                            .map((line) => line.trim())
                            .filter(Boolean),
                        })
                      }
                      placeholder="每行填写一步推进进程（如：第1周前半：完成数据集划分与快检脚本）…"
                      className="w-full rounded-[8px] border border-[var(--line-strong)] bg-[var(--surface-subtle)] px-3.5 py-2.5 text-[14px] leading-[1.75] text-[var(--ink)] outline-none focus:border-[var(--primary-navy)] focus:bg-white disabled:opacity-70"
                    />
                  </label>
                </div>

                {/* Detailed Work */}
                <div className="rounded-[10px] border border-[var(--line)] bg-white p-4">
                  <label className="block">
                    <span className="mb-1.5 block text-[13.5px] font-bold text-[var(--navy-dark)]">
                      🔬 详细工作内容（实验方法、控制变量、工时负荷与交付验收标准）
                    </span>
                    <textarea
                      rows={4}
                      disabled={detailLocked}
                      aria-label={`${detailDraft.stage_label} 说明`}
                      value={detailDraft.detailed_work ?? detailDraft.description}
                      onChange={(e) =>
                        updateDraft(detailDraft.id, {
                          description: e.target.value,
                          detailed_work: e.target.value,
                        })
                      }
                      className="w-full rounded-[8px] border border-[var(--line-strong)] bg-[var(--surface-subtle)] px-3.5 py-2.5 text-[14px] leading-[1.75] text-[var(--ink)] outline-none focus:border-[var(--primary-navy)] focus:bg-white disabled:opacity-70"
                    />
                  </label>
                </div>

                {detailDraft.acceptance_criteria && (
                  <div className="rounded-[10px] border border-[var(--line)] bg-[var(--surface-subtle)] p-4 text-[13.5px]">
                    <div className="mb-2 font-bold text-[var(--navy-dark)]">
                      📊 阶段量化验收参考
                    </div>
                    <div className="grid grid-cols-1 gap-1.5 md:grid-cols-2">
                      {detailDraft.acceptance_criteria.baselines &&
                        detailDraft.acceptance_criteria.baselines.length > 0 && (
                          <div>
                            <span className="font-semibold text-[var(--ink-secondary)]">对照基线：</span>
                            {detailDraft.acceptance_criteria.baselines.join('、')}
                          </div>
                        )}
                      {detailDraft.acceptance_criteria.primary_metrics &&
                        detailDraft.acceptance_criteria.primary_metrics.length > 0 && (
                          <div>
                            <span className="font-semibold text-[var(--ink-secondary)]">主评测指标：</span>
                            {detailDraft.acceptance_criteria.primary_metrics.join('、')}
                          </div>
                        )}
                      {detailDraft.acceptance_criteria.datasets &&
                        detailDraft.acceptance_criteria.datasets.length > 0 && (
                          <div>
                            <span className="font-semibold text-[var(--ink-secondary)]">实验数据集：</span>
                            {detailDraft.acceptance_criteria.datasets.join('、')}
                          </div>
                        )}
                      {detailDraft.acceptance_criteria.pass_threshold && (
                        <div>
                          <span className="font-semibold text-[var(--ink-secondary)]">通过判据：</span>
                          {detailDraft.acceptance_criteria.pass_threshold}
                        </div>
                      )}
                    </div>
                  </div>
                )}

                {/* Modal Footer with Prev / Next Stage Switcher */}
                <div className="flex flex-wrap items-center justify-between gap-2 border-t border-[var(--line)] pt-3">
                  <div className="flex items-center gap-2">
                    <button
                      type="button"
                      disabled={detailIdx <= 0}
                      onClick={() => {
                        if (detailIdx > 0) setDetailStageId(editableDrafts[detailIdx - 1]!.id);
                      }}
                      className="inline-flex items-center gap-1 rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[13px] font-medium hover:bg-[var(--surface-hover)] disabled:opacity-40"
                    >
                      <ChevronLeft className="h-4 w-4" />
                      上一阶段
                    </button>
                    <button
                      type="button"
                      disabled={detailIdx >= editableDrafts.length - 1}
                      onClick={() => {
                        if (detailIdx < editableDrafts.length - 1) {
                          setDetailStageId(editableDrafts[detailIdx + 1]!.id);
                        }
                      }}
                      className="inline-flex items-center gap-1 rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[13px] font-medium hover:bg-[var(--surface-hover)] disabled:opacity-40"
                    >
                      下一阶段
                      <ChevronRight className="h-4 w-4" />
                    </button>
                  </div>

                  <button
                    type="button"
                    onClick={() => setDetailStageId(null)}
                    className="rounded-[7px] bg-[var(--primary-navy)] px-4 py-1.5 text-[13px] font-semibold text-white hover:bg-[#163a69]"
                  >
                    完成查看 / 返回阶段卡片
                  </button>
                </div>
              </div>
            );
          })()}
        </DialogContent>
      </Dialog>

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
