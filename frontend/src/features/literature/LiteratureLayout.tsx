import { useQuery } from '@tanstack/react-query';
import { Plus } from 'lucide-react';
import { useState } from 'react';
import { Outlet, useLocation, useNavigate, useParams } from 'react-router-dom';
import { useProjectId } from '@/hooks/useProjectId';
import { listPapers } from '@/services/api/papers';
import { getProjectOverview } from '@/services/api/projects';
import { qk } from '@/services/queryKeys';
import { UploadPaperDialog } from './UploadPaperDialog';

export function LiteratureLayout() {
  const projectId = useProjectId();
  const { paperId } = useParams<{ paperId?: string }>();
  const location = useLocation();
  const navigate = useNavigate();
  const [uploadOpen, setUploadOpen] = useState(false);

  const { data: overview } = useQuery({
    queryKey: qk.projectOverview(projectId),
    queryFn: () => getProjectOverview(projectId),
  });

  const { data: papers = [] } = useQuery({
    queryKey: qk.papers(projectId),
    queryFn: () => listPapers(projectId),
  });

  const activePaper =
    papers.find((p) => p.id === paperId) ||
    papers.find((p) => p.parse_status === 'ready') ||
    papers[0];

  const isReader = location.pathname.includes('/literature/reader');
  const isCompare = location.pathname.includes('/literature/compare');
  const activeTab = isReader ? 'reader' : isCompare ? 'compare' : 'list';

  return (
    <div>
      <div className="mb-[18px] flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="app-page-title text-[20px] font-bold text-[var(--navy-dark)]">文献库</h1>
          <p className="mt-[3px] text-[12.5px] text-[var(--muted)]">
            {overview?.code || projectId} · 共 {papers.length} 篇文献，支持正文与批注定位及多篇条件对比
          </p>
        </div>
        <div className="flex items-center gap-2">
          <button type="button" onClick={() => navigate(`/student/${projectId}/planning/materials`)} className="rounded-[7px] border border-[var(--line)] bg-white px-3 py-1.5 text-[12.5px] text-[var(--teal)]">科研规划资料</button>
          <button
            type="button"
            onClick={() => setUploadOpen(true)}
            className="inline-flex items-center gap-1.5 rounded-[7px] border border-[var(--line-strong)] bg-white px-[13px] py-[6.5px] text-[12.5px] font-medium hover:bg-[var(--surface-hover)]"
          >
            <Plus className="h-4 w-4" />
            导入 PDF
          </button>
          <button
            type="button"
            onClick={() => {
              const ids = papers
                .filter((p) => p.parse_status === 'ready')
                .slice(0, 2)
                .map((p) => p.id)
                .join(',');
              navigate(`/student/${projectId}/literature/compare${ids ? `?ids=${ids}` : ''}`);
            }}
            className="rounded-[7px] bg-[var(--primary-navy)] px-[13px] py-[6.5px] text-[12.5px] font-medium text-white hover:bg-[#163a69]"
          >
            多篇对比
          </button>
        </div>
      </div>

      <div className="mb-4 inline-flex gap-[3px] rounded-[8px] bg-[#eaeff5] p-[3px]">
        <button
          type="button"
          onClick={() => navigate(`/student/${projectId}/literature`)}
          className={`rounded-[6px] px-3.5 py-1.5 text-[12.5px] font-semibold ${
            activeTab === 'list'
              ? 'bg-white text-[var(--primary-navy)] shadow-[var(--shadow-sm)]'
              : 'text-[var(--ink-secondary)]'
          }`}
        >
          文献列表
        </button>
        <button
          type="button"
          disabled={!activePaper}
          onClick={() => {
            if (activePaper) {
              navigate(`/student/${projectId}/literature/reader/${activePaper.id}?page=1`);
            }
          }}
          className={`rounded-[6px] px-3.5 py-1.5 text-[12.5px] font-semibold ${
            activeTab === 'reader'
              ? 'bg-white text-[var(--primary-navy)] shadow-[var(--shadow-sm)]'
              : 'text-[var(--ink-secondary)]'
          }`}
        >
          原文阅读{activePaper ? `（${activePaper.code}）` : ''}
        </button>
        <button
          type="button"
          onClick={() => {
            const ids = papers
              .filter((p) => p.parse_status === 'ready')
              .slice(0, 2)
              .map((p) => p.id)
              .join(',');
            navigate(`/student/${projectId}/literature/compare${ids ? `?ids=${ids}` : ''}`);
          }}
          className={`rounded-[6px] px-3.5 py-1.5 text-[12.5px] font-semibold ${
            activeTab === 'compare'
              ? 'bg-white text-[var(--primary-navy)] shadow-[var(--shadow-sm)]'
              : 'text-[var(--ink-secondary)]'
          }`}
        >
          多篇对比
        </button>
      </div>

      <Outlet />

      <UploadPaperDialog
        projectId={projectId}
        open={uploadOpen}
        onOpenChange={setUploadOpen}
      />
    </div>
  );
}
