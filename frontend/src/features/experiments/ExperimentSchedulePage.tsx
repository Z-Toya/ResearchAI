import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  ArrowDown,
  ArrowUp,
  CheckCircle2,
  Cpu,
  FlaskConical,
  FolderSync,
  History,
  Link2,
  ListOrdered,
  Lock,
  MessageSquareWarning,
  Plus,
  Save,
  Sparkles,
  Trash2,
  Unlock,
  Zap,
} from 'lucide-react';
import { useCallback, useEffect, useMemo, useState, type FormEvent } from 'react';
import { useSearchParams } from 'react-router-dom';
import { AcceptanceCriteriaBox } from '@/components/common/AcceptanceCriteriaBox';
import { ErrorState } from '@/components/common/ErrorState';
import { NotImplemented } from '@/components/common/NotImplemented';
import { StageDeliverablesBox } from '@/components/common/StageDeliverablesBox';
import { StatusTag } from '@/components/common/StatusTag';
import { VersionDiffSummaryBox } from '@/components/common/VersionDiffSummaryBox';
import { Dialog, DialogContent } from '@/components/ui/Dialog';
import { Sheet } from '@/components/ui/Sheet';
import { resequenceScheduleStages } from '@/features/experiments/stageOrderUtils';
import { DEFAULT_AI_MODEL, FALLBACK_AI_MODELS } from '@/features/planning/modelCatalog';
import { useProjectId } from '@/hooks/useProjectId';
import { listAIModels } from '@/services/api/ai';
import { confirmFeedback, listFeedbacks } from '@/services/api/mentor';
import { generatePlanningStages, getPlanningConfig } from '@/services/api/planning';
import { getProjectOverview } from '@/services/api/projects';
import {
  getSchedule,
  inspectArchiveMaterials,
  listScheduleVersions,
  syncScheduleFromArchives,
  updateSchedule,
} from '@/services/api/schedule';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';
import type {
  ConfirmFeedbackPayload,
  MentorFeedback,
  PlanStageItem,
  ScheduleResponse,
  SelectableAIModel,
  TaskStatus,
} from '@/types/domain';

const STATUS_LABELS: Record<TaskStatus, string> = {
  done: '已完成',
  in_progress: '进行中',
  refining: '按导师意见细化',
  pending: '待开展',
};

type InsertMode = 'replace' | 'append';

function parseWeekRange(range: string) {
  const hasProposal = range.includes('开题');
  const match =
    range.match(/(\d+)(?:\s*周?\s*[-—–−－~～至到]\s*第?\s*(\d+))?\s*周/) ??
    range.trim().match(/^(\d+)(?:\s*[-—–−－~～至到]\s*(\d+))?$/);
  const start = Number(match?.[1]);
  const end = Math.max(start, Number(match?.[2] ?? start));
  return {
    weeks: Number.isSafeInteger(end) && start > 0 ? { start, end } : undefined,
    hasProposal,
  };
}

