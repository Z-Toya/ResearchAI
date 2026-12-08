import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { UserCheck } from 'lucide-react';
import { useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { EmptyState } from '@/components/common/EmptyState';
import { ErrorState } from '@/components/common/ErrorState';
import { StageStepper } from '@/components/common/StageStepper';
import { StatCard } from '@/components/common/StatCard';
import { StatusTag } from '@/components/common/StatusTag';
import { Dialog, DialogContent } from '@/components/ui/Dialog';
import { useProjectId } from '@/hooks/useProjectId';
import { confirmFeedback } from '@/services/api/mentor';
import { getProjectOverview, listProjects, updateProject } from '@/services/api/projects';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';
import { ApiError } from '@/types/api';

export function WorkspacePage() {
  const projectId = useProjectId();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);

  const {
    data: overview,
    isLoading,
    error,
    refetch,
  } = useQuery({
    queryKey: qk.projectOverview(projectId),
    queryFn: () => getProjectOverview(projectId),
  });

  const { data: projects = [] } = useQuery({
    queryKey: qk.projects(),
    queryFn: listProjects,
  });

  const [mentorDialogOpen, setMentorDialogOpen] = useState(false);
  const [selectedMentorId, setSelectedMentorId] = useState('');
  const [mentorBindError, setMentorBindError] = useState<string | null>(null);

  const bindMentorMut = useMutation({
    mutationFn: (nextMentorId: string) =>
      updateProject(projectId, { mentor_id: nextMentorId.trim() }),
    onSuccess: (updated) => {
      setMentorDialogOpen(false);
      setMentorBindError(null);
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.projects() });
      pushToast(
        updated.mentor_name
          ? `已将本课题指导老师设置为：${updated.mentor_name}`
          : '已解除当前课题的指导老师绑定',
        'success',
      );
    },
    onError: (err) => {
      if (err instanceof ApiError) {
        setMentorBindError(err.message || '未找到该指导老师账户 ID，请核对后重试');
        return;
      }
      const action = classifyApiError(err);
      setMentorBindError(
        action.kind === 'toast' || action.kind === 'error_state'
          ? action.message
          : '设置指导老师失败',
      );
    },
  });

  useEffect(() => {
    if (!error) return;
    const action = classifyApiError(error);
    if (action.kind === 'toast' && action.redirectTo) {
      pushToast(action.message, action.tone);
      navigate(action.redirectTo, { replace: true });
    }
  }, [error, navigate, pushToast]);

  const confirmMut = useMutation({
    mutationFn: (feedbackId: string) =>
      confirmFeedback(projectId, feedbackId, { placement_mode: 'acknowledge_only' }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.schedule(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.scheduleVersions(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.planningStagesDraft(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.mentorInspect(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.feedbacks(projectId) });
      pushToast('已确认指导意见', 'success');
    },
    onError: (err) => {
      const action = classifyApiError(err);
      pushToast(action.kind === 'error_state' ? action.message : '确认操作失败', 'error');
    },
  });

  if (isLoading) {
    return <div className="py-10 text-[13px] text-[var(--muted)]">正在加载课题工作台…</div>;
  }

  if (error || !overview) {
    const action = classifyApiError(error);
    return (
      <ErrorState
        message={action.kind === 'error_state' ? action.message : '无法加载课题概览'}
        traceId={action.kind === 'error_state' ? action.traceId : undefined}
        onRetry={() => void refetch()}
      />
    );
  }

  const activeTask = overview.recent_tasks.find((t) => t.status === 'in_progress');

  return (
    <div>
      <div className="mb-[18px] flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="app-page-title text-[20px] font-bold text-[var(--navy-dark)]">
            {overview.name}
          </h1>
          <p className="mt-[3px] flex flex-wrap items-center gap-2 text-[12.5px] text-[var(--muted)]">
            <span>
              {overview.field} · 指导教师：{overview.mentor_name || '暂未选择指导老师'} · 实验环境：{overview.gpu_spec}
            </span>
            <button
              type="button"
              onClick={() => {
                const curProj = projects.find((p) => p.id === projectId);
                setSelectedMentorId(curProj?.mentor_id ?? '');
                setMentorDialogOpen(true);
              }}
              className="inline-flex items-center gap-1 rounded-[5px] border border-[#93b4dc] bg-[#f4f8fe] px-2 py-0.5 text-[11.5px] font-medium text-[var(--primary-navy)] hover:bg-[#e8f1fd]"
            >
              <UserCheck className="h-3 w-3" />
              选择/更换指导老师
            </button>
          </p>
        </div>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => navigate(`/student/${projectId}/planning/candidates`)}
            className="rounded-[7px] border border-[var(--line-strong)] bg-white px-[13px] py-[6.5px] text-[12.5px] font-medium hover:bg-[var(--surface-hover)]"
          >
            选题与规划
          </button>
          <button
            type="button"
            onClick={() => navigate(`/student/${projectId}/qa`)}
            className="rounded-[7px] bg-[var(--primary-navy)] px-[13px] py-[6.5px] text-[12.5px] font-medium text-white hover:bg-[#163a69]"
          >
            进入科研问答
          </button>
        </div>
      </div>

      <div className="mb-4 grid grid-cols-4 gap-3.5">
        <StatCard
          label="本课题文献"
          value={overview.stats.paper_count}
          unit="篇"
          sub={`${overview.stats.annotation_count} 条原文页码批注`}
        />
        <StatCard
          label="阶段完成率"
          value={overview.completion_pct}
          unit="%"
          sub={`当前执行：${activeTask?.task_code || '—'}`}
        />
        <StatCard
          label="实验档案"
          value={overview.stats.experiment_count}
          unit="组"
          sub="参数与数据集版本已记录"
        />
        <StatCard
          label="导师意见"
          value={overview.feedbacks.length}
          unit="条"
          sub={
            overview.stats.unread_feedback_count > 0
              ? `含 ${overview.stats.unread_feedback_count} 条新指导待确认`
              : '已全部查看'
          }
        />
      </div>

      <div className="mb-4 rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-2">
            <StatusTag tone="blue">当前研究问题</StatusTag>
            <strong className="text-[14.5px] text-[var(--navy-dark)]">
              {overview.research_question}
            </strong>
          </div>
          <StatusTag>目标方向：{overview.career_goal}</StatusTag>
        </div>
        <StageStepper currentStageIdx={overview.current_stage_idx} />
      </div>

      <div className="grid grid-cols-[minmax(0,1.65fr)_minmax(300px,1fr)] items-start gap-4">
        <div className="flex flex-col gap-3.5">
          <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
            <div className="mb-3 flex items-center justify-between">
              <h2 className="text-[14.5px] font-bold text-[var(--navy-dark)]">近期任务与验证结果</h2>
              <button
                type="button"
                onClick={() => navigate(`/student/${projectId}/experiments/archives`)}
                className="rounded-[6px] px-2.5 py-1 text-[12px] font-medium text-[var(--primary-navy)] hover:bg-[var(--primary-soft)]"
              >
                全部实验档案
              </button>
            </div>
            {overview.recent_tasks.length === 0 ? (
              <EmptyState title="暂无任务记录" description="前往科研规划生成阶段任务计划。" />
            ) : (
              <div className="overflow-x-auto rounded-[9px] border border-[var(--line)]">
                <table className="w-full border-collapse text-left text-[12.5px]">
                  <thead>
                    <tr className="border-b border-[var(--line)] bg-[#f7f9fc] text-[11.5px] font-semibold text-[var(--muted)]">
                      <th className="px-3.5 py-2.5">任务</th>
                      <th className="px-3.5 py-2.5 whitespace-nowrap">周期</th>
                      <th className="px-3.5 py-2.5">状态</th>
                      <th className="px-3.5 py-2.5">实验结论 / 产出</th>
                    </tr>
                  </thead>
                  <tbody>
                    {overview.recent_tasks.map((t) => (
                      <tr key={t.id} className="border-b border-[#eef2f6] last:border-b-0 hover:bg-[#fafcfe]">
                        <td className="px-3.5 py-2.5">
                          <strong className="text-[var(--navy-dark)]">
                            {t.task_code} · {t.title}
                          </strong>
                        </td>
                        <td className="px-3.5 py-2.5 whitespace-nowrap">{t.week_range}</td>
                        <td className="px-3.5 py-2.5">
                          <StatusTag
                            tone={
                              t.status === 'done'
                                ? 'green'
                                : t.status === 'in_progress'
                                  ? 'blue'
                                  : t.status === 'refining'
                                    ? 'red'
                                    : 'amber'
                            }
                          >
                            {t.status === 'done'
                              ? '已完成'
                              : t.status === 'in_progress'
                                ? '进行中'
                                : t.status === 'refining'
                                  ? '修改细化'
                                  : '待开展'}
                          </StatusTag>
                        </td>
                        <td className="px-3.5 py-2.5">
                          <div>{t.verdict}</div>
                          <div className="text-[11.5px] text-[var(--muted)]">{t.deliverable}</div>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </div>

          <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
            <div className="mb-3 flex items-center justify-between gap-2">
              <h2 className="text-[14.5px] font-bold text-[var(--navy-dark)]">我的课题列表</h2>
              <span className="text-[12px] text-[var(--muted)]">
                各课题文献、笔记、实验与问答上下文相互独立
              </span>
            </div>
            <div className="grid grid-cols-2 gap-3.5">
              {projects.map((pr) => {
                const isCurrent = pr.id === projectId;
                return (
                  <div
                    key={pr.id}
                    className={`rounded-[12px] border px-4 py-3.5 ${
                      isCurrent
                        ? 'border-[#93b4dc] bg-[#f8fbff]'
                        : 'border-[var(--line)] bg-[var(--surface-subtle)]'
                    }`}
                  >
                    <div className="flex items-center justify-between">
                      <StatusTag tone={isCurrent ? 'blue' : 'neutral'}>{pr.code}</StatusTag>
                      <span className="tabular-nums text-[12px] text-[var(--muted)]">
                        进度 {pr.completion_pct}%
                      </span>
                    </div>
                    <div className="mt-1.5 font-bold text-[var(--navy-dark)]">{pr.name}</div>
                    <div className="mt-0.5 text-[11.5px] text-[var(--muted)]">
                      {pr.paper_count} 篇文献 · {pr.experiment_count} 组实验
                    </div>
                    <div className="mt-2 h-1.5 overflow-hidden rounded-full bg-[#e6ecf2]">
                      <span
                        className="block h-full rounded-full bg-[var(--primary-navy)]"
                        style={{ width: `${pr.completion_pct}%` }}
                      />
                    </div>
                    <div className="mt-3 flex items-center justify-between">
                      <span className="text-[11.5px] text-[var(--muted)]">{pr.field}</span>
                      {isCurrent ? (
                        <StatusTag tone="green">当前课题</StatusTag>
                      ) : (
                        <button
                          type="button"
                          onClick={() => {
                            pushToast(`已切换课题空间：${pr.code}`);
                            navigate(`/student/${pr.id}/workspace`);
                          }}
                          className="rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[12px] font-medium hover:bg-[var(--surface-hover)]"
                        >
                          切换课题
                        </button>
                      )}
                    </div>
                  </div>
                );
              })}
            </div>
          </div>
        </div>

        <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
          <div className="mb-3 flex items-center justify-between">
            <h2 className="text-[14.5px] font-bold text-[var(--navy-dark)]">导师指导意见</h2>
            <span className="text-[11.5px] text-[var(--muted)]">
              {overview.mentor_name ? `来自 ${overview.mentor_name}` : '待绑定指导老师'}
            </span>
          </div>

          {overview.feedbacks.length === 0 ? (
            <EmptyState
              title="暂无指导记录"
              description="当前课题尚未收到导师批注与指导意见，数据与其它课题完全隔离。"
            />
          ) : (
            <div className="space-y-2.5">
              {overview.feedbacks.map((fb) => {
                const unread = fb.status === 'unread';
                return (
                  <div
                    key={fb.id}
                    className={`rounded-[8px] border p-3 ${
                      unread
                        ? 'border-[#f1c8c6] bg-[#fff9f8]'
                        : 'border-[var(--line)] bg-[var(--surface-subtle)]'
                    }`}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <StatusTag tone={unread ? 'red' : 'blue'}>
                        {fb.category} · {fb.target_ref}
                      </StatusTag>
                      <span className="text-[11px] text-[var(--muted)]">{fb.created_at}</span>
                    </div>
                    <p className="mt-2 text-[12.5px] leading-relaxed text-[var(--ink)]">
                      {fb.content}
                    </p>
                    {unread ? (
                      <div className="mt-2.5 flex flex-wrap items-center gap-2">
                        <button
                          type="button"
                          onClick={() =>
                            navigate(
                              `/student/${projectId}/experiments/schedule?feedback=${encodeURIComponent(fb.id)}`,
                            )
                          }
                          className="rounded-[6px] border border-[#c9dbf3] bg-[var(--primary-soft)] px-2.5 py-1 text-[12px] font-semibold text-[var(--primary-navy)] hover:bg-[#dce8f8]"
                        >
                          去排期查看详情并选位置确认
                        </button>
                        <button
                          type="button"
                          disabled={confirmMut.isPending}
                          onClick={() => confirmMut.mutate(fb.id)}
                          className="rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[11.5px] font-medium text-[var(--ink-secondary)] hover:bg-[var(--surface-hover)]"
                        >
                          {confirmMut.isPending ? '处理中…' : '仅确认已读'}
                        </button>
                      </div>
                    ) : (
                      <div className="mt-2 text-[11px] text-[var(--green)]">
                        已确认 {fb.confirmed_at ? `· ${fb.confirmed_at}` : ''}
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          )}
        </div>
      </div>

      <Dialog
        open={mentorDialogOpen}
        onOpenChange={(open) => {
          setMentorDialogOpen(open);
          if (!open) setMentorBindError(null);
        }}
      >
        <DialogContent
          title="绑定或更换本课题指导老师"
          description="输入指导老师的账户 ID 或登录账号完成绑定；显式选择上传的排期、成果文件、实验记录与冻结报告才会同步给对应老师。"
          maxWidth="max-w-md"
        >
          <div className="space-y-3 text-[12.5px]">
            <div>
              <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                指导老师账户 ID
              </label>
              <input
                aria-label="输入指导老师账户ID"
                value={selectedMentorId}
                onChange={(e) => {
                  setSelectedMentorId(e.target.value);
                  if (mentorBindError) setMentorBindError(null);
                }}
                placeholder="输入导师账户 ID 或登录账号（留空保存将解除绑定）"
                className={`w-full rounded-[7px] border px-3 py-2 text-[12.5px] outline-none ${
                  mentorBindError
                    ? 'border-[#e03131] bg-[#fff9f9]'
                    : 'border-[var(--line-strong)] focus:border-[var(--primary-navy)]'
                }`}
              />
              {mentorBindError && (
                <p className="mt-1.5 text-[12px] font-medium text-[#c92a2a]">{mentorBindError}</p>
              )}
            </div>
            <div className="flex justify-end gap-2 pt-2">
              {overview.mentor_name && (
                <button
                  type="button"
                  disabled={bindMentorMut.isPending}
                  onClick={() => bindMentorMut.mutate('')}
                  className="mr-auto rounded-[7px] border border-[#f1c8c6] bg-[var(--crimson-soft)] px-3 py-1.5 text-[12px] font-medium text-[var(--crimson)]"
                >
                  解除绑定
                </button>
              )}
              <button
                type="button"
                onClick={() => setMentorDialogOpen(false)}
                className="rounded-[7px] border border-[var(--line-strong)] bg-white px-3.5 py-1.5 text-[12px]"
              >
                取消
              </button>
              <button
                type="button"
                disabled={bindMentorMut.isPending}
                onClick={() => bindMentorMut.mutate(selectedMentorId)}
                className="rounded-[7px] bg-[var(--primary-navy)] px-4 py-1.5 text-[12px] font-semibold text-white hover:bg-[#163a69] disabled:opacity-50"
              >
                {bindMentorMut.isPending ? '保存中…' : '确认绑定'}
              </button>
            </div>
          </div>
        </DialogContent>
      </Dialog>
    </div>
  );
}
