import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Bell, CheckCheck, MessageSquare, X } from 'lucide-react';
import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { demoSwitch, fetchMe } from '@/services/api/auth';
import { getMentorOverview } from '@/services/api/mentor';
import { getProjectOverview } from '@/services/api/projects';
import { setToken } from '@/services/http';
import { qk } from '@/services/queryKeys';
import { isMentorNoticeUnread, useMentorNoticeStore } from '@/stores/useMentorNoticeStore';
import { useUiStore } from '@/stores/useUiStore';
import type { MentorSubmissionNotification, ViewMode } from '@/types/domain';

export function Topbar({
  viewMode,
  projectId,
}: {
  viewMode: ViewMode;
  projectId: string;
}) {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const setViewMode = useUiStore((s) => s.setViewMode);
  const openQuickQa = useUiStore((s) => s.openQuickQa);
  const pushToast = useUiStore((s) => s.pushToast);

  const [noticeMenuOpen, setNoticeMenuOpen] = useState(false);
  const readNoticeIds = useMentorNoticeStore((s) => s.readIds);
  const dismissedPopupIds = useMentorNoticeStore((s) => s.dismissedPopupIds);
  const markNoticeRead = useMentorNoticeStore((s) => s.markNoticeRead);
  const markAllNoticesRead = useMentorNoticeStore((s) => s.markAllNoticesRead);
  const dismissPopup = useMentorNoticeStore((s) => s.dismissPopup);

  const isRealMode = import.meta.env.VITE_API_MODE === 'real';

  const { data: me } = useQuery({
    queryKey: qk.me(),
    queryFn: fetchMe,
  });

  const { data: overview } = useQuery({
    queryKey: qk.projectOverview(projectId),
    queryFn: () => getProjectOverview(projectId),
    enabled: viewMode === 'student' && Boolean(projectId),
  });

  const { data: mentorOverview } = useQuery({
    queryKey: qk.mentorOverview(),
    queryFn: getMentorOverview,
    enabled: !isRealMode || me?.user.role === 'mentor',
    refetchInterval: viewMode === 'mentor' ? 15_000 : false,
  });

  const canSwitchView = !isRealMode || me?.demo_quick_switch === true;
  const allNotices = mentorOverview?.notifications ?? [];
  const unreadNotices = allNotices.filter((n) => isMentorNoticeUnread(n, readNoticeIds));
  const attentionCount = mentorOverview?.attention_count ?? (isRealMode ? 0 : 2);
  const mentorBadgeCount = unreadNotices.length > 0 ? unreadNotices.length : attentionCount;

  const activePopupNotice: MentorSubmissionNotification | undefined =
    viewMode === 'mentor'
      ? unreadNotices.find((n) => !dismissedPopupIds[n.id])
      : undefined;

  const handleOpenNotice = (notice: MentorSubmissionNotification) => {
    markNoticeRead(notice.id);
    setNoticeMenuOpen(false);
    navigate(notice.target_path);
  };

  const handleRoleSwitch = async (nextMode: ViewMode) => {
    if (isRealMode && me?.demo_quick_switch) {
      const preset =
        nextMode === 'mentor' ? 'mentor_zhu' : nextMode === 'router' ? 'admin' : 'student_lin';
      try {
        const res = await demoSwitch(preset);
        setToken(res.token);
        queryClient.clear();
      } catch {
        pushToast('切换演示视角失败', 'error');
        return;
      }
    }

    setViewMode(nextMode);
    if (nextMode === 'mentor') {
      navigate('/mentor/overview');
    } else if (nextMode === 'router') {
      navigate('/router/pipeline');
    } else {
      navigate(isRealMode ? '/student' : `/student/${projectId || 'proj-a'}/workspace`);
    }
  };

  return (
    <>
      <header className="app-topbar sticky top-0 z-30 flex h-[54px] items-center justify-between gap-4 border-b border-[var(--line)] bg-white/95 px-[26px] backdrop-blur-[8px]">
        {canSwitchView ? (
          <div
            role="tablist"
            aria-label="视角切换"
            className="inline-flex items-center gap-0.5 rounded-[8px] border border-[var(--line)] bg-[#edf1f6] p-[3px]"
          >
            <button
              type="button"
              role="tab"
              aria-selected={viewMode === 'student'}
              onClick={() => void handleRoleSwitch('student')}
              className={`inline-flex items-center gap-1.5 rounded-[6px] px-[13px] py-[5px] text-[12.5px] font-semibold ${
                viewMode === 'student'
                  ? 'bg-white text-[var(--navy)] shadow-[var(--shadow-sm)]'
                  : 'text-[var(--ink-secondary)] hover:text-[var(--navy)]'
              }`}
            >
              学生端
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={viewMode === 'mentor'}
              onClick={() => void handleRoleSwitch('mentor')}
              className={`relative inline-flex items-center gap-1.5 rounded-[6px] px-[13px] py-[5px] text-[12.5px] font-semibold ${
                viewMode === 'mentor'
                  ? 'bg-white text-[var(--navy)] shadow-[var(--shadow-sm)]'
                  : 'text-[var(--ink-secondary)] hover:text-[var(--navy)]'
              }`}
            >
              {unreadNotices.length > 0 && (
                <span
                  aria-hidden="true"
                  className="absolute -left-0.5 -top-0.5 h-2 w-2 rounded-full bg-[#e11d48] ring-2 ring-white"
                />
              )}
              导师端
              {mentorBadgeCount > 0 && (
                <span className="rounded bg-[var(--crimson-soft)] px-1.5 text-[10.5px] font-semibold text-[var(--crimson)]">
                  {mentorBadgeCount}
                </span>
              )}
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={viewMode === 'router'}
              onClick={() => void handleRoleSwitch('router')}
              className={`inline-flex items-center gap-1.5 rounded-[6px] px-[13px] py-[5px] text-[12.5px] font-semibold ${
                viewMode === 'router'
                  ? 'bg-white text-[var(--navy)] shadow-[var(--shadow-sm)]'
                  : 'text-[var(--ink-secondary)] hover:text-[var(--navy)]'
              }`}
            >
              模型调度
            </button>
          </div>
        ) : (
          <div className="text-[12.5px] font-semibold text-[var(--navy)]">
            当前身份：{me?.user.name || '已登录用户'}
          </div>
        )}

        <div className="flex items-center gap-2.5 text-[12px] text-[var(--ink-secondary)]">
          {viewMode === 'student' ? (
            <>
              <span>
                当前范围：<strong>{overview?.name || '低资源场景下的检索增强问答研究'}</strong>（独立资料库）
              </span>
              <button
                type="button"
                onClick={() => openQuickQa(null)}
                className="inline-flex items-center gap-1.5 rounded-[7px] bg-[var(--primary-navy)] px-3 py-1 text-[12px] font-medium text-white hover:bg-[#163a69]"
              >
                <MessageSquare className="h-3.5 w-3.5" />
                快捷问答
              </button>
            </>
          ) : viewMode === 'mentor' ? (
            <>
              <span>可见范围：阶段进度、实验记录、提交报告</span>
              <div className="relative">
                <button
                  type="button"
                  aria-label="学生提交通知"
                  onClick={() => setNoticeMenuOpen((v) => !v)}
                  className="relative inline-flex items-center gap-1.5 rounded-[7px] border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[12px] font-medium text-[var(--navy-dark)] hover:bg-[var(--surface-hover)]"
                >
                  {unreadNotices.length > 0 && (
                    <span
                      aria-hidden="true"
                      className="absolute -left-1 -top-1 h-2.5 w-2.5 rounded-full bg-[#e11d48] ring-2 ring-white"
                    />
                  )}
                  <Bell className="h-3.5 w-3.5 text-[var(--crimson)]" />
                  <span>提交通知</span>
                  {unreadNotices.length > 0 && (
                    <span className="rounded-full bg-[#e11d48] px-1.5 text-[10.5px] font-bold text-white">
                      {unreadNotices.length}
                    </span>
                  )}
                </button>

                {noticeMenuOpen && (
                  <div
                    role="region"
                    aria-label="学生提交通知列表"
                    className="absolute right-0 top-[calc(100%+8px)] z-50 w-[380px] rounded-[11px] border border-[var(--line)] bg-white p-3 shadow-[var(--shadow-lg)]"
                  >
                    <div className="mb-2 flex items-center justify-between border-b border-[var(--line)] pb-2">
                      <strong className="text-[12.5px] text-[var(--navy-dark)]">
                        学生最新提交与上传动态（未读 {unreadNotices.length}）
                      </strong>
                      {unreadNotices.length > 0 && (
                        <button
                          type="button"
                          onClick={() => markAllNoticesRead(allNotices)}
                          className="inline-flex items-center gap-1 text-[11px] font-medium text-[var(--primary-navy)] hover:underline"
                        >
                          <CheckCheck className="h-3 w-3" />
                          全部标为已读
                        </button>
                      )}
                    </div>
                    {allNotices.length === 0 ? (
                      <div className="py-5 text-center text-[12px] text-[var(--muted)]">
                        暂无学生上传或同步记录
                      </div>
                    ) : (
                      <div className="max-h-[320px] space-y-1.5 overflow-y-auto pr-0.5">
                        {allNotices.slice(0, 12).map((n) => {
                          const unread = isMentorNoticeUnread(n, readNoticeIds);
                          return (
                            <button
                              key={n.id}
                              type="button"
                              onClick={() => handleOpenNotice(n)}
                              className={`relative block w-full rounded-[8px] border p-2.5 text-left transition-colors ${
                                unread
                                  ? 'border-[#f4b4b8] bg-[#fff7f7] hover:bg-[#fdeeee]'
                                  : 'border-[var(--line)] bg-[var(--surface-subtle)] hover:bg-[var(--surface-hover)]'
                              }`}
                            >
                              {unread && (
                                <span
                                  aria-label={`${n.student_name} 未读红点`}
                                  className="absolute left-2 top-2.5 h-2 w-2 rounded-full bg-[#e11d48]"
                                />
                              )}
                              <div className={unread ? 'pl-3.5' : ''}>
                                <div className="flex items-center justify-between gap-2 text-[11.5px]">
                                  <strong className="text-[var(--navy-dark)]">
                                    {n.student_name} · {n.project_name}
                                  </strong>
                                  <span className="shrink-0 text-[10.5px] text-[var(--muted)]">
                                    {n.created_at}
                                  </span>
                                </div>
                                <div className="mt-0.5 text-[12px] font-medium text-[var(--crimson)]">
                                  {n.title}
                                </div>
                                {n.detail && (
                                  <div className="mt-0.5 line-clamp-1 text-[11px] text-[var(--ink-secondary)]">
                                    {n.detail}
                                  </div>
                                )}
                              </div>
                            </button>
                          );
                        })}
                      </div>
                    )}
                  </div>
                )}
              </div>
            </>
          ) : (
            <span>调度策略：按任务选用对应模型 · 已读章节自动缓存</span>
          )}
        </div>
      </header>

      {/* Live clickable mentor notification popup when a student uploads/syncs new content */}
      {activePopupNotice && (
        <div
          role="alert"
          className="fixed right-5 top-[64px] z-40 w-[370px] rounded-[11px] border border-[#f2b3b7] bg-white p-3.5 shadow-[var(--shadow-lg)]"
        >
          <div className="flex items-start justify-between gap-2">
            <div className="flex items-center gap-1.5 text-[12px] font-bold text-[var(--crimson)]">
              <span className="h-2 w-2 rounded-full bg-[#e11d48]" />
              <span>学生新提交通知</span>
            </div>
            <button
              type="button"
              aria-label="稍后查看通知"
              onClick={() => dismissPopup(activePopupNotice.id)}
              className="rounded p-0.5 text-[var(--muted)] hover:bg-[var(--surface-subtle)]"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          </div>
          <div className="mt-1 text-[12.5px] font-semibold text-[var(--navy-dark)]">
            {activePopupNotice.student_name}（{activePopupNotice.project_name}）
          </div>
          <p className="mt-0.5 text-[12px] text-[var(--ink-secondary)]">
            {activePopupNotice.title}
          </p>
          <div className="mt-2.5 flex items-center justify-between gap-2">
            <span className="text-[10.5px] text-[var(--muted)]">
              关闭后仍可在「提交通知」或学生列表红点处查看
            </span>
            <button
              type="button"
              onClick={() => handleOpenNotice(activePopupNotice)}
              className="shrink-0 rounded-[6px] bg-[var(--crimson)] px-2.5 py-1 text-[11.5px] font-semibold text-white hover:bg-[#9e312e]"
            >
              点击进入查看
            </button>
          </div>
        </div>
      )}
    </>
  );
}
