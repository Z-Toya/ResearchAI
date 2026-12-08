import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { CheckSquare, Send, Upload } from 'lucide-react';
import { useState } from 'react';
import { Outlet, useLocation, useNavigate } from 'react-router-dom';
import { StatusTag } from '@/components/common/StatusTag';
import { Dialog, DialogContent } from '@/components/ui/Dialog';
import { useProjectId } from '@/hooks/useProjectId';
import { classifyApiError } from '@/services/errorHandler';
import { getProjectOverview } from '@/services/api/projects';
import { getMentorSyncStatus, syncProgressToMentor } from '@/services/api/schedule';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';

export function ExperimentsLayout() {
  const projectId = useProjectId();
  const location = useLocation();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);

  const [syncOpen, setSyncOpen] = useState(false);
  const [syncSchedule, setSyncSchedule] = useState(false);
  const [selectedStageFileIds, setSelectedStageFileIds] = useState<string[]>([]);
  const [selectedDeliverableIds, setSelectedDeliverableIds] = useState<string[]>([]);
  const [selectedExpIds, setSelectedExpIds] = useState<string[]>([]);
  const [selectedReportIds, setSelectedReportIds] = useState<string[]>([]);

  const { data: overview } = useQuery({
    queryKey: qk.projectOverview(projectId),
    queryFn: () => getProjectOverview(projectId),
    enabled: Boolean(projectId),
  });
  const hasUnreadMentorFeedback = (overview?.stats.unread_feedback_count ?? 0) > 0;

  const { data: syncStatus, isLoading: loadingSync } = useQuery({
    queryKey: ['p', projectId, 'mentor-sync'],
    queryFn: async () => {
      const res = await getMentorSyncStatus(projectId);
      setSelectedStageFileIds(
        res.stage_files
          .filter((f) => f.source_kind === 'stage_file' && !f.synced_to_mentor)
          .map((f) => f.id),
      );
      setSelectedDeliverableIds(
        res.stage_files
          .filter((f) => f.source_kind === 'deliverable' && !f.synced_to_mentor)
          .map((f) => f.id),
      );
      setSelectedExpIds(res.experiments.filter((e) => !e.synced_to_mentor).map((e) => e.id));
      setSelectedReportIds(
        res.reports
          .filter((r) => r.review_status !== 'draft' && !r.synced_to_mentor)
          .map((r) => r.id),
      );
      return res;
    },
    enabled: Boolean(projectId && syncOpen),
    refetchOnWindowFocus: false,
  });

  const syncMut = useMutation({
    mutationFn: () =>
      syncProgressToMentor(projectId, {
        sync_schedule: syncSchedule,
        stage_file_ids: selectedStageFileIds,
        deliverable_ids: selectedDeliverableIds,
        experiment_ids: selectedExpIds,
        report_ids: selectedReportIds,
      }),
    onSuccess: (res) => {
      setSyncOpen(false);
      void queryClient.invalidateQueries({ queryKey: ['p', projectId] });
      void queryClient.invalidateQueries({ queryKey: qk.mentorInspect(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.mentorOverview() });
      const parts: string[] = [];
      if (res.synced_schedule) parts.push('进度排期');
      if (res.synced_files_count > 0) parts.push(`${res.synced_files_count} 份阶段成果文件`);
      if (res.synced_exps_count > 0) parts.push(`${res.synced_exps_count} 组实验批次`);
      if (res.synced_report_count > 0) parts.push(`${res.synced_report_count} 份阶段报告`);
      pushToast(
        parts.length > 0
          ? `已将所选内容（${parts.join('、')}）上传至导师端`
          : '已确认同步状态，未勾选新增上传项',
        'success',
      );
    },
    onError: (err) => {
      const action = classifyApiError(err);
      pushToast(
        action.kind === 'toast' || action.kind === 'error_state'
          ? action.message
          : '上传进展至导师端失败',
        'error',
      );
    },
  });

  const toggleItem = (list: string[], id: string, setter: (next: string[]) => void) => {
    setter(list.includes(id) ? list.filter((x) => x !== id) : [...list, id]);
  };

  const totalSelectedCount =
    (syncSchedule ? 1 : 0) +
    selectedStageFileIds.length +
    selectedDeliverableIds.length +
    selectedExpIds.length +
    selectedReportIds.length;

  const tab = location.pathname.includes('/experiments/schedule')
    ? 'schedule'
    : location.pathname.includes('/experiments/report')
      ? 'report'
      : 'archives';

  return (
    <div>
      <div className="mb-[18px] flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="app-page-title text-[20px] font-bold text-[var(--navy-dark)]">实验与进度</h1>
          <p className="mt-[3px] text-[12.5px] text-[var(--muted)]">
            管理实验环境参数、阶段成果归档、进度排期与阶段报告（所有内容默认学生私有，点击右上角自由勾选上传导师端）
          </p>
        </div>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => {
              setSyncSchedule(false);
              setSyncOpen(true);
            }}
            className="inline-flex items-center gap-1.5 rounded-[7px] border border-[#93b4dc] bg-[#f4f8fe] px-[13px] py-[6.5px] text-[12.5px] font-semibold text-[var(--primary-navy)] hover:bg-[#e8f1fd]"
          >
            <Upload className="h-3.5 w-3.5" />
            同步进展至导师端
          </button>
          <button
            type="button"
            onClick={() => navigate(`/student/${projectId}/experiments/report`)}
            className="rounded-[7px] bg-[var(--primary-navy)] px-[13px] py-[6.5px] text-[12.5px] font-medium text-white hover:bg-[#163a69]"
          >
            整理报告草稿
          </button>
        </div>
      </div>

      <div className="mb-4 inline-flex gap-[3px] rounded-[8px] bg-[#eaeff5] p-[3px]">
        <button
          type="button"
          onClick={() => navigate(`/student/${projectId}/experiments/archives`)}
          className={`rounded-[6px] px-3.5 py-1.5 text-[12.5px] font-semibold ${
            tab === 'archives'
              ? 'bg-white text-[var(--primary-navy)] shadow-[var(--shadow-sm)]'
              : 'text-[var(--ink-secondary)]'
          }`}
        >
          实验档案
        </button>
        <button
          type="button"
          onClick={() => navigate(`/student/${projectId}/experiments/schedule`)}
          className={`relative inline-flex items-center gap-1.5 rounded-[6px] px-3.5 py-1.5 text-[12.5px] font-semibold ${
            tab === 'schedule'
              ? 'bg-white text-[var(--primary-navy)] shadow-[var(--shadow-sm)]'
              : 'text-[var(--ink-secondary)]'
          }`}
        >
          <span>进度排期</span>
          {hasUnreadMentorFeedback && (
            <span
              aria-label="进度排期未读红点"
              className="h-2 w-2 rounded-full bg-[#e11d48]"
            />
          )}
        </button>
        <button
          type="button"
          onClick={() => navigate(`/student/${projectId}/experiments/report`)}
          className={`rounded-[6px] px-3.5 py-1.5 text-[12.5px] font-semibold ${
            tab === 'report'
              ? 'bg-white text-[var(--primary-navy)] shadow-[var(--shadow-sm)]'
              : 'text-[var(--ink-secondary)]'
          }`}
        >
          阶段报告
        </button>
      </div>

      <Outlet />

      <Dialog open={syncOpen} onOpenChange={setSyncOpen}>
        <DialogContent
          title="选择要上传至导师端的研究进展"
          description="学生端保存的排期、成果文件、实验批次和阶段报告不会自动同步；请勾选本次需要导师审阅的内容后点击上传。"
          maxWidth="max-w-2xl"
        >
          {loadingSync || !syncStatus ? (
            <div className="py-8 text-center text-[12.5px] text-[var(--muted)]">
              正在读取待上传进展清单…
            </div>
          ) : (
            <div className="max-h-[68vh] space-y-3.5 overflow-y-auto pr-1 text-[12.5px]">
              {/* 1. Schedule */}
              <div className="rounded-[9px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3">
                <div className="flex items-center justify-between gap-2">
                  <label className="flex cursor-pointer items-center gap-2 font-semibold text-[var(--navy-dark)]">
                    <input
                      type="checkbox"
                      checked={syncSchedule}
                      disabled={syncStatus.schedule.stage_count === 0}
                      onChange={(e) => setSyncSchedule(e.target.checked)}
                    />
                    <span>
                      1. 进度排期快照（共 {syncStatus.schedule.stage_count} 个阶段
                      {syncStatus.schedule.current_version
                        ? ` · 当前 ${syncStatus.schedule.current_version}`
                        : ''}
                      ）
                    </span>
                  </label>
                  <StatusTag tone={syncStatus.schedule.needs_sync ? 'amber' : 'green'}>
                    {syncStatus.schedule.stage_count === 0
                      ? '暂无排期'
                      : syncStatus.schedule.needs_sync
                        ? syncStatus.schedule.synced_to_mentor
                          ? `有新改动（导师端停留在 ${syncStatus.schedule.synced_version}）`
                          : '尚未上传导师端'
                        : '已与导师端一致'}
                  </StatusTag>
                </div>
              </div>

              {/* 2. Stage Files & Deliverables */}
              <div className="rounded-[9px] border border-[var(--line)] bg-white p-3">
                <div className="mb-2 flex items-center justify-between">
                  <strong className="text-[var(--navy-dark)]">
                    2. 阶段实验成果与归档附件（{syncStatus.stage_files.length} 份）
                  </strong>
                  {syncStatus.stage_files.length > 0 && (
                    <button
                      type="button"
                      onClick={() => {
                        setSelectedStageFileIds(
                          syncStatus.stage_files
                            .filter((f) => f.source_kind === 'stage_file')
                            .map((f) => f.id),
                        );
                        setSelectedDeliverableIds(
                          syncStatus.stage_files
                            .filter((f) => f.source_kind === 'deliverable')
                            .map((f) => f.id),
                        );
                      }}
                      className="inline-flex items-center gap-1 text-[11.5px] font-medium text-[var(--primary-navy)] hover:underline"
                    >
                      <CheckSquare className="h-3 w-3" />
                      全选附件
                    </button>
                  )}
                </div>
                {syncStatus.stage_files.length === 0 ? (
                  <p className="text-[12px] text-[var(--muted)]">暂无已归档的阶段成果文件</p>
                ) : (
                  <ul className="space-y-1.5">
                    {syncStatus.stage_files.map((f) => {
                      const checked =
                        f.source_kind === 'stage_file'
                          ? selectedStageFileIds.includes(f.id)
                          : selectedDeliverableIds.includes(f.id);
                      return (
                        <li
                          key={`${f.source_kind}-${f.id}`}
                          className="flex items-center justify-between gap-2 rounded-[6px] border border-[var(--line)] bg-[var(--surface-subtle)] px-2.5 py-1.5"
                        >
                          <label className="flex min-w-0 flex-1 cursor-pointer items-center gap-2">
                            <input
                              type="checkbox"
                              checked={checked}
                              onChange={() =>
                                f.source_kind === 'stage_file'
                                  ? toggleItem(
                                      selectedStageFileIds,
                                      f.id,
                                      setSelectedStageFileIds,
                                    )
                                  : toggleItem(
                                      selectedDeliverableIds,
                                      f.id,
                                      setSelectedDeliverableIds,
                                    )
                              }
                            />
                            <span className="truncate">
                              {f.task_code ? `[${f.task_code}] ` : ''}
                              {f.filename}
                            </span>
                          </label>
                          <StatusTag tone={f.synced_to_mentor ? 'green' : 'amber'}>
                            {f.synced_to_mentor ? '已上传' : '待上传'}
                          </StatusTag>
                        </li>
                      );
                    })}
                  </ul>
                )}
              </div>

              {/* 3. Experiments */}
              <div className="rounded-[9px] border border-[var(--line)] bg-white p-3">
                <div className="mb-2 flex items-center justify-between">
                  <strong className="text-[var(--navy-dark)]">
                    3. 实验数据批次（{syncStatus.experiments.length} 组）
                  </strong>
                  {syncStatus.experiments.length > 0 && (
                    <button
                      type="button"
                      onClick={() => setSelectedExpIds(syncStatus.experiments.map((e) => e.id))}
                      className="inline-flex items-center gap-1 text-[11.5px] font-medium text-[var(--primary-navy)] hover:underline"
                    >
                      <CheckSquare className="h-3 w-3" />
                      全选实验
                    </button>
                  )}
                </div>
                {syncStatus.experiments.length === 0 ? (
                  <p className="text-[12px] text-[var(--muted)]">暂无结构化实验批次记录</p>
                ) : (
                  <ul className="space-y-1.5">
                    {syncStatus.experiments.map((e) => (
                      <li
                        key={e.id}
                        className="flex items-center justify-between gap-2 rounded-[6px] border border-[var(--line)] bg-[var(--surface-subtle)] px-2.5 py-1.5"
                      >
                        <label className="flex min-w-0 flex-1 cursor-pointer items-center gap-2">
                          <input
                            type="checkbox"
                            checked={selectedExpIds.includes(e.id)}
                            onChange={() =>
                              toggleItem(selectedExpIds, e.id, setSelectedExpIds)
                            }
                          />
                          <span className="truncate">
                            <strong>
                              {e.exp_code} {e.version_tag}
                            </strong>{' '}
                            · {e.title}
                          </span>
                        </label>
                        <StatusTag tone={e.synced_to_mentor ? 'green' : 'amber'}>
                          {e.synced_to_mentor ? '已上传' : '待上传'}
                        </StatusTag>
                      </li>
                    ))}
                  </ul>
                )}
              </div>

              {/* 4. Stage Reports */}
              <div className="rounded-[9px] border border-[var(--line)] bg-white p-3">
                <div className="mb-2 flex items-center justify-between">
                  <strong className="text-[var(--navy-dark)]">
                    4. 阶段报告（{syncStatus.reports.length} 份）
                  </strong>
                </div>
                {syncStatus.reports.length === 0 ? (
                  <p className="text-[12px] text-[var(--muted)]">暂无阶段报告</p>
                ) : (
                  <ul className="space-y-1.5">
                    {syncStatus.reports.map((r) => {
                      const isDraft = r.review_status === 'draft';
                      return (
                        <li
                          key={r.id}
                          className="flex items-center justify-between gap-2 rounded-[6px] border border-[var(--line)] bg-[var(--surface-subtle)] px-2.5 py-1.5"
                        >
                          <label
                            className={`flex min-w-0 flex-1 items-center gap-2 ${
                              isDraft ? 'cursor-not-allowed opacity-60' : 'cursor-pointer'
                            }`}
                          >
                            <input
                              type="checkbox"
                              disabled={isDraft}
                              checked={!isDraft && selectedReportIds.includes(r.id)}
                              onChange={() =>
                                toggleItem(selectedReportIds, r.id, setSelectedReportIds)
                              }
                            />
                            <span className="truncate">{r.title}</span>
                          </label>
                          <StatusTag
                            tone={
                              r.synced_to_mentor
                                ? 'green'
                                : isDraft
                                  ? 'neutral'
                                  : 'amber'
                            }
                          >
                            {r.synced_to_mentor
                              ? '已上传导师端'
                              : isDraft
                                ? '草稿需先确认冻结'
                                : '已冻结待上传'}
                          </StatusTag>
                        </li>
                      );
                    })}
                  </ul>
                )}
              </div>

              <div className="flex items-center justify-between border-t border-[var(--line)] pt-3">
                <span className="text-[11.5px] text-[var(--muted)]">
                  已勾选 {totalSelectedCount} 项进展内容
                </span>
                <div className="flex gap-2">
                  <button
                    type="button"
                    onClick={() => setSyncOpen(false)}
                    className="rounded-[6px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12px] font-medium text-[var(--ink-secondary)]"
                  >
                    取消
                  </button>
                  <button
                    type="button"
                    disabled={syncMut.isPending || totalSelectedCount === 0}
                    onClick={() => syncMut.mutate()}
                    className="inline-flex items-center gap-1.5 rounded-[6px] bg-[var(--primary-navy)] px-4 py-1.5 text-[12px] font-semibold text-white hover:bg-[#163a69] disabled:opacity-50"
                  >
                    <Send className="h-3.5 w-3.5" />
                    {syncMut.isPending ? '正在上传…' : '确认上传至导师端'}
                  </button>
                </div>
              </div>
            </div>
          )}
        </DialogContent>
      </Dialog>
    </div>
  );
}
