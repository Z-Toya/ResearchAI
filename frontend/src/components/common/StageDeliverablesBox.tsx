import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { BarChart3, Check, Download, Eye, FileText, Paperclip, Pencil, Trash2, Upload, X } from 'lucide-react';
import { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react';
import { StatusTag } from '@/components/common/StatusTag';
import { Dialog, DialogContent } from '@/components/ui/Dialog';
import {
  canChartSheet,
  KIND_LABEL,
  stageFileKind,
  toImageBlob,
} from '@/features/experiments/stageFiles/fileKind';
import {
  ARCHIVE_ACCEPTED_FILE_ACCEPT,
  deleteStageDeliverable,
  downloadStageDeliverable,
  updateStageDeliverable,
  uploadArchiveFileToScheduleStage,
} from '@/services/api/schedule';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';
import type { StageDeliverable } from '@/types/domain';

const PdfPreview = lazy(() => import('@/features/experiments/stageFiles/PdfPreview'));
const SpreadsheetPreview = lazy(() => import('@/features/experiments/stageFiles/SpreadsheetPreview'));
const WordDocPreview = lazy(() => import('@/features/experiments/stageFiles/WordDocPreview'));

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

function isEditableTextFile(filename: string, mimeType: string): boolean {
  const lower = filename.toLowerCase();
  if (mimeType.toLowerCase().startsWith('text/')) return true;
  return ['.md', '.txt', '.csv', '.json', '.py', '.tex', '.log', '.yaml', '.yml'].some((ext) =>
    lower.endsWith(ext),
  );
}

interface StageDeliverablesBoxProps {
  projectId: string;
  stageId?: string;
  taskCode: string;
  deliverables?: StageDeliverable[];
  mode: 'student' | 'mentor';
  compact?: boolean;
}

export function StageDeliverablesBox({
  projectId,
  stageId,
  taskCode,
  deliverables = [],
  mode,
  compact = false,
}: StageDeliverablesBoxProps) {
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);
  const fileRef = useRef<HTMLInputElement | null>(null);

  const [selectedFile, setSelectedFile] = useState<File | null>(null);
  const [noteInput, setNoteInput] = useState('');
  const [downloadingId, setDownloadingId] = useState<string | null>(null);
  const [previewItem, setPreviewItem] = useState<StageDeliverable | null>(null);
  const [expandedSheetIds, setExpandedSheetIds] = useState<Record<string, boolean>>({});

  // Inline edit state for modifying auto-imported archive results or uploaded deliverables
  const [editingId, setEditingId] = useState<string | null>(null);
  const [editFilename, setEditFilename] = useState('');
  const [editNote, setEditNote] = useState('');
  const [editContent, setEditContent] = useState('');
  const [editSupportsText, setEditSupportsText] = useState(false);
  const [loadingEditText, setLoadingEditText] = useState(false);

  const invalidateAll = () => {
    void queryClient.invalidateQueries({ queryKey: qk.schedule(projectId) });
    void queryClient.invalidateQueries({ queryKey: qk.scheduleArchiveMaterials(projectId) });
    void queryClient.invalidateQueries({ queryKey: qk.planningStagesDraft(projectId) });
    void queryClient.invalidateQueries({ queryKey: qk.mentorInspect(projectId) });
    void queryClient.invalidateQueries({ queryKey: qk.mentorOverview() });
  };

  const uploadMut = useMutation({
    mutationFn: () => {
      if (!stageId) throw new Error('请先确认并写入排期后再提交成果文件');
      if (!selectedFile) throw new Error('请先选择要提交的成果文件');
      return uploadArchiveFileToScheduleStage(projectId, stageId, selectedFile, {
        note: noteInput,
      });
    },
    onSuccess: (res) => {
      setSelectedFile(null);
      setNoteInput('');
      if (fileRef.current) fileRef.current.value = '';
      invalidateAll();
      pushToast(`已归档阶段 ${taskCode} 成果文件《${res.deliverable.filename}》（可在顶部点击「同步进展至导师端」选择上传）`, 'success');
    },
    onError: (err) => {
      const action = classifyApiError(err);
      pushToast(
        action.kind === 'toast' || action.kind === 'error_state'
          ? action.message
          : err instanceof Error
            ? err.message
            : '提交阶段成果文件失败',
        'error',
      );
    },
  });

  const updateMut = useMutation({
    mutationFn: (deliverableId: string) => {
      const sid = stageId || deliverables.find((d) => d.id === deliverableId)?.stage_id;
      if (!sid) throw new Error('阶段尚未保存');
      return updateStageDeliverable(projectId, sid, deliverableId, {
        filename: editFilename.trim() || undefined,
        note: editNote,
        content: editSupportsText ? editContent : undefined,
      });
    },
    onSuccess: (res) => {
      setEditingId(null);
      invalidateAll();
      pushToast(`已保存成果文件《${res.deliverable.filename}》的修改，导师端同步更新`, 'success');
    },
    onError: (err) => {
      const action = classifyApiError(err);
      pushToast(
        action.kind === 'toast' || action.kind === 'error_state' ? action.message : '修改成果文件失败',
        'error',
      );
    },
  });

  const deleteMut = useMutation({
    mutationFn: (deliverableId: string) => {
      if (!stageId) throw new Error('阶段尚未保存');
      return deleteStageDeliverable(projectId, stageId, deliverableId);
    },
    onSuccess: (_res, deliverableId) => {
      if (editingId === deliverableId) setEditingId(null);
      invalidateAll();
      pushToast('已移除该阶段成果文件', 'default');
    },
    onError: (err) => {
      const action = classifyApiError(err);
      pushToast(
        action.kind === 'toast' || action.kind === 'error_state' ? action.message : '删除成果文件失败',
        'error',
      );
    },
  });

  const startEdit = async (item: StageDeliverable) => {
    setEditingId(item.id);
    setEditFilename(item.filename);
    setEditNote(item.note ?? '');
    const canText = isEditableTextFile(item.filename, item.mime_type);
    setEditSupportsText(canText);
    if (!canText) {
      setEditContent('');
      return;
    }
    setEditContent(item.text_excerpt ?? '');
    const sid = stageId || item.stage_id;
    if (!sid) return;
    try {
      setLoadingEditText(true);
      const blob = await downloadStageDeliverable(projectId, sid, item.id);
      const fullText = await blob.text();
      if (fullText) {
        setEditContent(fullText);
      }
    } catch {
      // Fall back to text_excerpt if blob fetch fails in mock mode
    } finally {
      setLoadingEditText(false);
    }
  };

  const handleDownload = async (item: StageDeliverable) => {
    const sid = stageId || item.stage_id;
    if (!sid) return;
    try {
      setDownloadingId(item.id);
      const blob = await downloadStageDeliverable(projectId, sid, item.id);
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = item.filename;
      document.body.appendChild(a);
      a.click();
      a.remove();
      setTimeout(() => URL.revokeObjectURL(url), 5000);
    } catch (err) {
      const action = classifyApiError(err);
      pushToast(
        action.kind === 'toast' || action.kind === 'error_state' ? action.message : '下载成果文件失败',
        'error',
      );
    } finally {
      setDownloadingId(null);
    }
  };

  if (mode === 'mentor' && deliverables.length === 0) {
    return <span className="text-[11.5px] text-[var(--muted)]">暂未归档或提交实验成果文件</span>;
  }

  return (
    <div
      className={`rounded-[8px] border border-[#dce6f2] bg-[#f8fbff] ${compact ? 'p-2.5' : 'p-3'} text-[11.5px]`}
    >
      <div className="flex flex-wrap items-center justify-between gap-1.5">
        <span className="inline-flex items-center gap-1 font-semibold text-[var(--navy-dark)]">
          <Paperclip className="h-3.5 w-3.5 text-[var(--primary-navy)]" />
          阶段实验成果与结果文件（{deliverables.length} 份）
        </span>
      </div>

      {deliverables.length > 0 && (
        <ul className="mt-2 space-y-1.5">
          {deliverables.map((item) => {
            const isEditingThis = editingId === item.id;
            const isArchive = item.source_type === 'archive';
            const kind = stageFileKind(item.filename);
            const sid = stageId || item.stage_id;
            const sheetOpen = Boolean(expandedSheetIds[item.id]);
            return (
              <li
                key={item.id}
                className="rounded-[6px] border border-[var(--line)] bg-white px-2.5 py-2"
              >
                <div className="flex flex-wrap items-start justify-between gap-2">
                  <div className="flex min-w-0 flex-1 items-start gap-2.5">
                    {kind === 'image' && sid && (
                      <DeliverableImageThumbnail
                        projectId={projectId}
                        stageId={sid}
                        item={item}
                        onOpen={() => setPreviewItem(item)}
                      />
                    )}
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <FileText className="h-3.5 w-3.5 shrink-0 text-[var(--teal)]" />
                        <strong className="break-all text-[12px] text-[var(--navy-dark)]">
                          {item.filename}
                        </strong>
                        <StatusTag tone="neutral">{KIND_LABEL[kind]}</StatusTag>
                        <StatusTag tone={isArchive ? 'blue' : 'neutral'}>
                          {isArchive
                            ? `实验档案${item.version_tag ? ` · ${item.version_tag}` : ''}`
                            : '补充提交成果'}
                        </StatusTag>
                        {mode === 'student' && (
                          <StatusTag tone={item.synced_to_mentor ? 'green' : 'amber'}>
                            {item.synced_to_mentor ? '已上传导师端' : '待选择上传'}
                          </StatusTag>
                        )}
                        <span className="text-[10.5px] text-[var(--muted)]">
                          ({formatBytes(item.size_bytes)})
                        </span>
                      </div>
                      {item.note && !isEditingThis && (
                        <div className="mt-0.5 text-[11.5px] text-[var(--ink-secondary)]">
                          结果说明：{item.note}
                        </div>
                      )}
                      {item.text_excerpt && !isEditingThis && (
                        <div className="mt-1 line-clamp-2 rounded bg-[var(--surface-subtle)] px-2 py-1 text-[11px] text-[var(--muted)]">
                          内容摘录：{item.text_excerpt}
                        </div>
                      )}
                    </div>
                  </div>

                  <div className="flex shrink-0 flex-wrap items-center gap-1">
                    {sid && kind === 'sheet' && (
                      <button
                        type="button"
                        aria-expanded={sheetOpen}
                        onClick={() =>
                          setExpandedSheetIds((prev) => ({ ...prev, [item.id]: !prev[item.id] }))
                        }
                        className="inline-flex items-center gap-1 rounded border border-[#93b4dc] bg-[#f4f8fe] px-2 py-0.5 text-[11px] font-medium text-[var(--primary-navy)] hover:bg-[#e8f1fd]"
                      >
                        <BarChart3 className="h-3 w-3" />
                        {sheetOpen ? '收起表格/图表' : '预览表格/图表'}
                      </button>
                    )}
                    {sid && kind !== 'sheet' && (
                      <button
                        type="button"
                        onClick={() => setPreviewItem(item)}
                        className="inline-flex items-center gap-1 rounded border border-[#93b4dc] bg-[#f4f8fe] px-2 py-0.5 text-[11px] font-medium text-[var(--primary-navy)] hover:bg-[#e8f1fd]"
                      >
                        <Eye className="h-3 w-3" />
                        {kind === 'image' ? '放大预览' : '在线阅览'}
                      </button>
                    )}
                    <button
                      type="button"
                      disabled={downloadingId === item.id}
                      onClick={() => void handleDownload(item)}
                      className="inline-flex items-center gap-1 rounded border border-[var(--line-strong)] bg-white px-2 py-0.5 text-[11px] font-medium text-[var(--ink-secondary)] hover:bg-[var(--surface-hover)] hover:text-[var(--navy-dark)]"
                    >
                      <Download className="h-3 w-3" />
                      {downloadingId === item.id ? '读取中…' : '查看/下载'}
                    </button>
                    {mode === 'student' && stageId && !isEditingThis && (
                      <button
                        type="button"
                        aria-label={`修改成果 ${item.filename}`}
                        onClick={() => void startEdit(item)}
                        className="inline-flex items-center gap-0.5 rounded border border-[var(--line-strong)] bg-white px-2 py-0.5 text-[11px] font-medium text-[var(--ink-secondary)] hover:bg-[var(--surface-hover)] hover:text-[var(--navy-dark)]"
                      >
                        <Pencil className="h-3 w-3" />
                        修改
                      </button>
                    )}
                    {mode === 'student' && stageId && (
                      <button
                        type="button"
                        aria-label={`删除成果 ${item.filename}`}
                        disabled={deleteMut.isPending}
                        onClick={() => deleteMut.mutate(item.id)}
                        className="rounded p-1 text-[var(--muted)] hover:bg-[#fdecec] hover:text-[var(--crimson)]"
                      >
                        <Trash2 className="h-3 w-3" />
                      </button>
                    )}
                  </div>
                </div>

                {isEditingThis && (
                  <div className="mt-2 space-y-2 border-t border-[var(--line)] pt-2">
                    <div className="grid grid-cols-2 gap-2">
                      <label className="block">
                        <span className="mb-0.5 block text-[10.5px] font-semibold text-[var(--muted)]">
                          结果文件名称
                        </span>
                        <input
                          aria-label="编辑结果文件名称"
                          value={editFilename}
                          onChange={(e) => setEditFilename(e.target.value)}
                          className="w-full rounded border border-[var(--line-strong)] px-2 py-1 text-[11.5px]"
                        />
                      </label>
                      <label className="block">
                        <span className="mb-0.5 block text-[10.5px] font-semibold text-[var(--muted)]">
                          结果说明（导师端可见）
                        </span>
                        <input
                          aria-label="编辑结果说明"
                          value={editNote}
                          onChange={(e) => setEditNote(e.target.value)}
                          className="w-full rounded border border-[var(--line-strong)] px-2 py-1 text-[11.5px]"
                        />
                      </label>
                    </div>
                    {editSupportsText && (
                      <label className="block">
                        <span className="mb-0.5 block text-[10.5px] font-semibold text-[var(--muted)]">
                          结果文件正文内容{loadingEditText ? '（正在读取全文…）' : ''}
                        </span>
                        <textarea
                          rows={4}
                          aria-label="编辑结果文件正文"
                          value={editContent}
                          onChange={(e) => setEditContent(e.target.value)}
                          className="w-full rounded border border-[var(--line-strong)] px-2 py-1.5 font-mono text-[11px]"
                        />
                      </label>
                    )}
                    <div className="flex justify-end gap-1.5">
                      <button
                        type="button"
                        onClick={() => setEditingId(null)}
                        className="inline-flex items-center gap-1 rounded border border-[var(--line-strong)] bg-white px-2.5 py-0.5 text-[11px] font-medium hover:bg-[var(--surface-hover)]"
                      >
                        <X className="h-3 w-3" />
                        取消
                      </button>
                      <button
                        type="button"
                        disabled={updateMut.isPending}
                        onClick={() => updateMut.mutate(item.id)}
                        className="inline-flex items-center gap-1 rounded bg-[var(--primary-navy)] px-2.5 py-0.5 text-[11px] font-semibold text-white hover:bg-[#163a69] disabled:opacity-50"
                      >
                        <Check className="h-3 w-3" />
                        {updateMut.isPending ? '保存中…' : '保存修改'}
                      </button>
                    </div>
                  </div>
                )}

                {kind === 'sheet' && sheetOpen && sid && (
                  <DeliverableSheetInline
                    projectId={projectId}
                    stageId={sid}
                    item={item}
                  />
                )}
              </li>
            );
          })}
        </ul>
      )}

      {mode === 'student' && stageId && (
        <div className="mt-2 space-y-1.5 border-t border-[#e4ecf6] pt-2">
          <div className="flex flex-wrap items-center gap-2">
            <input
              ref={fileRef}
              type="file"
              aria-label={`上传 ${taskCode} 成果文件`}
              accept={ARCHIVE_ACCEPTED_FILE_ACCEPT}
              onChange={(e) => setSelectedFile(e.target.files?.[0] ?? null)}
              className="max-w-[205px] text-[11px] text-[var(--ink-secondary)] file:mr-2 file:rounded file:border file:border-[var(--line-strong)] file:bg-white file:px-2 file:py-0.5 file:text-[11px] file:font-medium file:text-[var(--navy-dark)]"
            />
            <input
              value={noteInput}
              onChange={(e) => setNoteInput(e.target.value)}
              placeholder="补充成果说明（选填，同步导师端可见）…"
              className="min-w-[160px] flex-1 rounded-[5px] border border-[var(--line-strong)] bg-white px-2 py-1 text-[11.5px] outline-none focus:border-[var(--primary-navy)]"
            />
            <button
              type="button"
              disabled={!selectedFile || uploadMut.isPending}
              onClick={() => uploadMut.mutate()}
              className="inline-flex items-center gap-1 rounded-[5px] bg-[var(--teal)] px-2.5 py-1 text-[11.5px] font-semibold text-white hover:bg-[#0d635c] disabled:opacity-50"
            >
              <Upload className="h-3 w-3" />
              {uploadMut.isPending ? '上传中…' : '提交成果'}
            </button>
          </div>
          <div className="text-[10.5px] text-[var(--muted)]">
            支持 Word (.doc/.docx)、PDF (.pdf)、图片 (.png/.jpg/.webp/.svg)、Excel (.xls/.xlsx/.csv) 及代码/文档格式
          </div>
        </div>
      )}

      <DeliverablePreviewModal
        projectId={projectId}
        fallbackStageId={stageId}
        item={previewItem}
        onClose={() => setPreviewItem(null)}
        onDownload={(item) => void handleDownload(item)}
      />
    </div>
  );
}

