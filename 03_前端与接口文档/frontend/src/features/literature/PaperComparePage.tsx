import { useMutation, useQuery } from '@tanstack/react-query';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { NotImplemented } from '@/components/common/NotImplemented';
import { ErrorState } from '@/components/common/ErrorState';
import { useProjectId } from '@/hooks/useProjectId';
import { comparePapers } from '@/services/api/papers';
import { createCandidate } from '@/services/api/planning';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';

export function PaperComparePage() {
  const projectId = useProjectId();
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const pushToast = useUiStore((s) => s.pushToast);

  const idsParam = searchParams.get('ids') || '';
  const paperIds = idsParam ? idsParam.split(',').filter(Boolean) : [];

  const { data, isLoading, error, refetch } = useQuery({
    queryKey: qk.paperCompare(projectId, paperIds),
    queryFn: () => comparePapers(projectId, paperIds),
  });

  const addCandidateMut = useMutation({
    mutationFn: () =>
      createCandidate(projectId, {
        title: data?.suggested_topic || '多篇对比衍生研究问题',
        source_tag: '多篇文献对比衍生',
        reason: '基于多篇对比条件差异生成，待科研规划比选。',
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
    if (action.kind === 'not_implemented') return <NotImplemented title="多篇对比暂未开放" description="可先在科研规划的文献资料页查看所选文献原文摘录。" />;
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
          <div className="text-[12px] text-[var(--muted)]">
            对齐数据集规模与算力条件后比较方法优劣
          </div>
        </div>
        <button
          type="button"
          disabled={addCandidateMut.isPending}
          onClick={() => addCandidateMut.mutate()}
          className="rounded-[7px] bg-[var(--teal)] px-3.5 py-1.5 text-[12.5px] font-medium text-white hover:bg-[#0d635c]"
        >
          {addCandidateMut.isPending ? '转入中…' : '将候选问题转入科研规划'}
        </button>
      </div>

      <div className="overflow-x-auto rounded-[9px] border border-[var(--line)]">
        <table className="w-full border-collapse text-left text-[12.5px]">
          <thead>
            <tr className="border-b border-[var(--line)] bg-[#f7f9fc] text-[11.5px] font-semibold text-[var(--muted)]">
              <th className="w-[120px] px-3.5 py-2.5">对比维度</th>
              {data.papers.map((col) => (
                <th key={col.paper_id} className="px-3.5 py-2.5">
                  {col.paper_code} · {col.title} ({col.year})
                </th>
              ))}
              <th className="w-[260px] px-3.5 py-2.5">条件差异与课题切入点</th>
            </tr>
          </thead>
          <tbody>
            {data.rows.map((row) => (
              <tr key={row.dimension} className="border-b border-[#eef2f6] hover:bg-[#fafcfe]">
                <td className="px-3.5 py-2.5 font-bold text-[var(--navy-dark)]">{row.dimension}</td>
                {row.cells.map((cell) => (
                  <td key={cell.paper_id} className="px-3.5 py-2.5">
                    <span>{cell.text}</span>
                    {cell.page_no && (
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
            <tr className="bg-[#f8fbff]">
              <td className="px-3.5 py-3 font-bold text-[var(--navy-dark)]">候选问题</td>
              <td colSpan={data.papers.length + 1} className="px-3.5 py-3 font-bold text-[var(--navy-dark)]">
                {data.suggested_topic}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  );
}
