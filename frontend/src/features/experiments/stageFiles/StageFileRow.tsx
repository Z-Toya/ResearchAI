import {
  BarChart3,
  Download,
  Eye,
  FileImage,
  FileSpreadsheet,
  FileText,
  FileType,
  Trash2,
} from 'lucide-react';
import { lazy, Suspense, useEffect, useMemo, useState } from 'react';
import type { StageFileItem } from '@/types/domain';
import { canChartSheet, KIND_LABEL, stageFileKind, toImageBlob, type StageFileKind } from './fileKind';
import { formatSize, formatTime } from './format';
import { useStageFileBlob } from './useStageFileBlob';

// exceljs and papaparse only load when someone opens a spreadsheet.
const SpreadsheetPreview = lazy(() => import('./SpreadsheetPreview'));

const KIND_STYLE: Record<StageFileKind, { icon: typeof FileText; className: string }> = {
  image: { icon: FileImage, className: 'bg-[#ecfdf5] text-[#0f766e]' },
  sheet: { icon: FileSpreadsheet, className: 'bg-[#eff6ff] text-[#1e4b85]' },
  pdf: { icon: FileText, className: 'bg-[#fff1f2] text-[#be123c]' },
  doc: { icon: FileType, className: 'bg-[#eef2ff] text-[#4338ca]' },
};

function useObjectUrl(blob: Blob | null, fileName: string): string | null {
  const url = useMemo(() => (blob ? URL.createObjectURL(toImageBlob(blob, fileName)) : null), [blob, fileName]);
  useEffect(() => () => {
    if (url) URL.revokeObjectURL(url);
  }, [url]);
  return url;
}

interface StageFileRowProps {
  projectId: string;
  stageId: string;
  item: StageFileItem;
  busy: boolean;
  confirming: boolean;
  onDownload: () => void;
  onOpen: () => void;
  onAskDelete: () => void;
  onConfirmDelete: () => void;
  onCancelDelete: () => void;
}

