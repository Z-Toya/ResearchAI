import { ChevronLeft, ChevronRight } from 'lucide-react';
import { GlobalWorkerOptions, getDocument, type PDFDocumentProxy } from 'pdfjs-dist';
import pdfWorkerUrl from 'pdfjs-dist/build/pdf.worker.min.mjs?url';
import { useEffect, useRef, useState } from 'react';
import { getPaperFileBlob } from '@/services/api/papers';

GlobalWorkerOptions.workerSrc = pdfWorkerUrl;

export function PdfViewerPane({
  projectId,
  paperId,
  pageNo,
  onPageChange,
  onSelectQuote,
}: {
  projectId: string;
  paperId: string;
  pageNo: number;
  onPageChange: (page: number) => void;
  onSelectQuote?: (quote: string) => void;
}) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const [pdfDoc, setPdfDoc] = useState<PDFDocumentProxy | null>(null);
  const [totalPages, setTotalPages] = useState(0);
  const [error, setError] = useState<string | null>(null);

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

  useEffect(() => {
    if (!pdfDoc || !canvasRef.current) return;
    const targetPage = Math.min(Math.max(1, pageNo), pdfDoc.numPages);
    let cancelled = false;

    void (async () => {
      const page = await pdfDoc.getPage(targetPage);
      if (cancelled || !canvasRef.current) return;
      const viewport = page.getViewport({ scale: 1.35 });
      const canvas = canvasRef.current;
      const ctx = canvas.getContext('2d');
      if (!ctx) return;
      canvas.width = viewport.width;
      canvas.height = viewport.height;
      await page.render({ canvasContext: ctx, viewport, canvas }).promise;
    })();

    return () => {
      cancelled = true;
    };
  }, [pdfDoc, pageNo]);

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
      <div className="mb-3 flex items-center justify-between border-b border-[var(--line)] pb-2 text-[12px] text-[var(--muted)]">
        <span>授权 PDF 原件视图</span>
        <div className="flex items-center gap-2">
          <button
            type="button"
            disabled={pageNo <= 1}
            onClick={() => onPageChange(Math.max(1, pageNo - 1))}
            className="rounded border border-[var(--line)] p-1 hover:bg-[var(--surface-hover)]"
            aria-label="上一页"
          >
            <ChevronLeft className="h-3.5 w-3.5" />
          </button>
          <span className="tabular-nums font-mono text-[11.5px]">
            第 {pageNo} / {totalPages || '—'} 页
          </span>
          <button
            type="button"
            disabled={totalPages > 0 && pageNo >= totalPages}
            onClick={() => onPageChange(pageNo + 1)}
            className="rounded border border-[var(--line)] p-1 hover:bg-[var(--surface-hover)]"
            aria-label="下一页"
          >
            <ChevronRight className="h-3.5 w-3.5" />
          </button>
        </div>
      </div>

      {error ? (
        <div className="py-10 text-center text-[12.5px] text-[var(--crimson)]">{error}</div>
      ) : (
        <div className="overflow-x-auto">
          <canvas ref={canvasRef} className="mx-auto block max-w-full" />
        </div>
      )}
    </div>
  );
}
