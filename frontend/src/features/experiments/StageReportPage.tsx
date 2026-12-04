import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Lock } from 'lucide-react';
import { useEffect, useState } from 'react';
import { CitationText } from '@/components/common/CitationText';
import { EmptyState } from '@/components/common/EmptyState';
import { ErrorState } from '@/components/common/ErrorState';
import { StatusTag } from '@/components/common/StatusTag';
import { useProjectId } from '@/hooks/useProjectId';
import { generateReport, listReports, submitReport, updateReport } from '@/services/api/reports';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';

export function StageReportPage() {
  const projectId = useProjectId();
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

  const [selectedReportId, setSelectedReportId] = useState('');
  const activeReport = reports.find((report) => report.id === selectedReportId) ?? reports[0];
  const [editing, setEditing] = useState(false);
  const [backgroundMd, setBackgroundMd] = useState('');
  const [resultsMd, setResultsMd] = useState('');
  const [nextPlanMd, setNextPlanMd] = useState('');

  useEffect(() => {
    if (activeReport) {
      setBackgroundMd(activeReport.background_md);
      setResultsMd(activeReport.results_md);
      setNextPlanMd(activeReport.next_plan_md);
    }
  }, [activeReport]);

  const generateMut = useMutation({
    mutationFn: () => generateReport(projectId, {}),
    onSuccess: (report) => {
      setSelectedReportId(report.id);
      setEditing(false);
      void queryClient.invalidateQueries({ queryKey: qk.reports(projectId) });
      pushToast('已基于本课题文献与实验档案生成阶段报告草稿', 'success');
    },
    onError: (err) => pushToast(err instanceof Error ? err.message : '生成阶段报告失败', 'error'),
  });

  const saveMut = useMutation({
    mutationFn: () => {
      if (!activeReport) throw new Error('no report');
      return updateReport(projectId, activeReport.id, {
        background_md: backgroundMd,
        results_md: resultsMd,
        next_plan_md: nextPlanMd,
      });
    },
    onSuccess: () => {
      setEditing(false);
      void queryClient.invalidateQueries({ queryKey: qk.reports(projectId) });
      pushToast('阶段报告草稿已保存', 'success');
    },
    onError: (err) => pushToast(err instanceof Error ? err.message : '保存报告失败', 'error'),
  });

  const submitMut = useMutation({
    mutationFn: (reportId: string) => submitReport(projectId, reportId),
    onSuccess: () => {
      setEditing(false);
      void queryClient.invalidateQueries({ queryKey: qk.reports(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.experiments(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.mentorInspect(projectId) });
      pushToast('报告已提交导师审阅，关联实验版本已冻结为只读快照', 'success');
    },
    onError: (err) => pushToast(err instanceof Error ? err.message : '提交报告失败', 'error'),
  });

  if (isLoading) {
    return <div className="py-8 text-[13px] text-[var(--muted)]">正在加载阶段报告…</div>;
  }

  if (error) {
    const action = classifyApiError(error);
    return (
      <ErrorState
        message={action.kind === 'error_state' ? action.message : '加载阶段报告失败'}
        traceId={action.kind === 'error_state' ? action.traceId : undefined}
        onRetry={() => void refetch()}
      />
    );
  }

  if (!activeReport) {
    return (
      <EmptyState
        title="当前课题暂无阶段报告"
        description="点击下方按钮可汇总已解析文献与实验版本生成报告草稿。"
        action={
          <button
            type="button"
            disabled={generateMut.isPending}
            onClick={() => generateMut.mutate()}
            className="rounded-[7px] bg-[var(--primary-navy)] px-4 py-2 text-[12.5px] font-medium text-white"
          >
            {generateMut.isPending ? '生成中…' : '生成阶段报告草稿'}
          </button>
        }
      />
    );
  }

  const isLocked = activeReport.review_status !== 'draft';

  return (
    <div className="grid grid-cols-[minmax(0,1.65fr)_minmax(300px,1fr)] items-start gap-4">
      <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
        <div className="mb-3 flex flex-wrap items-center justify-between gap-3">
          <div>
            <h2 className="text-[17px] font-bold text-[var(--navy-dark)]">{activeReport.title}</h2>
            <div className="text-[12px] text-[var(--muted)]">
              基于本课题文献记录与实验数据生成（点击内联引用可回跳原页或实验版本）
            </div>
          </div>
          <div className="flex items-center gap-2">
            {reports.length > 1 && (
              <select
                aria-label="选择阶段报告"
                value={activeReport.id}
                onChange={(event) => {
                  setSelectedReportId(event.target.value);
                  setEditing(false);
                }}
                className="max-w-56 rounded-[7px] border border-[var(--line-strong)] px-2 py-1 text-[12px]"
              >
                {reports.map((report) => (
                  <option key={report.id} value={report.id}>
                    {report.title}（{report.review_status === 'draft' ? '草稿' : '已提交'}）
                  </option>
                ))}
              </select>
            )}
            <button
              type="button"
              disabled={generateMut.isPending}
              onClick={() => generateMut.mutate()}
              className="rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1 text-[12px] font-medium"
            >
              {generateMut.isPending ? '生成中…' : '生成阶段报告草稿'}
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
                    className="rounded-[7px] border border-[#c9dbf3] bg-[var(--primary-soft)] px-3 py-1.5 text-[12px] font-medium text-[var(--primary-navy)]"
                  >
                    保存草稿
                  </button>
                )}
                <button
                  type="button"
                  disabled={submitMut.isPending}
                  onClick={() => submitMut.mutate(activeReport.id)}
                  className="rounded-[7px] bg-[var(--primary-navy)] px-3.5 py-1.5 text-[12.5px] font-medium text-white hover:bg-[#163a69]"
                >
                  {submitMut.isPending ? '提交中…' : '提交导师审阅'}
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
            <div>
              <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                1. 研究背景与问题界定
              </label>
              <textarea
                rows={3}
                value={backgroundMd}
                onChange={(e) => setBackgroundMd(e.target.value)}
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-2 text-[12.5px]"
              />
            </div>
            <div>
              <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                2. 实验设置与阶段结果
              </label>
              <textarea
                rows={3}
                value={resultsMd}
                onChange={(e) => setResultsMd(e.target.value)}
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-2 text-[12.5px]"
              />
            </div>
            <div>
              <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                3. 下一步实验计划
              </label>
              <textarea
                rows={2}
                value={nextPlanMd}
                onChange={(e) => setNextPlanMd(e.target.value)}
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-2 text-[12.5px]"
              />
            </div>
          </div>
        ) : (
          <div className="space-y-4 leading-[1.8]">
            <div>
              <h4 className="font-bold text-[var(--navy-dark)]">1. 研究背景与问题界定</h4>
              <p className="mt-1 text-[12.5px] text-[var(--ink)]">
                <CitationText
                  text={activeReport.background_md}
                  projectId={projectId}
                  citations={activeReport.citations}
                />
              </p>
            </div>
            <div>
              <h4 className="font-bold text-[var(--navy-dark)]">2. 实验设置与阶段结果</h4>
              <p className="mt-1 text-[12.5px] text-[var(--ink)]">
                <CitationText
                  text={activeReport.results_md}
                  projectId={projectId}
                  citations={activeReport.citations}
                />
              </p>
            </div>
            <div>
              <h4 className="font-bold text-[14px] text-[var(--navy-dark)]">3. 下一步实验计划</h4>
              <p className="mt-1 text-[12.5px] text-[var(--ink)]">
                <CitationText
                  text={activeReport.next_plan_md}
                  projectId={projectId}
                  citations={activeReport.citations}
                />
              </p>
            </div>
          </div>
        )}
      </div>

      <div className="rounded-[12px] border border-[var(--line)] bg-[var(--surface-subtle)] px-5 py-[18px]">
        <h3 className="mb-3 text-[14.5px] font-bold text-[var(--navy-dark)]">引用与数据核对</h3>
        <div className="space-y-1.5 text-[12.5px] leading-[1.9]">
          <div>
            关联文献：{activeReport.bound_paper_labels.length} 篇（
            {activeReport.bound_paper_labels.join('、') || '暂无'}）
          </div>
          <div>
            关联实验（{isLocked ? '已冻结版本' : '待冻结'}）：
            {activeReport.bound_exp_versions.join('、') || '暂无'}
          </div>
          {activeReport.pending_exp_note && <div>待补实验：{activeReport.pending_exp_note}</div>}
          <div className="flex items-center gap-2 pt-1">
            <span>审阅状态：</span>
            <StatusTag tone={isLocked ? 'green' : 'amber'}>
              {activeReport.review_status === 'reviewed'
                ? '导师已审阅'
                : activeReport.review_status === 'submitted'
                  ? '已提交至导师端'
                  : '草稿未提交'}
            </StatusTag>
          </div>
        </div>
      </div>
    </div>
  );
}
