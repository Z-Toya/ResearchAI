import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Outlet, useLocation, useNavigate, useParams } from 'react-router-dom';
import { useProjectId } from '@/hooks/useProjectId';
import { listExperiments, syncExperimentToMentor } from '@/services/api/experiments';
import { getProjectOverview } from '@/services/api/projects';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';

export function ExperimentsLayout() {
  const projectId = useProjectId();
  const { experimentId } = useParams<{ experimentId?: string }>();
  const location = useLocation();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);

  const { data: overview } = useQuery({
    queryKey: qk.projectOverview(projectId),
    queryFn: () => getProjectOverview(projectId),
    enabled: Boolean(projectId),
  });
  const hasUnreadMentorFeedback = (overview?.stats.unread_feedback_count ?? 0) > 0;

  const { data: experiments = [] } = useQuery({
    queryKey: qk.experiments(projectId),
    queryFn: () => listExperiments(projectId),
    retry: false,
  });

  const targetExp =
    experiments.find((e) => e.id === experimentId) || experiments[experiments.length - 1];

  const syncMut = useMutation({
    mutationFn: () => {
      if (!targetExp) throw new Error('暂无可同步实验');
      return syncExperimentToMentor(projectId, targetExp.id);
    },
    onSuccess: (exp) => {
      void queryClient.invalidateQueries({ queryKey: qk.experiments(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.mentorInspect(projectId) });
      pushToast(`已将 ${exp.exp_code} ${exp.version_tag} 同步至导师端（只读快照）`, 'success');
    },
  });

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
            管理实验环境参数、数据集版本、结果指标与阶段报告草稿
          </p>
        </div>
        <div className="flex items-center gap-2">
          <button
            type="button"
            disabled={!targetExp || syncMut.isPending}
            onClick={() => syncMut.mutate()}
            className="rounded-[7px] border border-[var(--line-strong)] bg-white px-[13px] py-[6.5px] text-[12.5px] font-medium hover:bg-[var(--surface-hover)]"
          >
            {syncMut.isPending ? '同步中…' : '同步进展至导师端'}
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
    </div>
  );
}
