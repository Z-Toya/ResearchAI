import { useQuery } from '@tanstack/react-query';
import {
  BarChart3,
  BookOpen,
  Compass,
  Cpu,
  FlaskConical,
  LayoutGrid,
  MessageSquare,
  PenLine,
  PlusCircle,
  Target,
  Users,
} from 'lucide-react';
import type { ReactNode } from 'react';
import { NavLink, useLocation } from 'react-router-dom';
import { fetchMe } from '@/services/api/auth';
import { getMentorOverview } from '@/services/api/mentor';
import { getProjectOverview } from '@/services/api/projects';
import { qk } from '@/services/queryKeys';
import { isMentorNoticeUnread, useMentorNoticeStore } from '@/stores/useMentorNoticeStore';
import type { ViewMode } from '@/types/domain';
import { ProjectSwitcher } from './ProjectSwitcher';

function SidebarItem({
  to,
  label,
  icon,
  count,
  dot,
  end,
  activeMatch,
}: {
  to: string;
  label: string;
  icon: ReactNode;
  count?: string;
  dot?: boolean;
  end?: boolean;
  activeMatch?: boolean;
}) {
  return (
    <NavLink
      to={to}
      end={end}
      className={({ isActive }) => {
        const active = activeMatch !== undefined ? activeMatch : isActive;
        return `mb-0.5 flex w-full items-center justify-between gap-2 whitespace-nowrap rounded-[7px] px-2.5 py-[8.5px] text-left text-[13px] transition-colors ${
          active
            ? 'bg-[#2b6cb0]/35 font-semibold text-white shadow-[inset_3px_0_0_#56b4d3]'
            : 'text-[#c2d1e2] hover:bg-white/[0.07] hover:text-white'
        }`;
      }}
    >
      <span className="flex items-center gap-[9px]">
        {icon}
        <span>{label}</span>
      </span>
      {count ? (
        <span
          className={`rounded-full px-1.5 py-[1px] text-[11px] ${
            dot ? 'bg-[#d64541] font-semibold text-white' : 'bg-white/12 text-[#dce8f5]'
          }`}
        >
          {count}
        </span>
      ) : dot ? (
        <span
          aria-label={`${label}未读红点`}
          className="h-2.5 w-2.5 shrink-0 rounded-full bg-[#e11d48]"
        />
      ) : null}
    </NavLink>
  );
}

