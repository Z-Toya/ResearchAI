import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Download,
  FilePlus2,
  Lock,
  Pencil,
  Send,
  Sparkles,
  Unlock,
} from 'lucide-react';
import { useEffect, useMemo, useState, type FormEvent } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { ApiErrorFallback } from '@/components/common/ApiErrorFallback';
import { EmptyState } from '@/components/common/EmptyState';
import { MarkdownWithCitations } from '@/components/common/MarkdownWithCitations';
import { StatusTag, type TagTone } from '@/components/common/StatusTag';
import { ReportCitationPanel } from '@/components/experiments/ReportCitationPanel';
import { Dialog, DialogContent } from '@/components/ui/Dialog';
import { InsertCitationMenu } from '@/features/experiments/report/InsertCitationMenu';
import { StageEvidencePanel } from '@/features/experiments/report/StageEvidencePanel';
import { useProjectId } from '@/hooks/useProjectId';
import { listExperiments } from '@/services/api/experiments';
import { listPapers } from '@/services/api/papers';
import { getSchedule, listStageFiles } from '@/services/api/schedule';
import {
  createReport,
  freezeReport,
  generateReport,
  listReports,
  syncReportToMentor,
  toExpectedReportDraft,
  unfreezeReport,
  updateReport,
} from '@/services/api/reports';
import {
  buildReportMarkdown,
  downloadMarkdownFile,
  extractErrorMessage,
  invalidateM4Downstream,
  m4Routes,
} from '@/services/m4CrossModule';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';
import type { PlanStageItem, StageReport, TaskStatus } from '@/types/domain';

type ReportSectionField = 'background' | 'results' | 'next_plan';

const STAGE_TONE: Record<TaskStatus, TagTone> = {
  done: 'green',
  in_progress: 'blue',
  refining: 'red',
  pending: 'amber',
};

const STATUS_LABEL: Record<TaskStatus, string> = {
  done: '已完成',
  in_progress: '进行中',
  refining: '按导师意见细化',
  pending: '待开展',
};

type DraftBaselineSnapshot = {
  id: string;
  stage_id: string;
  title: string;
  background_md: string;
  results_md: string;
  next_plan_md: string;
  bound_paper_ids: string[];
  bound_exp_versions: string[];
};

function captureDraftBaseline(report: StageReport): DraftBaselineSnapshot {
  return {
    id: report.id,
    stage_id: report.stage_id ?? '',
    title: report.title,
    background_md: report.background_md,
    results_md: report.results_md,
    next_plan_md: report.next_plan_md,
    bound_paper_ids: [...report.bound_paper_ids],
    bound_exp_versions: [...report.bound_exp_versions],
  };
}

function sameStringList(a: string[], b: string[]): boolean {
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i += 1) {
    if (a[i] !== b[i]) return false;
  }
  return true;
}

function sameBaselineContent(
  base: DraftBaselineSnapshot | null,
  report: StageReport,
): boolean {
  if (!base) return false;
  return (
    base.id === report.id &&
    base.stage_id === (report.stage_id ?? '') &&
    base.title === report.title &&
    base.background_md === report.background_md &&
    base.results_md === report.results_md &&
    base.next_plan_md === report.next_plan_md &&
    sameStringList(base.bound_paper_ids, report.bound_paper_ids) &&
    sameStringList(base.bound_exp_versions, report.bound_exp_versions)
  );
}

