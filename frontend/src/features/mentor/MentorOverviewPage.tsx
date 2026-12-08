import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { BellRing, CheckCheck, UserMinus, UserPlus } from 'lucide-react';
import { useState, type FormEvent } from 'react';
import { useNavigate } from 'react-router-dom';
import { ErrorState } from '@/components/common/ErrorState';
import { StatCard } from '@/components/common/StatCard';
import { StatusTag } from '@/components/common/StatusTag';
import { Dialog, DialogContent } from '@/components/ui/Dialog';
import { fetchMe } from '@/services/api/auth';
import {
  addMentorStudent,
  getMentorOverview,
  removeMentorStudent,
} from '@/services/api/mentor';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { isMentorNoticeUnread, useMentorNoticeStore } from '@/stores/useMentorNoticeStore';
import { useUiStore } from '@/stores/useUiStore';
import type {
  MentorMode,
  MentorSubmissionNotification,
  RiskLevel,
  TaskStatus,
} from '@/types/domain';

const RISK_META: Record<RiskLevel, { label: string; tone: 'red' | 'amber' | 'green'; barColor: string }> = {
  lagging: { label: '进度滞后', tone: 'red', barColor: 'bg-[var(--crimson)]' },
  tuning: { label: '指标待调优', tone: 'amber', barColor: 'bg-[#d97706]' },
  normal: { label: '正常', tone: 'green', barColor: 'bg-[var(--primary-navy)]' },
};

const MODE_LABELS: Record<MentorMode, string> = {
  fixed: '已指定课题',
  scoped: '限定研究范围',
  multiple: '多候选比选',
  open: '自主选题',
};

function stageDotClass(status: TaskStatus): string {
  switch (status) {
    case 'done':
      return 'border-[#9ed5c5] bg-[var(--green-soft)] text-[var(--green)]';
    case 'in_progress':
      return 'border-[#b9d3f5] bg-[#eef5ff] text-[var(--primary-navy)]';
    case 'refining':
      return 'border-[#f1c8c6] bg-[var(--crimson-soft)] text-[var(--crimson)]';
    default:
      return 'border-[#f3d19e] bg-[var(--amber-soft)] text-[var(--amber)]';
  }
}

function stageShortStatus(status: TaskStatus): string {
  switch (status) {
    case 'done':
      return '完成';
    case 'in_progress':
      return '进行中';
    case 'refining':
      return '细化';
    default:
      return '待开展';
  }
}