export function StageFileRow({
  projectId,
  stageId,
  item,
  busy,
  confirming,
  onDownload,
  onOpen,
  onAskDelete,
  onConfirmDelete,
  onCancelDelete,
}: StageFileRowProps) {
  const kind = stageFileKind(item.file_name);
  const [expanded, setExpanded] = useState(false);
  const chartable = kind === 'sheet' && canChartSheet(item.file_name);
  const { data: blob, isLoading, error: blobError } = useStageFileBlob(
    projectId,
    stageId,
    item.id,
    kind === 'image' || (chartable && expanded),
  );
  const thumbUrl = useObjectUrl(kind === 'image' ? (blob ?? null) : null, item.file_name);
  const BadgeIcon = KIND_STYLE[kind].icon;

  return (
    <li
      id={`stage-file-${item.id}`}
      className="scroll-mt-24 px-3 py-2.5 text-[12px]"
    >
      <div className="flex items-center gap-3">
        {kind === 'image' ? (
          <button
            type="button"
            onClick={onOpen}
            aria-label={`查看 ${item.file_name}`}
            title="点击放大"
            className="flex h-12 w-12 shrink-0 items-center justify-center overflow-hidden rounded-[6px] border border-[var(--line)] bg-[var(--surface-subtle)]"
          >
            {thumbUrl ? (
              <img src={thumbUrl} alt={item.file_name} className="h-full w-full object-cover" />
            ) : (
              <span className="text-[10px] text-[var(--muted)]">{blobError ? '加载失败' : '加载中'}</span>
            )}
          </button>
        ) : (
          <span className={`flex h-9 w-9 shrink-0 items-center justify-center rounded-[6px] ${KIND_STYLE[kind].className}`}>
            <BadgeIcon className="h-4 w-4" />
          </span>
        )}

        <div className="min-w-0 flex-1">
          <p className="break-all text-[12.5px] font-medium text-[var(--navy-dark)]" title={item.file_name}>
            {item.file_name}
          </p>
          <p className="mt-0.5 flex flex-wrap items-center gap-x-2 text-[11px] text-[var(--muted)]">
            <span className="rounded-[4px] bg-[var(--surface-subtle)] px-1.5 py-px">{KIND_LABEL[kind]}</span>
            {item.synced_to_mentor ? (
              <span className="rounded-[4px] bg-[var(--green-soft)] px-1.5 py-px font-medium text-[var(--green)]">
                已上传导师端
              </span>
            ) : (
              <span className="rounded-[4px] bg-[var(--amber-soft)] px-1.5 py-px text-[var(--amber)]">
                待选择上传
              </span>
            )}
            <span>{formatSize(item.size_bytes)}</span>
            <span>{formatTime(item.created_at)}</span>
            {item.note && <span className="text-[var(--ink-secondary)]">{item.note}</span>}
          </p>
        </div>

        <span className="flex shrink-0 items-center gap-1">
          {kind === 'sheet' && (
            <button
              type="button"
              onClick={() => setExpanded((v) => !v)}
              aria-expanded={expanded}
              className="inline-flex items-center gap-1 rounded-[5px] border border-[var(--line-strong)] bg-white px-2 py-0.5 text-[11.5px] font-medium text-[var(--ink)] hover:bg-[var(--surface-hover)]"
            >
              <BarChart3 className="h-3.5 w-3.5 text-[var(--primary-navy)]" />
              {expanded ? '收起图表' : '预览图表'}
            </button>
          )}
          {(kind === 'pdf' || kind === 'doc') && (
            <button
              type="button"
              onClick={onOpen}
              className="inline-flex items-center gap-1 rounded-[5px] border border-[var(--line-strong)] bg-white px-2 py-0.5 text-[11.5px] font-medium text-[var(--ink)] hover:bg-[var(--surface-hover)]"
            >
              <Eye className="h-3.5 w-3.5 text-[var(--primary-navy)]" />
              预览
            </button>
          )}
          <button
            type="button"
            onClick={onDownload}
            aria-label={`下载 ${item.file_name}`}
            title="下载"
            className="rounded-[5px] p-1 text-[var(--primary-navy)] hover:bg-[var(--primary-soft)]"
          >
            <Download className="h-3.5 w-3.5" />
          </button>
          {confirming ? (
            <>
              <button
                type="button"
                disabled={busy}
                onClick={onConfirmDelete}
                className="rounded-[5px] border border-[#f1c8c6] bg-[var(--crimson-soft)] px-2 py-0.5 font-medium text-[var(--crimson)]"
              >
                确认删除
              </button>
              <button
                type="button"
                disabled={busy}
                onClick={onCancelDelete}
                className="rounded-[5px] px-2 py-0.5 text-[var(--ink-secondary)] hover:bg-[var(--surface-hover)]"
              >
                取消
              </button>
            </>
          ) : (
            <button
              type="button"
              onClick={onAskDelete}
              aria-label={`删除 ${item.file_name}`}
              title="删除"
              className="rounded-[5px] p-1 text-[var(--muted)] hover:bg-[#fff1f2] hover:text-[var(--crimson)]"
            >
              <Trash2 className="h-3.5 w-3.5" />
            </button>
          )}
        </span>
      </div>

      {kind === 'sheet' && expanded && (
        <div className="mt-2.5">
          {!chartable ? (
            <div className="rounded-[8px] border border-dashed border-[var(--line-strong)] bg-[var(--surface-subtle)] px-4 py-3 text-[12px] text-[var(--ink-secondary)]">
              旧版 .xls 文件无法在线生成图表。请下载后用 Excel 打开，或另存为 .xlsx 后重新上传。
            </div>
          ) : blobError ? (
            <div className="rounded-[8px] border border-[#f1c8c6] bg-[var(--crimson-soft)] px-4 py-3 text-[12.5px] text-[var(--crimson)]">
              读取表格失败，请下载后查看。
            </div>
          ) : isLoading || !blob ? (
            <div className="rounded-[8px] border border-[var(--line)] bg-white px-4 py-5 text-center text-[12.5px] text-[var(--muted)]">
              正在读取表格…
            </div>
          ) : (
            <Suspense
              fallback={
                <div className="rounded-[8px] border border-[var(--line)] bg-white px-4 py-5 text-center text-[12.5px] text-[var(--muted)]">
                  正在加载图表组件…
                </div>
              }
            >
              <SpreadsheetPreview blob={blob} fileName={item.file_name} />
            </Suspense>
          )}
        </div>
      )}
    </li>
  );
}
