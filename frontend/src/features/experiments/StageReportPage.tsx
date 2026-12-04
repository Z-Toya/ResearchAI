import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  BookOpen,
  Download,
  FilePlus2,
  FlaskConical,
  Lock,
  Sparkles,
} from 'lucide-react';
import { useEffect, useMemo, useState, type FormEvent } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { ApiErrorFallback } from '@/components/common/ApiErrorFallback';
import { EmptyState } from '@/components/common/EmptyState';
import { MarkdownWithCitations } from '@/components/common/MarkdownWithCitations';
import { StatusTag } from '@/components/common/StatusTag';
import { ReportCitationPanel } from '@/components/experiments/ReportCitationPanel';
import { Dialog, DialogContent } from '@/components/ui/Dialog';
import { useProjectId } from '@/hooks/useProjectId';
import { listExperiments } from '@/services/api/experiments';
import { listPapers } from '@/services/api/papers';
import {
  createReport,
  generateReport,
  listReports,
  submitReport,
  toExpectedReportDraft,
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
import type { StageReport } from '@/types/domain';

type ReportSectionField = 'background' | 'results' | 'next_plan';

type DraftBaselineSnapshot = {
  id: string;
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

  // 编辑态草稿表单与窗口实际编辑起点的服务端草稿基准快照
  const [editing, setEditing] = useState(false);
  const [draftBase, setDraftBase] = useState<DraftBaselineSnapshot | null>(null);
  const [titleDraft, setTitleDraft] = useState('');
  const [backgroundMd, setBackgroundMd] = useState('');
  const [resultsMd, setResultsMd] = useState('');
  const [nextPlanMd, setNextPlanMd] = useState('');
  const [activeField, setActiveField] = useState<ReportSectionField>('background');

  // 快捷插入引用锚点选择器
  const [anchorPaperId, setAnchorPaperId] = useState('');
  const [anchorPageNo, setAnchorPageNo] = useState('1');
  const [anchorExpId, setAnchorExpId] = useState('');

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

  // 切换课题空间时立即清空编辑态、基准快照、锚点选择与弹窗状态，杜绝跨课题残留
  useEffect(() => {
    setEditing(false);
    setDraftBase(null);
    setTitleDraft('');
    setBackgroundMd('');
    setResultsMd('');
    setNextPlanMd('');
    setActiveField('background');
    setAnchorPaperId('');
    setAnchorPageNo('1');
    setAnchorExpId('');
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

  useEffect(() => {
    if (readyPapers.length === 0) {
      if (anchorPaperId !== '') setAnchorPaperId('');
      return;
    }
    if (!readyPapers.some((p) => p.id === anchorPaperId)) {
      setAnchorPaperId(readyPapers[0]!.id);
    }
  }, [anchorPaperId, readyPapers]);

  useEffect(() => {
    if (experiments.length === 0) {
      if (anchorExpId !== '') setAnchorExpId('');
      return;
    }
    if (!experiments.some((e) => e.id === anchorExpId)) {
      setAnchorExpId(experiments[experiments.length - 1]!.id);
    }
  }, [anchorExpId, experiments]);

  const baselineForDirty =
    draftBase && activeReport && draftBase.id === activeReport.id ? draftBase : activeReport;

  const isDirty = useMemo(() => {
    if (!activeReport || activeReport.review_status !== 'draft' || !baselineForDirty) return false;
    return (
      titleDraft.trim() !== baselineForDirty.title.trim() ||
      backgroundMd !== baselineForDirty.background_md ||
      resultsMd !== baselineForDirty.results_md ||
      nextPlanMd !== baselineForDirty.next_plan_md
    );
  }, [activeReport, baselineForDirty, titleDraft, backgroundMd, resultsMd, nextPlanMd]);

  const hasRemoteDrift = useMemo(() => {
    if (!activeReport || !draftBase || draftBase.id !== activeReport.id) return false;
    return (
      activeReport.title !== draftBase.title ||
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
    setSelectedExpIds(experiments.map((e) => e.id));
    setGenDialogOpen(true);
  };

  const openManualDialog = () => {
    setManualTitle(`阶段研究进展报告（草稿 ${reports.length + 1}）`);
    setManualBackground('');
    setManualResults('');
    setManualNextPlan('');
    setManualDialogOpen(true);
  };

  const appendAnchorToActiveField = (anchorText: string) => {
    const append = (prev: string) => {
      const trimmedEnd = prev.replace(/\s+$/, '');
      return trimmedEnd ? `${trimmedEnd} ${anchorText}` : anchorText;
    };
    if (activeField === 'background') {
      setBackgroundMd(append);
    } else if (activeField === 'results') {
      setResultsMd(append);
    } else {
      setNextPlanMd(append);
    }
  };

  const handleInsertPaperAnchor = () => {
    const paper = readyPapers.find((p) => p.id === anchorPaperId);
    if (!paper) {
      pushToast('当前课题暂无已解析就绪的文献可供引用', 'warning');
      return;
    }
    const page = Math.max(1, Math.floor(Number(anchorPageNo) || 1));
    if (paper.page_count && page > paper.page_count) {
      pushToast(`页码 ${page} 超出 ${paper.code} 总页数（共 ${paper.page_count} 页）`, 'warning');
      return;
    }
    appendAnchorToActiveField(`[[paper:${paper.id}:${page}|${paper.code} p.${page}]]`);
    pushToast(`已向当前段落插入引用 ${paper.code} p.${page}`, 'default');
  };

  const handleInsertExpAnchor = () => {
    const exp = experiments.find((e) => e.id === anchorExpId);
    if (!exp) {
      pushToast('当前课题暂无实验版本可供引用', 'warning');
      return;
    }
    appendAnchorToActiveField(
      `[[exp:${exp.id}:${exp.version_tag}|实验 ${exp.exp_code} ${exp.version_tag}]]`,
    );
    pushToast(`已向当前段落插入引用 实验 ${exp.exp_code} ${exp.version_tag}`, 'default');
  };

  const generateMut = useMutation({
    mutationFn: (payload: { paper_ids?: string[]; experiment_ids?: string[] }) =>
      generateReport(projectId, payload),
    onSuccess: (created) => {
      queryClient.setQueryData<StageReport[]>(qk.reports(projectId), (old) =>
        old ? [created, ...old.filter((r) => r.id !== created.id)] : [created],
      );
      void invalidateM4Downstream(queryClient, projectId, ['reports']);
      setGenDialogOpen(false);
      setEditing(false);
      pushToast('已基于勾选范围生成新的阶段报告草稿', 'success');
      navigate(m4Routes.report(projectId, created.id));
    },
    onError: (err) => {
      pushToast(extractErrorMessage(err, '生成阶段报告草稿失败'), 'error');
    },
  });

  const createMut = useMutation({
    mutationFn: () =>
      createReport(projectId, {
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
        title: titleDraft.trim() || activeReport.title,
        background_md: backgroundMd,
        results_md: resultsMd,
        next_plan_md: nextPlanMd,
        ...toExpectedReportDraft(expectedSource),
      });
    },
    onSuccess: (saved) => {
      setDraftBase(captureDraftBaseline(saved));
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

  const submitMut = useMutation({
    mutationFn: async (target: StageReport) => {
      const expectedSource =
        draftBase && draftBase.id === target.id ? draftBase : target;
      let baseline: Pick<
        StageReport,
        | 'title'
        | 'background_md'
        | 'results_md'
        | 'next_plan_md'
        | 'bound_paper_ids'
        | 'bound_exp_versions'
      > = expectedSource;
      if (isDirty && target.review_status === 'draft') {
        baseline = await updateReport(projectId, target.id, {
          title: titleDraft.trim() || target.title,
          background_md: backgroundMd,
          results_md: resultsMd,
          next_plan_md: nextPlanMd,
          ...toExpectedReportDraft(expectedSource),
        });
        setDraftBase(captureDraftBaseline(baseline as StageReport));
      }
      return submitReport(projectId, target.id, toExpectedReportDraft(baseline));
    },
    onSuccess: (submitted) => {
      setDraftBase(captureDraftBaseline(submitted));
      setSubmitConfirmOpen(false);
      setEditing(false);
      void invalidateM4Downstream(queryClient, projectId, ['reports', 'mentor']);
      pushToast('报告已提交导师审阅，正文与关联实验版本已冻结为只读快照', 'success');
      navigate(m4Routes.report(projectId, submitted.id));
    },
    onError: (err) => {
      setSubmitConfirmOpen(false);
      void invalidateM4Downstream(queryClient, projectId, ['reports']);
      pushToast(extractErrorMessage(err, '提交阶段报告失败'), 'error');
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
  const fieldLabelMap: Record<ReportSectionField, string> = {
    background: '第 1 节：研究背景',
    results: '第 2 节：阶段结果',
    next_plan: '第 3 节：下一步计划',
  };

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
              return (
                <button
                  key={rep.id}
                  type="button"
                  onClick={() => {
                    setEditing(false);
                    navigate(m4Routes.report(projectId, rep.id));
                  }}
                  className={`inline-flex max-w-[260px] items-center gap-1.5 rounded-[8px] border px-2.5 py-1.5 text-[12px] transition ${
                    selected
                      ? 'border-[#93b4dc] bg-[#f0f6ff] font-semibold text-[var(--navy-dark)]'
                      : 'border-[var(--line)] bg-[var(--surface-subtle)] text-[var(--ink-secondary)] hover:border-[#cbd5e1]'
                  }`}
                >
                  <span className="truncate">{rep.title || `报告 #${idx + 1}`}</span>
                  <span
                    className={`inline-flex shrink-0 items-center gap-0.5 rounded px-1.5 py-0.5 text-[10.5px] font-medium ${
                      locked
                        ? 'bg-[var(--green-soft)] text-[var(--green)]'
                        : 'bg-[var(--amber-soft)] text-[var(--amber)]'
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
          description="可勾选本课题已解析文献与实验版本自动汇总生成报告草稿，或手动创建空白草稿。"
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
                勾选文献与实验生成草稿
              </button>
            </div>
          }
        />
      ) : (
        <div className="grid grid-cols-[minmax(0,1.65fr)_minmax(310px,1fr)] items-start gap-4">
          <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
            <div className="mb-3 flex flex-wrap items-start justify-between gap-3">
              <div className="min-w-0 flex-1">
                {editing && !isLocked ? (
                  <div>
                    <label className="mb-1 block text-[11.5px] font-semibold text-[var(--muted)]">
                      报告标题
                    </label>
                    <input
                      value={titleDraft}
                      onChange={(e) => setTitleDraft(e.target.value)}
                      className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 text-[15px] font-bold text-[var(--navy-dark)]"
                    />
                  </div>
                ) : (
                  <>
                    <h2 className="text-[17px] font-bold text-[var(--navy-dark)]">
                      {activeReport.title}
                    </h2>
                    <div className="mt-0.5 text-[12px] text-[var(--muted)]">
                      基于本课题文献记录与实验数据生成（点击内联引用徽章可回跳论文原页或冻结实验版本）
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
                      className="rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12px] font-medium hover:bg-[var(--surface-hover)]"
                    >
                      {editing ? '预览引用视图' : '编辑草稿'}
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
                      disabled={submitMut.isPending}
                      onClick={() => setSubmitConfirmOpen(true)}
                      className="rounded-[7px] bg-[var(--primary-navy)] px-3.5 py-1.5 text-[12.5px] font-medium text-white hover:bg-[#163a69]"
                    >
                      提交导师审阅
                    </button>
                  </>
                )}

                {isLocked && (
                  <StatusTag tone="green">
                    <Lock className="h-3 w-3" />
                    已提交冻结（只读）
                  </StatusTag>
                )}
              </div>
            </div>

            <div className="my-3 h-px bg-[var(--line)]" />

            {editing && !isLocked ? (
              <div className="space-y-3.5">
                {/* 快捷插入合法引用锚点工具条 */}
                <div className="space-y-2 rounded-[9px] border border-[#dce6f2] bg-[#f7faff] p-3 text-[12px]">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <span className="font-semibold text-[var(--navy-dark)]">
                      快捷插入可核验引用锚点
                    </span>
                    <span className="text-[11.5px] text-[var(--muted)]">
                      当前追加目标：<strong>{fieldLabelMap[activeField]}</strong>（点击下方任一输入框切换）
                    </span>
                  </div>

                  <div className="flex flex-wrap items-center gap-2">
                    <div className="flex items-center gap-1.5">
                      <BookOpen className="h-3.5 w-3.5 text-[var(--primary-navy)]" />
                      <select
                        value={anchorPaperId}
                        onChange={(e) => setAnchorPaperId(e.target.value)}
                        aria-label="选择引用文献"
                        className="rounded-[6px] border border-[var(--line-strong)] bg-white px-2 py-1 text-[12px]"
                      >
                        {readyPapers.length === 0 ? (
                          <option value="">暂无已就绪文献</option>
                        ) : (
                          readyPapers.map((p) => (
                            <option key={p.id} value={p.id}>
                              {p.code} · {p.title.slice(0, 22)}
                              {p.page_count ? ` (共${p.page_count}页)` : ''}
                            </option>
                          ))
                        )}
                      </select>
                      <input
                        type="number"
                        min={1}
                        value={anchorPageNo}
                        onChange={(e) => setAnchorPageNo(e.target.value)}
                        aria-label="引用页码"
                        placeholder="页码"
                        className="w-[64px] rounded-[6px] border border-[var(--line-strong)] bg-white px-2 py-1 font-mono text-[12px]"
                      />
                      <button
                        type="button"
                        disabled={readyPapers.length === 0}
                        onClick={handleInsertPaperAnchor}
                        className="rounded-[6px] border border-[#93b4dc] bg-white px-2.5 py-1 text-[11.5px] font-medium text-[var(--primary-navy)] hover:bg-[#edf4ff] disabled:opacity-45"
                      >
                        插入文献锚点
                      </button>
                    </div>

                    <div className="h-4 w-px bg-[var(--line)]" />

                    <div className="flex items-center gap-1.5">
                      <FlaskConical className="h-3.5 w-3.5 text-[var(--teal)]" />
                      <select
                        value={anchorExpId}
                        onChange={(e) => setAnchorExpId(e.target.value)}
                        aria-label="选择引用实验版本"
                        className="rounded-[6px] border border-[var(--line-strong)] bg-white px-2 py-1 text-[12px]"
                      >
                        {experiments.length === 0 ? (
                          <option value="">暂无实验版本</option>
                        ) : (
                          experiments.map((e) => (
                            <option key={e.id} value={e.id}>
                              {e.exp_code} {e.version_tag} · {e.title.slice(0, 18)}
                            </option>
                          ))
                        )}
                      </select>
                      <button
                        type="button"
                        disabled={experiments.length === 0}
                        onClick={handleInsertExpAnchor}
                        className="rounded-[6px] border border-[#94d3c8] bg-white px-2.5 py-1 text-[11.5px] font-medium text-[var(--teal)] hover:bg-[#effaf8] disabled:opacity-45"
                      >
                        插入实验锚点
                      </button>
                    </div>
                  </div>
                </div>

                <div>
                  <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                    1. 研究背景与问题界定
                  </label>
                  <textarea
                    rows={4}
                    value={backgroundMd}
                    onFocus={() => setActiveField('background')}
                    onChange={(e) => setBackgroundMd(e.target.value)}
                    className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-2 text-[12.5px] leading-[1.65]"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                    2. 实验设置与阶段结果
                  </label>
                  <textarea
                    rows={4}
                    value={resultsMd}
                    onFocus={() => setActiveField('results')}
                    onChange={(e) => setResultsMd(e.target.value)}
                    className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-2 text-[12.5px] leading-[1.65]"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                    3. 下一步实验计划
                  </label>
                  <textarea
                    rows={3}
                    value={nextPlanMd}
                    onFocus={() => setActiveField('next_plan')}
                    onChange={(e) => setNextPlanMd(e.target.value)}
                    className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-2 text-[12.5px] leading-[1.65]"
                  />
                </div>
              </div>
            ) : (
              <div className="space-y-4 leading-[1.8]">
                <div>
                  <h4 className="font-bold text-[var(--navy-dark)]">1. 研究背景与问题界定</h4>
                  <div className="mt-1">
                    {activeReport.background_md ? (
                      <MarkdownWithCitations
                        text={activeReport.background_md}
                        projectId={projectId}
                        citations={activeReport.citations}
                      />
                    ) : (
                      <span className="text-[12.5px] text-[var(--muted)]">（本节暂无内容）</span>
                    )}
                  </div>
                </div>
                <div>
                  <h4 className="font-bold text-[var(--navy-dark)]">2. 实验设置与阶段结果</h4>
                  <div className="mt-1">
                    {activeReport.results_md ? (
                      <MarkdownWithCitations
                        text={activeReport.results_md}
                        projectId={projectId}
                        citations={activeReport.citations}
                      />
                    ) : (
                      <span className="text-[12.5px] text-[var(--muted)]">（本节暂无内容）</span>
                    )}
                  </div>
                </div>
                <div>
                  <h4 className="font-bold text-[var(--navy-dark)]">3. 下一步实验计划</h4>
                  <div className="mt-1">
                    {activeReport.next_plan_md ? (
                      <MarkdownWithCitations
                        text={activeReport.next_plan_md}
                        projectId={projectId}
                        citations={activeReport.citations}
                      />
                    ) : (
                      <span className="text-[12.5px] text-[var(--muted)]">（本节暂无内容）</span>
                    )}
                  </div>
                </div>
              </div>
            )}
          </div>

          <ReportCitationPanel report={activeReport} />
        </div>
      )}

      {/* 弹窗 1：勾选文献与实验版本生成新草稿 */}
      <Dialog open={genDialogOpen} onOpenChange={setGenDialogOpen}>
        <DialogContent
          title="勾选证据范围生成阶段报告草稿"
          description="系统仅依据勾选的本课题已就绪文献与实验版本生成带内联引用锚点的报告草稿，严禁无依据扩写"
          maxWidth="max-w-xl"
        >
          <div className="max-h-[70vh] space-y-3.5 overflow-y-auto pr-1 text-[12.5px]">
            <div>
              <div className="mb-1.5 flex items-center justify-between">
                <span className="font-semibold text-[var(--ink-secondary)]">
                  纳入文献范围（已选 {selectedPaperIds.length} / {readyPapers.length} 篇就绪文献）
                </span>
                <button
                  type="button"
                  onClick={() =>
                    setSelectedPaperIds(
                      selectedPaperIds.length === readyPapers.length
                        ? []
                        : readyPapers.map((p) => p.id),
                    )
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
                    <label
                      key={p.id}
                      className="flex cursor-pointer items-start gap-2 rounded-[6px] bg-white px-2.5 py-1.5 text-[12px]"
                    >
                      <input
                        type="checkbox"
                        checked={selectedPaperIds.includes(p.id)}
                        onChange={() =>
                          toggleSelection(selectedPaperIds, p.id, setSelectedPaperIds)
                        }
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
                  纳入实验版本（已选 {selectedExpIds.length} / {experiments.length} 个版本）
                </span>
                <button
                  type="button"
                  onClick={() =>
                    setSelectedExpIds(
                      selectedExpIds.length === experiments.length
                        ? []
                        : experiments.map((e) => e.id),
                    )
                  }
                  className="text-[11.5px] text-[var(--primary-navy)] hover:underline"
                >
                  {selectedExpIds.length === experiments.length ? '清空选择' : '全选实验版本'}
                </button>
              </div>
              {experiments.length === 0 ? (
                <div className="rounded-[7px] border border-dashed border-[var(--line-strong)] p-2.5 text-[12px] text-[var(--muted)]">
                  当前课题暂无归档实验版本
                </div>
              ) : (
                <div className="max-h-[150px] space-y-1.5 overflow-y-auto rounded-[8px] border border-[var(--line)] bg-[var(--surface-subtle)] p-2.5">
                  {experiments.map((e) => (
                    <label
                      key={e.id}
                      className="flex cursor-pointer items-start gap-2 rounded-[6px] bg-white px-2.5 py-1.5 text-[12px]"
                    >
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
          description="创建后将进入编辑视图，可自由撰写并插入本课题文献或实验版本锚点"
          maxWidth="max-w-lg"
        >
          <form onSubmit={handleManualCreateSubmit} className="space-y-3 text-[12.5px]">
            <div>
              <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                报告标题
              </label>
              <input
                value={manualTitle}
                onChange={(e) => setManualTitle(e.target.value)}
                placeholder="输入阶段报告标题"
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
              />
            </div>
            <div>
              <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                研究背景与问题界定（可选初稿）
              </label>
              <textarea
                rows={2}
                value={manualBackground}
                onChange={(e) => setManualBackground(e.target.value)}
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
              />
            </div>
            <div>
              <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                实验设置与阶段结果（可选初稿）
              </label>
              <textarea
                rows={2}
                value={manualResults}
                onChange={(e) => setManualResults(e.target.value)}
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
              />
            </div>
            <div>
              <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                下一步实验计划（可选初稿）
              </label>
              <textarea
                rows={2}
                value={manualNextPlan}
                onChange={(e) => setManualNextPlan(e.target.value)}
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

      {/* 弹窗 3：防误触提交冻结二次确认 */}
      <Dialog open={submitConfirmOpen} onOpenChange={setSubmitConfirmOpen}>
        <DialogContent
          title="确认提交导师审阅并冻结报告快照？"
          description="请确认以下单向只读边界说明"
        >
          <div className="space-y-3 text-[12.5px] leading-[1.65] text-[var(--ink-secondary)]">
            <div className="rounded-[8px] border border-[var(--line)] bg-[var(--surface-subtle)] px-3.5 py-2.5 space-y-1.5">
              <div>
                1. 提交后，本份报告《<strong>{titleDraft || activeReport?.title}</strong>
                》的正文及关联文献、实验版本将<strong>永久冻结为只读快照</strong>，不可再次修改。
              </div>
              <div>
                2. 提交阶段报告<strong>不会自动改变实验记录本身的导师同步状态</strong>
                ；若需导师查看实验对照表详情，请在「实验档案」中同步对应版本。
              </div>
              <div>
                3. 冻结后仍可随时通过顶部「生成新草稿」或「手动新建草稿」撰写下一阶段报告。
              </div>
            </div>

            {isDirty && (
              <div className="rounded-[8px] border border-[#f3d19e] bg-[var(--amber-soft)] px-3.5 py-2 text-[12px] text-[var(--amber)]">
                检测到当前草稿有未保存的编辑改动：确认提交时将<strong>先自动保存最新修改</strong>
                ，再执行提交冻结，不会丢失您刚输入的内容。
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
                disabled={submitMut.isPending || !activeReport}
                onClick={() => {
                  if (activeReport) {
                    submitMut.mutate(activeReport);
                  }
                }}
                className="rounded-[7px] bg-[var(--primary-navy)] px-4 py-1.5 text-[12.5px] font-medium text-white hover:bg-[#163a69]"
              >
                {submitMut.isPending
                  ? '保存并冻结中…'
                  : isDirty
                    ? '自动保存并提交冻结'
                    : '确认提交冻结'}
              </button>
            </div>
          </div>
        </DialogContent>
      </Dialog>
    </div>
  );
}
