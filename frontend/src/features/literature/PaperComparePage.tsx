import { useMutation, useQuery } from '@tanstack/react-query';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { ErrorState } from '@/components/common/ErrorState';
import { useProjectId } from '@/hooks/useProjectId';
import { comparePapers, listPapers } from '@/services/api/papers';
import { createCandidate } from '@/services/api/planning';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';

export function PaperComparePage() {
  const projectId = useProjectId();
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const pushToast = useUiStore((s) => s.pushToast);

  const idsParam = searchParams.get('ids') || '';
  const paperIds = idsParam ? idsParam.split(',').filter(Boolean) : [];

  const { data, isLoading, error, refetch } = useQuery({
    queryKey: qk.paperCompare(projectId, paperIds),
    queryFn: () => comparePapers(projectId, paperIds),
  });
  const { data: library = [] } = useQuery({
    queryKey: qk.papers(projectId),
    queryFn: () => listPapers(projectId),
  });
  const selectedIds = data?.papers.map((paper) => paper.paper_id) ?? paperIds;
  const availablePapers = library.filter((paper) =>
    (paper.parse_status === 'ready' || (paper.parse_status === 'pending' && !paper.has_file)) &&
    !selectedIds.includes(paper.id),
  );

  const addCandidateMut = useMutation({
    mutationFn: (title: string) =>
      createCandidate(projectId, {
        title,
        source_tag: '多篇文献对比衍生',
        reason: '来自文献条件对比，待科研规划比选。',
      }),
    onSuccess: () => {
      pushToast('已将候选研究问题转入科研规划比选池', 'success');
      navigate(`/student/${projectId}/planning/candidates`);
    },
  });

  if (isLoading) {
    return <div className="py-8 text-[13px] text-[var(--muted)]">正在生成多篇文献条件对比表…</div>;
  }

  if (error || !data) {
    const action = classifyApiError(error);
    return (
      <ErrorState
        message={action.kind === 'error_state' ? action.message : '加载对比表失败'}
        traceId={action.kind === 'error_state' ? action.traceId : undefined}
        onRetry={() => void refetch()}
      />
    );
  }

  return (
    <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-[14.5px] font-bold text-[var(--navy-dark)]">多篇文献对比表</h2>
          <p className="text-[12px] text-[var(--muted)]">
            {data.papers.length < 2 ? '从文献库添加文献进行对比。' : '已核对的字段附原文页码。'}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {availablePapers.length > 0 && (
            <select
              aria-label="添加对比文献"
              value=""
              onChange={(event) => {
                const id = event.target.value;
                if (id) setSearchParams({ ids: [...selectedIds, id].join(',') });
              }}
              className="max-w-[270px] rounded-[7px] border border-[var(--line)] px-2.5 py-1.5 text-[12.5px]"
            >
              <option value="">添加对比文献</option>
              {availablePapers.map((paper) => (
                <option key={paper.id} value={paper.id}>{paper.code} · {paper.title}</option>
              ))}
            </select>
          )}
          {data.suggested_topic && (
            <button
              type="button"
              disabled={addCandidateMut.isPending}
              onClick={() => addCandidateMut.mutate(data.suggested_topic)}
              className="rounded-[7px] bg-[var(--teal)] px-3.5 py-1.5 text-[12.5px] font-medium text-white hover:bg-[#0d635c]"
            >
              {addCandidateMut.isPending ? '转入中…' : '将候选问题转入科研规划'}
            </button>
          )}
        </div>
      </div>

      {data.papers.length > 0 && (
        <div className="overflow-x-auto rounded-[9px] border border-[var(--line)]">
          <table className="w-full border-collapse text-left text-[12.5px]">
            <thead>
              <tr className="border-b border-[var(--line)] bg-[#f7f9fc] text-[11.5px] font-semibold text-[var(--muted)]">
                <th className="w-[120px] px-3.5 py-2.5">对比维度</th>
                {data.papers.map((col) => (
                  <th key={col.paper_id} className="px-3.5 py-2.5">
                    {col.paper_code} · {col.title}{col.year && ` (${col.year})`}
                  </th>
                ))}
                <th className="w-[260px] px-3.5 py-2.5">对比提示</th>
              </tr>
            </thead>
            <tbody>
              {data.rows.map((row) => (
                <tr key={row.dimension} className="border-b border-[#eef2f6] hover:bg-[#fafcfe]">
                  <td className="px-3.5 py-2.5 font-bold text-[var(--navy-dark)]">{row.dimension}</td>
                  {row.cells.map((cell) => (
                    <td key={cell.paper_id} className="px-3.5 py-2.5">
                      <span>{cell.text}</span>
                      {cell.verified && !!cell.page_no && (
                        <button
                          type="button"
                          onClick={() =>
                            navigate(
                              `/student/${projectId}/literature/reader/${cell.paper_id}?page=${cell.page_no}`,
                            )
                          }
                          className="ml-1.5 inline-flex items-center rounded bg-[var(--primary-soft)] px-1.5 py-0.5 font-mono text-[11px] font-semibold text-[var(--primary-navy)] hover:bg-[#dce8f8]"
                        >
                          p.{cell.page_no}
                        </button>
                      )}
                    </td>
                  ))}
                  <td className="px-3.5 py-2.5 text-[var(--ink-secondary)]">{row.insight}</td>
                </tr>
              ))}
              {data.suggested_topic && (
                <tr className="bg-[#f8fbff]">
                  <td className="px-3.5 py-3 font-bold text-[var(--navy-dark)]">候选问题</td>
                  <td colSpan={data.papers.length + 1} className="px-3.5 py-3 font-bold text-[var(--navy-dark)]">
                    {data.suggested_topic}
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}
