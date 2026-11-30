import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { History, Lock, Save } from 'lucide-react';
import { useEffect, useState } from 'react';
import { ErrorState } from '@/components/common/ErrorState';
import { StatusTag } from '@/components/common/StatusTag';
import { Sheet } from '@/components/ui/Sheet';
import { useProjectId } from '@/hooks/useProjectId';
import { getSchedule, listScheduleVersions, updateSchedule } from '@/services/api/schedule';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';
import type { PlanStageItem, TaskStatus } from '@/types/domain';

const COLUMNS = ['第1—2周', '第3—4周', '第5—6周', '第7—8周', '第9—10周', '开题节点'];

export function ExperimentSchedulePage() {
  const projectId = useProjectId();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);

  const [historyOpen, setHistoryOpen] = useState(false);
  const [draftStages, setDraftStages] = useState<PlanStageItem[]>([]);
  const [changeSummary, setChangeSummary] = useState('更新进行中任务排期说明');
  const [conflictBanner, setConflictBanner] = useState(false);

  const {
    data: schedule,
    isLoading,
    error,
    refetch,
  } = useQuery({
    queryKey: qk.schedule(projectId),
    queryFn: () => getSchedule(projectId),
  });

  const { data: versions = [] } = useQuery({
    queryKey: qk.scheduleVersions(projectId),
    queryFn: () => listScheduleVersions(projectId),
    enabled: historyOpen,
  });

  useEffect(() => {
    if (schedule?.stages) {
      setDraftStages(schedule.stages);
    }
  }, [schedule]);

  const saveMut = useMutation({
    mutationFn: () => {
      if (!schedule) throw new Error('no schedule');
      return updateSchedule(projectId, {
        base_version: schedule.current_version,
        change_summary: changeSummary,
        stages: draftStages,
      });
    },
    onSuccess: (updated) => {
      setConflictBanner(false);
      void queryClient.invalidateQueries({ queryKey: qk.schedule(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.scheduleVersions(projectId) });
      pushToast(`排期已保存并生成版本 ${updated.current_version}`, 'success');
    },
    onError: (err) => {
      const action = classifyApiError(err, { scene: 'schedule' });
      if (action.kind === 'toast') {
        setConflictBanner(true);
        pushToast(action.message, action.tone);
      }
    },
  });

  if (isLoading) {
    return <div className="py-8 text-[13px] text-[var(--muted)]">正在加载阶段排期…</div>;
  }

  if (error || !schedule) {
    const action = classifyApiError(error);
    return (
      <ErrorState
        message={action.kind === 'error_state' ? action.message : '加载排期失败'}
        traceId={action.kind === 'error_state' ? action.traceId : undefined}
        onRetry={() => void refetch()}
      />
    );
  }

  const updateRowField = (id: string, patch: Partial<PlanStageItem>) => {
    setDraftStages((prev) =>
      prev.map((row) => (row.id === id && row.status !== 'done' ? { ...row, ...patch } : row)),
    );
  };

  return (
    <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
      <div className="mb-3.5 flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2.5">
          <h2 className="text-[14.5px] font-bold text-[var(--navy-dark)]">阶段排期与修订记录</h2>
          <StatusTag tone="blue">
            计划版本 {schedule.current_version}（保留已完成任务原始记录）
          </StatusTag>
        </div>
        <div className="flex items-center gap-2">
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
            disabled={saveMut.isPending}
            onClick={() => saveMut.mutate()}
            className="inline-flex items-center gap-1 rounded-[6px] bg-[var(--primary-navy)] px-3 py-1 text-[12px] font-medium text-white hover:bg-[#163a69]"
          >
            <Save className="h-3.5 w-3.5" />
            {saveMut.isPending ? '保存中…' : '保存排期修订'}
          </button>
        </div>
      </div>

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

      <div className="grid grid-cols-[190px_repeat(6,minmax(0,1fr))] items-center rounded-[6px] bg-[#f7f9fc] px-2.5 py-2 text-[12px] font-semibold text-[var(--muted)]">
        <div>任务名称</div>
        {COLUMNS.map((col) => (
          <div key={col}>{col}</div>
        ))}
      </div>

      <div>
        {draftStages.map((s) => {
          const isDone = s.status === 'done';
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
              className="grid grid-cols-[190px_repeat(6,minmax(0,1fr))] items-center border-b border-[#eef2f6] py-2.5 text-[12px] last:border-b-0"
            >
              <div className="pr-2">
                <div className="flex items-center gap-1 font-semibold text-[var(--navy-dark)]">
                  <span>{s.title}</span>
                  {isDone && <Lock className="h-3 w-3 text-[var(--muted)]" />}
                </div>
                {!isDone && (
                  <div className="mt-1 flex items-center gap-1">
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
                  </div>
                )}
              </div>

              <div
                style={{
                  gridColumn: `${Math.min(5, Math.max(0, s.start_slot)) + 2} / span ${Math.max(1, s.span_slots)}`,
                }}
              >
                <span
                  className={`inline-flex h-6 w-full items-center rounded-[5px] px-2.5 text-[11px] font-semibold ${pillTone}`}
                >
                  {s.progress_note}
                </span>
              </div>
            </div>
          );
        })}
      </div>

      <div className="mt-4 flex items-center gap-2 border-t border-[var(--line)] pt-3">
        <span className="text-[12px] text-[var(--muted)]">修订说明：</span>
        <input
          value={changeSummary}
          onChange={(e) => setChangeSummary(e.target.value)}
          className="flex-1 rounded-[6px] border border-[var(--line-strong)] px-2.5 py-1 text-[12px]"
        />
      </div>

      <Sheet
        open={historyOpen}
        onOpenChange={setHistoryOpen}
        title="计划版本历史"
        subtitle="每次修订保存均生成不可变快照"
      >
        <div className="flex-1 space-y-3 overflow-y-auto p-4">
          {versions.map((v) => (
            <div
              key={v.id}
              className="rounded-[10px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3"
            >
              <div className="flex items-center justify-between">
                <StatusTag tone="blue">{v.version_tag}</StatusTag>
                <span className="text-[11px] text-[var(--muted)]">{v.created_at}</span>
              </div>
              <div className="mt-1.5 text-[12.5px] font-medium text-[var(--navy-dark)]">
                {v.change_summary}
              </div>
              <div className="mt-2 space-y-1 text-[11.5px] text-[var(--ink-secondary)]">
                {v.snapshot_tasks.map((st) => (
                  <div key={st.task_code}>
                    {st.title} · {st.status}
                  </div>
                ))}
              </div>
            </div>
          ))}
        </div>
      </Sheet>
    </div>
  );
}