function useDeliverableBlob(
  projectId: string,
  stageId: string,
  deliverableId: string,
  enabled: boolean,
) {
  return useQuery({
    queryKey: ['deliverable-blob', projectId, stageId, deliverableId] as const,
    queryFn: () => downloadStageDeliverable(projectId, stageId, deliverableId),
    enabled: Boolean(enabled && projectId && stageId && deliverableId),
    staleTime: 60_000,
    retry: false,
  });
}

function DeliverableImageThumbnail({
  projectId,
  stageId,
  item,
  onOpen,
}: {
  projectId: string;
  stageId: string;
  item: StageDeliverable;
  onOpen: () => void;
}) {
  const { data: blob, error } = useDeliverableBlob(projectId, stageId, item.id, true);
  const url = useMemo(
    () => (blob ? URL.createObjectURL(toImageBlob(blob, item.filename)) : null),
    [blob, item.filename],
  );
  useEffect(
    () => () => {
      if (url) URL.revokeObjectURL(url);
    },
    [url],
  );

  return (
    <button
      type="button"
      onClick={onOpen}
      aria-label={`预览图片 ${item.filename}`}
      title="点击放大预览图片"
      className="flex h-12 w-12 shrink-0 items-center justify-center overflow-hidden rounded-[6px] border border-[var(--line)] bg-[var(--surface-subtle)]"
    >
      {url ? (
        <img src={url} alt={item.filename} className="h-full w-full object-cover" />
      ) : (
        <span className="text-[10px] text-[var(--muted)]">{error ? '预览失败' : '加载中'}</span>
      )}
    </button>
  );
}

