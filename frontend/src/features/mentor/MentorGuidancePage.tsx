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
import { useMentorNoticeStore } from '@/stores/useMentorNoticeStore';
import { useUiStore } from '@/stores/useUiStore';
import { ApiError } from '@/types/api';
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
    refetchInterval: 10_000,
    refetchOnWindowFocus: true,
  });

  const { data: inspect, error: inspectError } = useQuery({
    queryKey: qk.mentorInspect(projectId),
    queryFn: () => getMentorInspect(projectId),
    refetchInterval: 10_000,
    refetchOnWindowFocus: true,
    retry: (count, err) => {
      if (err instanceof ApiError && (err.http_status === 404 || err.http_status === 403)) {
        return false;
      }
      return count < 1;
    },
  });

  useEffect(() => {
    if (
      inspectError instanceof ApiError &&
      (inspectError.http_status === 404 || inspectError.http_status === 403) &&
      overview
    ) {
      const stillExists = overview.students.some(
        (s) =>
          s.project_id === projectId ||
          s.related_projects?.some((rp) => rp.project_id === projectId),
      );
      if (stillExists) return;
      const fallbackProj = overview.students[0]?.project_id;
      pushToast('该课题已被学生移除，已自动同步至最新课题', 'default');
      if (fallbackProj && fallbackProj !== projectId) {
        navigate(`/mentor/projects/${fallbackProj}/guidance`, { replace: true });
      } else {
        navigate('/mentor/overview', { replace: true });
      }
    }
  }, [inspectError, overview, projectId, navigate, pushToast]);

  const markProjectNoticesRead = useMentorNoticeStore((s) => s.markProjectNoticesRead);
  useEffect(() => {
    if (overview?.notifications) {
      markProjectNoticesRead(projectId, overview.notifications, {
        studentId: inspect?.student_id,
        studentName: inspect?.student_name,
      });
    }
  }, [projectId, overview?.notifications, inspect?.student_id, inspect?.student_name, markProjectNoticesRead]);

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

  const studentOptions = useMemo(() => {
    const raw =
      overview && overview.students.length > 0
        ? overview.students
        : [
            {
              student_id: 'stu-lin',
              project_id: 'proj-a',
              student_name: '林同学',
              project_name: '低资源场景下的检索增强问答研究',
              related_projects: [
                {
                  project_id: 'proj-a',
                  project_name: '低资源场景下的检索增强问答研究',
                  selected_topic_title: '查询重写与轻量重排序的低算力组合优化',
                  completion_pct: 62,
                  is_primary: true,
                },
              ],
            },
          ];
    const seen = new Set<string>();
    return raw.filter((item) => {
      const k = item.student_id || item.student_name;
      if (seen.has(k)) return false;
      seen.add(k);
      return true;
    });
  }, [overview]);

  const activeStudentOptionValue = useMemo(() => {
    const matched = studentOptions.find(
      (item) =>
        item.project_id === projectId ||
        item.related_projects?.some((rp) => rp.project_id === projectId),
    );
    return matched?.project_id || projectId;
  }, [studentOptions, projectId]);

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

          {/* Topic Modification & Switching History inside the single bound student view */}
          <div className="mt-3 rounded-[9px] border border-[#dce6f2] bg-[#f8fbff] p-3 text-[12px]">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <strong className="text-[var(--navy-dark)]">
                课题修改与切换记录（{inspect.student_name}）
              </strong>
              {(inspect.related_projects?.length ?? 0) > 1 && (
                <div className="flex flex-wrap items-center gap-1.5">
                  <span className="text-[11px] text-[var(--muted)]">该学生名下课题切换：</span>
                  {inspect.related_projects?.map((rp) => (
                    <button
                      key={rp.project_id}
                      type="button"
                      onClick={() => navigate(`/mentor/projects/${rp.project_id}/guidance`)}
                      className={`rounded-[5px] border px-2 py-0.5 text-[11px] font-medium ${
                        rp.project_id === projectId
                          ? 'border-[var(--primary-navy)] bg-[var(--primary-navy)] text-white'
                          : 'border-[var(--line-strong)] bg-white text-[var(--ink-secondary)] hover:border-[var(--primary-navy)]'
                      }`}
                    >
                      {rp.project_name}
                    </button>
                  ))}
                </div>
              )}
            </div>
            {(inspect.topic_history?.length ?? 0) > 0 ? (
              <div className="mt-2 space-y-1.5">
                {inspect.topic_history?.slice(0, 5).map((tc) => (
                  <div
                    key={tc.id}
                    className="flex flex-wrap items-center justify-between gap-2 rounded-[6px] border border-[var(--line)] bg-white px-2.5 py-1.5 text-[11.5px]"
                  >
                    <div className="min-w-0">
                      <span className="mr-1.5 rounded bg-[var(--primary-soft)] px-1.5 py-0.5 text-[10.5px] font-semibold text-[var(--primary-navy)]">
                        {tc.action === 'switched'
                          ? '课题切换'
                          : tc.action === 'manual_updated'
                            ? '课题修改'
                            : tc.action === 'unselected'
                              ? '取消选题'
                              : tc.action === 'project_created'
                                ? '新增课题'
                                : tc.action === 'project_deleted'
                                  ? '移除课题'
                                  : '选定课题'}
                      </span>
                      <strong className="text-[var(--navy-dark)]">{tc.current_title}</strong>
                      {tc.previous_title && tc.previous_title !== tc.current_title && (
                        <span className="ml-1.5 text-[var(--muted)]">
                          （原：{tc.previous_title}）
                        </span>
                      )}
                    </div>
                    <span className="shrink-0 text-[11px] text-[var(--muted)]">{tc.changed_at}</span>
                  </div>
                ))}
              </div>
            ) : (
              <div className="mt-1 text-[11.5px] text-[var(--muted)]">
                当前保持选定课题「{inspect.selected_candidate_title || inspect.selected_question}」，暂无换题记录；后续若学生修改或重选课题将在此统一记录。
              </div>
            )}
          </div>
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
              绑定学生
            </label>
            <select
              aria-label="学生与课题"
              value={activeStudentOptionValue}
              onChange={(e) => navigate(`/mentor/projects/${e.target.value}/guidance`)}
              className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-2 text-[12.5px]"
            >
              {studentOptions.map((item) => (
                <option key={item.student_id || item.project_id} value={item.project_id}>
                  {item.student_name}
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