export function MentorOverviewPage() {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);
  const [selectedStudentKey, setSelectedStudentKey] = useState<string>('all');
  const [addStudentOpen, setAddStudentOpen] = useState(false);
  const [stuLoginName, setStuLoginName] = useState('');
  const [stuName, setStuName] = useState('');
  const [stuPassword, setStuPassword] = useState('');
  const [stuGrade, setStuGrade] = useState('');
  const [stuMajor, setStuMajor] = useState('');
  const [stuProjectName, setStuProjectName] = useState('');
  const [stuMentorMode, setStuMentorMode] = useState<MentorMode>('open');
  const [stuTopicDetail, setStuTopicDetail] = useState('');
  const [confirmRemoveId, setConfirmRemoveId] = useState<string | null>(null);

  const readNoticeIds = useMentorNoticeStore((s) => s.readIds);
  const { data: meInfo } = useQuery({
    queryKey: qk.me(),
    queryFn: fetchMe,
  });
  const markNoticeRead = useMentorNoticeStore((s) => s.markNoticeRead);
  const markProjectNoticesRead = useMentorNoticeStore((s) => s.markProjectNoticesRead);
  const markAllNoticesRead = useMentorNoticeStore((s) => s.markAllNoticesRead);

  const addStuMut = useMutation({
    mutationFn: () =>
      addMentorStudent({
        login_name: stuLoginName.trim(),
        name: stuName.trim() || stuLoginName.trim(),
        password: stuPassword.trim() || undefined,
        grade: stuGrade.trim() || undefined,
        major: stuMajor.trim() || undefined,
        project_name: stuProjectName.trim() || undefined,
        mentor_mode: stuMentorMode,
        mentor_topic_detail: stuTopicDetail.trim() || undefined,
      }),
    onSuccess: (res) => {
      setAddStudentOpen(false);
      setStuLoginName('');
      setStuName('');
      setStuPassword('');
      setStuGrade('');
      setStuMajor('');
      setStuProjectName('');
      setStuTopicDetail('');
      void queryClient.invalidateQueries({ queryKey: qk.mentorOverview() });
      pushToast(
        res.created_new_account
          ? `已创建并添加学生「${res.student_name}」（账号：${res.login_name}）`
          : `已关联已有学生「${res.student_name}」至课题组`,
        'success',
      );
    },
    onError: (err) => {
      const action = classifyApiError(err);
      pushToast(
        action.kind === 'toast' || action.kind === 'error_state'
          ? action.message
          : '添加指导学生失败',
        'error',
      );
    },
  });

  const removeStuMut = useMutation({
    mutationFn: (sid: string) => removeMentorStudent(sid),
    onSuccess: () => {
      setConfirmRemoveId(null);
      setSelectedStudentKey('all');
      void queryClient.invalidateQueries({ queryKey: qk.mentorOverview() });
      pushToast('已解除与该学生的指导关联', 'default');
    },
    onError: (err) => {
      setConfirmRemoveId(null);
      const action = classifyApiError(err);
      pushToast(
        action.kind === 'toast' || action.kind === 'error_state'
          ? action.message
          : '解除指导关联失败',
        'error',
      );
    },
  });

  const handleAddStudentSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (!stuLoginName.trim()) {
      pushToast('请输入学生登录账号', 'warning');
      return;
    }
    addStuMut.mutate();
  };

  const {
    data: overview,
    isLoading,
    error,
    refetch,
  } = useQuery({
    queryKey: qk.mentorOverview(),
    queryFn: getMentorOverview,
    refetchInterval: 10_000,
    refetchOnWindowFocus: true,
  });

  if (isLoading) {
    return <div className="py-8 text-[13px] text-[var(--muted)]">正在加载课题组学情总览…</div>;
  }

  if (error || !overview) {
    const action = classifyApiError(error);
    return (
      <ErrorState
        message={action.kind === 'error_state' ? action.message : '加载导师总览失败'}
        traceId={action.kind === 'error_state' ? action.traceId : undefined}
        onRetry={() => void refetch()}
      />
    );
  }

  const uniqueStudents = (() => {
    const seen = new Set<string>();
    return overview.students.filter((stu) => {
      const k = stu.student_id || stu.student_name;
      if (seen.has(k)) return false;
      seen.add(k);
      return true;
    });
  })();

  const firstProjectId = uniqueStudents[0]?.project_id;
  const allNotices = overview.notifications ?? [];
  const unreadNotices = allNotices.filter((n) => isMentorNoticeUnread(n, readNoticeIds));

  const unreadByStudent = new Map<string, MentorSubmissionNotification[]>();
  for (const n of unreadNotices) {
    const k = n.student_id || n.student_name;
    const list = unreadByStudent.get(k) ?? [];
    list.push(n);
    unreadByStudent.set(k, list);
  }

  const handleOpenSubmission = (notice: MentorSubmissionNotification) => {
    markNoticeRead(notice.id);
    markProjectNoticesRead(notice.project_id, allNotices, {
      studentId: notice.student_id,
      studentName: notice.student_name,
    });
    navigate(notice.target_path);
  };

  const openStudentPath = (
    stu: { project_id: string; student_id: string; student_name: string },
    path: string,
  ) => {
    markProjectNoticesRead(stu.project_id, allNotices, {
      studentId: stu.student_id,
      studentName: stu.student_name,
    });
    navigate(path);
  };

  const visibleStudents =
    selectedStudentKey === 'all'
      ? uniqueStudents
      : uniqueStudents.filter((s) => (s.student_id || s.student_name) === selectedStudentKey);

  return (
    <div>
      <div className="mb-[18px] flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="app-page-title text-[20px] font-bold text-[var(--navy-dark)]">
            学生选题与进度总览
          </h1>
          <p className="mt-[3px] flex flex-wrap items-center gap-2 text-[12.5px] text-[var(--muted)]">
            <span>
              {overview.group_name} · 查看指导学生的选题方向、阶段工作进度与实验结果，并下发针对性建议
            </span>
            {meInfo?.user && (
              <span className="rounded-[5px] border border-[#f1c8c6] bg-[var(--crimson-soft)] px-2 py-0.5 text-[11.5px] font-semibold text-[var(--crimson)]">
                我的导师账户 ID：{meInfo.user.login_name}（系统 ID：{meInfo.user.id}）
              </span>
            )}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={() => setAddStudentOpen(true)}
            className="inline-flex items-center gap-1.5 rounded-[7px] border border-[var(--line-strong)] bg-white px-[13px] py-[6.5px] text-[12.5px] font-semibold text-[var(--navy-dark)] hover:bg-[var(--surface-hover)]"
          >
            <UserPlus className="h-4 w-4 text-[var(--primary-navy)]" />
            添加指导学生
          </button>
          <button
            type="button"
            disabled={!firstProjectId}
            onClick={() => navigate(`/mentor/projects/${firstProjectId}/guidance`)}
            className="rounded-[7px] bg-[var(--crimson)] px-[13px] py-[6.5px] text-[12.5px] font-medium text-white hover:bg-[#9e312e] disabled:opacity-50"
          >
            填写指导意见
          </button>
        </div>
      </div>

      {/* Persistent Submission Notification Banner (never lost even if toast popup was missed) */}
      {unreadNotices.length > 0 && (
        <div
          role="region"
          aria-label="学生新提交提醒栏"
          className="mb-4 rounded-[11px] border border-[#f2b8bc] bg-[#fff8f8] px-4 py-3 shadow-[var(--shadow-sm)]"
        >
          <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2 text-[13px] font-bold text-[var(--crimson)]">
              <BellRing className="h-4 w-4 shrink-0" />
              <span>收到 {unreadNotices.length} 条学生新上传/提交内容（点击可直接进入对应核查界面）</span>
            </div>
            <button
              type="button"
              onClick={() => markAllNoticesRead(allNotices)}
              className="inline-flex items-center gap-1 rounded-[6px] border border-[#e9c2c5] bg-white px-2.5 py-1 text-[11.5px] font-medium text-[var(--ink-secondary)] hover:bg-[#fdeeee]"
            >
              <CheckCheck className="h-3.5 w-3.5" />
              全部标记已读
            </button>
          </div>
          <div className="grid grid-cols-2 gap-2 text-[12px]">
            {unreadNotices.slice(0, 4).map((n) => (
              <button
                key={n.id}
                type="button"
                onClick={() => handleOpenSubmission(n)}
                className="flex items-center justify-between gap-2 rounded-[8px] border border-[#f3ccd0] bg-white px-3 py-2 text-left transition-colors hover:border-[var(--crimson)] hover:bg-[#fff2f2]"
              >
                <div className="min-w-0">
                  <div className="truncate font-semibold text-[var(--navy-dark)]">
                    <span className="mr-1.5 inline-block h-2 w-2 rounded-full bg-[#e11d48]" />
                    {n.student_name} · {n.title}
                  </div>
                  <div className="truncate text-[11px] text-[var(--muted)]">
                    课题：{n.project_name} · {n.created_at}
                  </div>
                </div>
                <span className="shrink-0 text-[11.5px] font-semibold text-[var(--crimson)]">
                  查看 →
                </span>
              </button>
            ))}
          </div>
        </div>
      )}

      <div className="mb-4 grid grid-cols-4 gap-3.5">
        <StatCard label="指导学生" value={overview.total_students} unit="人" sub="研一至研三在研课题" />
        <StatCard
          label="正常推进"
          value={overview.normal_count}
          unit="人"
          valueColor="var(--green)"
          sub="按计划节点更新记录"
        />
        <StatCard
          label="需重点关注"
          value={overview.attention_count}
          unit="人"
          valueColor="var(--crimson)"
          sub="含指标波动与数据滞后项"
        />
        <StatCard
          label="待审阅材料"
          value={overview.pending_review_count}
          unit="份"
          sub="阶段实验报告与开题方案"
        />
      </div>

      <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
        <div className="mb-3 flex flex-wrap items-center justify-between gap-3">
          <h2 className="text-[14.5px] font-bold text-[var(--navy-dark)]">学生选题方向与工作推进明细</h2>
          <span className="text-[12px] text-[var(--muted)]">
            可查看每位学生的当前选题、各阶段任务进展、已同步实验记录并给予指导建议
          </span>
        </div>

        {/* Student Quick Filter Tags with Top-Left Red Dot for Unread Submissions */}
        <div
          role="group"
          aria-label="学生筛选标签"
          className="mb-3 flex flex-wrap items-center gap-2"
        >
          <button
            type="button"
            onClick={() => setSelectedStudentKey('all')}
            className={`rounded-[7px] border px-3 py-1 text-[12px] font-semibold transition-colors ${
              selectedStudentKey === 'all'
                ? 'border-[var(--primary-navy)] bg-[var(--primary-navy)] text-white'
                : 'border-[var(--line)] bg-[var(--surface-subtle)] text-[var(--ink-secondary)] hover:bg-[var(--surface-hover)]'
            }`}
          >
            全部学生 ({uniqueStudents.length})
          </button>
          {uniqueStudents.map((stu) => {
            const key = stu.student_id || stu.student_name;
            const stuUnreadList = unreadByStudent.get(key) ?? [];
            const hasRedDot = stuUnreadList.length > 0;
            const active = selectedStudentKey === key;
            return (
              <button
                key={key}
                type="button"
                onClick={() => setSelectedStudentKey((prev) => (prev === key ? 'all' : key))}
                className={`relative rounded-[7px] border px-3 py-1 text-[12px] font-medium transition-colors ${
                  active
                    ? 'border-[var(--primary-navy)] bg-[#eef5ff] font-semibold text-[var(--primary-navy)]'
                    : hasRedDot
                      ? 'border-[#f2b8bc] bg-[#fff7f7] text-[var(--navy-dark)] hover:bg-[#fdeeee]'
                      : 'border-[var(--line)] bg-white text-[var(--ink-secondary)] hover:bg-[var(--surface-hover)]'
                }`}
              >
                {hasRedDot && (
                  <span
                    aria-label={`${stu.student_name}标签新提交红点`}
                    title={`${stu.student_name}有 ${stuUnreadList.length} 条未读动态`}
                    className="absolute -left-1 -top-1 h-2.5 w-2.5 rounded-full bg-[#e11d48] ring-2 ring-white"
                  />
                )}
                <span>{stu.student_name}</span>
              </button>
            );
          })}
        </div>

        <div className="overflow-x-auto rounded-[9px] border border-[var(--line)]">
          <table className="w-full border-collapse text-left text-[12.5px]">
            <thead>
              <tr className="border-b border-[var(--line)] bg-[#f7f9fc] text-[11.5px] font-semibold text-[var(--muted)]">
                <th className="px-3.5 py-2.5">学生</th>
                <th className="px-3.5 py-2.5">课题与当前选题方向</th>
                <th className="px-3.5 py-2.5">阶段工作进度</th>
                <th className="px-3.5 py-2.5">当前状态说明</th>
                <th className="px-3.5 py-2.5">待办审阅</th>
                <th className="px-3.5 py-2.5">操作</th>
              </tr>
            </thead>
            <tbody>
              {visibleStudents.map((s) => {
                const risk = RISK_META[s.risk_level];
                const topicText =
                  s.selected_topic_title || s.research_question || s.mentor_topic_detail || '';
                const modeLabel = s.mentor_mode ? MODE_LABELS[s.mentor_mode] : undefined;
                const stuUnreadList = unreadByStudent.get(s.student_id || s.student_name) ?? [];
                const latestUnread = stuUnreadList[0];

                return (
                  <tr
                    key={`${s.student_id}-${s.project_id}`}
                    className="border-b border-[#eef2f6] last:border-b-0 hover:bg-[#fafcfe]"
                  >
                    <td className="px-3.5 py-3 align-top">
                      <div className="relative inline-flex items-center rounded-[6px] border border-[var(--line)] bg-[var(--surface-subtle)] px-2.5 py-1">
                        {latestUnread && (
                          <span
                            aria-label={`${s.student_name}新提交红点`}
                            className="absolute -left-1 -top-1 h-2.5 w-2.5 rounded-full bg-[#e11d48] ring-2 ring-white"
                          />
                        )}
                        <strong className="text-[var(--navy-dark)]">{s.student_name}</strong>
                      </div>
                      <div className="mt-1 text-[11.5px] text-[var(--muted)]">{s.grade}</div>
                    </td>

                    <td className="max-w-[300px] px-3.5 py-3 align-top">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className="font-semibold text-[var(--navy-dark)]">{s.project_name}</span>
                        {modeLabel && <StatusTag tone="neutral">{modeLabel}</StatusTag>}
                      </div>
                      {topicText && (
                        <div className="mt-1 line-clamp-2 text-[12px] text-[var(--ink-secondary)]">
                          选题：{topicText}
                        </div>
                      )}
                      {latestUnread ? (
                        <button
                          type="button"
                          onClick={() => handleOpenSubmission(latestUnread)}
                          className="mt-1 inline-flex max-w-full items-center gap-1 truncate rounded border border-[#f2b8bc] bg-[#fff5f5] px-2 py-0.5 text-left text-[11px] font-medium text-[var(--crimson)] hover:bg-[#fdeaea]"
                        >
                          <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-[#e11d48]" />
                          <span className="truncate">新提交：{latestUnread.title}</span>
                        </button>
                      ) : (
                        <div className="mt-0.5 text-[11px] text-[var(--muted)]">{s.latest_update}</div>
                      )}
                    </td>

                    <td className="w-[215px] px-3.5 py-3 align-top">
                      <div className="mb-1 flex items-center justify-between text-[11.5px]">
                        <span>{s.stage_name}</span>
                        <strong className="tabular-nums">{s.completion_pct}%</strong>
                      </div>
                      <div className="h-1.5 overflow-hidden rounded-full bg-[#e6ecf2]">
                        <span
                          className={`block h-full rounded-full ${risk.barColor}`}
                          style={{ width: `${s.completion_pct}%` }}
                        />
                      </div>
                      {s.stages_summary && s.stages_summary.length > 0 && (
                        <div className="mt-2 flex flex-wrap gap-1">
                          {s.stages_summary.slice(0, 4).map((st) => (
                            <span
                              key={st.id}
                              title={`${st.title}（${st.week_range}）`}
                              className={`rounded border px-1.5 py-0.5 text-[10.5px] font-medium ${stageDotClass(
                                st.status,
                              )}`}
                            >
                              {st.task_code}·{stageShortStatus(st.status)}
                            </span>
                          ))}
                        </div>
                      )}
                    </td>

                    <td className="px-3.5 py-3 align-top">
                      <StatusTag tone={risk.tone}>{risk.label}</StatusTag>
                      <div className="mt-1 text-[12px] text-[var(--ink-secondary)]">{s.status_note}</div>
                    </td>

                    <td className="px-3.5 py-3 align-top">
                      <StatusTag tone="blue">{s.pending_review}</StatusTag>
                      {(s.deliverable_count ?? 0) > 0 && (
                        <div className="mt-1 text-[11px] font-medium text-[var(--teal)]">
                          已提交阶段成果文件 {s.deliverable_count} 份
                        </div>
                      )}
                      {(s.unread_feedback_count ?? 0) > 0 && (
                        <div className="mt-1 text-[11px] text-[var(--amber)]">
                          {s.unread_feedback_count} 条建议待学生确认
                        </div>
                      )}
                    </td>

                    <td className="px-3.5 py-3 align-top">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <button
                          type="button"
                          onClick={() =>
                            openStudentPath(
                              s,
                              `/mentor/projects/${s.project_id}/experiments?tab=progress`,
                            )
                          }
                          className="rounded-[6px] border border-[#93b4dc] bg-[#f4f8fe] px-2.5 py-1 text-[12px] font-medium text-[var(--primary-navy)] hover:bg-[#e8f1fd]"
                        >
                          选题与进度
                        </button>
                        <button
                          type="button"
                          onClick={() =>
                            openStudentPath(s, `/mentor/projects/${s.project_id}/experiments`)
                          }
                          className="rounded-[6px] bg-[var(--primary-navy)] px-2.5 py-1 text-[12px] font-medium text-white hover:bg-[#163a69]"
                        >
                          实验详情
                        </button>
                        <button
                          type="button"
                          onClick={() =>
                            openStudentPath(s, `/mentor/projects/${s.project_id}/guidance`)
                          }
                          className="rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[12px] font-medium text-[var(--crimson)] hover:bg-[var(--surface-hover)]"
                        >
                          给予建议
                        </button>
                        {confirmRemoveId === s.student_id ? (
                          <span className="inline-flex items-center gap-1">
                            <button
                              type="button"
                              disabled={removeStuMut.isPending}
                              onClick={() => removeStuMut.mutate(s.student_id)}
                              className="rounded-[6px] bg-[var(--crimson)] px-2 py-1 text-[11px] font-medium text-white"
                            >
                              确认解绑
                            </button>
                            <button
                              type="button"
                              onClick={() => setConfirmRemoveId(null)}
                              className="rounded-[6px] border border-[var(--line-strong)] bg-white px-2 py-1 text-[11px]"
                            >
                              取消
                            </button>
                          </span>
                        ) : (
                          <button
                            type="button"
                            title="解除指导关系"
                            onClick={() => setConfirmRemoveId(s.student_id)}
                            className="rounded-[6px] p-1 text-[var(--muted)] hover:bg-[#fdecec] hover:text-[var(--crimson)]"
                          >
                            <UserMinus className="h-3.5 w-3.5" />
                          </button>
                        )}
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </div>

      <Dialog open={addStudentOpen} onOpenChange={setAddStudentOpen}>
        <DialogContent
          title="添加指导学生"
          description="可直接关联已注册的学生账号，或为尚未注册的学生一键开通学生端账号与课题空间。"
          maxWidth="max-w-lg"
        >
          <form onSubmit={handleAddStudentSubmit} className="space-y-3 text-[12.5px]">
            <div className="grid grid-cols-2 gap-3">
              <div>
                <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                  学生登录账号（必填）
                </label>
                <input
                  required
                  value={stuLoginName}
                  onChange={(e) => setStuLoginName(e.target.value)}
                  placeholder="如：student_zhang 或学号"
                  className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
                />
              </div>
              <div>
                <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                  学生姓名
                </label>
                <input
                  value={stuName}
                  onChange={(e) => setStuName(e.target.value)}
                  placeholder="如：张同学"
                  className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
                />
              </div>
            </div>

            <div className="grid grid-cols-3 gap-2.5">
              <div>
                <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                  初始密码（新账号）
                </label>
                <input
                  type="password"
                  value={stuPassword}
                  onChange={(e) => setStuPassword(e.target.value)}
                  placeholder="默认 123456"
                  className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
                />
              </div>
              <div>
                <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                  年级
                </label>
                <input
                  value={stuGrade}
                  onChange={(e) => setStuGrade(e.target.value)}
                  placeholder="如：2025级硕士"
                  className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
                />
              </div>
              <div>
                <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                  专业领域
                </label>
                <input
                  value={stuMajor}
                  onChange={(e) => setStuMajor(e.target.value)}
                  placeholder="如：计算机科学"
                  className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
                />
              </div>
            </div>

            <div className="grid grid-cols-2 gap-3">
              <div>
                <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                  课题名称（选填）
                </label>
                <input
                  value={stuProjectName}
                  onChange={(e) => setStuProjectName(e.target.value)}
                  placeholder="留空自动生成学生课题空间"
                  className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
                />
              </div>
              <div>
                <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                  导师选题指导模式
                </label>
                <select
                  value={stuMentorMode}
                  onChange={(e) => setStuMentorMode(e.target.value as MentorMode)}
                  className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-2.5 py-1.5"
                >
                  <option value="open">自主选题</option>
                  <option value="scoped">限定研究范围</option>
                  <option value="multiple">提供多个候选</option>
                  <option value="fixed">已指定具体课题</option>
                </select>
              </div>
            </div>

            {stuMentorMode !== 'open' && (
              <div>
                <label className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                  指定课题题目或范围说明（同步至学生选题条件）
                </label>
                <input
                  value={stuTopicDetail}
                  onChange={(e) => setStuTopicDetail(e.target.value)}
                  placeholder="输入老师指定的课题方向或范围要求…"
                  className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
                />
              </div>
            )}

            <div className="flex justify-end gap-2 pt-2">
              <button
                type="button"
                onClick={() => setAddStudentOpen(false)}
                className="rounded-[7px] border border-[var(--line-strong)] bg-white px-3.5 py-1.5"
              >
                取消
              </button>
              <button
                type="submit"
                disabled={addStuMut.isPending}
                className="rounded-[7px] bg-[var(--primary-navy)] px-4 py-1.5 font-semibold text-white hover:bg-[#163a69] disabled:opacity-50"
              >
                {addStuMut.isPending ? '正在添加…' : '确认添加学生'}
              </button>
            </div>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  );
}
