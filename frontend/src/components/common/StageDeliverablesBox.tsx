import { useMutation, useQueryClient } from '@tanstack/react-query';
import { Check, Download, FileText, Paperclip, Pencil, Trash2, Upload, X } from 'lucide-react';
import { useRef, useState } from 'react';
import { StatusTag } from '@/components/common/StatusTag';
import {
  ARCHIVE_ACCEPTED_FILE_ACCEPT,
  deleteStageDeliverable,
  downloadStageDeliverable,
  updateStageDeliverable,
  uploadArchiveFileToScheduleStage,
  uploadStageDeliverable,
} from '@/services/api/schedule';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';
import type { StageDeliverable } from '@/types/domain';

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
  sourceType?: 'upload' | 'archive';
  compact?: boolean;
  onUploaded?: (deliverable: StageDeliverable) => void;
  onUpdated?: (deliverable: StageDeliverable) => void;
  onDeleted?: (deliverableId: string) => void;
}

export function StageDeliverablesBox({
  projectId,
  stageId,
  taskCode,
  deliverables = [],
  mode,
  sourceType = 'upload',
  compact = false,
  onUploaded,
  onUpdated,
  onDeleted,
}: StageDeliverablesBoxProps) {
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);
  const fileRef = useRef<HTMLInputElement | null>(null);

  const [selectedFile, setSelectedFile] = useState<File | null>(null);
  const [noteInput, setNoteInput] = useState('');
  const [downloadingId, setDownloadingId] = useState<string | null>(null);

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
      if (sourceType === 'archive') {
        return uploadArchiveFileToScheduleStage(projectId, stageId, selectedFile, {
          note: noteInput || undefined,
        });
      }
      return uploadStageDeliverable(projectId, stageId, selectedFile, noteInput);
    },
    onSuccess: (res) => {
      setSelectedFile(null);
      setNoteInput('');
      if (fileRef.current) fileRef.current.value = '';
      onUploaded?.(res.deliverable);
      invalidateAll();
      pushToast(`已提交阶段 ${taskCode} 实验成果文件《${res.deliverable.filename}》，导师端已同步可见`, 'success');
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
      onUpdated?.(res.deliverable);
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
      onDeleted?.(deliverableId);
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
        {mode === 'student' && !stageId && (
          <span className="text-[11px] text-[var(--amber)]">
            先点击上方「确认并写入排期」即可在此上传或同步结果文件
          </span>
        )}
      </div>

      {deliverables.length > 0 && (
        <ul className="mt-2 space-y-1.5">
          {deliverables.map((item) => {
            const isEditingThis = editingId === item.id;
            const isArchive = item.source_type === 'archive';
            return (
              <li
                key={item.id}
                className="rounded-[6px] border border-[var(--line)] bg-white px-2.5 py-2"
              >
                <div className="flex flex-wrap items-start justify-between gap-2">
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <FileText className="h-3.5 w-3.5 shrink-0 text-[var(--teal)]" />
                      <strong className="break-all text-[12px] text-[var(--navy-dark)]">
                        {item.filename}
                      </strong>
                      <StatusTag tone={isArchive ? 'blue' : 'neutral'}>
                        {isArchive
                          ? `实验档案自动带入${item.version_tag ? ` · ${item.version_tag}` : ''}`
                          : '补充提交成果'}
                      </StatusTag>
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

                  <div className="flex shrink-0 items-center gap-1">
                    <button
                      type="button"
                      disabled={downloadingId === item.id}
                      onClick={() => void handleDownload(item)}
                      className="inline-flex items-center gap-1 rounded border border-[#93b4dc] bg-[#f4f8fe] px-2 py-0.5 text-[11px] font-medium text-[var(--primary-navy)] hover:bg-[#e8f1fd]"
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
    </div>
  );
}
