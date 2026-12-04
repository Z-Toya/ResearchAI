import { Sparkles } from 'lucide-react';
import { Outlet, useLocation, useNavigate } from 'react-router-dom';
import { useProjectId } from '@/hooks/useProjectId';

export function PlanningLayout() {
  const projectId = useProjectId();
  const location = useLocation();
  const navigate = useNavigate();

  const tab = location.pathname.includes('/planning/conditions')
    ? 'conditions'
    : location.pathname.includes('/planning/stages')
      ? 'stages'
      : location.pathname.includes('/planning/studio')
        ? 'studio'
        : 'candidates';

  return (
    <div>
      <div className="mb-[18px]">
        <h1 className="app-page-title text-[20px] font-bold text-[var(--navy-dark)]">科研规划</h1>
        <p className="mt-[3px] text-[12.5px] text-[var(--muted)]">
          完善导师课题/范围与关键词，结合文献与研究笔记进行 AI 方向评估或指定课题拆解，并生成阶段完成计划
        </p>
      </div>

      <div className="mb-4 inline-flex gap-[3px] rounded-[8px] bg-[#eaeff5] p-[3px]">
        <button
          type="button"
          onClick={() => navigate(`/student/${projectId}/planning/conditions`)}
          className={`rounded-[6px] px-3.5 py-1.5 text-[12.5px] font-semibold ${
            tab === 'conditions'
              ? 'bg-white text-[var(--primary-navy)] shadow-[var(--shadow-sm)]'
              : 'text-[var(--ink-secondary)]'
          }`}
        >
          选题条件
        </button>
        <button
          type="button"
          onClick={() => navigate(`/student/${projectId}/planning/candidates`)}
          className={`rounded-[6px] px-3.5 py-1.5 text-[12.5px] font-semibold ${
            tab === 'candidates'
              ? 'bg-white text-[var(--primary-navy)] shadow-[var(--shadow-sm)]'
              : 'text-[var(--ink-secondary)]'
          }`}
        >
          候选比选
        </button>
        <button
          type="button"
          onClick={() => navigate(`/student/${projectId}/planning/stages`)}
          className={`rounded-[6px] px-3.5 py-1.5 text-[12.5px] font-semibold ${
            tab === 'stages'
              ? 'bg-white text-[var(--primary-navy)] shadow-[var(--shadow-sm)]'
              : 'text-[var(--ink-secondary)]'
          }`}
        >
          阶段计划
        </button>
        <button
          type="button"
          onClick={() => navigate(`/student/${projectId}/planning/studio`)}
          className={`inline-flex items-center gap-1 rounded-[6px] px-3.5 py-1.5 text-[12.5px] font-semibold ${
            tab === 'studio'
              ? 'bg-white text-[var(--primary-navy)] shadow-[var(--shadow-sm)]'
              : 'text-[var(--ink-secondary)]'
          }`}
        >
          <Sparkles className="h-3.5 w-3.5" />
          AI 规划工坊
        </button>
      </div>

      <Outlet key={projectId} />
    </div>
  );
}