export function ExperimentSchedulePage() {
  const projectId = useProjectId();
  const [searchParams, setSearchParams] = useSearchParams();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);

  const [historyOpen, setHistoryOpen] = useState(false);
  const [addOpen, setAddOpen] = useState(false);
  const [simArchiveOpen, setSimArchiveOpen] = useState(false);
  const [unlockDone, setUnlockDone] = useState(false);
  const [autoResequence, setAutoResequence] = useState(true);
  const [draft, setDraft] = useState<ScheduleResponse>();
  const draftStages = draft?.project_id === projectId ? draft.stages : [];
  const [changeSummary, setChangeSummary] = useState('更新进行中任务排期说明');
  const [conflictBanner, setConflictBanner] = useState(false);

  // Add / Insert-Replace Task Dialog State
  const [insertMode, setInsertMode] = useState<InsertMode>('replace');
  const [insertPosition, setInsertPosition] = useState(1); // 1-based position when insertMode === 'replace'
  const [newTaskCode, setNewTaskCode] = useState('E01');
  const [newTitle, setNewTitle] = useState('');
  const [newWeekRange, setNewWeekRange] = useState('第1—2周');
  const [newDeliverable, setNewDeliverable] = useState('');
  const [newProgressNote, setNewProgressNote] = useState('待开展');
  const [newQuickValidation, setNewQuickValidation] = useState('');
  const [newDetailedWork, setNewDetailedWork] = useState('');
  const [selectedModel, setSelectedModel] = useState('');
  const [detailStageId, setDetailStageId] = useState<string | null>(null);
  const [apiSpecOpen, setApiSpecOpen] = useState(false);

  // Mentor feedback confirmation & student position selection state
  const [placingFeedback, setPlacingFeedback] = useState<MentorFeedback | null>(null);
  const [fbPlacementMode, setFbPlacementMode] = useState<
    'refine_stage' | 'insert_at' | 'append' | 'acknowledge_only'
  >('insert_at');
  const [fbTargetStageId, setFbTargetStageId] = useState('');
  const [fbInsertPos, setFbInsertPos] = useState(1);
  const [fbCustomTitle, setFbCustomTitle] = useState('');
  const [fbCustomWeek, setFbCustomWeek] = useState('第5—6周');
  const [fbCustomDeliverable, setFbCustomDeliverable] = useState('');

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

  const { data: planningConfig } = useQuery({
    queryKey: qk.planningConfig(projectId),
    queryFn: () => getPlanningConfig(projectId),
  });

  const { data: overview } = useQuery({
    queryKey: qk.projectOverview(projectId),
    queryFn: () => getProjectOverview(projectId),
  });

  // Lightweight integration helper to simulate/push a new Experiment Archive submission into schedule
  const [simExpCode, setSimExpCode] = useState('E03');
  const [simVersionTag, setSimVersionTag] = useState('v1.0');
  const [simTitle, setSimTitle] = useState('核心改进单变量对照实验');
  const [simEnv, setSimEnv] = useState('RTX 4090 (24GB) × 1 · 半精度');
  const [simDataset, setSimDataset] = useState('标准基准评测集 v1.0');
  const [simMetricScore, setSimMetricScore] = useState('91.6');
  const [simLatency, setSimLatency] = useState('28.5');
  const [simSummary, setSimSummary] = useState('完成单变量消融对比，主指标显著提升且响应耗时受控。');

  const {
    data: schedule,
    isLoading,
    error,
    refetch,
  } = useQuery({
    queryKey: qk.schedule(projectId),
    queryFn: () => getSchedule(projectId),
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });

  const { data: archiveSummary } = useQuery({
    queryKey: qk.scheduleArchiveMaterials(projectId),
    queryFn: () => inspectArchiveMaterials(projectId),
    retry: false,
  });

  const { data: feedbacks = [] } = useQuery({
    queryKey: qk.feedbacks(projectId),
    queryFn: () => listFeedbacks(projectId),
  });

  const { data: versions = [] } = useQuery({
    queryKey: qk.scheduleVersions(projectId),
    queryFn: () => listScheduleVersions(projectId),
    enabled: historyOpen,
  });

  useEffect(() => {
    setDetailStageId(null);
  }, [projectId]);

  useEffect(() => {
    if (schedule?.stages) {
      setDraft(schedule);
    }
  }, [schedule]);

  // Only tasks persisted as "done" on the server are locked unless unlockDone is enabled; unsaved local status changes remain reversible.
  const persistedDoneIds = useMemo(
    () =>
      unlockDone
        ? new Set<string>()
        : new Set((schedule?.stages ?? []).filter((s) => s.status === 'done').map((s) => s.id)),
    [schedule, unlockDone],
  );

  const invalidateScheduleAndMentor = () => {
    void queryClient.invalidateQueries({ queryKey: qk.schedule(projectId) });
    void queryClient.invalidateQueries({ queryKey: qk.scheduleVersions(projectId) });
    void queryClient.invalidateQueries({ queryKey: qk.scheduleArchiveMaterials(projectId) });
    void queryClient.invalidateQueries({ queryKey: qk.planningStagesDraft(projectId) });
    void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
    void queryClient.invalidateQueries({ queryKey: qk.feedbacks(projectId) });
    void queryClient.invalidateQueries({ queryKey: qk.mentorInspect(projectId) });
    void queryClient.invalidateQueries({ queryKey: qk.mentorOverview() });
  };

  const syncArchivesMut = useMutation({
    mutationFn: () => syncScheduleFromArchives(projectId),
    onSuccess: (res) => {
      if (res.synced_count > 0) setDraft(res.schedule);
      invalidateScheduleAndMentor();
      pushToast(
        res.synced_count > 0
          ? `已将 ${res.synced_count} 项实验档案材料加入排期`
          : `本次没有新增归档材料，当前排期版本为 ${res.schedule.current_version}`,
        'success',
      );
    },
    onError: (err) => {
      const action = classifyApiError(err, { scene: 'schedule' });
      pushToast(
        action.kind === 'toast' || action.kind === 'error_state'
          ? action.message
          : '从实验档案读取同步失败',
        'error',
      );
    },
  });

  const submitSimArchiveMut = useMutation({
    mutationFn: () =>
      syncScheduleFromArchives(projectId, {
        materials: [
          {
            exp_code: simExpCode.trim(),
            version_tag: simVersionTag.trim() || 'v1.0',
            title: simTitle.trim(),
            env_params: simEnv.trim(),
            dataset_version: simDataset.trim(),
            dataset_verified: true,
            summary: simSummary.trim(),
            metrics: [
              {
                group_name: `${simExpCode.trim()} 基线组`,
                recall_at_10: Math.max(0, (Number(simMetricScore) || 85) - 7.5),
                rank_acc: 78.2,
                latency_ms: (Number(simLatency) || 30) + 12,
                remark_tag: '基线对照',
                is_ours: false,
              },
              {
                group_name: `${simExpCode.trim()} 本阶段改进方案`,
                recall_at_10: Number(simMetricScore) || 91.6,
                rank_acc: 86.4,
                latency_ms: Number(simLatency) || 28.5,
                remark_tag: '本方案',
                is_ours: true,
              },
            ],
          },
        ],
      }),
    onSuccess: (res) => {
      setSimArchiveOpen(false);
      if (res.synced_count > 0) setDraft(res.schedule);
      invalidateScheduleAndMentor();
      pushToast(
        res.synced_count > 0
          ? `已同步 ${res.synced_count} 项实验档案材料到排期`
          : `本次没有新增归档材料，当前排期版本为 ${res.schedule.current_version}`,
        'success',
      );
    },
    onError: (err) => {
      const action = classifyApiError(err);
      pushToast(
        action.kind === 'toast' || action.kind === 'error_state'
          ? action.message
          : '接入实验档案材料失败',
        'error',
      );
    },
  });

  const aiRefineScheduleMut = useMutation({
    mutationFn: () =>
      generatePlanningStages(projectId, {
        force_regenerate: true,
        reset_locked: unlockDone,
        stage_count: Math.min(6, Math.max(3, draftStages.length || 4)),
        total_weeks: 10,
        include_papers: true,
        include_notes: true,
        model: activeModel.id,
      }),
    onSuccess: (generatedDrafts) => {
      setDraft((prev) => {
        const base = prev ?? schedule;
        if (!base) return prev;
        const existingByCode = new Map(base.stages.map((st) => [st.task_code, st]));
        const nextStages: PlanStageItem[] = generatedDrafts.map((gd, idx) => {
          const matched =
            base.stages.find((st) => st.id === gd.stage_id) ?? existingByCode.get(gd.task_code);
          if (matched && persistedDoneIds.has(matched.id)) {
            return {
              ...matched,
              planning_basis: matched.planning_basis || gd.planning_basis,
              quick_validation: matched.quick_validation || gd.quick_validation,
              work_milestones:
                matched.work_milestones && matched.work_milestones.length > 0
                  ? matched.work_milestones
                  : gd.work_milestones,
              detailed_work: matched.detailed_work || gd.detailed_work || gd.description,
              acceptance_criteria: matched.acceptance_criteria ?? gd.acceptance_criteria,
            };
          }
          return {
            id: matched?.id ?? `draft-ai-${idx}-${Date.now().toString(36)}`,
            project_id: projectId,
            task_code: gd.task_code,
            title: gd.title,
            week_range: gd.week_range,
            deliverable: gd.deliverable || matched?.deliverable || '阶段交付物',
            status: gd.status || matched?.status || 'pending',
            progress_note: matched?.progress_note || STATUS_LABELS[gd.status || 'pending'],
            plan_version: base.current_version,
            planning_basis: gd.planning_basis,
            quick_validation: gd.quick_validation,
            work_milestones: gd.work_milestones,
            detailed_work: gd.detailed_work || gd.description,
            acceptance_criteria: gd.acceptance_criteria ?? matched?.acceptance_criteria,
            verification: matched?.verification,
            deliverables: matched?.deliverables ?? gd.deliverables ?? [],
          };
        });
        return { ...base, stages: nextStages };
      });
      setChangeSummary('结合科研规划细化排期进程与快速可行性验证方案');
      pushToast(
        `已结合科研规划由 ${generatedDrafts[0]?.ai_model || activeModel.id} 细化各阶段工作进程、快速可行性验证与详细内容，确认无误请点「保存排期修订」`,
        'success',
      );
    },
    onError: (err) => {
      const action = classifyApiError(err, { scene: 'schedule' });
      pushToast(
        action.kind === 'toast' || action.kind === 'error_state'
          ? action.message
          : '结合科研规划细化排期失败',
        'error',
      );
    },
  });

  const saveMut = useMutation({
    mutationFn: () => {
      if (!draft || draft.project_id !== projectId) throw new Error('请先加载当前课题排期');
      return updateSchedule(projectId, {
        base_version: draft.current_version,
        change_summary: changeSummary.trim() || '更新阶段排期',
        reset_locked: unlockDone,
        stages: draft.stages,
      });
    },
    onSuccess: (updated) => {
      setConflictBanner(false);
      setUnlockDone(false);
      setDraft(updated);
      invalidateScheduleAndMentor();
      pushToast(`排期已保存并生成版本 ${updated.current_version}，导师端已同步更新`, 'success');
    },
    onError: (err) => {
      const action = classifyApiError(err, { scene: 'schedule' });
      if (action.kind === 'toast') {
        setConflictBanner(true);
        pushToast(action.message, action.tone);
      } else if (action.kind === 'error_state') {
        pushToast(action.message, 'error');
      }
    },
  });

  const openFeedbackPlacementModal = useCallback(
    (fb: MentorFeedback, preferredStage?: PlanStageItem) => {
      const stagesList = draft?.stages ?? schedule?.stages ?? [];
      const matchedStage =
        preferredStage ??
        stagesList.find((st) => {
          const hay = `${fb.target_ref} ${fb.content}`.toUpperCase();
          return (
            (st.task_code && hay.includes(st.task_code.toUpperCase())) ||
            (st.id && fb.target_ref.includes(st.id))
          );
        });
      setDetailStageId(null);
      setPlacingFeedback(fb);
      if (matchedStage && matchedStage.status !== 'done') {
        setFbPlacementMode('refine_stage');
        setFbTargetStageId(matchedStage.id);
      } else {
        setFbPlacementMode('insert_at');
        setFbTargetStageId(
          stagesList.find((s) => s.status !== 'done')?.id ?? stagesList[0]?.id ?? '',
        );
      }
      const matchedIdx = matchedStage ? stagesList.findIndex((s) => s.id === matchedStage.id) : -1;
      setFbInsertPos(
        matchedIdx >= 0
          ? Math.min(stagesList.length + 1, matchedIdx + 2)
          : Math.max(1, stagesList.length),
      );
      setFbCustomTitle(`落实导师建议：${fb.target_ref.slice(0, 18)}`);
      setFbCustomWeek(matchedStage?.week_range || '第5—6周');
      setFbCustomDeliverable(fb.content.slice(0, 42));
    },
    [draft?.stages, schedule?.stages],
  );

  useEffect(() => {
    const fbParam = searchParams.get('feedback');
    if (!fbParam || feedbacks.length === 0 || !schedule) return;
    const targetFb = feedbacks.find((f) => f.id === fbParam && f.status === 'unread');
    const nextParams = new URLSearchParams(searchParams);
    nextParams.delete('feedback');
    setSearchParams(nextParams, { replace: true });
    if (!targetFb) return;
    const matchedStage = schedule.stages.find((st) => {
      const hay = `${targetFb.target_ref} ${targetFb.content}`.toUpperCase();
      return st.task_code && hay.includes(st.task_code.toUpperCase());
    });
    if (matchedStage) {
      setDetailStageId(matchedStage.id);
    } else {
      openFeedbackPlacementModal(targetFb);
    }
  }, [searchParams, feedbacks, schedule, setSearchParams, openFeedbackPlacementModal]);

  const confirmFbPlacementMut = useMutation({
    mutationFn: () => {
      if (!placingFeedback) throw new Error('未选择导师指导意见');
      const stagesList = draft?.stages ?? schedule?.stages ?? [];
      const isAppend = fbPlacementMode === 'insert_at' && fbInsertPos > stagesList.length;
      const payload: ConfirmFeedbackPayload = {
        placement_mode: isAppend ? 'append' : fbPlacementMode,
        target_stage_id: fbPlacementMode === 'refine_stage' ? fbTargetStageId : undefined,
        insert_position:
          fbPlacementMode === 'insert_at' && !isAppend ? fbInsertPos : undefined,
        custom_title: fbCustomTitle.trim() || undefined,
        custom_week_range: fbCustomWeek.trim() || undefined,
        custom_deliverable: fbCustomDeliverable.trim() || undefined,
      };
      return confirmFeedback(projectId, placingFeedback.id, payload);
    },
    onSuccess: async () => {
      setPlacingFeedback(null);
      invalidateScheduleAndMentor();
      const fresh = await getSchedule(projectId);
      setDraft(fresh);
      pushToast('已确认导师意见并按你选择的位置更新排期', 'success');
    },
    onError: (err) => {
      const action = classifyApiError(err, { scene: 'schedule' });
      pushToast(
        action.kind === 'toast' || action.kind === 'error_state'
          ? action.message
          : '确认导师意见失败',
        'error',
      );
    },
  });

  if (isLoading) {
    return <div className="py-8 text-[13px] text-[var(--muted)]">正在加载阶段排期…</div>;
  }

  if (error || !schedule) {
    const action = classifyApiError(error);
    if (action.kind === 'not_implemented') {
      return <NotImplemented description={action.message} />;
    }
    return (
      <ErrorState
        message={action.kind === 'error_state' ? action.message : '加载排期失败'}
        traceId={action.kind === 'error_state' ? action.traceId : undefined}
        onRetry={() => void refetch()}
      />
    );
  }

  const setDraftStages = (update: (stages: PlanStageItem[]) => PlanStageItem[]) => {
    setDraft((current) => current && { ...current, stages: update(current.stages) });
  };

  const updateRowField = (id: string, patch: Partial<PlanStageItem>) => {
    if (persistedDoneIds.has(id)) return;
    setDraftStages((prev) => prev.map((row) => (row.id === id ? { ...row, ...patch } : row)));
  };

  const removeRow = (id: string) => {
    if (persistedDoneIds.has(id)) return;
    setDraftStages((prev) => {
      const filtered = prev.filter((row) => row.id !== id);
      return autoResequence ? resequenceScheduleStages(filtered, persistedDoneIds) : filtered;
    });
    if (autoResequence) {
      pushToast('已删除任务并自动将后续任务顺延前移（编号与周次已自动对齐）', 'default');
    }
  };

  const moveRow = (index: number, direction: 'up' | 'down') => {
    const targetIndex = direction === 'up' ? index - 1 : index + 1;
    if (targetIndex < 0 || targetIndex >= draftStages.length) return;

    const currentItem = draftStages[index]!;
    const neighborItem = draftStages[targetIndex]!;
    let effectiveLocked = persistedDoneIds;
    if (persistedDoneIds.has(currentItem.id) || persistedDoneIds.has(neighborItem.id)) {
      setUnlockDone(true);
      effectiveLocked = new Set<string>();
    }

    setDraftStages((prev) => {
      const next = [...prev];
      const temp = next[index]!;
      next[index] = next[targetIndex]!;
      next[targetIndex] = temp;
      return autoResequence ? resequenceScheduleStages(next, effectiveLocked) : next;
    });
  };

  const handleManualResequence = () => {
    let effectiveLocked = persistedDoneIds;
    if (persistedDoneIds.size > 0) {
      setUnlockDone(true);
      effectiveLocked = new Set<string>();
    }
    setDraftStages((prev) => resequenceScheduleStages(prev, effectiveLocked));
    pushToast('已按当前列表顺序重新顺延全部阶段编号（01、02…）与周次范围', 'success');
  };

  const openAddDialog = () => {
    if (draftStages.length > 0) {
      setInsertMode('replace');
      setInsertPosition(1);
      setNewTaskCode('E01');
      setNewWeekRange('第1—2周');
    } else {
      setInsertMode('append');
      setInsertPosition(1);
      setNewTaskCode('E01');
      setNewWeekRange('第1—2周');
    }
    setNewTitle('');
    setNewDeliverable('');
    setNewProgressNote('待开展');
    setAddOpen(true);
  };

  const handleSelectInsertMode = (nextMode: InsertMode) => {
    setInsertMode(nextMode);
    if (nextMode === 'append') {
      const nextPos = draftStages.length + 1;
      setNewTaskCode(`E${String(nextPos).padStart(2, '0')}`);
      setNewWeekRange(`第${(nextPos - 1) * 2 + 1}—${nextPos * 2}周`);
    } else {
      const pos = Math.min(Math.max(1, insertPosition), Math.max(1, draftStages.length));
      setInsertPosition(pos);
      setNewTaskCode(`E${String(pos).padStart(2, '0')}`);
      setNewWeekRange(`第${(pos - 1) * 2 + 1}—${pos * 2}周`);
    }
  };

  const handleSelectInsertPosition = (pos: number) => {
    setInsertPosition(pos);
    setNewTaskCode(`E${String(pos).padStart(2, '0')}`);
    setNewWeekRange(`第${(pos - 1) * 2 + 1}—${pos * 2}周`);
  };

  const handleAddTask = (e: FormEvent) => {
    e.preventDefault();
    const code = newTaskCode.trim();
    const title = newTitle.trim();
    const weekRange = newWeekRange.trim();
    if (!code || !title || !weekRange) return;
    const formattedTitle = title.startsWith(code) ? title : `${code} ${title}`;
    const newItem: PlanStageItem = {
      id: `draft-${Date.now().toString(36)}`,
      project_id: projectId,
      task_code: code,
      title: formattedTitle,
      week_range: weekRange,
      deliverable: newDeliverable.trim() || '阶段产出待补充',
      status: 'pending',
      progress_note: newProgressNote.trim() || '待开展',
      plan_version: schedule.current_version,
      planning_basis: `围绕当前科研规划主线补充执行「${title}」`,
      quick_validation:
        newQuickValidation.trim() ||
        `先抽取 50~100 条小样本或简化配置在 1~2 天内跑通「${title}」最小闭环，确认核心指标方向与资源占用可控后再推进全量工作。`,
      work_milestones: [
        `${weekRange} 前半：准备实验输入切片与快速可行性验证脚本`,
        `${weekRange} 中段：核对快检结果阈值并执行「${title}」主体工作`,
        `${weekRange} 后半：整理定量记录与交付成果《${newDeliverable.trim() || '阶段产出'}》`,
      ],
      detailed_work:
        newDetailedWork.trim() ||
        `围绕「${title}」严格固定对比变量与评价指标，完成实证验证并归档阶段交付材料。`,
      deliverables: [],
    };

    if (insertMode === 'replace' && draftStages.length > 0) {
      const targetIdx = Math.min(Math.max(0, insertPosition - 1), draftStages.length);
      const hasDisplacedDone = draftStages
        .slice(targetIdx)
        .some((item) => persistedDoneIds.has(item.id));
      let effectiveLocked = persistedDoneIds;
      if (hasDisplacedDone) {
        setUnlockDone(true);
        effectiveLocked = new Set<string>();
      }
      setDraftStages((prev) => {
        const next = [...prev];
        next.splice(targetIdx, 0, newItem);
        return resequenceScheduleStages(next, effectiveLocked);
      });
      pushToast(
        `已在第 ${targetIdx + 1} 顺位插入新任务，原位置及后续任务已自动下移顺延，点击「保存排期修订」生效`,
        'success',
      );
    } else {
      setDraftStages((prev) => {
        const next = [...prev, newItem];
        return autoResequence ? resequenceScheduleStages(next, persistedDoneIds) : next;
      });
      pushToast(`已向排期末尾添加任务 ${code}，点击「保存排期修订」生效`, 'default');
    }

    setAddOpen(false);
    setNewTitle('');
    setNewDeliverable('');
    setNewProgressNote('待开展');
    setNewQuickValidation('');
    setNewDetailedWork('');
  };

  const handleSimArchiveSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (!simExpCode.trim() || !simTitle.trim()) return;
    submitSimArchiveMut.mutate();
  };

  const rows = draftStages.map((task) => ({ task, ...parseWeekRange(task.week_range) }));
  const lastWeek = Math.max(0, ...rows.map(({ weeks }) => weeks?.end ?? 0));
  const weekStep = Math.max(1, Math.ceil(lastWeek / 24));
  const weekLabels = Array.from(
    { length: Math.ceil(lastWeek / weekStep) },
    (_, index) => 1 + index * weekStep,
  );
  const weekPercent = (weekCount: number) => `${(weekCount / Math.max(1, lastWeek)) * 100}%`;
  const gridColumns = '280px minmax(0, 1fr) 92px';
  const tickGuides =
    lastWeek > 0
      ? {
          backgroundImage: 'linear-gradient(to right, var(--line) 1px, transparent 1px)',
          backgroundSize: `${weekPercent(weekStep)} 100%`,
        }
      : undefined;

  const archiveItems = archiveSummary?.items ?? [];

  return (
    <div className="space-y-4">
      {/* Research Planning Bound Schedule Refinement Banner */}
      <div className="rounded-[12px] border border-[#c9dbf3] bg-[#f8fbff] px-5 py-3.5 shadow-[var(--shadow-sm)]">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-2">
              <Sparkles className="h-4 w-4 text-[var(--primary-navy)]" />
              <h3 className="text-[14px] font-bold text-[var(--navy-dark)]">
                紧扣科研规划生成细致排期 · 快速可行性验证与详细工作内容
              </h3>
              <StatusTag tone="green">已强绑定科研规划结论</StatusTag>
              {planningConfig?.literature_guard && (
                <StatusTag tone="blue">
                  已锚定文献库 {planningConfig.literature_guard.library_paper_count} 篇 + 复搜文献{' '}
                  {planningConfig.literature_guard.keyword_retrieved_count} 篇
                </StatusTag>
              )}
            </div>
            <p className="mt-1 truncate text-[12px] text-[var(--ink-secondary)]">
              当前规划锚点：
              <strong className="text-[var(--navy-dark)]">
                {planningConfig?.fixed_analysis?.specified_topic ||
                  planningConfig?.mentor_topic_detail ||
                  overview?.research_question ||
                  overview?.name ||
                  '当前课题研究主线'}
              </strong>
              {planningConfig?.keywords ? ` · 关键词：${planningConfig.keywords}` : ''}
              {' · 自动拆解每阶段「⚡ 快速验证可行性方法 + 📋 细致工作进程 + 🔬 详细工作内容」'}
            </p>
          </div>

          <div className="flex flex-wrap items-center gap-2 text-[12px]">
            <Cpu className="h-3.5 w-3.5 text-[var(--primary-navy)]" />
            <select
              aria-label="排期细化模型"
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
            <button
              type="button"
              disabled={aiRefineScheduleMut.isPending}
              onClick={() => aiRefineScheduleMut.mutate()}
              className="inline-flex items-center gap-1.5 rounded-[7px] bg-[var(--primary-navy)] px-3.5 py-1.5 text-[12px] font-semibold text-white hover:bg-[#163a69] disabled:opacity-50"
            >
              <Sparkles className="h-3.5 w-3.5" />
              {aiRefineScheduleMut.isPending
                ? '正在结合规划细化排期…'
                : '结合科研规划 AI 细化排期与快检'}
            </button>
          </div>
        </div>
      </div>

      {/* Experiment Archives -> Schedule Auto-Completion & Result File Sync Panel */}
      <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-4 shadow-[var(--shadow-sm)]">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <div className="flex flex-wrap items-center gap-2">
              <FolderSync className="h-4 w-4 text-[var(--primary-navy)]" />
              <h3 className="text-[14.5px] font-bold text-[var(--navy-dark)]">
                实验档案材料读取与自动进入排期接口
              </h3>
              <StatusTag tone={archiveItems.length > 0 ? 'blue' : 'neutral'}>
                已检测到实验档案材料 {archiveSummary?.total_archives ?? 0} 份
              </StatusTag>
              {(archiveSummary?.pending_sync_count ?? 0) > 0 && (
                <StatusTag tone="amber">
                  {archiveSummary?.pending_sync_count} 项新结果可自动入排期
                </StatusTag>
              )}
            </div>
            <p className="mt-1 text-[12px] text-[var(--muted)]">
              通过排期读取接口自动检测「实验档案」中已上交的实验批次与指标材料，自动判定阶段是否完成，并将对应实验结果文件带入排期（后续仍可自由修改，导师端同步可见）。
            </p>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              onClick={() => setApiSpecOpen((v) => !v)}
              className="inline-flex items-center gap-1 rounded-[7px] border border-[#93b4dc] bg-[#f4f8fe] px-2.5 py-1.5 text-[12px] font-medium text-[var(--primary-navy)] hover:bg-[#e8f1fd]"
            >
              <Link2 className="h-3.5 w-3.5" />
              {apiSpecOpen ? '收起档案交互接口' : '实验档案双向接口说明'}
            </button>
            <button
              type="button"
              onClick={() => setSimArchiveOpen(true)}
              className="inline-flex items-center gap-1 rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12px] font-medium text-[var(--ink-secondary)] hover:bg-[var(--surface-hover)] hover:text-[var(--navy-dark)]"
            >
              <FlaskConical className="h-3.5 w-3.5 text-[var(--teal)]" />
              联调接入实验材料
            </button>
            <button
              type="button"
              disabled={syncArchivesMut.isPending}
              onClick={() => syncArchivesMut.mutate()}
              className="inline-flex items-center gap-1.5 rounded-[7px] bg-[var(--teal)] px-3.5 py-1.5 text-[12px] font-semibold text-white hover:bg-[#0d635c] disabled:opacity-50"
            >
              <FolderSync className="h-3.5 w-3.5" />
              {syncArchivesMut.isPending ? '正在读取实验档案…' : '读取实验档案并自动入排期'}
            </button>
          </div>
        </div>

        {apiSpecOpen && (
          <div className="mt-3 rounded-[9px] border border-[#c9dbf3] bg-[#f8fbff] p-3 text-[11.5px] text-[var(--ink-secondary)]">
            <div className="mb-1.5 font-bold text-[var(--navy-dark)]">
              实验档案 ↔ 进度排期双向交互接口契约（供实验档案模块直接调用）
            </div>
            <div className="grid grid-cols-2 gap-2.5">
              <div className="rounded border border-[#dce6f2] bg-white p-2.5">
                <div className="font-semibold text-[var(--primary-navy)]">
                  1. 读取排期阶段列表与期望交付物
                </div>
                <div className="mt-0.5 font-mono text-[11px] text-[var(--ink)]">
                  GET /api/v1/projects/:id/schedule/archive-materials
                </div>
                <div className="mt-1 text-[11px] text-[var(--muted)]">
                  返回当前排期版本号（{archiveSummary?.schedule_version || schedule.current_version}）、全部阶段（stage_id / task_code / week_range / expected_deliverable）及上传地址（前端可直接调用 <code className="rounded bg-[#eef4fc] px-1">fetchScheduleSlotsForArchive</code>）。
                </div>
              </div>
              <div className="rounded border border-[#dce6f2] bg-white p-2.5">
                <div className="font-semibold text-[var(--teal)]">
                  2. 按排期阶段上传多格式档案文件
                </div>
                <div className="mt-0.5 font-mono text-[11px] text-[var(--ink)]">
                  POST /api/v1/projects/:id/stages/:stage_id_or_code/deliverables
                </div>
                <div className="mt-1 text-[11px] text-[var(--muted)]">
                  支持按 <code className="rounded bg-[#eef4fc] px-1">stage_id</code> 或 <code className="rounded bg-[#eef4fc] px-1">task_code</code>（如 E01）直接上传 <strong>Word (.doc/.docx)、PDF (.pdf)、图片 (.png/.jpg/.webp/.svg)、Excel (.xls/.xlsx/.csv)</strong> 等文件（前端可直接调用 <code className="rounded bg-[#eef4fc] px-1">uploadArchiveFileToScheduleStage</code>）。
                </div>
              </div>
            </div>
          </div>
        )}

        {archiveItems.length > 0 && (
          <div className="mt-3 grid grid-cols-2 gap-2.5">
            {archiveItems.map((item) => (
              <div
                key={item.experiment_id}
                className="flex items-start justify-between gap-2 rounded-[8px] border border-[#dce6f2] bg-[#f8fbff] px-3 py-2 text-[11.5px]"
              >
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <strong className="font-mono text-[var(--navy-dark)]">
                      {item.exp_code} {item.version_tag}
                    </strong>
                    <span className="truncate font-semibold text-[var(--ink)]">{item.title}</span>
                    <StatusTag
                      tone={
                        item.determined_status === 'done'
                          ? 'green'
                          : item.determined_status === 'refining'
                            ? 'amber'
                            : 'blue'
                      }
                    >
                      {item.determined_status === 'done'
                        ? '自动判定：已完成'
                        : item.determined_status === 'refining'
                          ? '自动判定：建议细化'
                          : '进行中'}
                    </StatusTag>
                    {item.already_in_schedule && (
                      <span className="inline-flex items-center gap-0.5 text-[11px] font-medium text-[var(--green)]">
                        <CheckCircle2 className="h-3 w-3" />
                        结果已入排期
                      </span>
                    )}
                  </div>
                  <div className="mt-0.5 text-[11px] text-[var(--ink-secondary)]">
                    {item.status_reason}
                  </div>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>

      {/* Main Schedule Editor & Timeline Card */}
      <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
        <div className="mb-3.5 flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-2.5">
            <h2 className="text-[14.5px] font-bold text-[var(--navy-dark)]">阶段排期与修订记录</h2>
            <StatusTag tone="blue">
              计划版本 {schedule.current_version}（保留已完成任务原始记录）
            </StatusTag>
            <label className="inline-flex items-center gap-1 rounded-[6px] border border-[#d7e3f4] bg-[#f8fbff] px-2.5 py-0.5 text-[11.5px] font-medium text-[var(--primary-navy)]">
              <input
                type="checkbox"
                checked={autoResequence}
                onChange={(e) => setAutoResequence(e.target.checked)}
              />
              删除/移动自动顺延编号与周次
            </label>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              onClick={handleManualResequence}
              className="inline-flex items-center gap-1 rounded-[6px] border border-[#93b4dc] bg-[#f4f8fe] px-2.5 py-1 text-[12px] font-medium text-[var(--primary-navy)] hover:bg-[#e8f1fd]"
            >
              <ListOrdered className="h-3.5 w-3.5" />
              一键顺延重排
            </button>
            {(schedule.stages ?? []).some((s) => s.status === 'done') && (
              <button
                type="button"
                onClick={() => setUnlockDone((v) => !v)}
                className={`inline-flex items-center gap-1 rounded-[6px] border px-2.5 py-1 text-[12px] font-medium ${
                  unlockDone
                    ? 'border-[#f3d19e] bg-[var(--amber-soft)] text-[var(--amber)]'
                    : 'border-[var(--line-strong)] bg-white text-[var(--ink-secondary)] hover:bg-[var(--surface-hover)]'
                }`}
              >
                <Unlock className="h-3.5 w-3.5" />
                {unlockDone ? '已解锁完成阶段（可修改）' : '解锁已完成阶段'}
              </button>
            )}
            <button
              type="button"
              onClick={openAddDialog}
              className="inline-flex items-center gap-1 rounded-[6px] border border-[var(--line-strong)] bg-white px-3 py-1 text-[12px] font-medium hover:bg-[var(--surface-hover)]"
            >
              <Plus className="h-3.5 w-3.5" />
              新增任务
            </button>
            <button
              type="button"
              onClick={() => setHistoryOpen(true)}
              className="inline-flex items-center gap-1 rounded-[6px] border border-[var(--line-strong)] bg-white px-3 py-1 text-[12px] font-medium hover:bg-[var(--surface-hover)]"
            >
              <History className="h-3.5 w-3.5" />
              版本历史
            </button>
            <button
              type="button"
              disabled={saveMut.isPending || draftStages.length === 0}
              onClick={() => saveMut.mutate()}
              className="inline-flex items-center gap-1 rounded-[6px] bg-[var(--primary-navy)] px-3 py-1 text-[12px] font-medium text-white hover:bg-[#163a69] disabled:opacity-50"
            >
              <Save className="h-3.5 w-3.5" />
              {saveMut.isPending ? '保存中…' : '保存排期修订'}
            </button>
          </div>
        </div>

        {(() => {
          const unreadFbs = feedbacks.filter((fb) => fb.status === 'unread');
          if (unreadFbs.length === 0) return null;
          return (
            <div
              role="region"
              aria-label="排期页导师意见待确认提示"
              className="mb-3 rounded-[9px] border border-[#f3d19e] bg-[#fffaf0] px-3.5 py-2.5 text-[12px]"
            >
              <div className="mb-1.5 flex flex-wrap items-center justify-between gap-2">
                <span className="flex items-center gap-1.5 font-bold text-[var(--amber)]">
                  <MessageSquareWarning className="h-4 w-4 shrink-0" />
                  收到 {unreadFbs.length} 条导师新下发意见（未自动新增排期任务，请先在详情中阅读理解，再点击确认选择其在排期中的位置）
                </span>
              </div>
              <div className="space-y-1.5">
                {unreadFbs.map((fb) => {
                  const matchedStage = draftStages.find((st) => {
                    const hay = `${fb.target_ref} ${fb.content}`.toUpperCase();
                    return st.task_code && hay.includes(st.task_code.toUpperCase());
                  });
                  return (
                    <div
                      key={fb.id}
                      className="flex flex-wrap items-center justify-between gap-2 rounded-[7px] border border-[#f3dfb8] bg-white px-3 py-1.5"
                    >
                      <div className="min-w-0 flex-1 text-[11.5px]">
                        <strong className="text-[var(--navy-dark)]">
                          [{fb.category} · {fb.target_ref}]
                        </strong>{' '}
                        <span className="text-[var(--ink-secondary)]">{fb.content}</span>
                      </div>
                      <div className="flex shrink-0 items-center gap-1.5">
                        {matchedStage && (
                          <button
                            type="button"
                            onClick={() => setDetailStageId(matchedStage.id)}
                            className="rounded border border-[#93b4dc] bg-[#f4f8fe] px-2.5 py-0.5 text-[11px] font-medium text-[var(--primary-navy)] hover:bg-[#e8f1fd]"
                          >
                            打开 {matchedStage.task_code} 详情查看
                          </button>
                        )}
                        <button
                          type="button"
                          onClick={() => openFeedbackPlacementModal(fb, matchedStage)}
                          className="rounded bg-[var(--primary-navy)] px-2.5 py-0.5 text-[11px] font-semibold text-white hover:bg-[#163a69]"
                        >
                          已看懂 · 确认并选择排期位置
                        </button>
                      </div>
                    </div>
                  );
                })}
              </div>
            </div>
          );
        })()}

        {conflictBanner && (
          <div className="mb-3 flex items-center justify-between rounded-[8px] border border-[#f3d19e] bg-[var(--amber-soft)] px-3.5 py-2 text-[12px] text-[var(--amber)]">
            <span>计划已被更新（409 / 40901），请刷新最新排期后再修改。</span>
            <button
              type="button"
              onClick={() => {
                setConflictBanner(false);
                void refetch();
              }}
              className="rounded bg-white px-2.5 py-0.5 text-[11.5px] font-semibold text-[var(--primary-navy)]"
            >
              立即刷新
            </button>
          </div>
        )}

        <div className="overflow-x-auto rounded-[6px]">
          <div style={{ minWidth: 372 + Math.max(1, weekLabels.length) * 50 }}>
            <div
              className="grid items-center bg-[var(--surface-subtle)] text-[11.5px] font-semibold text-[var(--ink-secondary)]"
              style={{ gridTemplateColumns: gridColumns }}
            >
              <div className="sticky left-0 z-10 self-stretch bg-[var(--surface-subtle)] px-2.5 py-2.5">
                任务名称与状态
              </div>
              <div className="relative h-full min-h-9" style={tickGuides}>
                {weekLabels.map((week) => {
                  const end = Math.min(week + weekStep - 1, lastWeek);
                  return (
                    <span
                      key={week}
                      className="absolute inset-y-0 flex items-center justify-center whitespace-nowrap"
                      style={{ left: weekPercent(week - 1), width: weekPercent(end - week + 1) }}
                    >
                      {end === week ? `第${week}周` : `第${week}—${end}周`}
                    </span>
                  );
                })}
              </div>
              <div className="border-l border-[var(--line)] px-2 py-2.5 text-center">开题节点</div>
            </div>

            {rows.map(({ task: s, weeks, hasProposal }, idx) => {
              const isLocked = persistedDoneIds.has(s.id);
              const timelineLabel =
                weeks &&
                (weeks.start === weeks.end
                  ? `第${weeks.start}周`
                  : `第${weeks.start}—${weeks.end}周`);
              const pillTone =
                s.status === 'done'
                  ? 'bg-[var(--green-soft)] text-[var(--green)]'
                  : s.status === 'in_progress'
                    ? 'bg-[var(--primary-soft)] text-[var(--primary-navy)]'
                    : s.status === 'refining'
                      ? 'bg-[var(--amber-soft)] text-[var(--amber)]'
                      : 'bg-[var(--teal-soft)] text-[var(--teal)]';

              return (
                <div
                  key={s.id}
                  className="grid border-b border-[var(--line)] text-[12px] last:border-b-0"
                  style={{ gridTemplateColumns: gridColumns }}
                >
                  <div className="sticky left-0 z-10 bg-white px-2.5 py-2">
                    <div className="flex items-center justify-between gap-1">
                      {isLocked ? (
                        <div className="flex min-w-0 items-center gap-1 font-semibold text-[var(--navy-dark)]">
                          <span className="truncate">{s.title}</span>
                          <Lock className="h-3 w-3 shrink-0 text-[var(--muted)]" />
                        </div>
                      ) : (
                        <input
                          aria-label={`${s.task_code} 标题`}
                          value={s.title}
                          onChange={(e) => updateRowField(s.id, { title: e.target.value })}
                          className="min-w-0 flex-1 rounded border border-transparent bg-transparent px-1 py-0.5 font-semibold text-[var(--navy-dark)] hover:border-[var(--line)] focus:border-[var(--primary-navy)] focus:bg-white focus:outline-none"
                        />
                      )}

                      <div className="flex shrink-0 items-center gap-0.5">
                        <button
                          type="button"
                          aria-label={`上移 ${s.task_code}`}
                          title="上移顺位"
                          disabled={idx === 0}
                          onClick={() => moveRow(idx, 'up')}
                          className="rounded p-0.5 text-[var(--muted)] hover:bg-[var(--surface-hover)] hover:text-[var(--primary-navy)] disabled:opacity-30"
                        >
                          <ArrowUp className="h-3.5 w-3.5" />
                        </button>
                        <button
                          type="button"
                          aria-label={`下移 ${s.task_code}`}
                          title="下移顺位"
                          disabled={idx === rows.length - 1}
                          onClick={() => moveRow(idx, 'down')}
                          className="rounded p-0.5 text-[var(--muted)] hover:bg-[var(--surface-hover)] hover:text-[var(--primary-navy)] disabled:opacity-30"
                        >
                          <ArrowDown className="h-3.5 w-3.5" />
                        </button>
                        {isLocked ? (
                          <button
                            type="button"
                            onClick={() => setUnlockDone(true)}
                            className="ml-0.5 shrink-0 rounded border border-[var(--line-strong)] bg-white px-1.5 py-0.5 text-[10.5px] font-medium text-[var(--primary-navy)] hover:bg-[var(--surface-hover)]"
                          >
                            修改
                          </button>
                        ) : (
                          <button
                            type="button"
                            aria-label={`删除 ${s.task_code}`}
                            title="删除任务并顺延后续顺位"
                            onClick={() => removeRow(s.id)}
                            className="rounded p-0.5 text-[var(--muted)] hover:bg-[var(--surface-hover)] hover:text-[var(--crimson)]"
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                          </button>
                        )}
                      </div>
                    </div>
                    {isLocked ? (
                      <div className="mt-1 space-y-0.5 text-[11px]">
                        {s.deliverable && (
                          <div className="truncate font-medium text-[var(--primary-navy)]">
                            产出：{s.deliverable}
                          </div>
                        )}
                        <p className="break-words text-[var(--ink-secondary)]">{s.progress_note}</p>
                      </div>
                    ) : (
                      <>
                        <div className="mt-1.5 flex gap-1.5">
                          <select
                            aria-label={`${s.task_code} 状态`}
                            value={s.status}
                            onChange={(e) =>
                              updateRowField(s.id, { status: e.target.value as TaskStatus })
                            }
                            className="rounded border border-[var(--line)] bg-white px-1.5 py-0.5 text-[11px]"
                          >
                            <option value="in_progress">进行中</option>
                            <option value="refining">按导师意见细化</option>
                            <option value="pending">待开展</option>
                            <option value="done">标记完成</option>
                          </select>
                          <input
                            aria-label={`${s.task_code} 周期`}
                            value={s.week_range}
                            onChange={(e) => updateRowField(s.id, { week_range: e.target.value })}
                            className="min-w-0 flex-1 rounded border border-[var(--line)] px-1.5 py-0.5 text-[11px]"
                          />
                        </div>
                        <input
                          aria-label={`${s.task_code} 交付物`}
                          value={s.deliverable}
                          onChange={(e) => updateRowField(s.id, { deliverable: e.target.value })}
                          placeholder="阶段结果/交付物…"
                          className="mt-1 w-full rounded border border-transparent px-1 py-0.5 text-[11px] font-medium text-[var(--primary-navy)] hover:border-[var(--line)] focus:border-[var(--primary-navy)] focus:outline-none"
                        />
                        <input
                          aria-label={`${s.task_code} 进展说明`}
                          value={s.progress_note}
                          onChange={(e) => updateRowField(s.id, { progress_note: e.target.value })}
                          className="mt-0.5 w-full rounded border border-transparent px-1 py-0.5 text-[11px] text-[var(--ink-secondary)] hover:border-[var(--line)] focus:border-[var(--primary-navy)] focus:outline-none"
                        />
                        {s.status === 'done' && !unlockDone && (
                          <div className="mt-0.5 text-[10.5px] text-[var(--green)]">
                            保存排期修订后将永久锁定
                          </div>
                        )}
                      </>
                    )}
                    <div className="mt-1.5 flex flex-wrap items-center gap-1 text-[10.5px]">
                      <button
                        type="button"
                        aria-label={`${s.task_code} 详情`}
                        onClick={() =>
                          setDetailStageId((prev) => (prev === s.id ? null : s.id))
                        }
                        className={`inline-flex items-center gap-1 rounded border px-2 py-0.5 font-semibold transition-colors ${
                          detailStageId === s.id
                            ? 'border-[var(--primary-navy)] bg-[var(--primary-navy)] text-white'
                            : 'border-[#93b4dc] bg-[#f4f8fe] text-[var(--primary-navy)] hover:bg-[#e8f1fd]'
                        }`}
                      >
                        详情
                        {s.deliverables && s.deliverables.length > 0 && (
                          <span
                            className={`rounded-full px-1 text-[9.5px] ${
                              detailStageId === s.id
                                ? 'bg-white/25 text-white'
                                : 'bg-[var(--teal)] text-white'
                            }`}
                          >
                            {s.deliverables.length}
                          </span>
                        )}
                      </button>
                      {(() => {
                        const rowUnreadFbs = feedbacks.filter((fb) => {
                          if (fb.status !== 'unread') return false;
                          const hay = `${fb.target_ref} ${fb.content}`.toUpperCase();
                          return Boolean(s.task_code && hay.includes(s.task_code.toUpperCase()));
                        });
                        if (rowUnreadFbs.length === 0) return null;
                        return (
                          <button
                            type="button"
                            onClick={() => setDetailStageId(s.id)}
                            className="inline-flex items-center gap-0.5 rounded border border-[#f3c693] bg-[#fff5eb] px-1.5 py-0.5 font-semibold text-[#c2410c] hover:bg-[#ffedd5]"
                          >
                            <MessageSquareWarning className="h-2.5 w-2.5" />
                            导师意见 ({rowUnreadFbs.length})
                          </button>
                        );
                      })()}
                      {s.quick_validation && (
                        <span
                          title={s.quick_validation}
                          className="inline-flex items-center gap-0.5 rounded bg-[#e6f7f4] px-1.5 py-0.5 font-medium text-[var(--teal)]"
                        >
                          <Zap className="h-2.5 w-2.5" />
                          含快检
                        </span>
                      )}
                      {s.work_milestones && s.work_milestones.length > 0 && (
                        <span className="rounded bg-[#eef4fc] px-1.5 py-0.5 font-medium text-[var(--primary-navy)]">
                          {s.work_milestones.length} 步进程
                        </span>
                      )}
                    </div>
                  </div>
                  <div className="relative min-h-12" style={tickGuides}>
                    {weeks && (
                      <div
                        role="img"
                        aria-label={`${s.task_code} ${timelineLabel}`}
                        className="absolute top-1/2 -translate-y-1/2 px-0.5"
                        style={{
                          left: weekPercent(weeks.start - 1),
                          width: weekPercent(weeks.end - weeks.start + 1),
                        }}
                      >
                        <span
                          title={s.week_range}
                          className={`block truncate rounded-[5px] px-1 py-1.5 text-center text-[11px] font-semibold ${pillTone}`}
                        >
                          {timelineLabel}
                        </span>
                      </div>
                    )}
                    {!weeks && !hasProposal && (
                      <span className="absolute left-2 top-1/2 -translate-y-1/2 text-[11px] text-[var(--muted)]">
                        周期待定
                      </span>
                    )}
                  </div>
                  <div className="flex items-center justify-center border-l border-[var(--line)]">
                    {hasProposal && (
                      <span
                        role="img"
                        aria-label={`${s.task_code} 开题节点`}
                        className={`rounded-[5px] px-2 py-1 text-[11px] font-semibold ${pillTone}`}
                      >
                        开题
                      </span>
                    )}
                  </div>
                </div>
              );
            })}
          </div>
        </div>

        <div className="mt-4 flex flex-wrap items-center justify-between gap-2 border-t border-[var(--line)] pt-3">
          <div className="flex min-w-[260px] flex-1 items-center gap-2">
            <span className="text-[12px] text-[var(--muted)]">修订说明：</span>
            <input
              value={changeSummary}
              onChange={(e) => setChangeSummary(e.target.value)}
              className="flex-1 rounded-[6px] border border-[var(--line-strong)] px-2.5 py-1 text-[12px]"
            />
          </div>
          <span className="text-[11.5px] text-[var(--muted)]">
            点击排期表各阶段左下角「详情」标签，可查看或编辑可行性快检、细致工作进程、详细内容与阶段成果文件
          </span>
        </div>
      </div>

      {/* On-demand Stage Detailed Breakdown Drawer (only shown when clicking a stage's 详情 tag) */}
      {(() => {
        const activeDetailStage = detailStageId
          ? draftStages.find((st) => st.id === detailStageId) ?? null
          : null;
        if (!activeDetailStage) return null;
        const rowLocked = persistedDoneIds.has(activeDetailStage.id);
        const isUnsavedNew = activeDetailStage.id.startsWith('draft-');
        return (
          <Sheet
            open={Boolean(activeDetailStage)}
            onOpenChange={(open) => {
              if (!open) setDetailStageId(null);
            }}
            title={`阶段排期细则 · ${activeDetailStage.title}`}
            subtitle={`${activeDetailStage.task_code} · ${activeDetailStage.week_range} · ${STATUS_LABELS[activeDetailStage.status]}`}
            widthClass="w-[600px]"
          >
            <div className="border-b border-[var(--line)] bg-[#f8fbff] px-[18px] py-2">
              <div className="flex flex-wrap items-center gap-1.5">
                <span className="text-[11px] font-semibold text-[var(--muted)]">切换阶段：</span>
                {draftStages.map((st) => (
                  <button
                    key={st.id}
                    type="button"
                    onClick={() => setDetailStageId(st.id)}
                    className={`rounded-[5px] border px-2 py-0.5 text-[11px] font-semibold transition-colors ${
                      st.id === activeDetailStage.id
                        ? 'border-[var(--primary-navy)] bg-[var(--primary-navy)] text-white'
                        : 'border-[var(--line)] bg-white text-[var(--ink-secondary)] hover:bg-[var(--surface-hover)]'
                    }`}
                  >
                    {st.task_code}
                  </button>
                ))}
              </div>
            </div>

            <div className="flex-1 space-y-3 overflow-y-auto px-[18px] py-4 text-[12px]">
              {(() => {
                const stageFeedbacks = feedbacks.filter((fb) => {
                  const hay = `${fb.target_ref} ${fb.content}`.toUpperCase();
                  return Boolean(
                    activeDetailStage.task_code &&
                      hay.includes(activeDetailStage.task_code.toUpperCase()),
                  );
                });
                if (stageFeedbacks.length === 0) return null;
                return (
                  <div className="space-y-2 rounded-[8px] border border-[#f3c693] bg-[#fffaf3] p-3 text-[11.5px]">
                    <div className="flex items-center gap-1.5 font-bold text-[#c2410c]">
                      <MessageSquareWarning className="h-3.5 w-3.5" />
                      本阶段关联导师指导意见（阅读理解后点击确认选择排期落位）
                    </div>
                    {stageFeedbacks.map((fb) => (
                      <div
                        key={fb.id}
                        className="rounded border border-[#f5dfc4] bg-white p-2.5 text-[11.5px]"
                      >
                        <div className="flex items-center justify-between gap-2">
                          <strong className="text-[var(--navy-dark)]">
                            {fb.category} · {fb.target_ref}
                          </strong>
                          <span className="text-[10.5px] text-[var(--muted)]">{fb.created_at}</span>
                        </div>
                        <p className="mt-1 leading-relaxed text-[var(--ink)]">{fb.content}</p>
                        {fb.status === 'unread' ? (
                          <div className="mt-2 flex justify-end">
                            <button
                              type="button"
                              onClick={() => openFeedbackPlacementModal(fb, activeDetailStage)}
                              className="rounded-[6px] bg-[var(--primary-navy)] px-2.5 py-1 text-[11px] font-semibold text-white hover:bg-[#163a69]"
                            >
                              已看懂 · 确认并选择排期位置
                            </button>
                          </div>
                        ) : (
                          <div className="mt-1.5 text-[10.5px] font-medium text-[var(--green)]">
                            ✓ 已确认处理 {fb.confirmed_at ? `· ${fb.confirmed_at}` : ''}
                          </div>
                        )}
                      </div>
                    ))}
                  </div>
                );
              })()}

              {activeDetailStage.planning_basis && (
                <div className="rounded-[7px] border border-[#dce6f2] bg-[#f8fbff] px-3 py-2 text-[11.5px] text-[var(--ink-secondary)]">
                  <strong className="text-[var(--primary-navy)]">🎯 科研规划承接：</strong>
                  {activeDetailStage.planning_basis}
                </div>
              )}

              {/* Quick Feasibility Validation */}
              <div className="rounded-[8px] border border-[#b7e4dc] bg-[#f3fbf9] p-3 text-[11.5px]">
                <div className="mb-1 flex items-center gap-1 font-bold text-[var(--teal)]">
                  <Zap className="h-3.5 w-3.5" />
                  快速验证可行性方法（低成本先验快检）
                </div>
                {rowLocked ? (
                  <p className="leading-relaxed text-[var(--ink)]">
                    {activeDetailStage.quick_validation || '已完成阶段可行性验证。'}
                  </p>
                ) : (
                  <textarea
                    rows={2}
                    aria-label={`${activeDetailStage.task_code} 快速验证可行性方法`}
                    value={activeDetailStage.quick_validation ?? ''}
                    onChange={(e) =>
                      updateRowField(activeDetailStage.id, { quick_validation: e.target.value })
                    }
                    placeholder="填写 1~3 天小样本/最小闭环快速验证可行性的具体方法与通过判据…"
                    className="w-full rounded border border-[#cdebe5] bg-white px-2.5 py-1.5 text-[11.5px] text-[var(--ink)] outline-none focus:border-[var(--teal)]"
                  />
                )}
              </div>

              {/* Fine-grained Work Milestones */}
              <div className="rounded-[8px] border border-[var(--line)] bg-white p-3 text-[11.5px]">
                <div className="mb-1 font-bold text-[var(--navy-dark)]">
                  📋 细致工作进程（按周/半周分步推进）
                </div>
                {rowLocked ? (
                  <ul className="space-y-1 text-[var(--ink-secondary)]">
                    {(activeDetailStage.work_milestones ?? []).map((step, sIdx) => (
                      <li key={sIdx}>
                        {sIdx + 1}. {step}
                      </li>
                    ))}
                  </ul>
                ) : (
                  <textarea
                    rows={4}
                    aria-label={`${activeDetailStage.task_code} 细致工作进程`}
                    value={(activeDetailStage.work_milestones ?? []).join('\n')}
                    onChange={(e) =>
                      updateRowField(activeDetailStage.id, {
                        work_milestones: e.target.value
                          .split('\n')
                          .map((line) => line.trim())
                          .filter(Boolean),
                      })
                    }
                    placeholder="每行一步具体工作进程（如：第1周前半：准备快检样本与评测脚本）…"
                    className="w-full rounded border border-[var(--line)] bg-[var(--surface-subtle)] px-2.5 py-1.5 text-[11.5px] text-[var(--ink-secondary)] outline-none focus:border-[var(--primary-navy)]"
                  />
                )}
              </div>

              {/* Detailed Work Content */}
              <div className="rounded-[8px] border border-[var(--line)] bg-white p-3 text-[11.5px]">
                <div className="mb-1 font-bold text-[var(--navy-dark)]">
                  🔬 详细工作内容（实验设计、控制变量与交付标准）
                </div>
                {rowLocked ? (
                  <p className="leading-relaxed text-[var(--ink-secondary)]">
                    {activeDetailStage.detailed_work || activeDetailStage.progress_note}
                  </p>
                ) : (
                  <textarea
                    rows={3}
                    aria-label={`${activeDetailStage.task_code} 详细工作内容`}
                    value={activeDetailStage.detailed_work ?? ''}
                    onChange={(e) =>
                      updateRowField(activeDetailStage.id, { detailed_work: e.target.value })
                    }
                    placeholder="填写本阶段具体实现方法、对照实验设置、评价指标与交付验收要求…"
                    className="w-full rounded border border-[var(--line)] bg-[var(--surface-subtle)] px-2.5 py-1.5 text-[11.5px] text-[var(--ink-secondary)] outline-none focus:border-[var(--primary-navy)]"
                  />
                )}
              </div>

              <AcceptanceCriteriaBox verification={activeDetailStage.verification} />

              <div className="border-t border-[var(--line)] pt-3">
                {isUnsavedNew ? (
                  <div className="text-[11.5px] text-[var(--muted)]">
                    新阶段草案：点击下方「保存排期修订」创建阶段后即可在此上传或同步实验成果文件。
                  </div>
                ) : (
                  <StageDeliverablesBox
                    projectId={projectId}
                    stageId={activeDetailStage.id}
                    taskCode={activeDetailStage.task_code}
                    deliverables={activeDetailStage.deliverables}
                    mode="student"
                    compact
                  />
                )}
              </div>
            </div>

            <div className="flex items-center justify-between gap-2 border-t border-[var(--line)] bg-[var(--surface-subtle)] px-[18px] py-3">
              <span className="text-[11px] text-[var(--muted)]">
                细则修改后点击「保存排期修订」统一落库
              </span>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => setDetailStageId(null)}
                  className="rounded-[6px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12px] font-medium hover:bg-[var(--surface-hover)]"
                >
                  收起细则
                </button>
                <button
                  type="button"
                  disabled={saveMut.isPending}
                  onClick={() => saveMut.mutate()}
                  className="inline-flex items-center gap-1 rounded-[6px] bg-[var(--primary-navy)] px-3.5 py-1.5 text-[12px] font-semibold text-white hover:bg-[#163a69] disabled:opacity-50"
                >
                  <Save className="h-3.5 w-3.5" />
                  {saveMut.isPending ? '保存中…' : '保存排期修订'}
                </button>
              </div>
            </div>
          </Sheet>
        );
      })()}

      {/* Add / Insert-Replace Task Dialog with Position Tabs */}
      <Dialog open={addOpen} onOpenChange={setAddOpen}>
        <DialogContent
          title="新增排期任务"
          description="可选择顶替任意既有阶段位置（原位置及后续任务自动下移顺延），或直接追加在末尾"
        >
          <form onSubmit={handleAddTask} className="space-y-3 text-[12.5px]">
            {draftStages.length > 0 && (
              <div className="space-y-2 rounded-[9px] border border-[#dce6f2] bg-[#f8fbff] p-3">
                <div className="flex gap-1.5 rounded-[7px] bg-[#e8eef6] p-1">
                  <button
                    type="button"
                    onClick={() => handleSelectInsertMode('replace')}
                    className={`flex-1 rounded-[5px] px-2.5 py-1.5 text-[12px] font-semibold transition-colors ${
                      insertMode === 'replace'
                        ? 'bg-white text-[var(--primary-navy)] shadow-[var(--shadow-sm)]'
                        : 'text-[var(--ink-secondary)] hover:text-[var(--navy-dark)]'
                    }`}
                  >
                    顶替指定位置（原任务自动下移）
                  </button>
                  <button
                    type="button"
                    onClick={() => handleSelectInsertMode('append')}
                    className={`flex-1 rounded-[5px] px-2.5 py-1.5 text-[12px] font-semibold transition-colors ${
                      insertMode === 'append'
                        ? 'bg-white text-[var(--primary-navy)] shadow-[var(--shadow-sm)]'
                        : 'text-[var(--ink-secondary)] hover:text-[var(--navy-dark)]'
                    }`}
                  >
                    追加到排期末尾
                  </button>
                </div>

                {insertMode === 'replace' ? (
                  <div className="space-y-1.5">
                    <span className="block text-[11.5px] font-semibold text-[var(--ink-secondary)]">
                      选择要顶替的阶段顺位（选中位置的原任务及之后任务会自动下移顺延）：
                    </span>
                    <div className="max-h-[156px] space-y-1 overflow-y-auto pr-1">
                      {draftStages.map((st, i) => {
                        const pos = i + 1;
                        const active = insertPosition === pos;
                        return (
                          <button
                            key={st.id}
                            type="button"
                            onClick={() => handleSelectInsertPosition(pos)}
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
                              原任务下移至第 {pos + 1} 顺位
                            </span>
                          </button>
                        );
                      })}
                    </div>
                  </div>
                ) : (
                  <div className="text-[11.5px] text-[var(--ink-secondary)]">
                    新任务将排在第 {draftStages.length + 1} 顺位（保持现有前 {draftStages.length}{' '}
                    项顺位不变）。
                  </div>
                )}
              </div>
            )}

            <div className="grid grid-cols-[110px_minmax(0,1fr)] gap-2.5">
              <div>
                <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                  任务编号
                </label>
                <input
                  required
                  value={newTaskCode}
                  onChange={(e) => setNewTaskCode(e.target.value)}
                  placeholder="E01"
                  className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5 font-mono"
                />
              </div>
              <div>
                <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                  任务名称
                </label>
                <input
                  required
                  value={newTitle}
                  onChange={(e) => setNewTitle(e.target.value)}
                  placeholder="例如：仿真环境搭建与基线标定实验"
                  className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
                />
              </div>
            </div>

            <label className="block">
              <span className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                周期（顶替插入后后续任务周次将按此跨度自动顺延）
              </span>
              <input
                required
                value={newWeekRange}
                onChange={(e) => setNewWeekRange(e.target.value)}
                placeholder="如 第1—2周 或 第1—3周"
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
              />
            </label>

            <div>
              <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                预期产出 / 交付物
              </label>
              <input
                value={newDeliverable}
                onChange={(e) => setNewDeliverable(e.target.value)}
                placeholder="如 基线脚本与对照指标表"
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
              />
            </div>

            <div>
              <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                ⚡ 快速验证可行性方法（选填，留空自动生成小样本快检方案）
              </label>
              <input
                value={newQuickValidation}
                onChange={(e) => setNewQuickValidation(e.target.value)}
                placeholder="如：1~2天抽取100条样本跑通脚本并验证指标方向…"
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
              />
            </div>

            <div>
              <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                🔬 详细工作内容（选填）
              </label>
              <input
                value={newDetailedWork}
                onChange={(e) => setNewDetailedWork(e.target.value)}
                placeholder="如：固定随机种子对比延迟与召回变化，输出消融对照表…"
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
              />
            </div>

            <div>
              <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                初始进展说明
              </label>
              <input
                value={newProgressNote}
                onChange={(e) => setNewProgressNote(e.target.value)}
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
              />
            </div>

            <div className="flex justify-end gap-2 pt-1">
              <button
                type="button"
                onClick={() => setAddOpen(false)}
                className="rounded-[6px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12px] font-medium hover:bg-[var(--surface-hover)]"
              >
                取消
              </button>
              <button
                type="submit"
                className="rounded-[6px] bg-[var(--primary-navy)] px-3.5 py-1.5 text-[12px] font-medium text-white hover:bg-[#163a69]"
              >
                加入草案
              </button>
            </div>
          </form>
        </DialogContent>
      </Dialog>

      {/* Integration Helper Dialog: Push/Simulate Archive Material into Schedule */}
      <Dialog open={simArchiveOpen} onOpenChange={setSimArchiveOpen}>
        <DialogContent
          title="接入 / 联调实验档案上交材料"
          description="向排期同步接口传入实验档案材料，验证自动判定阶段完成、生成结果文件进入排期并同步给导师端的完整链路"
        >
          <form onSubmit={handleSimArchiveSubmit} className="space-y-3 text-[12.5px]">
            <div className="grid grid-cols-[100px_100px_minmax(0,1fr)] gap-2.5">
              <label className="block">
                <span className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                  阶段任务号
                </span>
                <input
                  required
                  value={simExpCode}
                  onChange={(e) => setSimExpCode(e.target.value)}
                  placeholder="E03"
                  className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5 font-mono"
                />
              </label>
              <label className="block">
                <span className="mb-1 block font-semibold text-[var(--ink-secondary)]">版本号</span>
                <input
                  value={simVersionTag}
                  onChange={(e) => setSimVersionTag(e.target.value)}
                  placeholder="v1.0"
                  className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5 font-mono"
                />
              </label>
              <label className="block">
                <span className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                  实验结果标题
                </span>
                <input
                  required
                  value={simTitle}
                  onChange={(e) => setSimTitle(e.target.value)}
                  className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
                />
              </label>
            </div>

            <div className="grid grid-cols-2 gap-2.5">
              <label className="block">
                <span className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                  运行环境参数
                </span>
                <input
                  value={simEnv}
                  onChange={(e) => setSimEnv(e.target.value)}
                  className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
                />
              </label>
              <label className="block">
                <span className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                  数据集版本
                </span>
                <input
                  value={simDataset}
                  onChange={(e) => setSimDataset(e.target.value)}
                  className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
                />
              </label>
            </div>

            <div className="grid grid-cols-2 gap-2.5">
              <label className="block">
                <span className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                  核心准确率 / 主指标 (%)
                </span>
                <input
                  value={simMetricScore}
                  onChange={(e) => setSimMetricScore(e.target.value)}
                  className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5 font-mono"
                />
              </label>
              <label className="block">
                <span className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                  单次响应耗时 (ms)
                </span>
                <input
                  value={simLatency}
                  onChange={(e) => setSimLatency(e.target.value)}
                  className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5 font-mono"
                />
              </label>
            </div>

            <label className="block">
              <span className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                实验结论小结
              </span>
              <textarea
                rows={2}
                value={simSummary}
                onChange={(e) => setSimSummary(e.target.value)}
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
              />
            </label>

            <div className="flex justify-end gap-2 pt-1">
              <button
                type="button"
                onClick={() => setSimArchiveOpen(false)}
                className="rounded-[6px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12px] font-medium hover:bg-[var(--surface-hover)]"
              >
                取消
              </button>
              <button
                type="submit"
                disabled={submitSimArchiveMut.isPending}
                className="rounded-[6px] bg-[var(--teal)] px-3.5 py-1.5 text-[12px] font-semibold text-white hover:bg-[#0d635c] disabled:opacity-50"
              >
                {submitSimArchiveMut.isPending ? '读取入排期中…' : '自动判定并同步入排期'}
              </button>
            </div>
          </form>
        </DialogContent>
      </Dialog>

      <Sheet
        open={historyOpen}
        onOpenChange={setHistoryOpen}
        title="计划版本历史"
        subtitle="每次修订保存均生成不可变快照"
      >
        <div className="flex-1 space-y-3 overflow-y-auto p-4">
          {versions.map((v) => (
            <section
              key={v.id}
              aria-label={`版本 ${v.version_tag}`}
              className="rounded-[10px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3"
            >
              <div className="flex items-center justify-between">
                <div className="flex items-center gap-2">
                  <StatusTag tone="blue">{v.version_tag}</StatusTag>
                  <span className="text-[11px] text-[var(--muted)]">
                    {v.snapshot_tasks.length} 项任务
                  </span>
                </div>
                <span className="text-[11px] text-[var(--muted)]">{v.created_at}</span>
              </div>
              <div className="mt-1.5 text-[12.5px] font-medium text-[var(--navy-dark)]">
                {v.change_summary}
              </div>
              <VersionDiffSummaryBox diff={v.diff_from_previous} />
              {v.snapshot_tasks.length > 0 &&
                v.snapshot_tasks.every((task) => task.week_range === undefined) && (
                  <p className="mt-1.5 text-[11px] text-[var(--muted)]">
                    早期版本记录任务名称和状态。
                  </p>
                )}
              <ul className="mt-2 divide-y divide-[var(--line)] text-[11.5px] text-[var(--ink-secondary)]">
                {v.snapshot_tasks.map((st, index) => {
                  const details = [
                    { label: '周期', value: st.week_range },
                    { label: '交付物', value: st.deliverable },
                    { label: '进展说明', value: st.progress_note },
                  ].filter(({ value }) => value !== undefined);
                  return (
                    <li key={`${st.task_code}-${index}`} className="py-1.5">
                      <div className="flex items-start justify-between gap-2">
                        <span className="min-w-0 break-words font-medium">{st.title}</span>
                        <StatusTag
                          tone={
                            st.status === 'done'
                              ? 'green'
                              : st.status === 'in_progress'
                                ? 'blue'
                                : st.status === 'refining'
                                  ? 'amber'
                                  : 'neutral'
                          }
                        >
                          {STATUS_LABELS[st.status] || st.status}
                        </StatusTag>
                      </div>
                      {details.length > 0 && (
                        <dl className="mt-1 grid grid-cols-[4rem_minmax(0,1fr)] gap-x-2 gap-y-0.5">
                          {details.map(({ label, value }) => (
                            <div key={label} className="contents">
                              <dt className="text-[var(--muted)]">{label}</dt>
                              <dd className="break-words">{value || '—'}</dd>
                            </div>
                          ))}
                        </dl>
                      )}
                    </li>
                  );
                })}
              </ul>
            </section>
          ))}
        </div>
      </Sheet>

      {/* Student Mentor-Feedback Confirmation & Schedule Position Selector Dialog */}
      <Dialog
        open={Boolean(placingFeedback)}
        onOpenChange={(open) => {
          if (!open) setPlacingFeedback(null);
        }}
      >
        <DialogContent
          title="确认导师指导意见 · 选择在排期中的位置"
          description="请在你理解导师建议后，自主决定将该建议细化合入某个现有阶段，或插入到排期指定顺位。"
          maxWidth="max-w-[580px]"
        >
          {placingFeedback && (
            <div className="space-y-3 text-[12.5px]">
              <div className="rounded-[8px] border border-[#f3d19e] bg-[#fffaf0] p-3 text-[12px]">
                <div className="font-bold text-[var(--navy-dark)]">
                  {placingFeedback.category} · {placingFeedback.target_ref}
                </div>
                <p className="mt-1 text-[var(--ink)]">{placingFeedback.content}</p>
              </div>

              <div className="grid grid-cols-3 gap-1.5 rounded-[8px] bg-[#eaeff5] p-1">
                <button
                  type="button"
                  onClick={() => setFbPlacementMode('insert_at')}
                  className={`rounded-[6px] px-2 py-1.5 text-[11.5px] font-semibold transition-colors ${
                    fbPlacementMode === 'insert_at'
                      ? 'bg-white text-[var(--primary-navy)] shadow-[var(--shadow-sm)]'
                      : 'text-[var(--ink-secondary)]'
                  }`}
                >
                  插入排期指定位置
                </button>
                <button
                  type="button"
                  onClick={() => setFbPlacementMode('refine_stage')}
                  className={`rounded-[6px] px-2 py-1.5 text-[11.5px] font-semibold transition-colors ${
                    fbPlacementMode === 'refine_stage'
                      ? 'bg-white text-[var(--primary-navy)] shadow-[var(--shadow-sm)]'
                      : 'text-[var(--ink-secondary)]'
                  }`}
                >
                  合入并细化现有阶段
                </button>
                <button
                  type="button"
                  onClick={() => setFbPlacementMode('acknowledge_only')}
                  className={`rounded-[6px] px-2 py-1.5 text-[11.5px] font-semibold transition-colors ${
                    fbPlacementMode === 'acknowledge_only'
                      ? 'bg-white text-[var(--primary-navy)] shadow-[var(--shadow-sm)]'
                      : 'text-[var(--ink-secondary)]'
                  }`}
                >
                  仅确认已知晓
                </button>
              </div>

              {fbPlacementMode === 'insert_at' && (
                <div className="space-y-2.5 rounded-[9px] border border-[#dce6f2] bg-[#f8fbff] p-3">
                  <div>
                    <span className="mb-1 block text-[11.5px] font-semibold text-[var(--ink-secondary)]">
                      选择插入到排期中的位置（后续阶段自动顺延）：
                    </span>
                    <div className="max-h-[140px] space-y-1 overflow-y-auto pr-1">
                      {draftStages.map((st, idx) => {
                        const pos = idx + 1;
                        const active = fbInsertPos === pos;
                        return (
                          <button
                            key={st.id}
                            type="button"
                            onClick={() => setFbInsertPos(pos)}
                            className={`flex w-full items-center justify-between rounded-[6px] border px-2.5 py-1.5 text-left text-[11.5px] ${
                              active
                                ? 'border-[var(--primary-navy)] bg-[#eef5ff] font-semibold text-[var(--primary-navy)]'
                                : 'border-[var(--line)] bg-white text-[var(--ink-secondary)] hover:bg-[var(--surface-hover)]'
                            }`}
                          >
                            <span className="truncate">
                              第 {pos} 顺位（插在 {st.task_code}「{st.title.slice(0, 16)}」之前）
                            </span>
                            <span className="shrink-0 text-[10.5px] text-[var(--muted)]">
                              {st.week_range}
                            </span>
                          </button>
                        );
                      })}
                      <button
                        type="button"
                        onClick={() => setFbInsertPos(draftStages.length + 1)}
                        className={`flex w-full items-center justify-between rounded-[6px] border px-2.5 py-1.5 text-left text-[11.5px] ${
                          fbInsertPos === draftStages.length + 1
                            ? 'border-[var(--primary-navy)] bg-[#eef5ff] font-semibold text-[var(--primary-navy)]'
                            : 'border-[var(--line)] bg-white text-[var(--ink-secondary)] hover:bg-[var(--surface-hover)]'
                        }`}
                      >
                        <span>第 {draftStages.length + 1} 顺位 · 追加到排期末尾</span>
                        <span className="text-[10.5px] text-[var(--muted)]">末尾顺位</span>
                      </button>
                    </div>
                  </div>

                  <div className="grid grid-cols-2 gap-2">
                    <label className="block">
                      <span className="mb-0.5 block text-[11px] font-semibold text-[var(--ink-secondary)]">
                        跟进任务标题
                      </span>
                      <input
                        aria-label="导师建议任务标题"
                        value={fbCustomTitle}
                        onChange={(e) => setFbCustomTitle(e.target.value)}
                        className="w-full rounded border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[12px]"
                      />
                    </label>
                    <label className="block">
                      <span className="mb-0.5 block text-[11px] font-semibold text-[var(--ink-secondary)]">
                        计划周期
                      </span>
                      <input
                        aria-label="导师建议任务周期"
                        value={fbCustomWeek}
                        onChange={(e) => setFbCustomWeek(e.target.value)}
                        className="w-full rounded border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[12px]"
                      />
                    </label>
                  </div>
                  <label className="block">
                    <span className="mb-0.5 block text-[11px] font-semibold text-[var(--ink-secondary)]">
                      预期交付物
                    </span>
                    <input
                      aria-label="导师建议预期交付物"
                      value={fbCustomDeliverable}
                      onChange={(e) => setFbCustomDeliverable(e.target.value)}
                      className="w-full rounded border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[12px]"
                    />
                  </label>
                </div>
              )}

              {fbPlacementMode === 'refine_stage' && (
                <div className="space-y-2 rounded-[9px] border border-[#dce6f2] bg-[#f8fbff] p-3">
                  <label className="block">
                    <span className="mb-1 block text-[11.5px] font-semibold text-[var(--ink-secondary)]">
                      选择要吸收该导师意见的现有阶段（不会额外新建排期任务）：
                    </span>
                    <select
                      aria-label="选择吸收导师意见的阶段"
                      value={fbTargetStageId}
                      onChange={(e) => setFbTargetStageId(e.target.value)}
                      className="w-full rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1.5 text-[12px]"
                    >
                      {draftStages
                        .filter((st) => st.status !== 'done')
                        .map((st) => (
                          <option key={st.id} value={st.id}>
                            {st.task_code} · {st.title}（{st.week_range}）
                          </option>
                        ))}
                    </select>
                  </label>
                </div>
              )}

              {fbPlacementMode === 'acknowledge_only' && (
                <div className="rounded-[8px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3 text-[12px] text-[var(--ink-secondary)]">
                  仅将该条导师意见标记为「已确认阅读」，不会自动新增或改动现有排期阶段。
                </div>
              )}

              <div className="flex justify-end gap-2 pt-1">
                <button
                  type="button"
                  onClick={() => setPlacingFeedback(null)}
                  className="rounded-[6px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12px] font-medium hover:bg-[var(--surface-hover)]"
                >
                  取消
                </button>
                <button
                  type="button"
                  disabled={confirmFbPlacementMut.isPending}
                  onClick={() => confirmFbPlacementMut.mutate()}
                  className="rounded-[6px] bg-[var(--primary-navy)] px-4 py-1.5 text-[12px] font-semibold text-white hover:bg-[#163a69] disabled:opacity-50"
                >
                  {confirmFbPlacementMut.isPending ? '正在确认写入…' : '确认并应用至排期'}
                </button>
              </div>
            </div>
          )}
        </DialogContent>
      </Dialog>
    </div>
  );
}
