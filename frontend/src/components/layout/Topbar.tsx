import { useQuery, useQueryClient } from '@tanstack/react-query';
import { LogOut, MessageSquare } from 'lucide-react';
import { useNavigate } from 'react-router-dom';
import { demoSwitch, fetchMe } from '@/services/api/auth';
import { getMentorOverview } from '@/services/api/mentor';
import { getProjectOverview } from '@/services/api/projects';
import { clearToken, setToken } from '@/services/http';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';
import type { ViewMode } from '@/types/domain';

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
  });

  const canSwitchView = !isRealMode || me?.demo_quick_switch === true;
  const attentionCount = mentorOverview?.attention_count ?? (isRealMode ? 0 : 2);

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
      navigate(`/student/${projectId || 'proj-a'}/workspace`);
    }
  };

  const handleLogout = () => {
    clearToken();
    queryClient.clear();
    setViewMode('student');
    navigate('/login', { replace: true });
  };

  return (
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
            className={`inline-flex items-center gap-1.5 rounded-[6px] px-[13px] py-[5px] text-[12.5px] font-semibold ${
              viewMode === 'mentor'
                ? 'bg-white text-[var(--navy)] shadow-[var(--shadow-sm)]'
                : 'text-[var(--ink-secondary)] hover:text-[var(--navy)]'
            }`}
          >
            导师端
            {attentionCount > 0 && (
              <span className="rounded bg-[var(--crimson-soft)] px-1.5 text-[10.5px] font-semibold text-[var(--crimson)]">
                {attentionCount}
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
          <span>可见范围：阶段进度、实验记录、提交报告</span>
        ) : (
          <span>调度策略：按任务选用对应模型 · 已读章节自动缓存</span>
        )}
        {isRealMode && (
          <button
            type="button"
            onClick={handleLogout}
            title="退出当前登录账号"
            className="inline-flex items-center gap-1 rounded-[7px] border border-[var(--line)] bg-white px-2.5 py-1 text-[12px] font-medium text-[var(--ink-secondary)] hover:border-[var(--line-strong)] hover:bg-[var(--surface-subtle)] hover:text-[var(--navy)]"
          >
            <LogOut className="h-3.5 w-3.5" />
            退出登录
          </button>
        )}
      </div>
    </header>
  );
}
