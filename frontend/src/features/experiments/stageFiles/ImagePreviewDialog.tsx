import { Download } from 'lucide-react';
import { lazy, Suspense, useEffect, useMemo } from 'react';
import { Dialog, DialogContent } from '@/components/ui/Dialog';
import type { StageFileItem } from '@/types/domain';
import { fileExt, stageFileKind, toImageBlob } from './fileKind';
import { formatSize } from './format';
import { useStageFileBlob } from './useStageFileBlob';

const PdfPreview = lazy(() => import('./PdfPreview'));
const WordDocPreview = lazy(() => import('./WordDocPreview'));

interface ImagePreviewDialogProps {
  projectId: string;
  stageId: string;
  item: StageFileItem | null;
  onClose: () => void;
  onDownload: (item: StageFileItem) => void;
}

// Full-size look at one image or PDF. The list row already fetched the image bytes, so
// opening this reuses the cached blob instead of downloading again.
export function ImagePreviewDialog({ projectId, stageId, item, onClose, onDownload }: ImagePreviewDialogProps) {
  const kind = item ? stageFileKind(item.file_name) : 'doc';
  const { data: blob, isLoading, error } = useStageFileBlob(
    projectId,
    stageId,
    item?.id ?? '',
    item !== null,
  );
  const url = useMemo(
    () => (blob && item && kind === 'image' ? URL.createObjectURL(toImageBlob(blob, item.file_name)) : null),
    [blob, item, kind],
  );
  useEffect(() => () => {
    if (url) URL.revokeObjectURL(url);
  }, [url]);

  const description = item ? `${formatSize(item.size_bytes)}${item.note ? ` · ${item.note}` : ''}` : undefined;

  return (
    <Dialog open={item !== null} onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        title={item?.file_name ?? ''}
        description={description}
        maxWidth={kind === 'pdf' || kind === 'doc' ? 'max-w-4xl' : 'max-w-3xl'}
      >
        {item && (
          <>
            {error ? (
              <div className="rounded-[8px] border border-[#f1c8c6] bg-[var(--crimson-soft)] px-4 py-3 text-[12.5px] text-[var(--crimson)]">
                文件读取失败，请下载后查看。
              </div>
            ) : isLoading || !blob ? (
              <div className="py-10 text-center text-[12.5px] text-[var(--muted)]">正在读取文件…</div>
            ) : kind === 'pdf' ? (
              <Suspense fallback={<div className="py-10 text-center text-[12.5px] text-[var(--muted)]">正在加载 PDF 阅读器…</div>}>
                <PdfPreview blob={blob} />
              </Suspense>
            ) : kind === 'doc' ? (
              <Suspense fallback={<div className="py-10 text-center text-[12.5px] text-[var(--muted)]">正在加载文档阅读器…</div>}>
                <WordDocPreview blob={blob} fileName={item.file_name} />
              </Suspense>
            ) : url ? (
              <div className="flex items-center justify-center rounded-[8px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3">
                <img src={url} alt={item.file_name} className="max-h-[68vh] max-w-full rounded-[4px] object-contain" />
              </div>
            ) : null}
            <div className="mt-3 flex justify-end">
              <button
                type="button"
                onClick={() => onDownload(item)}
                className="inline-flex items-center gap-1 rounded-[6px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12px] font-medium text-[var(--ink)] hover:bg-[var(--surface-hover)]"
              >
                <Download className="h-3.5 w-3.5" />
                下载{fileExt(item.file_name).slice(1).toUpperCase()}
              </button>
            </div>
          </>
        )}
      </DialogContent>
    </Dialog>
  );
}
