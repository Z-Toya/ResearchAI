import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Download, ExternalLink, RefreshCw, Search, Trash2, Upload } from 'lucide-react';
import { useEffect, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { CollapsibleAsideLayout } from '@/components/common/CollapsibleAsideLayout';
import { EmptyState } from '@/components/common/EmptyState';
import { ErrorState } from '@/components/common/ErrorState';
import { ParseStatusTag } from '@/components/common/ParseStatusTag';
import { StatusTag } from '@/components/common/StatusTag';
import { useProjectId } from '@/hooks/useProjectId';
import {
  attachPaperPdfFile,
  deletePaper,
  getPaperFileBlob,
  listPapers,
  reparsePaper,
} from '@/services/api/papers';
import { searchProject } from '@/services/api/search';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';

export function LiteratureListPage() {
  const projectId = useProjectId();
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const focusedPaperId = params.get('paper_id');
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);

  const [searchMode, setSearchMode] = useState<'content' | 'tag'>('content');
  const [searchQuery, setSearchQuery] = useState('');
  const [debouncedQuery, setDebouncedQuery] = useState('');
  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedQuery(searchQuery.trim()), 300);
    return () => window.clearTimeout(timer);
  }, [searchQuery]);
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
          p.parse_status === 'pending' ||
          p.parse_status === 'processing' ||
          p.parse_status === 'deleting' ||
          (((p.index_version ?? 0) > 0 || p.is_sample) && p.tags_ready === false),
      );
      return hasInFlight ? 3000 : false;
    },
  });

  useEffect(() => {
    if (focusedPaperId) document.getElementById(`paper-row-${focusedPaperId}`)?.scrollIntoView({ block: 'center' });
  }, [focusedPaperId, papers]);

  const searchLayers = searchMode === 'tag' ? ['tag'] as const : ['paper', 'annotation', 'note'] as const;
  const { data: searchData, error: searchError, isFetching: searching, refetch: retrySearch } = useQuery({
    queryKey: qk.search(projectId, debouncedQuery, [...searchLayers]),
    queryFn: () => searchProject(projectId, debouncedQuery, [...searchLayers]),
    enabled: debouncedQuery.length > 0,
  });
  const publication = papers.map((paper) => `${paper.id}:${paper.index_version}:${paper.parse_status}:${paper.tags_ready}:${paper.tags?.join()}`).join('|');
  useEffect(() => {
    void queryClient.invalidateQueries({ queryKey: ['p', projectId, 'search'] });
    void queryClient.invalidateQueries({ queryKey: ['p', projectId, 'planning-materials'] });
  }, [publication, projectId, queryClient]);

  const reparseMut = useMutation({
    mutationFn: (paperId: string) => reparsePaper(projectId, paperId),
    onError: (err) => pushToast(classifyApiError(err).message, 'error'),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['p', projectId] });
      pushToast('已重新提交解析任务', 'success');
    },
  });

  const [uploadingPaperId, setUploadingPaperId] = useState<string | null>(null);
  const attachFileMut = useMutation({
    mutationFn: ({ paperId, file }: { paperId: string; file: File }) => {
      setUploadingPaperId(paperId);
      return attachPaperPdfFile(projectId, paperId, file);
    },
    onSuccess: (updated) => {
      void queryClient.invalidateQueries({ queryKey: ['p', projectId] });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      pushToast(`已上传《${updated.title}》PDF 原件并提交解析`, 'success');
    },
    onError: (err) => {
      pushToast(classifyApiError(err).message || '上传该文献 PDF 原件失败', 'error');
    },
    onSettled: () => {
      setUploadingPaperId(null);
    },
  });

  const handleDownloadPaperPdf = async (paperId: string, title: string) => {
    try {
      const blob = await getPaperFileBlob(projectId, paperId);
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `${title.replace(/[\\/:*?"<>|]/g, '_').slice(0, 80) || paperId}.pdf`;
      document.body.appendChild(a);
      a.click();
      a.remove();
      window.setTimeout(() => URL.revokeObjectURL(url), 3000);
    } catch (err) {
      pushToast(classifyApiError(err).message || '下载 PDF 原件失败', 'error');
    }
  };

  const deleteMut = useMutation({
    mutationFn: (paperId: string) => deletePaper(projectId, paperId),
    onError: (err) => pushToast(classifyApiError(err).message, 'error'),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['p', projectId] });
      void queryClient.invalidateQueries({ queryKey: qk.notes(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.annotations(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      pushToast('已移除文献，保留关联笔记、批注和历史摘录', 'default');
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
  const tagFilter = searchMode === 'tag' ? debouncedQuery.toLowerCase() : '';
  const visiblePapers = tagFilter
    ? papers.filter((paper) => paper.tags?.some((tag) => tag.toLowerCase().includes(tagFilter)))
    : papers;
  const tagCounts = new Map<string, number>();
  for (const paper of papers) {
    for (const tag of paper.tags ?? []) tagCounts.set(tag, (tagCounts.get(tag) ?? 0) + 1);
  }
  const popularTags = [...tagCounts].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0], 'zh-CN')).slice(0, 12);
  const selectTag = (tag: string) => {
    setSearchMode('tag');
    setSearchQuery(tag);
    setDebouncedQuery(tag);
  };
  const clearTagFilter = () => {
    setSearchQuery('');
    setDebouncedQuery('');
  };

  return (
    <CollapsibleAsideLayout
      label="检索面板"
      columnsClassName="xl:grid-cols-[minmax(0,1.65fr)_minmax(300px,1fr)]"
      header={
        <div className="flex items-center gap-2 text-[14.5px] font-bold text-[var(--navy-dark)]">
          <Search className="h-4 w-4 text-[var(--primary-navy)]" />
          <span>课题内检索定位</span>
        </div>
      }
      aside={
        <>
          <div role="group" aria-label="检索方式" className="mb-3 inline-flex gap-1 rounded-[8px] bg-[#eaeff5] p-1">
            {([['content', '全文检索'], ['tag', '标签检索']] as const).map(([mode, label]) => (
              <button key={mode} type="button" aria-pressed={searchMode === mode} onClick={() => {
                setSearchMode(mode);
                clearTagFilter();
              }} className={`rounded-[6px] px-3 py-1 text-[12px] font-semibold ${searchMode === mode ? 'bg-white text-[var(--primary-navy)] shadow-[var(--shadow-sm)]' : 'text-[var(--ink-secondary)]'}`}>
                {label}
              </button>
            ))}
          </div>
          <input
            aria-label="课题内检索"
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            placeholder={searchMode === 'tag' ? '输入标签，如：大语言模型、文献综述' : '搜索论文正文、批注与笔记'}
            className="mb-2.5 w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-2 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
          />

          {searchMode === 'tag' && popularTags.length > 0 && (
            <div className="mb-3">
              <p className="mb-1.5 text-[11.5px] text-[var(--muted)]">本课题标签（点击筛选）</p>
              <div className="flex flex-wrap gap-1.5">
                {popularTags.map(([tag, count]) => (
                  <button key={tag} type="button" onClick={() => selectTag(tag)} aria-label={`按标签筛选：${tag}`} className="rounded-full border border-[#c7e3e1] bg-[var(--teal-soft)] px-2.5 py-0.5 text-[11.5px] text-[var(--teal)] hover:border-[var(--teal)]">
                    {tag} <span className="opacity-70">{count}</span>
                  </button>
                ))}
              </div>
            </div>
          )}
          <div aria-live="polite" className="mb-2.5 text-[12px] text-[var(--muted)]">
            {searchMode === 'tag' ? `匹配 ${hits.length} 篇文献（点击查看原文）：` : `命中 ${hits.length} 条本课题记录（点击跳转具体位置）：`}
          </div>

          {searchError ? (
            <ErrorState message={classifyApiError(searchError).message} onRetry={() => void retrySearch()} />
          ) : !debouncedQuery ? (
            <p className="text-[12px] text-[var(--muted)]">{searchMode === 'tag' ? '选择上方标签，或输入标签关键词；左侧文献列表会同步筛选。' : '输入关键词，检索当前课题的论文正文、批注和笔记。'}</p>
          ) : searching ? (
            <p className="text-[12px] text-[var(--muted)]">正在检索…</p>
          ) : hits.length === 0 ? (
            <EmptyState title="未命中本课题记录" description="尝试更换检索词，检索范围严格限定在当前课题内。" />
          ) : (
            <div className="space-y-2.5">
              {hits.map((hit) => {
                const isTag = hit.layer === 'tag';
                const isPaper = hit.layer === 'paper' || isTag;
                const isAnn = hit.layer === 'annotation';
                return (
                  <button
                    key={hit.id}
                    type="button"
                    onClick={() => {
                      if (isAnn && hit.source_removed) {
                        navigate(`/student/${projectId}/notes`);
                      } else if (isPaper || isAnn) {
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
                    <div className="flex items-start justify-between gap-2">
                      <div className="min-w-0 flex-1">
                        <StatusTag tone={isPaper ? 'blue' : isAnn ? 'amber' : 'teal'}>
                          {isTag ? '标签匹配' : isPaper ? '论文正文' : isAnn ? '阅读批注' : '研究笔记'}
                        </StatusTag>
                        <div className="mt-1 break-words text-[12px] font-semibold text-[var(--navy-dark)]">{hit.label}</div>
                      </div>
                      <span
                        className={`shrink-0 whitespace-nowrap text-[11.5px] font-medium ${
                          hit.layer === 'note' ? 'text-[var(--teal)]' : 'text-[var(--primary-navy)]'
                        }`}
                      >
                        {isPaper ? '查看原文' : isAnn ? (hit.source_removed ? '原文不可用 · 打开笔记' : '定位批注') : '打开笔记'}
                      </span>
                    </div>
                    <p className="mt-1.5 text-[12px] text-[var(--ink)]">{hit.excerpt}</p>
                  </button>
                );
              })}
            </div>
          )}
        </>
      }
    >
      <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
        <div className="mb-3 flex flex-wrap items-center justify-between gap-3">
          <h2 className="text-[14.5px] font-bold text-[var(--navy-dark)]">课题文献列表</h2>
          <div className="flex items-center gap-2">
            {selectedIds.length > 0 && <button type="button" onClick={() => navigate(`/student/${projectId}/planning/materials?paper_ids=${selectedIds.join(',')}`)} className="rounded-[6px] border border-[var(--line)] px-2.5 py-1 text-[12px] text-[var(--teal)]">用于科研规划 ({selectedIds.length})</button>}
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
            <span className="text-[12px] text-[var(--muted)]">按课题保存文献与来源信息</span>
          </div>
        </div>

        {tagFilter && (
          <div className="mb-3 flex flex-wrap items-center justify-between gap-2 rounded-[7px] bg-[var(--teal-soft)] px-3 py-2 text-[12px] text-[var(--teal)]">
            <span>标签包含「{debouncedQuery}」：显示 {visiblePapers.length} / {papers.length} 篇文献</span>
            <button type="button" onClick={clearTagFilter} className="rounded px-2 py-0.5 font-medium hover:bg-white">清除标签筛选</button>
          </div>
        )}
        {papers.length === 0 ? (
          <EmptyState title="暂无文献" description="点击右上角「导入 PDF」添加当前课题参考文献。" />
        ) : visiblePapers.length === 0 ? (
          <EmptyState title="未找到匹配标签的文献" description="尝试其他标签，或清除标签筛选查看全部文献。" />
        ) : (
          <div className="overflow-x-auto rounded-[9px] border border-[var(--line)]">
            <table className="w-full min-w-[960px] border-collapse text-left text-[12.5px]">
              <thead className="[&_th]:whitespace-nowrap">
                <tr className="border-b border-[var(--line)] bg-[#f7f9fc] text-[11.5px] font-semibold text-[var(--muted)]">
                  <th className="w-8 px-3 py-2.5">选</th>
                  <th className="px-3.5 py-2.5">标题 / 来源</th>
                  <th className="px-3.5 py-2.5">状态与分类</th>
                  <th className="min-w-[140px] px-3.5 py-2.5">标签分类</th>
                  <th className="px-3.5 py-2.5">实验数据与算力</th>
                  <th className="px-3.5 py-2.5">操作</th>
                </tr>
              </thead>
              <tbody>
                {visiblePapers.map((d) => (
                  <tr id={`paper-row-${d.id}`} key={d.id} className="border-b border-[#eef2f6] last:border-b-0 hover:bg-[#fafcfe]">
                    <td className="px-3 py-2.5">
                      <input
                        type="checkbox"
                        disabled={d.parse_status !== 'ready'}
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
                        {d.authors} · {d.venue} {d.year} · {d.page_count ? `${d.page_count}页` : ['pending', 'processing'].includes(d.parse_status) ? '解析中' : '页数未知'}
                      </div>
                      {d.parse_status === 'failed' && d.last_error && (
                        <div className="mt-1 text-[11.5px] text-[var(--crimson)]">
                          失败原因：{d.last_error}
                        </div>
                      )}
                      {!d.has_file && !d.is_sample && (
                        <div className="mt-1.5 flex flex-wrap items-center gap-2 rounded-[6px] border border-[#f3d19e] bg-[#fffaf0] px-2.5 py-1 text-[11.5px] text-[#b45309]">
                          <span>该文献暂无法直接自动拉取 PDF 原件，请访问来源页自行下载后点击右侧「上传 PDF」：</span>
                          <a
                            href={
                              d.source_url && /^https?:\/\//i.test(d.source_url)
                                ? d.source_url
                                : `https://scholar.google.com/scholar?q=${encodeURIComponent(d.title)}`
                            }
                            target="_blank"
                            rel="noopener noreferrer"
                            className="inline-flex items-center gap-1 font-semibold text-[var(--primary-navy)] underline hover:text-[#163a69]"
                          >
                            <span>前往论文网址获取 PDF</span>
                            <ExternalLink className="h-3 w-3" />
                          </a>
                        </div>
                      )}
                    </td>
                    <td className="px-3.5 py-2.5">
                      <div className="flex flex-col items-start gap-1">
                        <ParseStatusTag status={d.parse_status} />
                        <StatusTag tone="blue">{d.category}</StatusTag>
                      </div>
                    </td>
                    <td className="px-3.5 py-2.5">
                      {(d.tags?.length ?? 0) > 0 ? (
                        <div className="flex max-w-[220px] flex-wrap gap-1.5">
                          {d.tags?.map((tag) => (
                            <button key={tag} type="button" onClick={() => selectTag(tag)} aria-label={`按标签筛选：${tag}`} title="点击按此标签筛选文献" className="rounded-full border border-[#c7e3e1] bg-[var(--teal-soft)] px-2 py-0.5 text-[11.5px] text-[var(--teal)] hover:border-[var(--teal)]">
                              {tag}
                            </button>
                          ))}
                        </div>
                      ) : (
                        <span className="text-[11.5px] text-[var(--muted)]">
                          {['pending', 'processing'].includes(d.parse_status) && !(d.index_version ?? 0) ? '解析后自动生成' : d.tags_ready === false && d.parse_status === 'ready' ? '正在提取标签…' : '未提取到明确标签'}
                        </span>
                      )}
                    </td>
                    <td className="px-3.5 py-2.5 text-[12px]">
                      <div>{d.dataset_info}</div>
                      <div className="text-[11.5px] text-[var(--muted)]">{d.compute_info}</div>
                    </td>
                    <td className="px-3.5 py-2.5">
                      <div className="flex flex-wrap items-center gap-1.5">
                        {(d.parse_status === 'ready' || (d.index_version ?? 0) > 0) && (
                          <button
                            type="button"
                            onClick={() =>
                              navigate(`/student/${projectId}/literature/reader/${d.id}?page=1`)
                            }
                            className="rounded-[6px] border border-[#c9dbf3] bg-[var(--primary-soft)] px-2.5 py-1 text-[12px] font-medium text-[var(--primary-navy)] hover:bg-[#dce8f8]"
                          >
                            阅读
                          </button>
                        )}
                        {d.has_file && (
                          <button
                            type="button"
                            onClick={() => void handleDownloadPaperPdf(d.id, d.title)}
                            className="inline-flex items-center gap-1 rounded-[6px] border border-[#b7e4dc] bg-[#f3fbf9] px-2 py-1 text-[11.5px] font-medium text-[var(--teal)] hover:bg-[#e6f7f4]"
                          >
                            <Download className="h-3 w-3" />
                            下载
                          </button>
                        )}
                        {!d.has_file && !d.is_sample && (
                          <label className="inline-flex cursor-pointer items-center gap-1 rounded-[6px] border border-[#93b4dc] bg-[#f4f8fe] px-2.5 py-1 text-[11.5px] font-semibold text-[var(--primary-navy)] hover:bg-[#e8f1fd]">
                            <Upload className="h-3 w-3" />
                            <span>{uploadingPaperId === d.id ? '上传中…' : '上传 PDF'}</span>
                            <input
                              type="file"
                              accept=".pdf,application/pdf"
                              className="hidden"
                              disabled={uploadingPaperId === d.id}
                              onChange={(e) => {
                                const f = e.target.files?.[0];
                                e.target.value = '';
                                if (!f) return;
                                if (f.size > 32 * 1024 * 1024) {
                                  pushToast('单个 PDF 文件不能超过 32MB', 'error');
                                  return;
                                }
                                attachFileMut.mutate({ paperId: d.id, file: f });
                              }}
                            />
                          </label>
                        )}
                        {d.has_file && ['ready', 'failed'].includes(d.parse_status) && (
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
                          disabled={deleteMut.isPending}
                          onClick={() => { if (window.confirm('确定移除这篇文献吗？已有笔记、批注和历史引用摘录会保留。')) deleteMut.mutate(d.id); }}
                          aria-label={`移除 ${d.code}`}
                          className="rounded-[6px] p-1 text-[var(--muted)] hover:bg-[var(--crimson-soft)] hover:text-[var(--crimson)]"
                        >
                          <Trash2 className="h-3.5 w-3.5" />
                        </button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </CollapsibleAsideLayout>
  );
}
