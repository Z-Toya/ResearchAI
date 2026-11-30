import { useQuery } from '@tanstack/react-query';
import { useNavigate } from 'react-router-dom';
import { listProjects } from '@/services/api/projects';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';

export function ProjectSwitcher({ projectId }: { projectId: string }) {
  const navigate = useNavigate();
  const pushToast = useUiStore((s) => s.pushToast);

  const { data: projects = [] } = useQuery({
    queryKey: qk.projects(),
    queryFn: listProjects,
  });

  const current = projects.find((p) => p.id === projectId);

  return (
    <div className="mx-1 mt-3 mb-1 rounded-[8px] border border-white/10 bg-white/[0.06] p-2.5">
      <div className="mb-1.5 flex items-center justify-between text-[11px] text-[#8fa6bf]">
        <span>当前课题</span>
        <span>{current?.code || projectId}</span>
      </div>
      <select
        aria-label="切换课题"
        value={projectId}
        onChange={(e) => {
          const nextId = e.target.value;
          const nextProj = projects.find((p) => p.id === nextId);
          pushToast(`已切换课题空间：${nextProj?.code || nextId}`);
          navigate(`/student/${nextId}/workspace`);
        }}
        className="w-full rounded-[6px] border border-white/15 bg-[#091424]/60 px-2 py-1.5 text-[12px] font-semibold text-white outline-none focus:border-[#56b4d3]"
      >
        {projects.map((pr) => (
          <option key={pr.id} value={pr.id} className="bg-[#0f243c] text-white">
            {pr.name}
          </option>
        ))}
      </select>
    </div>
  );
}
