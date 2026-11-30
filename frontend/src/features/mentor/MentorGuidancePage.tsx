import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useState, type FormEvent } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { EmptyState } from '@/components/common/EmptyState';
import { ErrorState } from '@/components/common/ErrorState';
import { StatusTag } from '@/components/common/StatusTag';
import { createFeedback, listFeedbacks } from '@/services/api/mentor';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';

export function MentorGuidancePage() {
  const { projectId = 'proj-a' } = useParams<{ projectId: string }>();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);

  const [targetRef, setTargetRef] = useState('实验 E02 v2.1');
  const [category, setCategory] = useState('实验设计');
  const [content, setContent] = useState(
    '请在 E03 中按单跳事实题与多跳复杂题分别统计单次响应耗时，并补充统计显著性检验。',
  );

  const {
    data: feedbacks = [],
    isLoading,
    error,
    refetch,
  } = useQuery({
    queryKey: qk.mentorFeedbacks(projectId),
    queryFn: () => listFeedbacks(projectId),
    refetchInterval: 30000,
    refetchOnWindowFocus: true,
  });

  const sendMut = useMutation({
    mutationFn: () =>
      createFeedback(projectId, {
        target_ref: targetRef,
        category,
        content,
      }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: qk.mentorFeedbacks(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      pushToast('指导意见已发送至学生课题空间', 'success');
    },
    onError: (err) => {
      const action = classifyApiError(err);
      pushToast(action.kind === 'error_state' ? action.message : '发送失败', 'error');
    },
  });

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (!content.trim()) return;
    sendMut.mutate();
  };

  return (
    <div>
      <div className="mb-[18px]">
        <h1 className="app-page-title text-[20px] font-bold text-[var(--navy-dark)]">指导意见管理</h1>
        <p className="mt-[3px] text-[12.5px] text-[var(--muted)]">
          针对具体实验版本、阶段报告或计划任务发送指导意见，同步至学生课题空间并跟踪确认回执
        </p>
      </div>

      <div className="grid grid-cols-[minmax(0,1.06fr)_minmax(0,1fr)] items-start gap-4">
        <form
          onSubmit={handleSubmit}
          className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]"
        >
          <h2 className="mb-3.5 text-[14.5px] font-bold text-[var(--navy-dark)]">填写指导意见</h2>

          <div className="mb-3.5">
            <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
              学生与课题
            </label>
            <select
              aria-label="学生与课题"
              value={projectId}
              onChange={(e) => navigate(`/mentor/projects/${e.target.value}/guidance`)}
              className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-2 text-[12.5px]"
            >
              <option value="proj-a">林同学 · 低资源场景下的检索增强问答研究</option>
              <option value="proj-b">林同学 · 跨模态医学影像小样本分割研究</option>
            </select>
          </div>

          <div className="mb-3.5 grid grid-cols-2 gap-3.5">
            <div>
              <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                关联对象（必填）
              </label>
              <select
                aria-label="关联对象"
                value={targetRef}
                onChange={(e) => setTargetRef(e.target.value)}
                className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-2 text-[12.5px]"
              >
                <option value="实验 E02 v2.1">实验 E02 v2.1</option>
                <option value="阶段研究报告">阶段研究报告</option>
                <option value="计划任务 E03">计划任务 E03</option>
              </select>
            </div>
            <div>
              <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                意见类别
              </label>
              <select
                aria-label="意见类别"
                value={category}
                onChange={(e) => setCategory(e.target.value)}
                className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-2 text-[12.5px]"
              >
                <option value="实验设计">实验设计</option>
                <option value="文献补充">文献补充</option>
                <option value="进度提醒">进度提醒</option>
              </select>
            </div>
          </div>

          <div className="mb-3.5">
            <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
              具体建议
            </label>
            <textarea
              rows={4}
              value={content}
              onChange={(e) => setContent(e.target.value)}
              className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-2 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
            />
          </div>

          <div className="flex items-center justify-between">
            <span className="text-[12px] text-[var(--muted)]">提交后同步至学生端「课题概览」</span>
            <button
              type="submit"
              disabled={sendMut.isPending}
              className="rounded-[7px] bg-[var(--crimson)] px-3.5 py-1.5 text-[12.5px] font-medium text-white hover:bg-[#9e312e]"
            >
              {sendMut.isPending ? '发送中…' : '发送意见'}
            </button>
          </div>
        </form>

        <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
          <h2 className="mb-3.5 text-[14.5px] font-bold text-[var(--navy-dark)]">
            历史指导记录（{feedbacks.length}）
          </h2>

          {isLoading ? (
            <div className="text-[12.5px] text-[var(--muted)]">正在加载记录…</div>
          ) : error ? (
            <ErrorState message="加载指导记录失败" onRetry={() => void refetch()} />
          ) : feedbacks.length === 0 ? (
            <EmptyState title="暂无历史指导意见" description="下发后的指导意见及学生确认回执将展示在此处。" />
          ) : (
            <div className="space-y-2.5">
              {feedbacks.map((f) => {
                const unread = f.status === 'unread';
                return (
                  <div
                    key={f.id}
                    className="rounded-[10px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3"
                  >
                    <div className="flex items-center justify-between gap-2">
                      <StatusTag tone={unread ? 'amber' : 'green'}>
                        {unread ? '待学生查看' : '已确认'} · {f.category}
                      </StatusTag>
                      <span className="text-[11px] text-[var(--muted)]">
                        {f.confirmed_at ? `确认于 ${f.confirmed_at}` : f.created_at}
                      </span>
                    </div>
                    <div className="mt-1.5 text-[12px] font-semibold text-[var(--navy-dark)]">
                      关联：{f.target_ref}
                    </div>
                    <p className="mt-1 text-[12.5px] text-[var(--ink)]">{f.content}</p>
                  </div>
                );
              })}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
