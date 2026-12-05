import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { approveCandidate, listCandidates } from '@/services/api/planning';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';
import type { PlanWeightMode } from '@/types/domain';

export function ScopedCandidateReview({
  projectId,
  mode,
  scope,
}: {
  projectId: string;
  mode: PlanWeightMode;
  scope: string;
}) {
  const queryClient = useQueryClient();
  const pushToast = useUiStore((state) => state.pushToast);
  const {
    data: candidates = [],
    isError,
    refetch,
  } = useQuery({
    queryKey: qk.pendingCandidates(projectId, mode, scope),
    queryFn: () => listCandidates(projectId, mode, true),
    enabled: scope.trim().length > 0,
  });

  const approve = useMutation({
    mutationFn: (id: string) => approveCandidate(projectId, id),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['p', projectId, 'candidates'] });
      pushToast('已加入候选比选池', 'success');
    },
    onError: (err) => {
      const action = classifyApiError(err, { scene: 'planning' });
      pushToast(
        action.kind === 'toast' || action.kind === 'error_state' ? action.message : '确认候选失败',
        'error',
      );
      void queryClient.invalidateQueries({ queryKey: qk.planningConfig(projectId) });
    },
  });

  const approveAll = useMutation({
    mutationFn: async () => {
      for (const item of candidates) {
        await approveCandidate(projectId, item.id);
      }
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['p', projectId, 'candidates'] });
      pushToast(`已将全部 ${candidates.length} 个符合范围的候选方向加入比选池`, 'success');
    },
    onError: (err) => {
      const action = classifyApiError(err, { scene: 'planning' });
      pushToast(
        action.kind === 'toast' || action.kind === 'error_state' ? action.message : '批量确认失败',
        'error',
      );
      void queryClient.invalidateQueries({ queryKey: ['p', projectId, 'candidates'] });
      void queryClient.invalidateQueries({ queryKey: qk.planningConfig(projectId) });
    },
  });

  if (isError) {
    return (
      <button
        type="button"
        className="text-[12px] text-[var(--primary-navy)]"
        onClick={() => void refetch()}
      >
        加载待确认候选失败，重试
      </button>
    );
  }
  if (!candidates.length) return null;

  return (
    <section
      aria-label="待确认的 AI 候选"
      className="rounded-[10px] border border-[#93b4dc] bg-[#f8fbff] p-4"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h3 className="text-[14px] font-bold text-[var(--navy-dark)]">待确认的 AI 候选</h3>
          <p className="mt-0.5 text-[12px] text-[var(--ink-secondary)]">导师划定范围：{scope}</p>
        </div>
        {candidates.length > 1 && (
          <button
            type="button"
            disabled={approveAll.isPending || approve.isPending}
            onClick={() => approveAll.mutate()}
            className="rounded-[6px] bg-[var(--primary-navy)] px-3 py-1 text-[12px] font-medium text-white hover:bg-[#163a69] disabled:opacity-50"
          >
            {approveAll.isPending ? '入池中…' : '全部确认入池'}
          </button>
        )}
      </div>
      <ul className="mt-2 divide-y divide-[var(--line)]">
        {candidates.map((candidate) => (
          <li
            key={candidate.id}
            className="flex flex-wrap items-start justify-between gap-2.5 py-2.5"
          >
            <div className="min-w-[200px] flex-1 text-[12px]">
              <h4 className="font-semibold text-[var(--navy-dark)]">{candidate.title}</h4>
              <p className="mt-1 text-[12px] text-[var(--ink-secondary)]">
                模型提供的范围依据：{candidate.scope_basis}
              </p>
            </div>
            <button
              type="button"
              disabled={approve.isPending || approveAll.isPending}
              onClick={() => approve.mutate(candidate.id)}
              className="rounded-[6px] border border-[var(--line-strong)] bg-white px-3 py-1 text-[12px] font-medium hover:bg-[var(--surface-hover)] disabled:opacity-50"
            >
              确认符合范围并入池
            </button>
          </li>
        ))}
      </ul>
    </section>
  );
}
