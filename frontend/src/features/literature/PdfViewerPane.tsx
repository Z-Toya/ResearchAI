import { useQuery } from '@tanstack/react-query';
import { ChevronDown, ChevronLeft, ChevronRight, ChevronUp, FileText, ListTree, Search } from 'lucide-react';
import {
  GlobalWorkerOptions,
  getDocument,
  type PDFDocumentProxy,
  type RenderTask,
  setLayerDimensions,
  TextLayer,
} from 'pdfjs-dist/legacy/build/pdf.mjs';
import pdfWorkerUrl from 'pdfjs-dist/legacy/build/pdf.worker.min.mjs?url';
import { type CSSProperties, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { getPaperFileBlob, getPaperPages } from '@/services/api/papers';
import { qk } from '@/services/queryKeys';

GlobalWorkerOptions.workerSrc = pdfWorkerUrl;

/** 连续滚动时当前页前后各预渲染的页数。 */
const RENDER_WINDOW = 2;
const ZOOM_STEPS = [0.5, 0.75, 1, 1.25, 1.5, 2];
const MIN_ZOOM = ZOOM_STEPS[0] ?? 0.5;
const MAX_ZOOM = ZOOM_STEPS[ZOOM_STEPS.length - 1] ?? 2;

function stepZoom(current: number, dir: -1 | 1): number {
  const idx = ZOOM_STEPS.indexOf(current);
  const next = ZOOM_STEPS[Math.min(ZOOM_STEPS.length - 1, Math.max(0, idx + dir))];
  return next ?? current;
}

function normalizeMatchText(s: string): string {
  return s.replace(/\s+/g, ' ').trim().toLowerCase();
}

interface PdfPageTextItem {
  str?: string;
}

/**
 * 把文本层里跨多个 span 的命中片段标出来：先把 span 拼成一条字符串并记录每个 span 的起始偏移，
 * 再把所有命中区间覆盖到的 span 加上高亮类。返回第一个命中的 span 供定位。
 */
function highlightTextLayer(container: HTMLElement, queries: string[]): HTMLElement | null {
  const spans = Array.from(container.querySelectorAll('span'));
  for (const sp of spans) sp.classList.remove('pdf-hl-match');
  const normQueries = queries.map(normalizeMatchText).filter((q) => q.length >= 2);
  if (normQueries.length === 0) return null;

  let text = '';
  const offsets: { span: HTMLElement; start: number; end: number }[] = [];
  for (const sp of spans) {
    const raw = sp.textContent ?? '';
    if (!raw) continue;
    const norm = raw.replace(/\s+/g, ' ');
    offsets.push({ span: sp, start: text.length, end: text.length + norm.length });
    text += norm;
  }
  const haystack = text.toLowerCase();
  let firstMatch: HTMLElement | null = null;
  for (const q of normQueries) {
    let from = 0;
    while (from <= haystack.length) {
      const idx = haystack.indexOf(q, from);
      if (idx === -1) break;
      const end = idx + q.length;
      for (const seg of offsets) {
        if (seg.start < end && seg.end > idx) {
          seg.span.classList.add('pdf-hl-match');
          if (!firstMatch) firstMatch = seg.span;
        }
      }
      from = idx + Math.max(1, q.length);
    }
  }
  return firstMatch;
}

interface PdfPageCanvasProps {
  doc: PDFDocumentProxy;
  pageNo: number;
  scale: number;
  queries: string[];
}

/** 单页画布 + 文本层；缩放或高亮词变化时重绘。 */
function PdfPageCanvas({ doc, pageNo, scale, queries }: PdfPageCanvasProps) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const textLayerRef = useRef<HTMLDivElement | null>(null);
  const [size, setSize] = useState<{ width: number; height: number } | null>(null);

  useEffect(() => {
    let cancelled = false;
    let renderTask: RenderTask | null = null;
    let textLayer: TextLayer | null = null;

    void (async () => {
      try {
        const page = await doc.getPage(pageNo);
        const viewport = page.getViewport({ scale });
        if (cancelled || !canvasRef.current || !textLayerRef.current) return;
        const canvas = canvasRef.current;
        const textContainer = textLayerRef.current;
        const ctx = canvas.getContext('2d');
        if (!ctx) return;

        canvas.width = viewport.width;
        canvas.height = viewport.height;
        textContainer.innerHTML = '';
        setLayerDimensions(textContainer, viewport);
        setSize({ width: viewport.width, height: viewport.height });

        renderTask = page.render({ canvasContext: ctx, viewport, canvas });
        textLayer = new TextLayer({
          textContentSource: page.streamTextContent(),
          container: textContainer,
          viewport,
        });
        await Promise.all([renderTask.promise, textLayer.render()]);
        if (!cancelled) highlightTextLayer(textContainer, queries);
      } catch {
        // 缩放或切页导致的取消静默忽略
      }
    })();

    return () => {
      cancelled = true;
      renderTask?.cancel();
      textLayer?.cancel();
    };
  }, [doc, pageNo, scale, queries]);

  const layerStyle: CSSProperties | undefined = size
    ? ({
        width: `${size.width}px`,
        height: `${size.height}px`,
        '--total-scale-factor': String(scale),
      } as CSSProperties)
    : undefined;

  return (
    <div className="relative mx-auto shadow-[var(--shadow-sm)]" style={layerStyle}>
      <canvas ref={canvasRef} aria-label={`PDF 第${pageNo}页`} className="block" />
      <div ref={textLayerRef} className="pdf-text-layer" />
    </div>
  );
}

