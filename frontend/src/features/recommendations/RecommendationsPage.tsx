import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useNavigate } from 'react-router-dom';
import { EmptyState } from '@/components/common/EmptyState';
import { ErrorState } from '@/components/common/ErrorState';
import { StatusTag } from '@/components/common/StatusTag';
import { useProjectId } from '@/hooks/useProjectId';
import { adoptRecommendation, listRecommendations } from '@/services/api/recommendations';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';

const REC_META = {
  frontier: { label: '前沿方法', tone: 'blue' as const },
  similar: { label: '相近研究', tone: 'teal' as const },
  skill: { label: '实验技能', tone: 'amber' as const },
};

export function RecommendationsPage() {
  const projectId = useProjectId();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);
  const openPaper = (paperId: string, target: 'literature' | 'compare') => {
    const id = encodeURIComponent(paperId);
    const path = target === 'compare' ? `/compare?ids=${id}` : `?paper_id=${id}`;
    navigate(`/student/${projectId}/literature${path}`);
  };

  const {
    data: recs = [],
    isLoading,
    error,
    refetch,
  } = useQuery({
    queryKey: qk.recommendations(projectId),
    queryFn: () => listRecommendations(projectId),
  });

  const adoptMut = useMutation({
    mutationFn: ({ id, target }: { id: string; target: 'literature' | 'compare' | 'schedule' }) =>
      adoptRecommendation(projectId, id, target),
    onSuccess: (updated, { target }) => {
      void queryClient.invalidateQueries({ queryKey: qk.recommendations(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.papers(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.schedule(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.scheduleVersions(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.planningStagesDraft(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      const destination = { schedule: '排期', literature: '文献库', compare: '对比表' }[target];
      pushToast(`已将「${updated.title}」加入${destination}`, 'success');
      if (target === 'compare' && updated.adopted_paper_id) {
        openPaper(updated.adopted_paper_id, target);
      }
    },
    onError: (err) => {
      const action = classifyApiError(err);
      pushToast(action.kind === 'error_state' || action.kind === 'toast' || action.kind === 'not_implemented' ? action.message : '采纳推荐失败', 'error');
    },
  });

  if (isLoading) {
    return <div className="py-8 text-[13px] text-[var(--muted)]">正在加载相关推荐…</div>;
  }

  if (error) {
    const action = classifyApiError(error);
    return (
      <ErrorState
        message={action.kind === 'error_state' ? action.message : '加载相关推荐失败'}
        traceId={action.kind === 'error_state' ? action.traceId : undefined}
        onRetry={() => void refetch()}
      />
    );
  }

  return (
    <div>
      <div className="mb-[18px]">
        <h1 className="app-page-title text-[20px] font-bold text-[var(--navy-dark)]">相关推荐</h1>
        <p className="mt-[3px] text-[12.5px] text-[var(--muted)]">
          根据当前课题方向、已读文献与正在开展的实验任务推送参考资料与工具（所有推荐均保留真实出处与日期）
        </p>
      </div>

      {recs.length === 0 ? (
        <EmptyState title="暂无推荐条目" description="当前课题尚无匹配的推荐资源。" />
      ) : (
        <div className="grid grid-cols-3 gap-3.5">
          {recs.map((r) => {
            const meta = REC_META[r.rec_type];
            const paperId = r.adopted_paper_id;
            const paperTarget = r.adopt_target === 'compare' ? 'compare' : 'literature';
            return (
              <div
                key={r.id}
                className="flex flex-col justify-between rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]"
              >
                <div>
                  <div className="mb-2.5 flex items-center justify-between gap-2">
                    <StatusTag tone={meta.tone}>{meta.label}</StatusTag>
                    <span className="text-[11.5px] text-[var(--muted)]">
                      {r.source_venue} · {r.pub_date}
                    </span>
                  </div>
                  <h3 className="text-[14.5px] font-bold leading-[1.5] text-[var(--navy-dark)]">
                    {r.title}
                  </h3>
                  <p className="mt-2.5 text-[12px] text-[var(--ink-secondary)]">{r.reason}</p>
                </div>

                <div className="mt-4 flex items-center justify-between border-t border-[var(--line)] pt-2.5">
                  <span className="text-[11.5px] text-[var(--muted)]">需手动确认采纳</span>
                  <button
                    type="button"
                    disabled={adoptMut.isPending || (r.adopted && !paperId)}
                    onClick={() => {
                      if (paperId) openPaper(paperId, paperTarget);
                      else adoptMut.mutate({ id: r.id, target: r.adopt_target });
                    }}
                    className={`rounded-[6px] border px-3 py-1 text-[12px] font-medium ${
                      r.adopted
                        ? 'border-[var(--line-strong)] bg-white text-[var(--ink)]'
                        : 'border-[var(--primary-navy)] bg-[var(--primary-navy)] text-white hover:bg-[#163a69]'
                    }`}
                  >
                    {paperId ? (paperTarget === 'compare' ? '查看对比表' : '在文献库查看') : r.adopted ? '已加入课题' : r.action_label}
                  </button>
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}
