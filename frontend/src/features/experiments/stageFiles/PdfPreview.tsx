import { ChevronLeft, ChevronRight } from 'lucide-react';
import { GlobalWorkerOptions, getDocument, type PDFDocumentProxy } from 'pdfjs-dist';
import pdfWorkerUrl from 'pdfjs-dist/build/pdf.worker.min.mjs?url';
import { useEffect, useRef, useState } from 'react';

GlobalWorkerOptions.workerSrc = pdfWorkerUrl;

// Loaded on demand together with pdfjs, which the literature reader also uses.
export default function PdfPreview({ blob }: { blob: Blob }) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const frameRef = useRef<HTMLDivElement | null>(null);
  const [doc, setDoc] = useState<PDFDocumentProxy | null>(null);
  const [pageNo, setPageNo] = useState(1);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let loaded: PDFDocumentProxy | null = null;
    setError(null);
    setDoc(null);
    setPageNo(1);
    void (async () => {
      try {
        loaded = await getDocument({ data: await blob.arrayBuffer() }).promise;
        setDoc(loaded);
      } catch (err) {
        console.error('stage file pdf load failed', err);
        setError('PDF 加载失败，请下载后查看。');
      }
    })();
    return () => {
      void loaded?.destroy();
    };
  }, [blob]);

  useEffect(() => {
    if (!doc || !canvasRef.current) return;
    let cancelled = false;
    let renderTask: { cancel: () => void; promise: Promise<unknown> } | null = null;
    const target = Math.min(Math.max(1, pageNo), doc.numPages);

    void (async () => {
      try {
        const page = await doc.getPage(target);
        if (cancelled || !canvasRef.current) return;
        const base = page.getViewport({ scale: 1 });
        const available = frameRef.current?.clientWidth ?? base.width;
        const scale = Math.min(1.8, Math.max(0.4, available / base.width));
        const viewport = page.getViewport({ scale });
        const canvas = canvasRef.current;
        canvas.width = viewport.width;
        canvas.height = viewport.height;
        const ctx = canvas.getContext('2d');
        if (!ctx) return;
        renderTask = page.render({ canvasContext: ctx, viewport, canvas });
        await renderTask.promise;
      } catch {
        // Turning the page before the previous render finished cancels it; nothing to show.
      }
    })();

    return () => {
      cancelled = true;
      renderTask?.cancel();
    };
  }, [doc, pageNo]);

  if (error) {
    return <div className="rounded-[8px] border border-[#f1c8c6] bg-[var(--crimson-soft)] px-4 py-3 text-[12.5px] text-[var(--crimson)]">{error}</div>;
  }

  return (
    <div>
      <div className="mb-2 flex items-center justify-between gap-2 text-[12px] text-[var(--muted)]">
        <span>{doc ? `共 ${doc.numPages} 页` : '正在加载 PDF…'}</span>
        <div className="flex items-center gap-2">
          <button
            type="button"
            disabled={!doc || pageNo <= 1}
            onClick={() => setPageNo((n) => Math.max(1, n - 1))}
            className="rounded border border-[var(--line)] p-1 hover:bg-[var(--surface-hover)] disabled:opacity-40"
            aria-label="上一页"
          >
            <ChevronLeft className="h-3.5 w-3.5" />
          </button>
          <span className="font-mono text-[11.5px] tabular-nums">第 {doc ? pageNo : '—'} 页</span>
          <button
            type="button"
            disabled={!doc || pageNo >= doc.numPages}
            onClick={() => setPageNo((n) => n + 1)}
            className="rounded border border-[var(--line)] p-1 hover:bg-[var(--surface-hover)] disabled:opacity-40"
            aria-label="下一页"
          >
            <ChevronRight className="h-3.5 w-3.5" />
          </button>
        </div>
      </div>
      <div ref={frameRef} className="max-h-[62vh] overflow-auto rounded-[8px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3">
        <canvas ref={canvasRef} className="mx-auto block shadow-[var(--shadow-sm)]" />
      </div>
    </div>
  );
}