interface OutlineEntry {
  title: string;
  pageNo: number;
  depth: number;
}

async function resolveOutline(doc: PDFDocumentProxy): Promise<OutlineEntry[]> {
  const raw = await doc.getOutline().catch(() => null);
  if (!raw || raw.length === 0) return [];
  const out: OutlineEntry[] = [];
  const walk = async (items: typeof raw, depth: number): Promise<void> => {
    for (const item of items) {
      const title = (item.title ?? '').trim();
      let pageNo = 0;
      if (item.dest !== undefined && item.dest !== null) {
        try {
          pageNo = (await doc.getPageIndex(item.dest as unknown as Parameters<PDFDocumentProxy['getPageIndex']>[0])) + 1;
        } catch {
          pageNo = 0;
        }
      }
      if (title) out.push({ title, pageNo, depth });
      if (item.items && item.items.length > 0) await walk(item.items, depth + 1);
    }
  };
  await walk(raw, 0);
  return out;
}

export interface PdfViewerPaneProps {
  projectId: string;
  paperId: string;
  pageNo: number;
  highlightText?: string | null;
  onPageChange: (page: number) => void;
  onSelectQuote?: (quote: string) => void;
}

interface SearchState {
  query: string;
  pages: number[];
  status: 'idle' | 'searching' | 'done';
}

