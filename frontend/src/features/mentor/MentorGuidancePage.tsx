import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Target } from 'lucide-react';
import { useEffect, useMemo, useState, type FormEvent } from 'react';
import { useNavigate, useParams, useSearchParams } from 'react-router-dom';
import { EmptyState } from '@/components/common/EmptyState';
import { ErrorState } from '@/components/common/ErrorState';
import { StatusTag } from '@/components/common/StatusTag';
import {
  createFeedback,
  getMentorInspect,
  getMentorOverview,
  listFeedbacks,
} from '@/services/api/mentor';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';
import type { MentorMode } from '@/types/domain';

const MODE_LABELS: Record<MentorMode, string> = {
  fixed: '已指定课题',
  scoped: '限定研究方向',
  multiple: '提供多个候选',
  open: '允许自主选题',
};

export function MentorGuidancePage() {
  const { projectId = 'proj-a' } = useParams<{ projectId: string }>();
  const [searchParams] = useSearchParams();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);

  const [targetRef, setTargetRef] = useState('实验 E02 v2.1');
  const [category, setCategory] = useState('实验设计');
  const [content, setContent] = useState(
    '请在 E03 中按单跳事实题与多跳复杂题分别统计单次响应耗时，并补充统计显著性检验。',
  );

  const { data: overview } = useQuery({
    queryKey: qk.mentorOverview(),
    queryFn: getMentorOverview,
  });

  const { data: inspect } = useQuery({
    queryKey: qk.mentorInspect(projectId),
    queryFn: () => getMentorInspect(projectId),
  });

  const targetOptions = useMemo(() => {
    const items: string[] = [];
    if (inspect) {
      const topicShort = (inspect.selected_candidate_title || inspect.selected_question || '').slice(
        0,
        26,
      );
      if (topicShort) {
        items.push(`选题方向：${topicShort}`);
      }
      for (const st of inspect.stages ?? []) {
        items.push(`计划任务 ${st.task_code}`);
      }
      for (const exp of inspect.experiments) {
        items.push(`实验 ${exp.exp_code} ${exp.version_tag}`);
      }
      for (const rep of inspect.reports) {
        items.push(rep.title);
      }
    }
    if (items.length === 0) {
      return ['选题方向与开题方案', '实验 E02 v2.1', '阶段研究报告', '计划任务 E03'];
    }
    return Array.from(new Set(items));
  }, [inspect]);

  useEffect(() => {
    const paramTarget = searchParams.get('target');
    const paramCategory = searchParams.get('category');
    if (paramTarget) {
      setTargetRef(paramTarget);
    } else if (targetOptions[0]) {
      setTargetRef((prev) => (prev ? prev : targetOptions[0] ?? '选题方向与开题方案'));
    }
    if (paramCategory) {
      setCategory(paramCategory);
    }
  }, [searchParams, targetOptions]);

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
        target_ref: targetRef.trim() || '选题与进度规划',
        category,
        content: content.trim(),
      }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: qk.mentorFeedbacks(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.mentorOverview() });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      pushToast('指导建议已发送至学生课题空间，学生确认后将同步至进度排期', 'success');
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

  const studentOptions =
    overview && overview.students.length > 0
      ? overview.students
      : [
          {
            project_id: 'proj-a',
            student_name: '林同学',
            project_name: '低资源场景下的检索增强问答研究',
          },
          {
            project_id: 'proj-b',
            student_name: '林同学',
            project_name: '跨模态医学影像小样本分割研究',
          },
        ];

  return (
    <div className="space-y-4">
      <div>
        <h1 className="app-page-title text-[20px] font-bold text-[var(--navy-dark)]">
          指导意见与选题进度建议
        </h1>
        <p className="mt-[3px] text-[12.5px] text-[var(--muted)]">
          查看学生当前选题方向与阶段工作进展，针对选题、计划任务、实验版本或报告下发建议并跟踪学生回执
        </p>
      </div>

      {/* Live Student Topic & Work Progress Snapshot */}
      {inspect && (
        <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-4 shadow-[var(--shadow-sm)]">
          <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <Target className="h-4 w-4 text-[var(--primary-navy)]" />
              <strong className="text-[14px] text-[var(--navy-dark)]">
                {inspect.student_name} · 当前选题与工作进度速览
              </strong>
              {inspect.mentor_mode && (
                <StatusTag tone="blue">{MODE_LABELS[inspect.mentor_mode]}</StatusTag>
              )}
              <StatusTag tone="neutral">整体完成度 {inspect.completion_pct ?? 0}%</StatusTag>
            </div>
            <button
              type="button"
              onClick={() => navigate(`/mentor/projects/${projectId}/experiments?tab=progress`)}
              className="text-[12px] font-medium text-[var(--primary-navy)] hover:underline"
            >
              查看完整选题与排期明细 →
            </button>
          </div>

          <div className="text-[12.5px] text-[var(--ink)]">
            <strong>当前选题/研究问题：</strong>
            {inspect.selected_candidate_title || inspect.selected_question}
          </div>
          {inspect.mentor_topic_detail && (
            <div className="mt-1 text-[12px] text-[var(--ink-secondary)]">
              <strong>课题/范围要求：</strong>
              {inspect.mentor_topic_detail}
            </div>
          )}

          {(inspect.stages ?? []).length > 0 && (
            <div className="mt-2.5 flex flex-wrap items-center gap-1.5 text-[11.5px]">
              <span className="text-[var(--muted)]">点击快速关联阶段给建议：</span>
              {(inspect.stages ?? []).map((st) => (
                <button
                  key={st.id}
                  type="button"
                  onClick={() => {
                    setTargetRef(`计划任务 ${st.task_code}`);
                    setCategory('进度提醒');
                  }}
                  className="rounded-[6px] border border-[var(--line-strong)] bg-[var(--surface-subtle)] px-2 py-0.5 text-[var(--ink-secondary)] hover:border-[var(--crimson)] hover:text-[var(--crimson)]"
                >
                  {st.task_code} · {st.title.replace(st.task_code, '').trim().slice(0, 12)}（
                  {st.status === 'done'
                    ? '已完成'
                    : st.status === 'in_progress'
                      ? '进行中'
                      : '待开展'}
                  ）
                </button>
              ))}
            </div>
          )}
        </div>
      )}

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
              {studentOptions.map((item) => (
                <option key={item.project_id} value={item.project_id}>
                  {item.student_name} · {item.project_name}
                </option>
              ))}
            </select>
          </div>

          <div className="mb-3.5 grid grid-cols-2 gap-3.5">
            <div>
              <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                关联对象（可选取或直接输入）
              </label>
              <input
                aria-label="关联对象"
                list="mentor-target-options"
                value={targetRef}
                onChange={(e) => setTargetRef(e.target.value)}
                placeholder="如：选题方向 / 计划任务 E02 / 实验 E02 v2.1"
                className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-2 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
              />
              <datalist id="mentor-target-options">
                {targetOptions.map((opt) => (
                  <option key={opt} value={opt} />
                ))}
              </datalist>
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
                <option value="选题建议">选题建议</option>
                <option value="进度提醒">进度提醒</option>
                <option value="实验设计">实验设计</option>
                <option value="方法实现">方法实现</option>
                <option value="文献补充">文献补充</option>
              </select>
            </div>
          </div>

          <div className="mb-3.5">
            <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
              具体指导建议
            </label>
            <textarea
              rows={4}
              aria-label="具体指导建议"
              value={content}
              onChange={(e) => setContent(e.target.value)}
              placeholder="针对学生的选题聚焦度、实现方案可行性或当前阶段任务滞后点提出明确建议…"
              className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-2 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
            />
          </div>

          <div className="flex items-center justify-between">
            <span className="text-[12px] text-[var(--muted)]">
              提交后同步至学生端「课题概览」，学生确认后自动关联至排期任务
            </span>
            <button
              type="submit"
              disabled={sendMut.isPending || !content.trim()}
              className="rounded-[7px] bg-[var(--crimson)] px-3.5 py-1.5 text-[12.5px] font-medium text-white hover:bg-[#9e312e] disabled:opacity-50"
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
            <EmptyState
              title="暂无历史指导意见"
              description="下发后的指导意见及学生确认回执将展示在此处。"
            />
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
