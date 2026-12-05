import { ChevronLeft, ChevronRight } from 'lucide-react';
import { GlobalWorkerOptions, getDocument, type PDFDocumentProxy, type RenderTask } from 'pdfjs-dist/legacy/build/pdf.mjs';
import pdfWorkerUrl from 'pdfjs-dist/legacy/build/pdf.worker.min.mjs?url';
import { useEffect, useRef, useState } from 'react';
import { getPaperFileBlob } from '@/services/api/papers';

GlobalWorkerOptions.workerSrc = pdfWorkerUrl;

export function PdfViewerPane({ projectId, paperId, pageNo, onPageChange, onSelectQuote }: {
  projectId: string; paperId: string; pageNo: number;
  onPageChange: (page: number) => void; onSelectQuote?: (quote: string) => void;
}) {
  const paneRef = useRef<HTMLDivElement | null>(null);
  const [paneWidth, setPaneWidth] = useState(0);
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const [pdfDoc, setPdfDoc] = useState<PDFDocumentProxy | null>(null);
  const [totalPages, setTotalPages] = useState(0);
  const [error, setError] = useState<string | null>(null);
  const current = Math.min(Math.max(1, pageNo), totalPages || 1);
  useEffect(() => {
    const pane = paneRef.current;
    if (!pane) return;
    const observer = new ResizeObserver(([entry]) => {
      if (entry) setPaneWidth(Math.floor(entry.contentRect.width));
    });
    observer.observe(pane);
    return () => observer.disconnect();
  }, []);

  useEffect(() => {
    const abort = new AbortController();
    let task: ReturnType<typeof getDocument> | undefined;
    setPdfDoc(null); setTotalPages(0); setError(null);
    void (async () => {
      try {
        const blob = await getPaperFileBlob(projectId, paperId, abort.signal);
        if (abort.signal.aborted) return;
        task = getDocument({ data: await blob.arrayBuffer() });
        const doc = await task.promise;
        if (!abort.signal.aborted) { setPdfDoc(doc); setTotalPages(doc.numPages); }
      } catch (err) {
        if (!abort.signal.aborted) setError(err instanceof Error ? err.message : 'PDF 加载失败');
      }
    })();
    return () => { abort.abort(); void task?.destroy(); };
  }, [projectId, paperId]);

  useEffect(() => {
    if (!pdfDoc || !canvasRef.current || paneWidth <= 0) return;
    let cancelled = false;
    let render: RenderTask | undefined;
    void (async () => {
      try {
        const page = await pdfDoc.getPage(Math.min(Math.max(1, pageNo), pdfDoc.numPages));
        const canvas = canvasRef.current;
        if (cancelled || !canvas) return;
        const context = canvas.getContext('2d');
        if (!context) return;
        const pageWidth = page.getViewport({ scale: 1 }).width;
        const pixelRatio = Math.min(window.devicePixelRatio || 1, 2);
        const viewport = page.getViewport({ scale: (paneWidth / pageWidth) * pixelRatio });
        canvas.width = viewport.width; canvas.height = viewport.height;
        render = page.render({ canvas, canvasContext: context, viewport });
        await render.promise;
      } catch (err) {
        if (!cancelled) setError(err instanceof Error ? err.message : 'PDF 页面渲染失败');
      }
    })();
    return () => { cancelled = true; render?.cancel(); };
  }, [pdfDoc, pageNo, paneWidth]);

  return <div ref={paneRef} className="min-w-0 rounded-[10px] border border-[#d5dfe9] bg-white p-4" onMouseUp={() => {
    const quote = window.getSelection()?.toString().trim();
    if (quote) onSelectQuote?.(quote);
  }}>
    <div className="mb-3 flex items-center justify-between border-b border-[var(--line)] pb-2 text-[12px] text-[var(--muted)]">
      <span>PDF 原件</span>
      <div className="flex items-center gap-2">
        <button type="button" disabled={!pdfDoc || current <= 1} onClick={() => onPageChange(current - 1)} aria-label="上一页" className="rounded border border-[var(--line)] p-1"><ChevronLeft className="h-3.5 w-3.5" /></button>
        <span className="tabular-nums font-mono text-[11.5px]">第 {current} / {totalPages || '—'} 页</span>
        <button type="button" disabled={!pdfDoc || current >= totalPages} onClick={() => onPageChange(current + 1)} aria-label="下一页" className="rounded border border-[var(--line)] p-1"><ChevronRight className="h-3.5 w-3.5" /></button>
      </div>
    </div>
    {error ? <div role="alert" className="py-10 text-center text-[12.5px] text-[var(--crimson)]">{error}</div> : <div className="overflow-x-auto">
      {!pdfDoc && <p className="py-6 text-center text-[12px] text-[var(--muted)]">正在加载 PDF 原件…</p>}
      <canvas ref={canvasRef} aria-label="PDF 页面" className="mx-auto block h-auto w-full" />
    </div>}
  </div>;
}
