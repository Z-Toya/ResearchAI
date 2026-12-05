import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ChevronLeft, ChevronRight, MessageSquare } from 'lucide-react';
import { useState, type FormEvent } from 'react';
import { useParams, useSearchParams } from 'react-router-dom';
import { CollapsibleAsideLayout } from '@/components/common/CollapsibleAsideLayout';
import { ErrorState } from '@/components/common/ErrorState';
import { NotImplemented } from '@/components/common/NotImplemented';
import { StatusTag } from '@/components/common/StatusTag';
import { useProjectId } from '@/hooks/useProjectId';
import { createAnnotation, listAnnotations } from '@/services/api/annotations';
import { getPaperDetail, getPaperKeypoints, getPaperPages } from '@/services/api/papers';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';
import { PdfViewerPane } from './PdfViewerPane';

export function PaperReaderPage() {
  const projectId = useProjectId();
  const { paperId = 'pA' } = useParams<{ paperId: string }>();
  const [searchParams, setSearchParams] = useSearchParams();
  const queryClient = useQueryClient();
  const openQuickQa = useUiStore((s) => s.openQuickQa);
  const pushToast = useUiStore((s) => s.pushToast);

  const pageParam = Number(searchParams.get('page') || '1');
  const requestedPageNo = Number.isSafeInteger(pageParam) && pageParam > 0 ? pageParam : 1;
  const highlightId = searchParams.get('hl');

  const [rightTab, setRightTab] = useState<'annotations' | 'summary'>('annotations');
  const [annComment, setAnnComment] = useState('');
  const [selectedQuote, setSelectedQuote] = useState('');
  const [taskRef, setTaskRef] = useState('E02');

  const { data: paper, error: paperError } = useQuery({
    queryKey: qk.paperDetail(projectId, paperId),
    queryFn: () => getPaperDetail(projectId, paperId),
    refetchInterval: (query) => ['pending', 'processing'].includes(query.state.data?.parse_status ?? '') ? 3000 : false,
  });
  const currentPageNo = Math.min(requestedPageNo, paper?.page_count || requestedPageNo);

  const { data: pagesData, error: pagesError } = useQuery({
    queryKey: qk.paperPages(projectId, paperId),
    queryFn: () => getPaperPages(projectId, paperId),
    enabled: Boolean(paper && ((paper.index_version ?? 0) > 0 || paper.is_sample || (!paper.has_file && paper.parse_status === 'ready'))),
  });

  const { data: annotations = [], error: annotationsError } = useQuery({
    queryKey: qk.annotations(projectId, paperId),
    queryFn: () => listAnnotations(projectId, paperId),
    enabled: Boolean(paper) && rightTab === 'annotations',
    retry: false,
  });

  const { data: keypointsData, error: keypointsError } = useQuery({
    queryKey: qk.paperKeypoints(projectId, paperId),
    queryFn: () => getPaperKeypoints(projectId, paperId),
    enabled: Boolean(paper) && rightTab === 'summary',
    retry: false,
  });

  const jumpToPage = (nextPage: number) => {
    const next = new URLSearchParams(searchParams);
    next.set('page', String(nextPage));
    setSearchParams(next, { replace: true });
  };

  const addAnnMut = useMutation({
    mutationFn: (payload: { page_no: number; quote: string; comment: string; task_ref: string }) =>
      createAnnotation(projectId, {
        paper_id: paperId,
        ...payload,
      }),
    onSuccess: () => {
      setAnnComment('');
      setSelectedQuote('');
      void queryClient.invalidateQueries({ queryKey: qk.annotations(projectId, paperId) });
      void queryClient.invalidateQueries({ queryKey: qk.annotations(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      pushToast('批注已保存并同步至研究笔记侧栏', 'success');
    },
    onError: (err) => pushToast(classifyApiError(err).message, 'error'),
  });

  if (paperError || (!paper?.has_file && pagesError)) {
    const action = classifyApiError(paperError || pagesError);
    return (
      <ErrorState
        message={action.kind === 'error_state' ? action.message : '无法读取文献正文'}
        traceId={action.kind === 'error_state' ? action.traceId : undefined}
      />
    );
  }

  if (!paper) return <p className="py-8 text-[13px] text-[var(--muted)]">正在加载文献…</p>;

  const pages = pagesData?.pages ?? [];
  const activePage =
    pages.find((pg) => pg.page_no === currentPageNo) || pages[0];
  const totalPages = paper?.page_count ?? pagesData?.page_count ?? pages.length;

  const renderHighlightedContent = (content: string) => {
    const hls = activePage?.highlights ?? [];
    if (hls.length === 0) return content;

    const targetHl = (highlightId ? hls.find((h) => h.id === highlightId) : undefined) || hls[0];
    if (!targetHl || !content.includes(targetHl.text)) {
      return content;
    }

    const idx = content.indexOf(targetHl.text);
    const before = content.slice(0, idx);
    const after = content.slice(idx + targetHl.text.length);
    return (
      <>
        {before}
        <span className="hl-excerpt">{targetHl.text}</span>
        {after}
      </>
    );
  };

  const handleAddAnnotation = (e: FormEvent) => {
    e.preventDefault();
    const comment = annComment.trim();
    if (!comment) return;
    const defaultQuote =
      selectedQuote ||
      activePage?.highlights?.[0]?.text ||
      activePage?.content.slice(0, 60) ||
      '原文摘录';
    addAnnMut.mutate({
      page_no: activePage?.page_no ?? currentPageNo,
      quote: defaultQuote,
      comment,
      task_ref: taskRef,
    });
  };

  return (
    <>
      {paper.parse_status !== 'ready' && <div role="status" className="mb-4 rounded-lg bg-[var(--amber-soft)] p-3 text-[12px] text-[var(--amber)]">
        {paper.parse_status === 'failed' ? `正文解析失败：${paper.last_error || '请返回文献库重新解析'}` : '正在解析正文与索引，完成后会自动更新。'}{paper.has_file ? ' 已保存的 PDF 原件可继续阅读。' : ''}
      </div>}
      <CollapsibleAsideLayout
        label="批注面板"
        columnsClassName="xl:grid-cols-[minmax(0,1.06fr)_minmax(0,1fr)]"
        header={
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="inline-flex gap-[3px] rounded-[8px] bg-[#eaeff5] p-[3px]">
              <button
                type="button"
                onClick={() => setRightTab('annotations')}
                className={`rounded-[6px] px-3 py-1 text-[12.5px] font-semibold ${
                  rightTab === 'annotations'
                    ? 'bg-white text-[var(--primary-navy)] shadow-[var(--shadow-sm)]'
                    : 'text-[var(--ink-secondary)]'
                }`}
              >
                阅读批注 ({annotations.length})
              </button>
              <button
                type="button"
                onClick={() => setRightTab('summary')}
                className={`rounded-[6px] px-3 py-1 text-[12.5px] font-semibold ${
                  rightTab === 'summary'
                    ? 'bg-white text-[var(--primary-navy)] shadow-[var(--shadow-sm)]'
                    : 'text-[var(--ink-secondary)]'
                }`}
              >
                要点提取
              </button>
            </div>

            <button
              type="button"
              onClick={() =>
                openQuickQa({
                  paper_id: paperId,
                  paper_code: paper?.code || pagesData?.paper_code || '当前论文',
                  page_no: activePage?.page_no ?? currentPageNo,
                  preset_query: `结合 ${paper?.code || '当前论文'} 第 ${activePage?.page_no ?? currentPageNo} 页内容，分析实验设计对本课题的启发`,
                })
              }
              className="inline-flex items-center gap-1 rounded-[6px] border border-[#c9dbf3] bg-[var(--primary-soft)] px-2.5 py-1 text-[12px] font-medium text-[var(--primary-navy)] hover:bg-[#dce8f8]"
            >
              <MessageSquare className="h-3.5 w-3.5" />
              针对本页提问
            </button>
          </div>
        }
        aside={
          <>
            {rightTab === 'annotations' && annotationsError ? (
              classifyApiError(annotationsError).kind === 'not_implemented'
                ? <NotImplemented title="阅读批注暂未开放" description="当前可以阅读文献原文，批注保存将在阅读笔记模块接入后开放。" />
                : <ErrorState message={classifyApiError(annotationsError).message} />
            ) : rightTab === 'summary' && keypointsError ? (
              classifyApiError(keypointsError).kind === 'not_implemented'
                ? <NotImplemented title="要点提取暂未开放" description="文献原件和解析后的页文本已可读取，要点提取将在对应模块接入后开放。" />
                : <ErrorState message={classifyApiError(keypointsError).message} />
            ) : rightTab === 'annotations' ? (
              <div className="space-y-2.5">
                {annotations.map((a) => (
                  <div
                    key={a.id}
                    onClick={() => jumpToPage(a.page_no)}
                    className="cursor-pointer rounded-[10px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3 hover:border-[#93b4dc]"
                  >
                    <div className="flex items-center justify-between gap-2">
                      <StatusTag tone="amber">页码 p.{a.page_no}</StatusTag>
                      <StatusTag tone="blue">关联任务 {a.task_ref}</StatusTag>
                    </div>
                    <div className="mt-1.5 text-[11.5px] text-[var(--muted)]">原文：“{a.quote}”</div>
                    <div className="mt-1.5 text-[12.5px] font-medium text-[var(--ink)]">{a.comment}</div>
                  </div>
                ))}

                <form onSubmit={handleAddAnnotation} className="pt-2">
                  <div className="mb-1.5 flex items-center justify-between">
                    <label className="text-[12px] font-semibold text-[var(--ink-secondary)]">
                      添加批注（定位至 {paper?.code || '论文'} p.{activePage?.page_no ?? currentPageNo}）
                    </label>
                    <input
                      value={taskRef}
                      onChange={(e) => setTaskRef(e.target.value)}
                      className="w-20 rounded border border-[var(--line-strong)] px-2 py-0.5 font-mono text-[11px]"
                      aria-label="关联任务号"
                    />
                  </div>
                  {selectedQuote && (
                    <div className="mb-2 rounded bg-[var(--amber-soft)] px-2.5 py-1 text-[11.5px] text-[var(--amber)]">
                      已选摘录：“{selectedQuote.slice(0, 80)}”
                    </div>
                  )}
                  <div className="flex items-center gap-2">
                    <input
                      value={annComment}
                      onChange={(e) => setAnnComment(e.target.value)}
                      placeholder="输入阅读记录或实验注意点…"
                      className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
                    />
                    <button
                      type="submit"
                      disabled={addAnnMut.isPending}
                      className="shrink-0 rounded-[7px] bg-[var(--primary-navy)] px-3.5 py-1.5 text-[12.5px] font-medium text-white hover:bg-[#163a69]"
                    >
                      保存
                    </button>
                  </div>
                </form>
              </div>
            ) : (
              <div className="space-y-2.5">
                {(keypointsData?.items ?? []).map((kp) => (
                  <div
                    key={kp.key}
                    className="rounded-[10px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3"
                  >
                    <div className="flex items-center justify-between gap-2">
                      <strong className="text-[13px] text-[var(--navy-dark)]">{kp.label}</strong>
                      {kp.is_not_mentioned || kp.page_no === null ? (
                        <StatusTag>原文未提及</StatusTag>
                      ) : (
                        <button
                          type="button"
                          onClick={() => kp.page_no && jumpToPage(kp.page_no)}
                          className="rounded bg-[var(--primary-soft)] px-1.5 py-0.5 font-mono text-[11px] font-semibold text-[var(--primary-navy)] hover:bg-[#dce8f8]"
                        >
                          p.{kp.page_no}
                          {!kp.verified ? ' · 待核实' : ''}
                        </button>
                      )}
                    </div>
                    <p
                      className={`mt-1 text-[12px] ${
                        kp.is_not_mentioned ? 'text-[var(--muted)]' : 'text-[var(--ink)]'
                      }`}
                    >
                      {kp.value}
                    </p>
                  </div>
                ))}
              </div>
            )}
          </>
        }
      >
        {paper.has_file ? (
          <PdfViewerPane
            projectId={projectId}
            paperId={paperId}
            pageNo={currentPageNo}
            onPageChange={jumpToPage}
            onSelectQuote={setSelectedQuote}
          />
        ) : (
          <div className="paper-sheet">
            <div className="mb-4 flex items-center justify-between border-b border-[var(--line)] pb-2 font-sans text-[11.5px] text-[var(--muted)]">
              <span>
                {paper?.is_sample && '演示样例 · '}{paper?.code || pagesData?.paper_code} · {paper?.venue || pagesData?.venue}{' '}
                {paper?.year || pagesData?.year}
              </span>
              <div className="flex items-center gap-2">
                {pages.map((pg) => (
                  <button
                    key={pg.page_no}
                    type="button"
                    onClick={() => jumpToPage(pg.page_no)}
                    className={`rounded px-1.5 py-0.5 font-mono text-[11px] ${
                      (activePage?.page_no ?? currentPageNo) === pg.page_no
                        ? 'bg-[var(--primary-soft)] font-semibold text-[var(--primary-navy)]'
                        : 'hover:bg-[var(--surface-hover)]'
                    }`}
                  >
                    p.{pg.page_no}
                  </button>
                ))}
                <button
                  type="button"
                  disabled={currentPageNo <= 1}
                  onClick={() => jumpToPage(Math.max(1, currentPageNo - 1))}
                  className="rounded border border-[var(--line)] p-0.5"
                  aria-label="上一页"
                >
                  <ChevronLeft className="h-3.5 w-3.5" />
                </button>
                <span className="tabular-nums font-mono">
                  第 {activePage?.page_no ?? currentPageNo} / {totalPages || 1} 页
                </span>
                <button
                  type="button"
                  onClick={() => {
                    const nextIdx = pages.findIndex((p) => p.page_no > (activePage?.page_no ?? 0));
                    const nextPg = nextIdx >= 0 ? pages[nextIdx]?.page_no : currentPageNo + 1;
                    if (nextPg) jumpToPage(nextPg);
                  }}
                  className="rounded border border-[var(--line)] p-0.5"
                  aria-label="下一页"
                >
                  <ChevronRight className="h-3.5 w-3.5" />
                </button>
              </div>
            </div>

            <h2 className="mb-1.5 text-center text-[16.5px] font-bold text-[var(--navy-dark)]">
              {paper?.title || pagesData?.title}
            </h2>
            <p className="mb-4 text-center text-[11.5px] text-[var(--muted)]">
              {paper?.authors || pagesData?.authors}
            </p>

            {activePage ? (
              <div>
                {activePage.heading && (
                  <h4 className="mb-2 text-[13.5px] font-bold text-[var(--navy-dark)]">
                    {activePage.heading}
                  </h4>
                )}
                <p className="mb-3 whitespace-pre-wrap text-[12.5px] leading-[1.85] text-[var(--ink)]">
                  {renderHighlightedContent(activePage.content)}
                </p>
                <p className="text-[12px] text-[var(--ink-secondary)]">
                  {paper.is_sample ? '当前显示演示样例页文本；导入自己的 PDF 后可以阅读原件。' : '当前显示解析后的页文本。'}
                </p>
              </div>
            ) : (
              <p className="text-center text-[12.5px] text-[var(--muted)]">
                暂无第 {currentPageNo} 页文本，请点击上方页码切换。
              </p>
            )}
          </div>
        )}
      </CollapsibleAsideLayout>
    </>
  );
}