export function Sidebar({
  viewMode,
  projectId,
}: {
  viewMode: ViewMode;
  projectId: string;
}) {
  const location = useLocation();
  const { data: me } = useQuery({ queryKey: qk.me(), queryFn: fetchMe });
  const displayName = me?.user.name || me?.user.login_name;

  const { data: overview } = useQuery({
    queryKey: qk.projectOverview(projectId),
    queryFn: () => getProjectOverview(projectId),
    enabled: viewMode === 'student' && Boolean(projectId),
  });

  const { data: mentorOverview } = useQuery({
    queryKey: qk.mentorOverview(),
    queryFn: getMentorOverview,
    enabled: viewMode === 'mentor',
    refetchInterval: viewMode === 'mentor' ? 10_000 : false,
    refetchOnWindowFocus: true,
  });

  const mentorPathMatch = /^\/mentor\/projects\/([^/]+)/.exec(location.pathname);
  const activeMentorProjectId =
    mentorPathMatch?.[1] || mentorOverview?.students[0]?.project_id;

  const readNoticeIds = useMentorNoticeStore((s) => s.readIds);

  if (viewMode === 'mentor') {
    const unreadSubCount = (mentorOverview?.notifications ?? []).filter((n) =>
      isMentorNoticeUnread(n, readNoticeIds),
    ).length;
    const progressReminderLabel = unreadSubCount > 0 ? `${unreadSubCount}条新提醒` : undefined;
    const hasProgressReminder = unreadSubCount > 0;
    return (
      <aside
        className="app-sidebar fixed bottom-0 left-0 top-0 z-40 flex w-[224px] flex-col px-3 pb-6 pt-[18px] text-[#d8e3ef]"
        style={{ background: 'var(--sidebar-mentor)' }}
      >
        <div className="flex items-center gap-2.5 border-b border-white/[0.08] px-2.5 pb-4 pt-0.5">
          <div className="flex h-[30px] w-[30px] shrink-0 items-center justify-center rounded-[8px] bg-[#9e3734] text-white">
            <Users className="h-4 w-4" />
          </div>
          <span className="text-[16px] font-bold tracking-[1px] text-white">智研导航</span>
        </div>

        <div className="mx-1 mt-3 mb-1 rounded-[8px] border border-white/10 bg-white/[0.06] p-2.5">
          <div className="mb-1 flex items-center justify-between text-[11px] text-[#8fa6bf]">
            <span>当前课题组</span>
            <span>{mentorOverview?.term}</span>
          </div>
          <div className="text-[12.5px] font-semibold text-white">
            {mentorOverview?.group_name}
          </div>
        </div>

        <div className="px-2.5 pb-1 pt-3.5 text-[11px] font-semibold text-[#7891ab]">课题组跟进</div>
        <SidebarItem
          to="/mentor/overview"
          label="学生进度"
          icon={<LayoutGrid className="h-4 w-4" />}
          count={progressReminderLabel}
          dot={hasProgressReminder}
        />
        {activeMentorProjectId && (
          <>
            <SidebarItem
              to={`/mentor/projects/${activeMentorProjectId}/experiments`}
              label="实验记录"
              icon={<FlaskConical className="h-4 w-4" />}
              activeMatch={location.pathname.includes('/experiments')}
            />
            <SidebarItem
              to={`/mentor/projects/${activeMentorProjectId}/guidance`}
              label="指导意见"
              icon={<MessageSquare className="h-4 w-4" />}
              activeMatch={location.pathname.includes('/guidance')}
            />
          </>
        )}

        <div className="mt-auto flex items-center gap-2.5 border-t border-white/[0.08] px-2 pt-3">
          <div className="flex h-[30px] w-[30px] shrink-0 items-center justify-center rounded-full bg-[#fae6e6] text-[12.5px] font-bold text-[var(--crimson)]">
            {displayName?.slice(0, 1)}
          </div>
          <div>
            <div className="text-[12.5px] font-semibold text-white">{displayName}</div>
            <div className="text-[11px] text-[#8fa6bf]">指导教师</div>
          </div>
        </div>
      </aside>
    );
  }

  if (viewMode === 'router') {
    return (
      <aside
        className="app-sidebar fixed bottom-0 left-0 top-0 z-40 flex w-[224px] flex-col px-3 pb-6 pt-[18px] text-[#d8e3ef]"
        style={{ background: 'var(--sidebar-router)' }}
      >
        <div className="flex items-center gap-2.5 border-b border-white/[0.08] px-2.5 pb-4 pt-0.5">
          <div className="flex h-[30px] w-[30px] shrink-0 items-center justify-center rounded-[8px] bg-[#3b4c6b] text-white">
            <Cpu className="h-4 w-4" />
          </div>
          <span className="text-[16px] font-bold tracking-[1px] text-white">智研导航</span>
        </div>

        <div className="mx-1 mt-3 mb-1 rounded-[8px] border border-white/10 bg-white/[0.06] p-2.5">
          <div className="mb-1 flex items-center justify-between text-[11px] text-[#8fa6bf]">
            <span>多模型服务</span>
          </div>
          <div className="text-[12.5px] font-semibold text-white">任务分流与费用参考</div>
        </div>

        <div className="px-2.5 pb-1 pt-3.5 text-[11px] font-semibold text-[#7891ab]">调度管理</div>
        <SidebarItem
          to="/router/pipeline"
          label="调用链路"
          icon={<Cpu className="h-4 w-4" />}
        />
        <SidebarItem
          to="/router/metrics"
          label="成本测算"
          icon={<BarChart3 className="h-4 w-4" />}
        />

        <div className="mt-auto flex items-center gap-2.5 border-t border-white/[0.08] px-2 pt-3">
          <div className="flex h-[30px] w-[30px] shrink-0 items-center justify-center rounded-full bg-[#e2e8f0] text-[12.5px] font-bold text-[#334155]">
            系
          </div>
          <div>
            <div className="text-[12.5px] font-semibold text-white">模型调度中心</div>
            <div className="text-[11px] text-[#8fa6bf]">后台配置视图</div>
          </div>
        </div>
      </aside>
    );
  }

  const unreadCount = overview?.stats.unread_feedback_count ?? 0;
  const paperCount = overview?.stats.paper_count ?? 0;
  const noteTotal = (overview?.stats.annotation_count ?? 0) + (overview?.stats.note_count ?? 0);

  return (
    <aside
      className="app-sidebar fixed bottom-0 left-0 top-0 z-40 flex w-[224px] flex-col px-3 pb-6 pt-[18px] text-[#d8e3ef]"
      style={{ background: 'var(--navy-dark)' }}
    >
      <div className="flex items-center gap-2.5 border-b border-white/[0.08] px-2.5 pb-4 pt-0.5">
        <div className="flex h-[30px] w-[30px] shrink-0 items-center justify-center rounded-[8px] bg-[#255b99] text-white">
          <Compass className="h-4 w-4" />
        </div>
        <span className="text-[16px] font-bold tracking-[1px] text-white">智研导航</span>
      </div>

      <ProjectSwitcher projectId={projectId} />

      {projectId && (
        <>
          <div className="px-2.5 pb-1 pt-3.5 text-[11px] font-semibold text-[#7891ab]">资料与记录</div>
          <SidebarItem
            to={`/student/${projectId}/workspace`}
            label="课题概览"
            icon={<LayoutGrid className="h-4 w-4" />}
            count={unreadCount > 0 ? String(unreadCount) : undefined}
            dot={unreadCount > 0}
          />
          <SidebarItem
            to={`/student/${projectId}/literature`}
            label="文献库"
            icon={<BookOpen className="h-4 w-4" />}
            count={paperCount > 0 ? String(paperCount) : undefined}
            activeMatch={location.pathname.startsWith(`/student/${projectId}/literature`)}
          />
          <SidebarItem
            to={`/student/${projectId}/notes`}
            label="研究笔记"
            icon={<PenLine className="h-4 w-4" />}
            count={noteTotal > 0 ? String(noteTotal) : undefined}
            activeMatch={location.pathname.startsWith(`/student/${projectId}/notes`)}
          />

          <div className="px-2.5 pb-1 pt-3.5 text-[11px] font-semibold text-[#7891ab]">分析与规划</div>
          <SidebarItem
            to={`/student/${projectId}/qa`}
            label="科研问答"
            icon={<MessageSquare className="h-4 w-4" />}
            activeMatch={location.pathname.startsWith(`/student/${projectId}/qa`)}
          />
          <SidebarItem
            to={`/student/${projectId}/planning/candidates`}
            label="科研规划"
            icon={<Target className="h-4 w-4" />}
            activeMatch={location.pathname.startsWith(`/student/${projectId}/planning`)}
          />

          <div className="px-2.5 pb-1 pt-3.5 text-[11px] font-semibold text-[#7891ab]">执行与拓展</div>
          <SidebarItem
            to={`/student/${projectId}/experiments/archives`}
            label="实验与进度"
            icon={<FlaskConical className="h-4 w-4" />}
            dot={unreadCount > 0}
            activeMatch={location.pathname.startsWith(`/student/${projectId}/experiments`)}
          />
          <SidebarItem
            to={`/student/${projectId}/recommendations`}
            label="相关推荐"
            icon={<PlusCircle className="h-4 w-4" />}
          />
        </>
      )}

      <div className="mt-auto flex items-center gap-2.5 border-t border-white/[0.08] px-2 pt-3">
        <div className="flex h-[30px] w-[30px] shrink-0 items-center justify-center rounded-full bg-[#dce8f8] text-[12.5px] font-bold text-[var(--primary-navy)]">
          {displayName?.slice(0, 1)}
        </div>
        <div>
          <div className="text-[12.5px] font-semibold text-white">{displayName}</div>
          <div className="text-[11px] text-[#8fa6bf]">
            {[me?.user.grade, overview?.mentor_name && `导师 ${overview.mentor_name}`].filter(Boolean).join(' · ')}
          </div>
        </div>
      </div>
    </aside>
  );
}