export function PdfViewerPane({
  projectId,
  paperId,
  pageNo,
  highlightText,
  onPageChange,
  onSelectQuote,
}: PdfViewerPaneProps) {
  const [pdfDoc, setPdfDoc] = useState<PDFDocumentProxy | null>(null);
  const [totalPages, setTotalPages] = useState(0);
  const [error, setError] = useState<string | null>(null);
  const [showExtractedText, setShowExtractedText] = useState(false);

  // 自适应宽度与缩放
  const scrollRef = useRef<HTMLDivElement | null>(null);
  const [containerWidth, setContainerWidth] = useState(0);
  const [zoom, setZoom] = useState(1);
  // 每页在 1 倍缩放下的原始宽高，占位与缩放都按真实尺寸计算，避免渲染后重排
  const [pageSizes, setPageSizes] = useState<Record<number, { w: number; h: number }>>({});

  // 目录
  const [outline, setOutline] = useState<OutlineEntry[]>([]);
  const [showOutline, setShowOutline] = useState(false);

  // 页内搜索
  const [searchInput, setSearchInput] = useState('');
  const [search, setSearch] = useState<SearchState>({ query: '', pages: [], status: 'idle' });
  const searchAbortRef = useRef<AbortController | null>(null);
  const pageTextCache = useRef(new Map<number, string>());

  const pageRefs = useRef(new Map<number, HTMLDivElement>());
  const reportedPageRef = useRef(pageNo);
  const didInitialScroll = useRef(false);

  // 切换课题或文献时重置状态
  useEffect(() => {
    setShowExtractedText(false);
    setPdfDoc(null);
    setTotalPages(0);
    setOutline([]);
    setShowOutline(false);
    setPageSizes({});
    setSearch({ query: '', pages: [], status: 'idle' });
    setSearchInput('');
    pageTextCache.current.clear();
    didInitialScroll.current = false;
    reportedPageRef.current = pageNo;
  }, [projectId, paperId]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    const abort = new AbortController();
    let loadedDoc: PDFDocumentProxy | null = null;

    setError(null);
    void (async () => {
      try {
        const blob = await getPaperFileBlob(projectId, paperId, abort.signal);
        const buf = await blob.arrayBuffer();
        const task = getDocument({ data: buf });
        loadedDoc = await task.promise;
        if (abort.signal.aborted) return;
        setPdfDoc(loadedDoc);
        setTotalPages(loadedDoc.numPages);
        resolveOutline(loadedDoc)
          .then((entries) => {
            if (!abort.signal.aborted) setOutline(entries);
          })
          .catch(() => undefined);
      } catch (err) {
        if (!abort.signal.aborted) {
          setError(err instanceof Error ? err.message : 'PDF 加载失败');
        }
      }
    })();

    return () => {
      abort.abort();
      void loadedDoc?.destroy();
    };
  }, [projectId, paperId]);

  // 容器宽度变化时重新适配
  useEffect(() => {
    const el = scrollRef.current;
    if (!el) return;
    const update = () => setContainerWidth(el.clientWidth - 32);
    update();
    if (typeof ResizeObserver === 'undefined') return;
    const observer = new ResizeObserver(update);
    observer.observe(el);
    return () => observer.disconnect();
  }, [showExtractedText]);

  // 读取每页原始宽度，用于按页自适应缩放
  useEffect(() => {
    if (!pdfDoc) return;
    let cancelled = false;
    void (async () => {
      const sizes: Record<number, { w: number; h: number }> = {};
      for (let n = 1; n <= pdfDoc.numPages; n += 1) {
        if (cancelled) return;
        const page = await pdfDoc.getPage(n);
        const vp = page.getViewport({ scale: 1 });
        sizes[n] = { w: vp.width, h: vp.height };
        if (n % 10 === 0 || n === pdfDoc.numPages) setPageSizes({ ...sizes });
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [pdfDoc]);

  const scaleFor = useCallback(
    (n: number) => {
      const base = pageSizes[n]?.w;
      if (!base || containerWidth <= 0) return null;
      return Math.max(0.3, (containerWidth / base) * zoom);
    },
    [pageSizes, containerWidth, zoom],
  );

  const scrollToPage = useCallback((target: number) => {
    const container = scrollRef.current;
    const wrapper = pageRefs.current.get(target);
    if (!container || !wrapper) return;
    container.scrollTo({ top: Math.max(0, wrapper.offsetTop - 12), behavior: 'auto' });
  }, []);

  // 首次加载完成、或外部（目录/搜索/页码框）指定页码时滚动到该页。
  // 程序化滚动后的短时间内忽略滚动观察器，避免它把「滚动途中经过的页」误报为当前页。
  const settleUntilRef = useRef(0);
  useLayoutEffect(() => {
    if (!pdfDoc || containerWidth <= 0) return;
    settleUntilRef.current = performance.now() + 500;
    if (!didInitialScroll.current) {
      didInitialScroll.current = true;
      scrollToPage(pageNo);
      return;
    }
    if (pageNo !== reportedPageRef.current) {
      reportedPageRef.current = pageNo;
      scrollToPage(pageNo);
    }
  }, [pdfDoc, containerWidth, pageNo, scrollToPage]);

  // 宽度（开关目录、窗口变化）或缩放改变后页面重排，把当前页重新对齐到顶部。
  const lastLayoutRef = useRef('');
  useLayoutEffect(() => {
    const key = `${containerWidth}|${zoom}`;
    if (lastLayoutRef.current === key) return;
    const isFirst = lastLayoutRef.current === '';
    lastLayoutRef.current = key;
    if (isFirst || containerWidth <= 0) return;
    settleUntilRef.current = performance.now() + 500;
    scrollToPage(reportedPageRef.current);
  }, [containerWidth, zoom, scrollToPage]);

  // 滚动时把可见部分最多的页上报为当前页（回调放在 ref 里，避免父组件每次渲染都重建观察器）
  const onPageChangeRef = useRef(onPageChange);
  onPageChangeRef.current = onPageChange;
  useEffect(() => {
    const container = scrollRef.current;
    if (!container || showExtractedText || typeof IntersectionObserver === 'undefined') return;
    const observer = new IntersectionObserver(
      () => {
        if (!didInitialScroll.current || performance.now() < settleUntilRef.current) return;
        // 回调只带发生变化的条目，这里对全部页重新比较可见高度，避免被部分条目带偏。
        const rootRect = container.getBoundingClientRect();
        let best = 0;
        let bestVisible = 0;
        for (const [n, el] of pageRefs.current) {
          const rect = el.getBoundingClientRect();
          const visible = Math.min(rect.bottom, rootRect.bottom) - Math.max(rect.top, rootRect.top);
          if (visible > bestVisible) {
            bestVisible = visible;
            best = n;
          }
        }
        if (best > 0 && best !== reportedPageRef.current) {
          reportedPageRef.current = best;
          onPageChangeRef.current(best);
        }
      },
      { root: container, threshold: [0, 0.25, 0.5, 0.75, 1] },
    );
    const observed = Array.from(pageRefs.current.values());
    for (const el of observed) observer.observe(el);
    return () => observer.disconnect();
  }, [totalPages, showExtractedText]);

  const pageText = useCallback(
    async (n: number, signal?: AbortSignal) => {
      const cached = pageTextCache.current.get(n);
      if (cached !== undefined) return cached;
      if (!pdfDoc) return '';
      const page = await pdfDoc.getPage(n);
      const content = await page.getTextContent();
      const text = (content.items as PdfPageTextItem[])
        .map((item) => item.str ?? '')
        .join(' ');
      pageTextCache.current.set(n, text);
      if (signal?.aborted) return text;
      return text;
    },
    [pdfDoc],
  );

  const runSearch = async (raw: string) => {
    const query = normalizeMatchText(raw);
    searchAbortRef.current?.abort();
    if (!pdfDoc || !query) {
      setSearch({ query: '', pages: [], status: 'idle' });
      return;
    }
    const controller = new AbortController();
    searchAbortRef.current = controller;
    setSearch({ query: raw.trim(), pages: [], status: 'searching' });
    const found: number[] = [];
    for (let n = 1; n <= pdfDoc.numPages; n += 1) {
      if (controller.signal.aborted) return;
      const text = await pageText(n, controller.signal);
      if (normalizeMatchText(text).includes(query)) {
        found.push(n);
        setSearch((prev) => ({ ...prev, pages: [...found] }));
      }
    }
    if (controller.signal.aborted) return;
    setSearch((prev) => ({ ...prev, status: 'done' }));
    const firstHit = found[0];
    // 不在这里改 reportedPageRef：由定位 effect 负责滚动并标记到达。
    if (firstHit !== undefined) onPageChange(firstHit);
  };

  const activeQueries = useMemo(
    () => [highlightText?.trim(), search.query.trim()].filter((q): q is string => !!q && q.length >= 2),
    [highlightText, search.query],
  );

  const hitIndex = search.pages.indexOf(pageNo);
  const gotoHit = (dir: -1 | 1) => {
    if (search.pages.length === 0) return;
    const base = hitIndex >= 0 ? hitIndex : 0;
    const next = search.pages[(base + dir + search.pages.length) % search.pages.length];
    if (next === undefined) return;
    onPageChange(next);
  };

  const gotoPageInput = (value: string) => {
    const n = Number(value);
    if (!Number.isFinite(n)) return;
    const clamped = Math.min(Math.max(1, Math.floor(n)), totalPages || 1);
    onPageChange(clamped);
  };

  const { data: extractedPageData, isLoading: extractedLoading } = useQuery({
    queryKey: qk.paperPages(projectId, paperId, `single-${pageNo}`),
    queryFn: () => getPaperPages(projectId, paperId, pageNo, pageNo),
    enabled: showExtractedText,
  });

  const extractedContent =
    extractedPageData?.pages.find((p) => p.page_no === pageNo)?.content ??
    extractedPageData?.pages[0]?.content ??
    '';

  const renderExtractedWithHighlight = (content: string) => {
    const q = activeQueries[0];
    if (!q) return content;
    const idx = content.toLowerCase().indexOf(q.toLowerCase());
    if (idx === -1) return content;
    return (
      <>
        {content.slice(0, idx)}
        <span className="hl-excerpt">{content.slice(idx, idx + q.length)}</span>
        {content.slice(idx + q.length)}
      </>
    );
  };

  const pageNumbers = Array.from({ length: totalPages }, (_, i) => i + 1);
  const toolButton =
    'inline-flex h-7 items-center gap-1 rounded-[6px] border border-[var(--line-strong)] bg-[var(--surface-subtle)] px-2 text-[11.5px] font-medium text-[var(--ink-secondary)] hover:bg-[var(--surface-hover)] hover:text-[var(--navy-dark)] disabled:cursor-not-allowed disabled:opacity-40';

  return (
    <div
      className="rounded-[10px] border border-[#d5dfe9] bg-white p-3"
      onMouseUp={() => {
        const sel = window.getSelection()?.toString().trim();
        if (sel && onSelectQuote) onSelectQuote(sel);
      }}
    >
      <div className="mb-2 flex flex-wrap items-center gap-x-3 gap-y-2 border-b border-[var(--line)] pb-2 text-[12px] text-[var(--muted)]">
        <div className="flex items-center gap-1.5">
          <button
            type="button"
            onClick={() => setShowOutline((v) => !v)}
            className={toolButton}
            aria-pressed={showOutline}
            aria-label="切换目录"
          >
            <ListTree className="h-3.5 w-3.5" />
            目录
          </button>
          <button
            type="button"
            onClick={() => setShowExtractedText((v) => !v)}
            className={toolButton}
            aria-label="切换提取文本视图"
          >
            <FileText className="h-3.5 w-3.5" />
            {showExtractedText ? '返回 PDF 画布' : '提取文本'}
          </button>
        </div>

        <div className="flex items-center gap-1">
          <button
            type="button"
            className={toolButton}
            disabled={pageNo <= 1}
            onClick={() => gotoPageInput(String(pageNo - 1))}
            aria-label="上一页"
          >
            <ChevronLeft className="h-3.5 w-3.5" />
          </button>
          <label className="flex items-center gap-1">
            <span className="sr-only">页码</span>
            <input
              key={`${paperId}-${pageNo}`}
              defaultValue={pageNo}
              onBlur={(e) => gotoPageInput(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter') gotoPageInput((e.target as HTMLInputElement).value);
              }}
              inputMode="numeric"
              className="h-7 w-12 rounded-[6px] border border-[var(--line-strong)] bg-white text-center font-mono text-[11.5px] tabular-nums text-[var(--ink)]"
            />
          </label>
          <span className="font-mono text-[11.5px] tabular-nums">/ {totalPages || '—'}</span>
          <button
            type="button"
            className={toolButton}
            disabled={totalPages > 0 && pageNo >= totalPages}
            onClick={() => gotoPageInput(String(pageNo + 1))}
            aria-label="下一页"
          >
            <ChevronRight className="h-3.5 w-3.5" />
          </button>
        </div>

        <div className="flex items-center gap-1">
          <button
            type="button"
            className={toolButton}
            disabled={zoom <= MIN_ZOOM}
            onClick={() => setZoom((z) => stepZoom(z, -1))}
            aria-label="缩小"
          >
            −
          </button>
          <label className="flex items-center gap-1">
            <span className="sr-only">缩放</span>
            <select
              value={zoom}
              onChange={(e) => setZoom(Number(e.target.value))}
              className="h-7 rounded-[6px] border border-[var(--line-strong)] bg-white px-1 text-[11.5px] text-[var(--ink)]"
            >
              <option value={1}>适合宽度</option>
              {ZOOM_STEPS.filter((z) => z !== 1).map((z) => (
                <option key={z} value={z}>
                  {Math.round(z * 100)}%
                </option>
              ))}
            </select>
          </label>
          <button
            type="button"
            className={toolButton}
            disabled={zoom >= MAX_ZOOM}
            onClick={() => setZoom((z) => stepZoom(z, 1))}
            aria-label="放大"
          >
            +
          </button>
        </div>

        <form
          className="flex items-center gap-1"
          onSubmit={(e) => {
            e.preventDefault();
            void runSearch(searchInput);
          }}
        >
          <label className="flex items-center gap-1">
            <span className="sr-only">在本文中搜索</span>
            <Search className="h-3.5 w-3.5 text-[var(--muted)]" />
            <input
              value={searchInput}
              onChange={(e) => setSearchInput(e.target.value)}
              placeholder="在本文中搜索"
              className="h-7 w-36 rounded-[6px] border border-[var(--line-strong)] bg-white px-2 text-[11.5px] text-[var(--ink)] placeholder:text-[var(--muted)]"
            />
          </label>
          <button type="button" className={toolButton} onClick={() => gotoHit(-1)} disabled={search.pages.length === 0} aria-label="上一个命中">
            <ChevronUp className="h-3.5 w-3.5" />
          </button>
          <button type="button" className={toolButton} onClick={() => gotoHit(1)} disabled={search.pages.length === 0} aria-label="下一个命中">
            <ChevronDown className="h-3.5 w-3.5" />
          </button>
          {search.status === 'searching' && <span className="text-[11px]">检索中…</span>}
          {search.status === 'done' && (
            <span className="font-mono text-[11px] tabular-nums">
              {search.pages.length === 0 ? '无结果' : `${hitIndex >= 0 ? hitIndex + 1 : '—'} / ${search.pages.length} 页`}
            </span>
          )}
          {search.status === 'done' && search.pages.length > 0 && (
            <button type="button" className="text-[11px] hover:underline" onClick={() => { setSearch({ query: '', pages: [], status: 'idle' }); setSearchInput(''); }}>
              清除
            </button>
          )}
        </form>
      </div>

      {error ? (
        <div className="py-10 text-center text-[12.5px] text-[var(--crimson)]">{error}</div>
      ) : showExtractedText ? (
        <div className="paper-sheet border-0 p-2">
          {extractedLoading ? (
            <div className="py-8 text-center font-sans text-[12.5px] text-[var(--muted)]">正在读取第 {pageNo} 页提取文本…</div>
          ) : extractedContent ? (
            <p className="whitespace-pre-wrap text-[12.5px] leading-[1.85] text-[var(--ink)]">{renderExtractedWithHighlight(extractedContent)}</p>
          ) : (
            <div className="py-8 text-center font-sans text-[12.5px] text-[var(--muted)]">第 {pageNo} 页暂无提取文本记录。</div>
          )}
        </div>
      ) : (
        <div className="flex gap-3">
          {showOutline && (
            <nav
              aria-label="论文目录"
              className="max-h-[calc(100vh-230px)] w-[200px] shrink-0 overflow-y-auto rounded-[8px] border border-[var(--line)] bg-[var(--surface-subtle)] p-2"
            >
              <div className="mb-1.5 px-1 text-[11px] font-semibold text-[var(--muted)]">
                {outline.length > 0 ? '章节目录' : '页码导航'}
              </div>
              {outline.length > 0 ? (
                <ul className="space-y-0.5">
                  {outline.map((entry, i) => (
                    <li key={`${entry.title}-${i}`}>
                      <button
                        type="button"
                        disabled={entry.pageNo <= 0}
                        onClick={() => gotoPageInput(String(entry.pageNo))}
                        className={`w-full truncate rounded px-1.5 py-1 text-left text-[11.5px] leading-[1.4] hover:bg-[var(--surface-hover)] disabled:cursor-default ${
                          entry.pageNo === pageNo ? 'bg-[var(--primary-soft)] font-semibold text-[var(--primary-navy)]' : 'text-[var(--ink-secondary)]'
                        }`}
                        style={{ paddingLeft: `${6 + entry.depth * 10}px` }}
                        title={entry.title}
                      >
                        {entry.title}
                      </button>
                    </li>
                  ))}
                </ul>
              ) : (
                <div className="grid grid-cols-5 gap-1">
                  {pageNumbers.map((n) => (
                    <button
                      key={n}
                      type="button"
                      onClick={() => gotoPageInput(String(n))}
                      className={`rounded px-1 py-1 font-mono text-[11px] tabular-nums ${
                        n === pageNo ? 'bg-[var(--primary-soft)] font-semibold text-[var(--primary-navy)]' : 'text-[var(--ink-secondary)] hover:bg-[var(--surface-hover)]'
                      }`}
                    >
                      {n}
                    </button>
                  ))}
                </div>
              )}
            </nav>
          )}

          <div ref={scrollRef} className="relative max-h-[calc(100vh-230px)] min-w-0 flex-1 overflow-x-auto overflow-y-auto px-4 py-3">
            {!pdfDoc && !error && <div className="py-10 text-center text-[12.5px] text-[var(--muted)]">正在加载 PDF…</div>}
            {pdfDoc && totalPages > 0 && (
              <div className="mx-auto flex w-full flex-col items-center gap-4">
                {pageNumbers.map((n) => {
                  const scale = scaleFor(n);
                  const size = pageSizes[n];
                  const width = scale && size ? scale * size.w : containerWidth;
                  const height = scale && size ? scale * size.h : containerWidth * 1.3;
                  const shouldRender = scale !== null && Math.abs(n - pageNo) <= RENDER_WINDOW;
                  return (
                    <div
                      key={n}
                      data-page={n}
                      ref={(el) => {
                        if (el) pageRefs.current.set(n, el);
                        else pageRefs.current.delete(n);
                      }}
                      className="shrink-0"
                      style={{ width, height }}
                    >
                      {shouldRender && scale !== null ? (
                        <PdfPageCanvas doc={pdfDoc} pageNo={n} scale={scale} queries={activeQueries} />
                      ) : (
                        <div className="flex h-full w-full items-center justify-center rounded-[4px] bg-[#f4f6f9] font-mono text-[11px] text-[var(--muted)]">
                          p.{n}
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
