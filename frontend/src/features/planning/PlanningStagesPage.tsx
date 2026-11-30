import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useNavigate } from 'react-router-dom';
import { ErrorState } from '@/components/common/ErrorState';
import { StatusTag } from '@/components/common/StatusTag';
import { useProjectId } from '@/hooks/useProjectId';
import { confirmPlanningStages, generatePlanningStages } from '@/services/api/planning';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';

export function PlanningStagesPage() {
  const projectId = useProjectId();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);

  const {
    data: drafts = [],
    isLoading,
    error,
    refetch,
  } = useQuery({
    queryKey: qk.planningStagesDraft(projectId),
    queryFn: () => generatePlanningStages(projectId),
  });

  const confirmMut = useMutation({
    mutationFn: () => confirmPlanningStages(projectId, drafts),
    onSuccess: (res) => {
      void queryClient.invalidateQueries({ queryKey: qk.schedule(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.scheduleVersions(projectId) });
      pushToast(`已确认四阶段计划并写入排期（${res.version_tag}）`, 'success');
    },
  });

  if (isLoading) {
    return <div className="py-8 text-[13px] text-[var(--muted)]">正在生成四阶段计划草案…</div>;
  }

  if (error) {
    const action = classifyApiError(error);
    return (
      <ErrorState
        message={action.kind === 'error_state' ? action.message : '生成阶段计划失败'}
        traceId={action.kind === 'error_state' ? action.traceId : undefined}
        onRetry={() => void refetch()}
      />
    );
  }

  return (
    <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
      <div className="mb-3.5 flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-[14.5px] font-bold text-[var(--navy-dark)]">阶段研究计划草案</h2>
          <div className="text-[12px] text-[var(--muted)]">
            确认后进入「实验与进度」模块跟踪执行
          </div>
        </div>
        <div className="flex items-center gap-2">
          <button
            type="button"
            disabled={confirmMut.isPending || drafts.length === 0}
            onClick={() => confirmMut.mutate()}
            className="rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12.5px] font-medium hover:bg-[var(--surface-hover)]"
          >
            {confirmMut.isPending ? '写入中…' : '确认并写入排期'}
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

      <div className="grid grid-cols-2 gap-3.5">
        {drafts.map((d) => (
          <div
            key={d.id}
            className="rounded-[10px] border border-[var(--line)] bg-[var(--surface-subtle)] p-4"
          >
            <div className="flex items-center justify-between gap-2">
              <strong className="text-[13.5px] text-[var(--navy-dark)]">{d.stage_label}</strong>
              <StatusTag tone={d.status === 'done' ? 'green' : d.status === 'in_progress' ? 'blue' : 'neutral'}>
                {d.status === 'done' ? '已完成' : d.status === 'in_progress' ? '进行中' : '待开展'}
              </StatusTag>
            </div>
            <p className="mt-2 text-[12px] text-[var(--ink-secondary)]">{d.description}</p>
          </div>
        ))}
      </div>
    </div>
  );
}