function DeliverableSheetInline({
  projectId,
  stageId,
  item,
}: {
  projectId: string;
  stageId: string;
  item: StageDeliverable;
}) {
  const chartable = canChartSheet(item.filename);
  const { data: blob, isLoading, error } = useDeliverableBlob(
    projectId,
    stageId,
    item.id,
    chartable,
  );

  if (!chartable) {
    return (
      <div className="mt-2 rounded-[8px] border border-dashed border-[var(--line-strong)] bg-[var(--surface-subtle)] px-3 py-2.5 text-[11.5px] text-[var(--ink-secondary)]">
        旧版 .xls 文件无法直接在线生成图表，请下载后查看或另存为 .xlsx/.csv 格式上传。
      </div>
    );
  }
  if (error) {
    return (
      <div className="mt-2 rounded-[8px] border border-[#f1c8c6] bg-[var(--crimson-soft)] px-3 py-2.5 text-[11.5px] text-[var(--crimson)]">
        读取表格数据失败，请点击下载按钮查看原件。
      </div>
    );
  }
  if (isLoading || !blob) {
    return (
      <div className="mt-2 rounded-[8px] border border-[var(--line)] bg-white px-3 py-4 text-center text-[11.5px] text-[var(--muted)]">
        正在读取表格与图表数据…
      </div>
    );
  }
  return (
    <div className="mt-2.5">
      <Suspense
        fallback={
          <div className="rounded-[8px] border border-[var(--line)] bg-white px-3 py-4 text-center text-[11.5px] text-[var(--muted)]">
            正在加载表格与柱状图/曲线图组件…
          </div>
        }
      >
        <SpreadsheetPreview blob={blob} fileName={item.filename} />
      </Suspense>
    </div>
  );
}

