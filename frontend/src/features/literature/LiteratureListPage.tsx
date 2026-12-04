import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { RefreshCw, Search, Trash2 } from 'lucide-react';
import { useEffect, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { EmptyState } from '@/components/common/EmptyState';
import { ErrorState } from '@/components/common/ErrorState';
import { ParseStatusTag } from '@/components/common/ParseStatusTag';
import { StatusTag } from '@/components/common/StatusTag';
import { useProjectId } from '@/hooks/useProjectId';
import { deletePaper, listPapers, reparsePaper } from '@/services/api/papers';
import { searchProject } from '@/services/api/search';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';

export function LiteratureListPage() {
  const projectId = useProjectId();
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const focusedPaperId = searchParams.get('paper_id');
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);

  const [searchQuery, setSearchQuery] = useState('检索');
  const [selectedIds, setSelectedIds] = useState<string[]>([]);

  const {
    data: papers = [],
    isLoading,
    error,
    refetch,
  } = useQuery({
    queryKey: qk.papers(projectId),
    queryFn: () => listPapers(projectId),
    refetchInterval: (query) => {
      const list = query.state.data;
      const hasInFlight = list?.some(
        (p) =>
          (p.parse_status === 'pending' && p.has_file) ||
          p.parse_status === 'processing' ||
          p.parse_status === 'deleting',
      );
      return hasInFlight ? 3000 : false;
    },
  });

  useEffect(() => {
    if (!isLoading && focusedPaperId) {
      document.getElementById(`paper-${focusedPaperId}`)?.scrollIntoView({ block: 'nearest' });
    }
  }, [focusedPaperId, isLoading]);

  const { data: searchData } = useQuery({
    queryKey: qk.search(projectId, searchQuery, ['paper', 'annotation', 'note']),
    queryFn: () => searchProject(projectId, searchQuery, ['paper', 'annotation', 'note']),
  });

  const reparseMut = useMutation({
    mutationFn: (paperId: string) => reparsePaper(projectId, paperId),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: qk.papers(projectId) });
      pushToast('已重新提交解析任务', 'success');
    },
  });

  const deleteMut = useMutation({
    mutationFn: (paperId: string) => deletePaper(projectId, paperId),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: qk.papers(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      pushToast('已提交文献移除任务，历史引用将保留摘录并标记来源已移除', 'default');
    },
  });

  const toggleCompareId = (id: string) => {
    setSelectedIds((prev) =>
      prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id],
    );
  };

  if (isLoading) {
    return <div className="py-8 text-[13px] text-[var(--muted)]">正在加载课题文献台账…</div>;
  }

  if (error) {
    const action = classifyApiError(error);
    return (
      <ErrorState
        message={action.kind === 'error_state' ? action.message : '加载文献列表失败'}
        traceId={action.kind === 'error_state' ? action.traceId : undefined}
        onRetry={() => void refetch()}
      />
    );
  }

  const hits = searchData?.hits ?? [];

  return (
    <div className="grid grid-cols-[minmax(0,1.65fr)_minmax(300px,1fr)] items-start gap-4">
      <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
        <div className="mb-3 flex items-center justify-between gap-3">
          <h2 className="text-[14.5px] font-bold text-[var(--navy-dark)]">课题文献列表</h2>
          <div className="flex items-center gap-2">
            {selectedIds.length >= 2 && (
              <button
                type="button"
                onClick={() =>
                  navigate(
                    `/student/${projectId}/literature/compare?ids=${selectedIds.join(',')}`,
                  )
                }
                className="rounded-[6px] bg-[var(--teal)] px-2.5 py-1 text-[12px] font-medium text-white"
              >
                对比已选 ({selectedIds.length})
              </button>
            )}
            <span className="text-[12px] text-[var(--muted)]">按研究主题自动归类，支持手动调整</span>
          </div>
        </div>

        {papers.length === 0 ? (
          <EmptyState title="暂无文献" description="点击右上角「导入 PDF」添加当前课题参考文献。" />
        ) : (
          <div className="overflow-x-auto rounded-[9px] border border-[var(--line)]">
            <table className="w-full border-collapse text-left text-[12.5px]">
              <thead>
                <tr className="border-b border-[var(--line)] bg-[#f7f9fc] text-[11.5px] font-semibold text-[var(--muted)]">
                  <th className="w-8 px-3 py-2.5">选</th>
                  <th className="px-3.5 py-2.5">标题 / 来源</th>
                  <th className="px-3.5 py-2.5">状态与分类</th>
                  <th className="px-3.5 py-2.5">实验数据与算力</th>
                  <th className="px-3.5 py-2.5">操作</th>
                </tr>
              </thead>
              <tbody>
                {papers.map((d) => {
                  const awaitingFile = d.parse_status === 'pending' && !d.has_file;
                  return (
                    <tr key={d.id} id={`paper-${d.id}`} className={`border-b border-[#eef2f6] last:border-b-0 ${focusedPaperId === d.id ? 'bg-[var(--primary-soft)]' : 'hover:bg-[#fafcfe]'}`}>
                      <td className="px-3 py-2.5">
                        <input
                          type="checkbox"
                          disabled={d.parse_status !== 'ready' && !awaitingFile}
                          checked={selectedIds.includes(d.id)}
                          onChange={() => toggleCompareId(d.id)}
                          aria-label={`选择对比 ${d.code}`}
                        />
                      </td>
                      <td className="px-3.5 py-2.5">
                        <strong className="text-[var(--navy-dark)]">
                          {d.code} · {d.title}
                        </strong>
                        <div className="text-[11.5px] text-[var(--muted)]">
                          {[d.authors, [d.venue, d.year].filter(Boolean).join(' '), d.page_count ? `${d.page_count}页` : ''].filter(Boolean).join(' · ')}
                        </div>
                        {d.parse_status === 'failed' && d.last_error && (
                          <div className="mt-1 text-[11.5px] text-[var(--crimson)]">
                            失败原因：{d.last_error}
                          </div>
                        )}
                      </td>
                      <td className="px-3.5 py-2.5">
                        <div className="flex flex-col items-start gap-1">
                          {awaitingFile ? <StatusTag tone="amber">待上传原件</StatusTag> : <ParseStatusTag status={d.parse_status} />}
                          <StatusTag tone="blue">{d.category}</StatusTag>
                        </div>
                      </td>
                      <td className="px-3.5 py-2.5 text-[12px]">
                        <div>{d.dataset_info}</div>
                        <div className="text-[11.5px] text-[var(--muted)]">{d.compute_info}</div>
                      </td>
                      <td className="px-3.5 py-2.5">
                        <div className="flex items-center gap-1.5">
                          {d.parse_status === 'ready' && (
                            <button
                              type="button"
                              onClick={() =>
                                navigate(`/student/${projectId}/literature/reader/${d.id}?page=4`)
                              }
                              className="rounded-[6px] border border-[#c9dbf3] bg-[var(--primary-soft)] px-2.5 py-1 text-[12px] font-medium text-[var(--primary-navy)] hover:bg-[#dce8f8]"
                            >
                              阅读
                            </button>
                          )}
                          {d.parse_status === 'failed' && (
                            <button
                              type="button"
                              onClick={() => reparseMut.mutate(d.id)}
                              className="inline-flex items-center gap-1 rounded-[6px] border border-[var(--line-strong)] bg-white px-2 py-1 text-[11.5px] font-medium hover:bg-[var(--surface-hover)]"
                            >
                              <RefreshCw className="h-3 w-3" />
                              重新解析
                            </button>
                          )}
                          <button
                            type="button"
                            onClick={() => deleteMut.mutate(d.id)}
                            aria-label={`移除 ${d.code}`}
                            className="rounded-[6px] p-1 text-[var(--muted)] hover:bg-[var(--crimson-soft)] hover:text-[var(--crimson)]"
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                          </button>
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>

      <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
        <div className="mb-3 flex items-center gap-2 text-[14.5px] font-bold text-[var(--navy-dark)]">
          <Search className="h-4 w-4 text-[var(--primary-navy)]" />
          <span>课题内检索定位</span>
        </div>

        <input
          value={searchQuery}
          onChange={(e) => setSearchQuery(e.target.value)}
          placeholder="搜索论文正文、批注与笔记"
          className="mb-2.5 w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-2 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
        />

        <div className="mb-2.5 text-[12px] text-[var(--muted)]">
          命中 {hits.length} 条本课题记录（点击跳转具体位置）：
        </div>

        {hits.length === 0 ? (
          <EmptyState title="未命中本课题记录" description="尝试更换检索词，检索范围严格限定在当前课题内。" />
        ) : (
          <div className="space-y-2.5">
            {hits.map((hit) => {
              const isPaper = hit.layer === 'paper';
              const isAnn = hit.layer === 'annotation';
              return (
                <button
                  key={hit.id}
                  type="button"
                  onClick={() => {
                    if (isPaper || isAnn) {
                      const page = hit.page_no ?? 1;
                      const hl = hit.highlight_id ? `&hl=${encodeURIComponent(hit.highlight_id)}` : '';
                      navigate(
                        `/student/${projectId}/literature/reader/${hit.target_id}?page=${page}${hl}`,
                      );
                    } else {
                      navigate(`/student/${projectId}/notes/${hit.target_id}`);
                    }
                  }}
                  className="block w-full rounded-[10px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3 text-left hover:border-[#93b4dc] hover:bg-[#f8fbff]"
                >
                  <div className="flex items-center justify-between gap-2">
                    <StatusTag tone={isPaper ? 'blue' : isAnn ? 'amber' : 'teal'}>
                      {isPaper ? '论文正文' : isAnn ? '阅读批注' : '研究笔记'} · {hit.label}
                    </StatusTag>
                    <span
                      className={`text-[11.5px] font-medium ${
                        hit.layer === 'note' ? 'text-[var(--teal)]' : 'text-[var(--primary-navy)]'
                      }`}
                    >
                      {isPaper ? '查看原文' : isAnn ? '定位批注' : '打开笔记'}
                    </span>
                  </div>
                  <p className="mt-1.5 text-[12px] text-[var(--ink)]">{hit.excerpt}</p>
                </button>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}