export function StageReportPage() {
  const projectId = useProjectId();
  const { reportId } = useParams<{ reportId?: string }>();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);

  const {
    data: reports = [],
    isLoading,
    error,
    refetch,
  } = useQuery({
    queryKey: qk.reports(projectId),
    queryFn: () => listReports(projectId),
  });

  const { data: papers = [] } = useQuery({
    queryKey: qk.papers(projectId),
    queryFn: () => listPapers(projectId),
  });

  const { data: experiments = [] } = useQuery({
    queryKey: qk.experiments(projectId),
    queryFn: () => listExperiments(projectId),
  });

  const readyPapers = useMemo(
    () => papers.filter((p) => p.parse_status === 'ready'),
    [papers],
  );

  const activeReport = useMemo(
    () => reports.find((r) => r.id === reportId) ?? reports[0],
    [reports, reportId],
  );

  // 报告所属的排期阶段决定证据区汇总哪些实验版本和归档文件。
  const { data: schedule } = useQuery({
    queryKey: qk.schedule(projectId),
    queryFn: () => getSchedule(projectId),
  });
  const stages = useMemo(() => schedule?.stages ?? [], [schedule]);
  const stage: PlanStageItem | undefined = useMemo(
    () => stages.find((s) => s.id === activeReport?.stage_id),
    [stages, activeReport?.stage_id],
  );
  const stageExps = useMemo(
    () => (stage ? experiments.filter((e) => e.exp_code.trim() === stage.task_code.trim()) : []),
    [experiments, stage],
  );
  const { data: stageFiles = [] } = useQuery({
    queryKey: qk.stageFiles(projectId, stage?.id ?? ''),
    queryFn: () => listStageFiles(projectId, stage?.id ?? ''),
    enabled: stage !== undefined,
  });


  // 编辑态草稿表单与窗口实际编辑起点的服务端草稿基准快照
  const [editing, setEditing] = useState(false);
  const [draftBase, setDraftBase] = useState<DraftBaselineSnapshot | null>(null);
  const [titleDraft, setTitleDraft] = useState('');
  const [backgroundMd, setBackgroundMd] = useState('');
  const [resultsMd, setResultsMd] = useState('');
  const [nextPlanMd, setNextPlanMd] = useState('');

  // 报告所属阶段：编辑草稿时可改；生成与手动新建弹窗各自保留一份选择
  const [stageDraft, setStageDraft] = useState('');
  const [genStageId, setGenStageId] = useState('');
  const [manualStageId, setManualStageId] = useState('');

  // 弹窗开关：按范围自动生成 / 手动新建草稿 / 提交冻结二次确认
  const [genDialogOpen, setGenDialogOpen] = useState(false);
  const [selectedPaperIds, setSelectedPaperIds] = useState<string[]>([]);
  const [selectedExpIds, setSelectedExpIds] = useState<string[]>([]);

  const [manualDialogOpen, setManualDialogOpen] = useState(false);
  const [manualTitle, setManualTitle] = useState('');
  const [manualBackground, setManualBackground] = useState('');
  const [manualResults, setManualResults] = useState('');
  const [manualNextPlan, setManualNextPlan] = useState('');

  const [submitConfirmOpen, setSubmitConfirmOpen] = useState(false);

  // 切换课题空间时立即清空编辑态、基准快照与弹窗状态，杜绝跨课题残留
  useEffect(() => {
    setEditing(false);
    setDraftBase(null);
    setTitleDraft('');
    setBackgroundMd('');
    setResultsMd('');
    setNextPlanMd('');
    setStageDraft('');
    setGenStageId('');
    setManualStageId('');
    setGenDialogOpen(false);
    setSelectedPaperIds([]);
    setSelectedExpIds([]);
    setManualDialogOpen(false);
    setSubmitConfirmOpen(false);
  }, [projectId]);

  useEffect(() => {
    if (!activeReport) {
      if (draftBase !== null) setDraftBase(null);
      setTitleDraft('');
      setBackgroundMd('');
      setResultsMd('');
      setNextPlanMd('');
      return;
    }

    if (activeReport.review_status !== 'draft') {
      setEditing(false);
      if (!sameBaselineContent(draftBase, activeReport)) {
        setDraftBase(captureDraftBaseline(activeReport));
      }
      setTitleDraft(activeReport.title);
      setBackgroundMd(activeReport.background_md);
      setResultsMd(activeReport.results_md);
      setNextPlanMd(activeReport.next_plan_md);
      return;
    }

    if (!draftBase || draftBase.id !== activeReport.id) {
      setDraftBase(captureDraftBaseline(activeReport));
      setTitleDraft(activeReport.title);
      setBackgroundMd(activeReport.background_md);
      setResultsMd(activeReport.results_md);
      setNextPlanMd(activeReport.next_plan_md);
      return;
    }

    const hasLocalChanges =
      titleDraft.trim() !== draftBase.title.trim() ||
      backgroundMd !== draftBase.background_md ||
      resultsMd !== draftBase.results_md ||
      nextPlanMd !== draftBase.next_plan_md;

    // 仅当窗口当前没有基于旧草稿产生的本地未保存修改时，才随服务端最新草稿推进基准；
    // 若用户已在旧草稿 A 上编辑了 C，则保留 C 与起点基准 A，避免静默冲掉输入或偷换基准覆盖新草稿 B。
    if (!hasLocalChanges && !sameBaselineContent(draftBase, activeReport)) {
      setDraftBase(captureDraftBaseline(activeReport));
      setTitleDraft(activeReport.title);
      setBackgroundMd(activeReport.background_md);
      setResultsMd(activeReport.results_md);
      setNextPlanMd(activeReport.next_plan_md);
    }
  }, [activeReport, draftBase, titleDraft, backgroundMd, resultsMd, nextPlanMd]);

  // 所属阶段跟随服务端报告；切换报告或保存成功后重新同步
  useEffect(() => {
    setStageDraft(activeReport?.stage_id ?? '');
  }, [activeReport?.id, activeReport?.stage_id]);

  // 生成草稿弹窗：选中阶段后，实验版本只在該阶段的记录里勾选
  const genStage = useMemo(() => stages.find((s) => s.id === genStageId), [stages, genStageId]);
  const genExperiments = useMemo(
    () => (genStage ? experiments.filter((e) => e.exp_code.trim() === genStage.task_code.trim()) : experiments),
    [experiments, genStage],
  );
  const { data: genFiles = [] } = useQuery({
    queryKey: qk.stageFiles(projectId, genStageId),
    queryFn: () => listStageFiles(projectId, genStageId),
    enabled: genStage !== undefined && genDialogOpen,
  });
  // 数据未返回时 experiments 的兜底空数组每次渲染都是新引用，因此按内容（ID 串）判断是否变化
  const genExperimentIds = genExperiments.map((e) => e.id).join(',');
  useEffect(() => {
    if (!genDialogOpen) return;
    setSelectedExpIds((prev) => (prev.join(',') === genExperimentIds ? prev : genExperimentIds ? genExperimentIds.split(',') : []));
  }, [genExperimentIds, genDialogOpen]);

  const baselineForDirty =
    draftBase && activeReport && draftBase.id === activeReport.id ? draftBase : activeReport;

  const isDirty = useMemo(() => {
    if (!activeReport || activeReport.review_status !== 'draft' || !baselineForDirty) return false;
    // 只改了所属阶段也算未保存修改：提交前必须先保存，否则冻结的仍是旧阶段
    return (
      stageDraft !== (baselineForDirty.stage_id ?? '') ||
      titleDraft.trim() !== baselineForDirty.title.trim() ||
      backgroundMd !== baselineForDirty.background_md ||
      resultsMd !== baselineForDirty.results_md ||
      nextPlanMd !== baselineForDirty.next_plan_md
    );
  }, [activeReport, baselineForDirty, stageDraft, titleDraft, backgroundMd, resultsMd, nextPlanMd]);

  const hasRemoteDrift = useMemo(() => {
    if (!activeReport || !draftBase || draftBase.id !== activeReport.id) return false;
    return (
      activeReport.title !== draftBase.title ||
      (activeReport.stage_id ?? '') !== draftBase.stage_id ||
      activeReport.background_md !== draftBase.background_md ||
      activeReport.results_md !== draftBase.results_md ||
      activeReport.next_plan_md !== draftBase.next_plan_md ||
      !sameStringList(activeReport.bound_paper_ids, draftBase.bound_paper_ids) ||
      !sameStringList(activeReport.bound_exp_versions, draftBase.bound_exp_versions)
    );
  }, [activeReport, draftBase]);

  const syncWithLatestServerDraft = () => {
    if (!activeReport) return;
    setDraftBase(captureDraftBaseline(activeReport));
    setTitleDraft(activeReport.title);
    setBackgroundMd(activeReport.background_md);
    setResultsMd(activeReport.results_md);
    setNextPlanMd(activeReport.next_plan_md);
    if (activeReport.review_status !== 'draft') {
      setEditing(false);
    }
    pushToast('已同步为服务端最新草稿内容', 'default');
  };

  const openGenerateDialog = () => {
    setSelectedPaperIds(readyPapers.map((p) => p.id));
    // 默认选中第一个还没有报告的阶段；全部写过则不绑定
    const reported = new Set(reports.map((r) => r.stage_id));
    setGenStageId(stages.find((s) => !reported.has(s.id))?.id ?? '');
    setGenDialogOpen(true);
  };

  const openManualDialog = () => {
    setManualStageId('');
    setManualTitle(`阶段研究进展报告（草稿 ${reports.length + 1}）`);
    setManualBackground('');
    setManualResults('');
    setManualNextPlan('');
    setManualDialogOpen(true);
  };

  const appendAnchor = (field: ReportSectionField, anchorText: string) => {
    const append = (prev: string) => {
      const trimmedEnd = prev.replace(/\s+$/, '');
      return trimmedEnd ? `${trimmedEnd} ${anchorText}` : anchorText;
    };
    if (field === 'background') {
      setBackgroundMd(append);
    } else if (field === 'results') {
      setResultsMd(append);
    } else {
      setNextPlanMd(append);
    }
  };

  // 手动新建时选了阶段且标题还是默认文案，就按阶段编号自动命名
  const changeManualStage = (next: string) => {
    setManualStageId(next);
    const picked = stages.find((s) => s.id === next);
    const defaultTitle = `阶段研究进展报告（草稿 ${reports.length + 1}）`;
    if (picked && (manualTitle.trim() === '' || manualTitle === defaultTitle)) {
      setManualTitle(`${picked.task_code} 阶段报告`);
    }
  };

  const generateMut = useMutation({
    mutationFn: (payload: { stage_id?: string; paper_ids?: string[]; experiment_ids?: string[] }) =>
      generateReport(projectId, payload),
    onSuccess: (created) => {
      queryClient.setQueryData<StageReport[]>(qk.reports(projectId), (old) =>
        old ? [created, ...old.filter((r) => r.id !== created.id)] : [created],
      );
      void invalidateM4Downstream(queryClient, projectId, ['reports']);
      setGenDialogOpen(false);
      setEditing(false);
      pushToast('已生成该阶段的报告草稿，正文中的引用均已核验', 'success');
      navigate(m4Routes.report(projectId, created.id));
    },
    onError: (err) => {
      pushToast(extractErrorMessage(err, '生成阶段报告草稿失败'), 'error');
    },
  });

  const createMut = useMutation({
    mutationFn: () =>
      createReport(projectId, {
        stage_id: manualStageId || undefined,
        title: manualTitle.trim(),
        background_md: manualBackground,
        results_md: manualResults,
        next_plan_md: manualNextPlan,
      }),
    onSuccess: (created) => {
      queryClient.setQueryData<StageReport[]>(qk.reports(projectId), (old) =>
        old ? [created, ...old.filter((r) => r.id !== created.id)] : [created],
      );
      void invalidateM4Downstream(queryClient, projectId, ['reports']);
      setManualDialogOpen(false);
      setEditing(true);
      pushToast('已新建阶段报告空白草稿，可直接编辑并插入证据锚点', 'success');
      navigate(m4Routes.report(projectId, created.id));
    },
    onError: (err) => {
      pushToast(extractErrorMessage(err, '新建阶段报告草稿失败'), 'error');
    },
  });

  const saveMut = useMutation({
    mutationFn: () => {
      if (!activeReport) throw new Error('未选中报告');
      const expectedSource =
        draftBase && draftBase.id === activeReport.id ? draftBase : activeReport;
      return updateReport(projectId, activeReport.id, {
        // 所属阶段只在改动时提交，避免覆盖其他窗口对草稿正文的修改
        ...(stageDraft !== (activeReport.stage_id ?? '') ? { stage_id: stageDraft } : {}),
        title: titleDraft.trim() || activeReport.title,
        background_md: backgroundMd,
        results_md: resultsMd,
        next_plan_md: nextPlanMd,
        ...toExpectedReportDraft(expectedSource),
      });
    },
    onSuccess: (saved) => {
      setDraftBase(captureDraftBaseline(saved));
      setStageDraft(saved.stage_id ?? '');
      setTitleDraft(saved.title);
      setBackgroundMd(saved.background_md);
      setResultsMd(saved.results_md);
      setNextPlanMd(saved.next_plan_md);
      setEditing(false);
      void invalidateM4Downstream(queryClient, projectId, ['reports']);
      pushToast('阶段报告草稿已保存并完成内联引文核验', 'success');
    },
    onError: (err) => {
      void invalidateM4Downstream(queryClient, projectId, ['reports']);
      pushToast(extractErrorMessage(err, '保存阶段报告草稿失败'), 'error');
    },
  });

  const freezeMut = useMutation({
    mutationFn: async (target: StageReport) => {
      const expectedSource =
        draftBase && draftBase.id === target.id ? draftBase : target;
      let baseline: Pick<
        StageReport,
        | 'stage_id'
        | 'title'
        | 'background_md'
        | 'results_md'
        | 'next_plan_md'
        | 'bound_paper_ids'
        | 'bound_exp_versions'
      > = expectedSource;
      if (isDirty && target.review_status === 'draft') {
        baseline = await updateReport(projectId, target.id, {
          ...(stageDraft !== (target.stage_id ?? '') ? { stage_id: stageDraft } : {}),
          title: titleDraft.trim() || target.title,
          background_md: backgroundMd,
          results_md: resultsMd,
          next_plan_md: nextPlanMd,
          ...toExpectedReportDraft(expectedSource),
        });
        setDraftBase(captureDraftBaseline(baseline as StageReport));
      }
      return freezeReport(projectId, target.id, toExpectedReportDraft(baseline));
    },
    onSuccess: (frozen) => {
      setDraftBase(captureDraftBaseline(frozen));
      setSubmitConfirmOpen(false);
      setEditing(false);
      void invalidateM4Downstream(queryClient, projectId, ['reports']);
      pushToast('报告内容已确认冻结（只读锁定，可随时点击「解冻报告」修改，或点击「上传至导师端」共享）', 'success');
      navigate(m4Routes.report(projectId, frozen.id));
    },
    onError: (err) => {
      setSubmitConfirmOpen(false);
      void invalidateM4Downstream(queryClient, projectId, ['reports']);
      pushToast(extractErrorMessage(err, '冻结阶段报告失败'), 'error');
    },
  });

  const unfreezeMut = useMutation({
    mutationFn: (target: StageReport) => unfreezeReport(projectId, target.id),
    onSuccess: (unfrozen) => {
      setDraftBase(captureDraftBaseline(unfrozen));
      setStageDraft(unfrozen.stage_id ?? '');
      setTitleDraft(unfrozen.title);
      setBackgroundMd(unfrozen.background_md);
      setResultsMd(unfrozen.results_md);
      setNextPlanMd(unfrozen.next_plan_md);
      setEditing(true);
      void invalidateM4Downstream(queryClient, projectId, ['reports', 'mentor']);
      pushToast('报告已解冻并进入网页直接编辑模式，修改完成后可重新确认冻结', 'success');
    },
    onError: (err) => {
      pushToast(extractErrorMessage(err, '解冻阶段报告失败'), 'error');
    },
  });

  const syncReportMut = useMutation({
    mutationFn: (target: StageReport) => syncReportToMentor(projectId, target.id),
    onSuccess: (synced) => {
      setDraftBase(captureDraftBaseline(synced));
      void invalidateM4Downstream(queryClient, projectId, ['reports', 'mentor']);
      pushToast('已将冻结阶段报告上传至导师端审阅', 'success');
    },
    onError: (err) => {
      pushToast(extractErrorMessage(err, '上传阶段报告至导师端失败'), 'error');
    },
  });

  const handleExportMarkdown = () => {
    if (!activeReport) return;
    const effectiveReport: StageReport =
      editing && !isLocked
        ? {
            ...activeReport,
            title: titleDraft.trim() || activeReport.title,
            background_md: backgroundMd,
            results_md: resultsMd,
            next_plan_md: nextPlanMd,
          }
        : activeReport;
    const md = buildReportMarkdown(effectiveReport);
    downloadMarkdownFile(`${effectiveReport.title}_${effectiveReport.id}.md`, md);
    pushToast('已导出阶段报告 Markdown 文件', 'success');
  };

  const handleManualCreateSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (!manualTitle.trim()) {
      pushToast('请输入阶段报告标题', 'warning');
      return;
    }
    createMut.mutate();
  };

  const toggleSelection = (list: string[], id: string, setter: (next: string[]) => void) => {
    if (list.includes(id)) {
      setter(list.filter((item) => item !== id));
    } else {
      setter([...list, id]);
    }
  };

  if (isLoading) {
    return <div className="py-8 text-[13px] text-[var(--muted)]">正在加载阶段报告…</div>;
  }

  if (error) {
    return (
      <ApiErrorFallback
        error={error}
        fallbackMessage="加载阶段报告失败"
        onRetry={() => void refetch()}
      />
    );
  }

  const isLocked = activeReport ? activeReport.review_status !== 'draft' : false;

  const SECTION_DEFS: Array<{ field: ReportSectionField; label: string; hint: string }> = [
    { field: 'background', label: '1. 研究背景与问题界定', hint: '本阶段要解决的问题、依据的文献结论' },
    { field: 'results', label: '2. 实验设置与阶段结果', hint: '对照组、指标与结论；下方「本阶段证据」可直接引用' },
    { field: 'next_plan', label: '3. 下一步实验计划', hint: '待验证的问题与下一步安排' },
  ];
  const SECTION_VALUE: Record<ReportSectionField, string> = {
    background: backgroundMd,
    results: resultsMd,
    next_plan: nextPlanMd,
  };

  const citationSources = { papers: readyPapers, experiments, files: stageFiles };
  const insertTo = (field: ReportSectionField, anchorText: string) => appendAnchor(field, anchorText);

  const stageSelector = (value: string, onChange: (next: string) => void, label: string) => (
    <select
      value={value}
      onChange={(e) => onChange(e.target.value)}
      aria-label={label}
      className="max-w-[260px] rounded-[6px] border border-[var(--line-strong)] bg-white px-2 py-1 text-[12px]"
    >
      <option value="">不绑定阶段</option>
      {(schedule?.stages ?? []).map((s) => (
        <option key={s.id} value={s.id}>
          {s.task_code} · {s.title.replace(`${s.task_code} `, '')}（{s.week_range}）
        </option>
      ))}
    </select>
  );

  return (
    <div className="space-y-3.5">
      {/* 顶部多报告切换与常驻新建工具栏 */}
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-[12px] border border-[var(--line)] bg-white px-4 py-3 shadow-[var(--shadow-sm)]">
        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-1.5">
          <span className="mr-1 text-[12px] font-semibold text-[var(--muted)]">报告版本：</span>
          {reports.length === 0 ? (
            <span className="text-[12px] text-[var(--muted)]">尚未创建阶段报告</span>
          ) : (
            reports.map((rep, idx) => {
              const selected = activeReport?.id === rep.id;
              const locked = rep.review_status !== 'draft';
              const repStage = (schedule?.stages ?? []).find((s) => s.id === rep.stage_id);
              return (
                <button
                  key={rep.id}
                  type="button"
                  onClick={() => {
                    setEditing(false);
                    navigate(m4Routes.report(projectId, rep.id));
                  }}
                  className={`inline-flex max-w-[280px] items-center gap-1.5 rounded-[8px] border px-2.5 py-1.5 text-[12px] transition ${
                    selected
                      ? 'border-[#93b4dc] bg-[#f0f6ff] font-semibold text-[var(--navy-dark)]'
                      : 'border-[var(--line)] bg-[var(--surface-subtle)] text-[var(--ink-secondary)] hover:border-[#cbd5e1]'
                  }`}
                >
                  {repStage && <span className="font-mono text-[11px] text-[var(--primary-navy)]">{repStage.task_code}</span>}
                  <span className="truncate">{rep.title || `报告 #${idx + 1}`}</span>
                  <span
                    className={`inline-flex shrink-0 items-center gap-0.5 rounded px-1.5 py-0.5 text-[10.5px] font-medium ${
                      locked ? 'bg-[var(--green-soft)] text-[var(--green)]' : 'bg-[var(--amber-soft)] text-[var(--amber)]'
                    }`}
                  >
                    {locked && <Lock className="h-2.5 w-2.5" />}
                    {locked ? '已冻结' : '草稿'}
                  </span>
                </button>
              );
            })
          )}
        </div>

        <div className="flex shrink-0 items-center gap-2">
          <button
            type="button"
            onClick={openManualDialog}
            className="inline-flex items-center gap-1 rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12px] font-medium text-[var(--navy-dark)] hover:bg-[var(--surface-hover)]"
          >
            <FilePlus2 className="h-3.5 w-3.5" />
            手动新建草稿
          </button>
          <button
            type="button"
            onClick={openGenerateDialog}
            className="inline-flex items-center gap-1 rounded-[7px] bg-[var(--primary-navy)] px-3 py-1.5 text-[12px] font-medium text-white hover:bg-[#163a69]"
          >
            <Sparkles className="h-3.5 w-3.5" />
            生成新草稿
          </button>
        </div>
      </div>

      {!activeReport ? (
        <EmptyState
          title="当前课题暂无阶段报告"
          description="选择一个排期阶段，勾选该阶段的文献、实验版本与归档文件即可生成报告草稿，也可以手动创建空白草稿。"
          action={
            <div className="flex items-center justify-center gap-2.5">
              <button
                type="button"
                onClick={openManualDialog}
                className="rounded-[7px] border border-[var(--line-strong)] bg-white px-4 py-2 text-[12.5px] font-medium text-[var(--navy-dark)]"
              >
                手动新建草稿
              </button>
              <button
                type="button"
                onClick={openGenerateDialog}
                className="rounded-[7px] bg-[var(--primary-navy)] px-4 py-2 text-[12.5px] font-medium text-white"
              >
                按阶段生成草稿
              </button>
            </div>
          }
        />
      ) : (
        <div className="grid grid-cols-[minmax(0,1.75fr)_minmax(300px,1fr)] items-start gap-4">
          <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
            <div className="mb-3 flex flex-wrap items-start justify-between gap-3">
              <div className="min-w-0 flex-1">
                {editing && !isLocked ? (
                  <div className="space-y-2">
                    <div>
                      <label className="mb-1 block text-[11.5px] font-semibold text-[var(--muted)]">报告标题</label>
                      <input
                        value={titleDraft}
                        onChange={(e) => setTitleDraft(e.target.value)}
                        aria-label="报告标题"
                        className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 text-[15px] font-bold text-[var(--navy-dark)]"
                      />
                    </div>
                    <div className="flex flex-wrap items-center gap-2 text-[12px]">
                      <span className="text-[var(--muted)]">所属阶段</span>
                      {stageSelector(stageDraft, setStageDraft, '报告所属阶段')}
                      <span className="text-[11.5px] text-[var(--muted)]">绑定后自动汇总该阶段的实验与归档文件</span>
                    </div>
                  </div>
                ) : (
                  <>
                    <h2 className="text-[17px] font-bold text-[var(--navy-dark)]">{activeReport.title}</h2>
                    <div className="mt-1 flex flex-wrap items-center gap-2 text-[12px] text-[var(--muted)]">
                      <span>点击正文中的引用可回到论文原页、实验版本或阶段文件</span>
                      {stage ? (
                        <>
                          <StatusTag tone={STAGE_TONE[stage.status]}>
                            {stage.task_code} · {stage.week_range}
                          </StatusTag>
                          <span>状态：{STATUS_LABEL[stage.status]}</span>
                          <span>预期交付：{stage.deliverable || '暂未填写'}</span>
                        </>
                      ) : activeReport.stage_id ? (
                        <StatusTag tone="red">所属阶段已从排期中移除</StatusTag>
                      ) : (
                        <span>未绑定阶段</span>
                      )}
                    </div>
                  </>
                )}
              </div>

              <div className="flex flex-wrap items-center gap-2">
                {hasRemoteDrift && !isLocked && (
                  <button
                    type="button"
                    onClick={syncWithLatestServerDraft}
                    className="inline-flex items-center gap-1 rounded-full border border-[#f5c2c7] bg-[#fff5f5] px-2.5 py-0.5 text-[11px] font-medium text-[#c92a2a] hover:bg-[#ffe3e3]"
                  >
                    检测到远端新版本 · 点击同步最新草稿
                  </button>
                )}

                {editing && isDirty && (
                  <span className="inline-flex items-center gap-1 rounded-full bg-[var(--amber-soft)] px-2.5 py-0.5 text-[11px] font-medium text-[var(--amber)]">
                    ● 有未保存修改
                  </span>
                )}

                <button
                  type="button"
                  onClick={handleExportMarkdown}
                  className="inline-flex items-center gap-1 rounded-[7px] border border-[var(--line-strong)] bg-white px-2.5 py-1.5 text-[12px] font-medium text-[var(--ink-secondary)] hover:bg-[var(--surface-hover)] hover:text-[var(--navy-dark)]"
                >
                  <Download className="h-3.5 w-3.5" />
                  导出 Markdown
                </button>

                {!isLocked && (
                  <>
                    <button
                      type="button"
                      onClick={() => setEditing((v) => !v)}
                      className="inline-flex items-center gap-1 rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12px] font-medium hover:bg-[var(--surface-hover)]"
                    >
                      <Pencil className="h-3.5 w-3.5" />
                      {editing ? '完成编辑' : '编辑草稿'}
                    </button>
                    {editing && (
                      <button
                        type="button"
                        disabled={saveMut.isPending}
                        onClick={() => saveMut.mutate()}
                        className="rounded-[7px] border border-[#c9dbf3] bg-[var(--primary-soft)] px-3 py-1.5 text-[12px] font-medium text-[var(--primary-navy)] hover:bg-[#dce8f8]"
                      >
                        {saveMut.isPending ? '保存中…' : '保存草稿'}
                      </button>
                    )}
                    <button
                      type="button"
                      disabled={freezeMut.isPending}
                      onClick={() => setSubmitConfirmOpen(true)}
                      className="inline-flex items-center gap-1 rounded-[7px] bg-[var(--primary-navy)] px-3.5 py-1.5 text-[12.5px] font-medium text-white hover:bg-[#163a69]"
                    >
                      <Lock className="h-3.5 w-3.5" />
                      内容确认冻结报告
                    </button>
                  </>
                )}

                {isLocked && (
                  <>
                    <StatusTag tone="green">
                      <Lock className="h-3 w-3" />
                      已确认冻结（只读）
                    </StatusTag>
                    <button
                      type="button"
                      disabled={unfreezeMut.isPending}
                      onClick={() => unfreezeMut.mutate(activeReport)}
                      className="inline-flex items-center gap-1 rounded-[7px] border border-[#f3d19e] bg-[var(--amber-soft)] px-3 py-1.5 text-[12px] font-medium text-[var(--amber)] hover:brightness-95"
                    >
                      <Unlock className="h-3.5 w-3.5" />
                      {unfreezeMut.isPending ? '解冻中…' : '解冻报告'}
                    </button>
                    {activeReport.synced_to_mentor || activeReport.review_status === 'submitted' || activeReport.review_status === 'reviewed' ? (
                      <StatusTag tone="blue">已上传导师端</StatusTag>
                    ) : (
                      <button
                        type="button"
                        disabled={syncReportMut.isPending}
                        onClick={() => syncReportMut.mutate(activeReport)}
                        className="inline-flex items-center gap-1 rounded-[7px] bg-[var(--teal)] px-3 py-1.5 text-[12px] font-medium text-white hover:brightness-95"
                      >
                        <Send className="h-3.5 w-3.5" />
                        {syncReportMut.isPending ? '上传中…' : '上传至导师端'}
                      </button>
                    )}
                  </>
                )}
              </div>
            </div>

            <div className="my-3 h-px bg-[var(--line)]" />

            {editing && !isLocked ? (
              <div className="space-y-5">
                {SECTION_DEFS.map(({ field, label, hint }) => (
                  <section key={field} aria-label={label}>
                    <div className="mb-1.5 flex flex-wrap items-baseline justify-between gap-2">
                      <label htmlFor={`report-${field}`} className="text-[12.5px] font-bold text-[var(--navy-dark)]">
                        {label}
                      </label>
                      <span className="text-[11px] text-[var(--muted)]">{hint}</span>
                    </div>
                    <div className="grid gap-3 lg:grid-cols-2">
                      <div>
                        <textarea
                          id={`report-${field}`}
                          rows={5}
                          value={SECTION_VALUE[field]}
                          onChange={(e) => {
                            if (field === 'background') setBackgroundMd(e.target.value);
                            else if (field === 'results') setResultsMd(e.target.value);
                            else setNextPlanMd(e.target.value);
                          }}
                          className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-2 font-mono text-[12px] leading-[1.65]"
                        />
                        <div className="mt-1.5 flex flex-wrap items-center gap-2">
                          <InsertCitationMenu
                            {...citationSources}
                            sectionLabel={label}
                            onInsert={(text) => insertTo(field, text)}
                          />
                          <span className="text-[11px] text-[var(--muted)]">引用会追加到本节末尾，保存时自动核验</span>
                        </div>
                      </div>
                      <div className="rounded-[7px] border border-[var(--line)] bg-[var(--surface-subtle)] px-3.5 py-2.5">
                        <div className="mb-1 text-[11px] font-semibold uppercase tracking-wide text-[var(--muted)]">实时预览</div>
                        {SECTION_VALUE[field].trim() ? (
                          <MarkdownWithCitations
                            text={SECTION_VALUE[field]}
                            projectId={projectId}
                            citations={activeReport.citations}
                          />
                        ) : (
                          <p className="text-[12px] text-[var(--muted)]">开始输入后这里会显示排版效果。</p>
                        )}
                      </div>
                    </div>
                    {field === 'results' && (
                      <StageEvidencePanel
                        projectId={projectId}
                        stageId={stage?.id ?? ''}
                        experiments={stageExps}
                        files={stageFiles}
                        onCite={(text) => insertTo('results', text)}
                      />
                    )}
                  </section>
                ))}
              </div>
            ) : (
              <div className="space-y-5 leading-[1.8]">
                {!isLocked && (
                  <div className="flex items-center justify-between rounded-[8px] border border-[#dce6f2] bg-[#f8fbff] px-3 py-2 text-[12px] text-[var(--ink-secondary)]">
                    <span>当前为草稿状态，无需下载 Markdown，可直接在网页端修改标题与各章节文字内容。</span>
                    <button
                      type="button"
                      onClick={() => setEditing(true)}
                      className="inline-flex items-center gap-1 font-semibold text-[var(--primary-navy)] hover:underline"
                    >
                      <Pencil className="h-3.5 w-3.5" />
                      点击直接在网页修改文字
                    </button>
                  </div>
                )}
                {SECTION_DEFS.map(({ field, label }) => (
                  <section key={field} aria-label={label}>
                    <div className="mb-1 flex items-center justify-between gap-2">
                      <h4 className="font-bold text-[var(--navy-dark)]">{label}</h4>
                      {!isLocked && (
                        <button
                          type="button"
                          onClick={() => setEditing(true)}
                          className="text-[11px] font-medium text-[var(--primary-navy)] hover:underline"
                        >
                          直接修改本节文字
                        </button>
                      )}
                    </div>
                    {SECTION_VALUE[field] ? (
                      <MarkdownWithCitations
                        text={SECTION_VALUE[field]}
                        projectId={projectId}
                        citations={activeReport.citations}
                      />
                    ) : (
                      <span className="text-[12.5px] text-[var(--muted)]">（本节暂无内容）</span>
                    )}
                    {field === 'results' && (
                      <div className="mt-3">
                        <StageEvidencePanel
                          projectId={projectId}
                          stageId={stage?.id ?? ''}
                          experiments={stageExps}
                          files={stageFiles}
                        />
                      </div>
                    )}
                  </section>
                ))}
              </div>
            )}
          </div>

          <ReportCitationPanel report={activeReport} />
        </div>
      )}

      {/* 弹窗 1：按阶段勾选证据范围生成新草稿 */}
      <Dialog open={genDialogOpen} onOpenChange={setGenDialogOpen}>
        <DialogContent
          title="按阶段生成报告草稿"
          description="草稿只依据勾选的文献、实验版本和该阶段归档的文件撰写，每一处数据都带可核验的引用"
          maxWidth="max-w-xl"
        >
          <div className="max-h-[70vh] space-y-3.5 overflow-y-auto pr-1 text-[12.5px]">
            <div>
              <div className="mb-1.5 font-semibold text-[var(--ink-secondary)]">报告所属阶段</div>
              {stageSelector(genStageId, setGenStageId, '生成草稿的阶段')}
              <p className="mt-1 text-[11.5px] text-[var(--muted)]">
                {genStageId
                  ? '实验版本默认只勾选该阶段的记录；标题和背景会带上阶段信息。'
                  : '不绑定阶段时，会汇总课题内全部实验版本。'}
              </p>
            </div>

            <div>
              <div className="mb-1.5 flex items-center justify-between">
                <span className="font-semibold text-[var(--ink-secondary)]">
                  纳入文献范围（已选 {selectedPaperIds.length} / {readyPapers.length} 篇就绪文献）
                </span>
                <button
                  type="button"
                  onClick={() =>
                    setSelectedPaperIds(selectedPaperIds.length === readyPapers.length ? [] : readyPapers.map((p) => p.id))
                  }
                  className="text-[11.5px] text-[var(--primary-navy)] hover:underline"
                >
                  {selectedPaperIds.length === readyPapers.length ? '清空选择' : '全选就绪文献'}
                </button>
              </div>
              {readyPapers.length === 0 ? (
                <div className="rounded-[7px] border border-dashed border-[var(--line-strong)] p-2.5 text-[12px] text-[var(--muted)]">
                  当前课题暂无解析就绪（ready）的文献
                </div>
              ) : (
                <div className="max-h-[150px] space-y-1.5 overflow-y-auto rounded-[8px] border border-[var(--line)] bg-[var(--surface-subtle)] p-2.5">
                  {readyPapers.map((p) => (
                    <label key={p.id} className="flex cursor-pointer items-start gap-2 rounded-[6px] bg-white px-2.5 py-1.5 text-[12px]">
                      <input
                        type="checkbox"
                        checked={selectedPaperIds.includes(p.id)}
                        onChange={() => toggleSelection(selectedPaperIds, p.id, setSelectedPaperIds)}
                        className="mt-0.5"
                      />
                      <span>
                        <strong>{p.code}</strong> · {p.title}
                      </span>
                    </label>
                  ))}
                </div>
              )}
            </div>

            <div>
              <div className="mb-1.5 flex items-center justify-between">
                <span className="font-semibold text-[var(--ink-secondary)]">
                  纳入实验版本（已选 {selectedExpIds.length} / {genExperiments.length} 个版本）
                </span>
                <button
                  type="button"
                  onClick={() =>
                    setSelectedExpIds(selectedExpIds.length === genExperiments.length ? [] : genExperiments.map((e) => e.id))
                  }
                  className="text-[11.5px] text-[var(--primary-navy)] hover:underline"
                >
                  {selectedExpIds.length === genExperiments.length ? '清空选择' : '全选实验版本'}
                </button>
              </div>
              {genExperiments.length === 0 ? (
                <div className="rounded-[7px] border border-dashed border-[var(--line-strong)] p-2.5 text-[12px] text-[var(--muted)]">
                  {genStageId ? '该阶段还没有实验记录' : '当前课题暂无归档实验版本'}
                </div>
              ) : (
                <div className="max-h-[150px] space-y-1.5 overflow-y-auto rounded-[8px] border border-[var(--line)] bg-[var(--surface-subtle)] p-2.5">
                  {genExperiments.map((e) => (
                    <label key={e.id} className="flex cursor-pointer items-start gap-2 rounded-[6px] bg-white px-2.5 py-1.5 text-[12px]">
                      <input
                        type="checkbox"
                        checked={selectedExpIds.includes(e.id)}
                        onChange={() => toggleSelection(selectedExpIds, e.id, setSelectedExpIds)}
                        className="mt-0.5"
                      />
                      <span>
                        <strong>
                          {e.exp_code} {e.version_tag}
                        </strong>{' '}
                        · {e.title}
                      </span>
                    </label>
                  ))}
                </div>
              )}
              {genStageId && (
                <p className="mt-1 text-[11.5px] text-[var(--muted)]">
                  该阶段已归档 {genFiles.length} 个成果文件{genFiles.length > 0 ? '，会在草稿中一并列出并附引用' : ''}
                </p>
              )}
            </div>

            <div className="flex justify-end gap-2 pt-2">
              <button
                type="button"
                onClick={() => setGenDialogOpen(false)}
                className="rounded-[7px] border border-[var(--line-strong)] bg-white px-3.5 py-1.5 text-[12.5px]"
              >
                取消
              </button>
              <button
                type="button"
                disabled={generateMut.isPending}
                onClick={() =>
                  generateMut.mutate({
                    stage_id: genStageId || undefined,
                    paper_ids: selectedPaperIds,
                    experiment_ids: selectedExpIds,
                  })
                }
                className="rounded-[7px] bg-[var(--primary-navy)] px-4 py-1.5 text-[12.5px] font-medium text-white hover:bg-[#163a69]"
              >
                {generateMut.isPending ? '生成中…' : '立即生成草稿'}
              </button>
            </div>
          </div>
        </DialogContent>
      </Dialog>

      {/* 弹窗 2：手动新建空白草稿 */}
      <Dialog open={manualDialogOpen} onOpenChange={setManualDialogOpen}>
        <DialogContent
          title="手动新建阶段报告草稿"
          description="选择所属阶段后可直接引用该阶段的实验版本和归档文件；各节内容也可以创建后再写"
          maxWidth="max-w-lg"
        >
          <form onSubmit={handleManualCreateSubmit} className="space-y-3 text-[12.5px]">
            <div>
              <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">所属阶段（可选）</label>
              {stageSelector(manualStageId, changeManualStage, '手动新建草稿的阶段')}
            </div>
            <div>
              <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">报告标题</label>
              <input
                value={manualTitle}
                onChange={(e) => setManualTitle(e.target.value)}
                placeholder="输入阶段报告标题"
                aria-label="手动新建草稿的标题"
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
              />
            </div>
            <div>
              <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">研究背景与问题界定（可选初稿）</label>
              <textarea
                rows={2}
                value={manualBackground}
                onChange={(e) => setManualBackground(e.target.value)}
                aria-label="研究背景初稿"
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
              />
            </div>
            <div>
              <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">实验设置与阶段结果（可选初稿）</label>
              <textarea
                rows={2}
                value={manualResults}
                onChange={(e) => setManualResults(e.target.value)}
                aria-label="阶段结果初稿"
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
              />
            </div>
            <div>
              <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">下一步实验计划（可选初稿）</label>
              <textarea
                rows={2}
                value={manualNextPlan}
                onChange={(e) => setManualNextPlan(e.target.value)}
                aria-label="下一步计划初稿"
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
              />
            </div>
            <div className="flex justify-end gap-2 pt-1">
              <button
                type="button"
                onClick={() => setManualDialogOpen(false)}
                className="rounded-[7px] border border-[var(--line-strong)] bg-white px-3.5 py-1.5"
              >
                取消
              </button>
              <button
                type="submit"
                disabled={createMut.isPending}
                className="rounded-[7px] bg-[var(--primary-navy)] px-4 py-1.5 font-medium text-white hover:bg-[#163a69]"
              >
                {createMut.isPending ? '创建中…' : '创建并进入编辑'}
              </button>
            </div>
          </form>
        </DialogContent>
      </Dialog>

      {/* 弹窗 3：防误触确认冻结二次确认 */}
      <Dialog open={submitConfirmOpen} onOpenChange={setSubmitConfirmOpen}>
        <DialogContent title="确认报告内容并冻结锁定？" description="冻结后正文锁定不可编辑；如需修改可点击「解冻报告」，如需分享给导师请点击「上传至导师端」">
          <div className="space-y-3 text-[12.5px] leading-[1.65] text-[var(--ink-secondary)]">
            <div className="space-y-1.5 rounded-[8px] border border-[var(--line)] bg-[var(--surface-subtle)] px-3.5 py-2.5">
              <div>
                1. 确认冻结后，本份报告《<strong>{titleDraft || activeReport?.title}</strong>
                》的正文及关联文献、实验版本、阶段文件将进入<strong>只读冻结状态</strong>，防止误触篡改。
              </div>
              <div>
                2. 冻结报告<strong>不会自动上传到导师端</strong>
                ；确认无误后，您可单独点击「上传至导师端」或在右上角「同步进展至导师端」中勾选上传。
              </div>
              <div>3. 后续如需补充或修订报告文字，随时点击<strong>「解冻报告」</strong>即可直接在网页端修改。</div>
            </div>

            {isDirty && (
              <div className="rounded-[8px] border border-[#f3d19e] bg-[var(--amber-soft)] px-3.5 py-2 text-[12px] text-[var(--amber)]">
                检测到当前草稿有未保存的编辑改动：确认冻结时将<strong>先自动保存最新修改</strong>
                ，再执行冻结锁定，不会丢失您刚输入的内容。
              </div>
            )}

            <div className="flex justify-end gap-2 pt-1">
              <button
                type="button"
                onClick={() => setSubmitConfirmOpen(false)}
                className="rounded-[7px] border border-[var(--line-strong)] bg-white px-3.5 py-1.5 text-[12.5px]"
              >
                返回检查
              </button>
              <button
                type="button"
                disabled={freezeMut.isPending || !activeReport}
                onClick={() => {
                  if (activeReport) {
                    freezeMut.mutate(activeReport);
                  }
                }}
                className="rounded-[7px] bg-[var(--primary-navy)] px-4 py-1.5 text-[12.5px] font-medium text-white hover:bg-[#163a69]"
              >
                {freezeMut.isPending ? '保存并冻结中…' : isDirty ? '自动保存并确认冻结' : '确认冻结报告'}
              </button>
            </div>
          </div>
        </DialogContent>
      </Dialog>
    </div>
  );
}