function DeliverablePreviewModal({
  projectId,
  fallbackStageId,
  item,
  onClose,
  onDownload,
}: {
  projectId: string;
  fallbackStageId?: string;
  item: StageDeliverable | null;
  onClose: () => void;
  onDownload: (item: StageDeliverable) => void;
}) {
  const sid = item ? fallbackStageId || item.stage_id : '';
  const kind = item ? stageFileKind(item.filename) : 'doc';
  const { data: blob, isLoading, error } = useDeliverableBlob(
    projectId,
    sid,
    item?.id ?? '',
    Boolean(item && sid),
  );
  const imgUrl = useMemo(
    () => (blob && item && kind === 'image' ? URL.createObjectURL(toImageBlob(blob, item.filename)) : null),
    [blob, item, kind],
  );
  useEffect(
    () => () => {
      if (imgUrl) URL.revokeObjectURL(imgUrl);
    },
    [imgUrl],
  );

  return (
    <Dialog open={item !== null} onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        title={item?.filename ?? '成果文件在线阅览'}
        description={
          item
            ? `${KIND_LABEL[kind]} · ${formatBytes(item.size_bytes)}${item.note ? ` · ${item.note}` : ''}`
            : undefined
        }
        maxWidth={kind === 'pdf' || kind === 'doc' ? 'max-w-4xl' : 'max-w-3xl'}
      >
        {item && (
          <>
            {error ? (
              <div className="rounded-[8px] border border-[#f1c8c6] bg-[var(--crimson-soft)] px-4 py-3 text-[12.5px] text-[var(--crimson)]">
                在线读取文件失败，请点击下方按钮下载原件查看。
              </div>
            ) : isLoading || !blob ? (
              <div className="py-10 text-center text-[12.5px] text-[var(--muted)]">正在加载文件内容…</div>
            ) : kind === 'pdf' ? (
              <Suspense
                fallback={
                  <div className="py-10 text-center text-[12.5px] text-[var(--muted)]">
                    正在加载 PDF 阅读器…
                  </div>
                }
              >
                <PdfPreview blob={blob} />
              </Suspense>
            ) : kind === 'image' && imgUrl ? (
              <div className="flex items-center justify-center rounded-[8px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3">
                <img
                  src={imgUrl}
                  alt={item.filename}
                  className="max-h-[68vh] max-w-full rounded-[4px] object-contain"
                />
              </div>
            ) : (
              <Suspense
                fallback={
                  <div className="py-10 text-center text-[12.5px] text-[var(--muted)]">
                    正在加载文档阅读器…
                  </div>
                }
              >
                <WordDocPreview blob={blob} fileName={item.filename} />
              </Suspense>
            )}
            <div className="mt-3 flex justify-end gap-2">
              <button
                type="button"
                onClick={() => onDownload(item)}
                className="inline-flex items-center gap-1 rounded-[6px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12px] font-medium text-[var(--ink)] hover:bg-[var(--surface-hover)]"
              >
                <Download className="h-3.5 w-3.5" />
                下载原件
              </button>
            </div>
          </>
        )}
      </DialogContent>
    </Dialog>
  );
}
