import { useQuery } from '@tanstack/react-query';
import { ChevronLeft, ChevronRight, FileText } from 'lucide-react';
import {
  GlobalWorkerOptions,
  getDocument,
  type PDFDocumentProxy,
  type RenderTask,
  setLayerDimensions,
  TextLayer,
} from 'pdfjs-dist';
import pdfWorkerUrl from 'pdfjs-dist/build/pdf.worker.min.mjs?url';
import { type CSSProperties, useEffect, useRef, useState } from 'react';
import { getPaperFileBlob, getPaperPages } from '@/services/api/papers';
import { qk } from '@/services/queryKeys';

GlobalWorkerOptions.workerSrc = pdfWorkerUrl;

function normalizeMatchText(s: string): string {
  return s.replace(/\s+/g, ' ').trim().toLowerCase();
}

export interface PdfViewerPaneProps {
  projectId: string;
  paperId: string;
  pageNo: number;
  highlightText?: string | null;
  onPageChange: (page: number) => void;
  onSelectQuote?: (quote: string) => void;
}

export function PdfViewerPane({
  projectId,
  paperId,
  pageNo,
  highlightText,
  onPageChange,
  onSelectQuote,
}: PdfViewerPaneProps) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const textLayerRef = useRef<HTMLDivElement | null>(null);
  const [pdfDoc, setPdfDoc] = useState<PDFDocumentProxy | null>(null);
  const [totalPages, setTotalPages] = useState(0);
  const [viewportSize, setViewportSize] = useState<{
    width: number;
    height: number;
    scale: number;
  } | null>(null);
  const [showExtractedText, setShowExtractedText] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // 切换课题或文献时重置本页文本兜底视图与文档引用
  useEffect(() => {
    setShowExtractedText(false);
    setPdfDoc(null);
    setTotalPages(0);
    setViewportSize(null);
  }, [projectId, paperId]);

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
        if (!abort.signal.aborted) {
          setPdfDoc(loadedDoc);
          setTotalPages(loadedDoc.numPages);
        }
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

  const applyTextLayerHighlight = (container: HTMLDivElement | null, query: string | null | undefined) => {
    if (!container) return;
    const spans = Array.from(container.querySelectorAll('span'));
    for (const sp of spans) {
      sp.classList.remove('pdf-hl-match');
    }
    const normQuery = query ? normalizeMatchText(query) : '';
    if (!normQuery) return;

    let firstMatched: HTMLElement | null = null;
    for (const sp of spans) {
      const spanText = normalizeMatchText(sp.textContent ?? '');
      if (!spanText) continue;
      const matched =
        spanText.includes(normQuery) || (spanText.length >= 4 && normQuery.includes(spanText));
      if (matched) {
        sp.classList.add('pdf-hl-match');
        if (!firstMatched) {
          firstMatched = sp;
        }
      }
    }
    if (firstMatched && typeof firstMatched.scrollIntoView === 'function') {
      firstMatched.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
    }
  };

  useEffect(() => {
    if (showExtractedText || !pdfDoc || !canvasRef.current || !textLayerRef.current) return;
    const targetPage = Math.min(Math.max(1, pageNo), pdfDoc.numPages);
    let cancelled = false;
    let renderTask: RenderTask | null = null;
    let textLayer: TextLayer | null = null;

    void (async () => {
      try {
        const page = await pdfDoc.getPage(targetPage);
        if (cancelled || !canvasRef.current || !textLayerRef.current) return;

        const scale = 1.32;
        const viewport = page.getViewport({ scale });
        const canvas = canvasRef.current;
        const textContainer = textLayerRef.current;
        const ctx = canvas.getContext('2d');
        if (!ctx) return;

        canvas.width = viewport.width;
        canvas.height = viewport.height;
        textContainer.innerHTML = '';
        setLayerDimensions(textContainer, viewport);
        setViewportSize({
          width: viewport.width,
          height: viewport.height,
          scale: viewport.scale,
        });

        renderTask = page.render({ canvasContext: ctx, viewport, canvas });
        textLayer = new TextLayer({
          textContentSource: page.streamTextContent(),
          container: textContainer,
          viewport,
        });

        await Promise.all([renderTask.promise, textLayer.render()]);
        if (!cancelled) {
          applyTextLayerHighlight(textContainer, highlightText);
        }
      } catch {
        // 翻页取消或销毁触发的中断静默忽略
      }
    })();

    return () => {
      cancelled = true;
      renderTask?.cancel();
      textLayer?.cancel();
    };
  }, [pdfDoc, pageNo, showExtractedText, highlightText]);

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
    const q = highlightText?.trim();
    if (!q) return content;
    const lowerContent = content.toLowerCase();
    const lowerQ = q.toLowerCase();
    const idx = lowerContent.indexOf(lowerQ);
    if (idx === -1) return content;
    return (
      <>
        {content.slice(0, idx)}
        <span className="hl-excerpt">{content.slice(idx, idx + q.length)}</span>
        {content.slice(idx + q.length)}
      </>
    );
  };

  const layerStyle: CSSProperties | undefined = viewportSize
    ? ({
        width: `${viewportSize.width}px`,
        height: `${viewportSize.height}px`,
        '--total-scale-factor': String(viewportSize.scale),
      } as CSSProperties)
    : undefined;

  return (
    <div
      className="rounded-[10px] border border-[#d5dfe9] bg-white p-4"
      onMouseUp={() => {
        const sel = window.getSelection()?.toString().trim();
        if (sel && onSelectQuote) {
          onSelectQuote(sel);
        }
      }}
    >
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2 border-b border-[var(--line)] pb-2 text-[12px] text-[var(--muted)]">
        <div className="flex items-center gap-2">
          <span>{showExtractedText ? '本页提取文本视图' : '授权 PDF 原件视图（支持划词摘录）'}</span>
          <button
            type="button"
            onClick={() => setShowExtractedText((v) => !v)}
            className="inline-flex items-center gap-1 rounded-[6px] border border-[var(--line-strong)] bg-[var(--surface-subtle)] px-2 py-0.5 text-[11.5px] font-medium text-[var(--ink-secondary)] hover:bg-[var(--surface-hover)] hover:text-[var(--navy-dark)]"
          >
            <FileText className="h-3 w-3" />
            {showExtractedText ? '返回 PDF 画布' : '查看本页提取文本'}
          </button>
        </div>

        <div className="flex items-center gap-2">
          <button
            type="button"
            disabled={pageNo <= 1}
            onClick={() => onPageChange(Math.max(1, pageNo - 1))}
            className="rounded border border-[var(--line)] p-1 hover:bg-[var(--surface-hover)] disabled:opacity-40"
            aria-label="上一页"
          >
            <ChevronLeft className="h-3.5 w-3.5" />
          </button>
          <span className="font-mono text-[11.5px] tabular-nums">
            第 {pageNo} / {totalPages || '—'} 页
          </span>
          <button
            type="button"
            disabled={totalPages > 0 && pageNo >= totalPages}
            onClick={() => onPageChange(pageNo + 1)}
            className="rounded border border-[var(--line)] p-1 hover:bg-[var(--surface-hover)] disabled:opacity-40"
            aria-label="下一页"
          >
            <ChevronRight className="h-3.5 w-3.5" />
          </button>
        </div>
      </div>

      {error ? (
        <div className="py-10 text-center text-[12.5px] text-[var(--crimson)]">{error}</div>
      ) : showExtractedText ? (
        <div className="paper-sheet border-0 p-2">
          {extractedLoading ? (
            <div className="py-8 text-center font-sans text-[12.5px] text-[var(--muted)]">
              正在读取第 {pageNo} 页提取文本…
            </div>
          ) : extractedContent ? (
            <p className="whitespace-pre-wrap text-[12.5px] leading-[1.85] text-[var(--ink)]">
              {renderExtractedWithHighlight(extractedContent)}
            </p>
          ) : (
            <div className="py-8 text-center font-sans text-[12.5px] text-[var(--muted)]">
              第 {pageNo} 页暂无提取文本记录。
            </div>
          )}
        </div>
      ) : (
        <div className="overflow-x-auto">
          <div className="relative mx-auto" style={layerStyle}>
            <canvas ref={canvasRef} className="block" />
            <div ref={textLayerRef} className="pdf-text-layer" />
          </div>
        </div>
      )}
    </div>
  );
}
