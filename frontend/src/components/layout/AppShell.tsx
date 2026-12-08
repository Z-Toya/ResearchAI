import { useQuery } from '@tanstack/react-query';
import { AlertTriangle, X } from 'lucide-react';
import { useEffect } from 'react';
import { Link, Outlet, useLocation, useNavigate, useSearchParams } from 'react-router-dom';
import { QuickQaDrawer } from '@/components/copilot/QuickQaDrawer';
import { useProjectId } from '@/hooks/useProjectId';
import { fetchMe } from '@/services/api/auth';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';
import type { ViewMode } from '@/types/domain';
import { Sidebar } from './Sidebar';
import { Topbar } from './Topbar';

export function AppShell() {
  const location = useLocation();
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const projectId = useProjectId();
  const setViewMode = useUiStore((s) => s.setViewMode);
  const ragDegraded = useUiStore((s) => s.rag_degraded);
  const setRagDegraded = useUiStore((s) => s.setRagDegraded);
  const isRealMode = import.meta.env.VITE_API_MODE === 'real';

  const { data: me } = useQuery({
    queryKey: qk.me(),
    queryFn: fetchMe,
    enabled: isRealMode,
  });

  useEffect(() => {
    if (!isRealMode || !me?.user) return;
    if (me.user.role === 'student' && location.pathname.startsWith('/mentor')) {
      navigate('/student', { replace: true });
    } else if (me.user.role === 'mentor' && location.pathname.startsWith('/student')) {
      navigate('/mentor/overview', { replace: true });
    }
  }, [isRealMode, me?.user, location.pathname, navigate]);

  const viewMode: ViewMode = location.pathname.startsWith('/mentor')
    ? 'mentor'
    : location.pathname.startsWith('/router')
      ? 'router'
      : 'student';

  useEffect(() => {
    setViewMode(viewMode);
  }, [viewMode, setViewMode]);

  const isEmbed = searchParams.get('embed') === '1';

  useEffect(() => {
    document.body.classList.toggle('embed-mode', isEmbed);
    return () => {
      document.body.classList.remove('embed-mode');
    };
  }, [isEmbed]);

  return (
    <div className="flex min-h-screen">
      <Sidebar viewMode={viewMode} projectId={projectId} />
      <div className="app-main-area ml-[224px] flex min-w-0 flex-1 flex-col">
        <Topbar viewMode={viewMode} projectId={projectId} />
        {viewMode === 'student' && projectId && <nav className="app-mobile-nav" aria-label="页面导航">
          <Link to={`/student/${projectId}/workspace`}>课题概览</Link>
          <Link to={`/student/${projectId}/literature`}>文献库</Link>
          <Link to={`/student/${projectId}/planning/materials`}>科研规划资料</Link>
          <Link to={`/student/${projectId}/qa`}>科研问答</Link>
          <Link to={`/student/${projectId}/notes`}>研究笔记</Link>
        </nav>}


        {ragDegraded && (
          <div className="flex items-center justify-between border-b border-[#f3d19e] bg-[var(--amber-soft)] px-[26px] py-2 text-[12.5px] text-[var(--amber)]">
            <div className="flex items-center gap-2 font-medium">
              <AlertTriangle className="h-4 w-4 shrink-0" />
              <span>检索服务暂不可用，文献检索与问答暂停，其余功能正常</span>
            </div>
            <button
              type="button"
              onClick={() => setRagDegraded(false)}
              className="rounded p-1 hover:bg-black/5"
              aria-label="关闭提示"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          </div>
        )}

        <main className="app-page-wrap mx-auto w-full max-w-[1440px] px-[26px] pb-10 pt-[22px]">
          <Outlet />
        </main>
      </div>

      {viewMode === 'student' && projectId && <QuickQaDrawer projectId={projectId} />}
    </div>
  );
}
