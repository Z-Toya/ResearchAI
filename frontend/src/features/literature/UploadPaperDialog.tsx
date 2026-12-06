import { useMutation, useQueryClient } from '@tanstack/react-query';
import { FileUp, Trash2 } from 'lucide-react';
import { useState, type FormEvent } from 'react';
import { useNavigate } from 'react-router-dom';
import { Dialog, DialogContent } from '@/components/ui/Dialog';
import { uploadPaper, uploadPapersBatch } from '@/services/api/papers';
import { classifyApiError } from '@/services/errorHandler';
import { useUiStore } from '@/stores/useUiStore';

const MAX_SINGLE_PDF_BYTES = 32 * 1024 * 1024;
const MAX_BATCH_TOTAL_BYTES = 100 * 1024 * 1024;
const MAX_BATCH_FILES = 10;

export function UploadPaperDialog({
  projectId,
  open,
  onOpenChange,
}: {
  projectId: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);
  const [files, setFiles] = useState<File[]>([]);
  const [title, setTitle] = useState('');
  const [authors, setAuthors] = useState('');
  const [year, setYear] = useState('');
  const [venue, setVenue] = useState('');
  const [category, setCategory] = useState('');
  const [error, setError] = useState('');
  const [duplicateId, setDuplicateId] = useState<string | null>(null);

  const reset = () => {
    setFiles([]);
    setTitle('');
    setAuthors('');
    setYear('');
    setVenue('');
    setCategory('');
    setError('');
    setDuplicateId(null);
  };

  const upload = useMutation({
    mutationFn: async (selected: File[]) => {
      if (selected.length === 1) {
        const body = new FormData();
        body.append('file', selected[0]!);
        for (const [key, value] of Object.entries({ title, authors, year, venue, category })) {
          if (value.trim()) body.append(key, value.trim());
        }
        const single = await uploadPaper(projectId, body);
        return {
          uploaded_count: 1,
          papers: [single.paper],
          skipped_duplicates: [] as string[],
          errors: [] as string[],
        };
      }
      const body = new FormData();
      for (const f of selected) {
        body.append('files', f);
      }
      if (category.trim()) body.append('category', category.trim());
      return uploadPapersBatch(projectId, body);
    },
    onSuccess: (res) => {
      void queryClient.invalidateQueries({ queryKey: ['p', projectId] });
      const dupNote =
        res.skipped_duplicates.length > 0 ? `（跳过 ${res.skipped_duplicates.length} 篇重复文献）` : '';
      const errNote = res.errors.length > 0 ? `；部分异常：${res.errors.join('；')}` : '';
      pushToast(
        res.uploaded_count > 1
          ? `已批量导入 ${res.uploaded_count} 篇 PDF 文献，后台正在解析建库${dupNote}${errNote}`
          : `PDF 已保存，正在解析正文并建立索引${dupNote}${errNote}`,
        'success',
      );
      reset();
      onOpenChange(false);
    },
    onError: (err) => {
      const action = classifyApiError(err, { scene: 'upload' });
      setError(action.message);
      if (action.kind === 'duplicate_paper') setDuplicateId(action.existingPaperId ?? null);
    },
  });

  const addFiles = (incoming: FileList | File[] | null) => {
    setDuplicateId(null);
    setError('');
    if (!incoming || incoming.length === 0) return;

    const list = Array.from(incoming);
    for (const candidate of list) {
      if (!candidate.name.toLowerCase().endsWith('.pdf')) {
        setError(`文件「${candidate.name}」不是 PDF 格式，仅支持导入 PDF 文献`);
        return;
      }
      if (candidate.size <= 0) {
        setError(`文件「${candidate.name}」为空文件，无法上传`);
        return;
      }
      if (candidate.size > MAX_SINGLE_PDF_BYTES) {
        setError(`文件「${candidate.name}」超过单篇 32MB 上限，不支持超大文件上传`);
        return;
      }
    }

    const merged = [...files];
    for (const f of list) {
      if (!merged.some((existing) => existing.name === f.name && existing.size === f.size)) {
        merged.push(f);
      }
    }
    if (merged.length > MAX_BATCH_FILES) {
      setError(`单次最多批量导入 ${MAX_BATCH_FILES} 个 PDF 文件（当前共选 ${merged.length} 个）`);
      return;
    }
    const totalBytes = merged.reduce((sum, f) => sum + f.size, 0);
    if (totalBytes > MAX_BATCH_TOTAL_BYTES) {
      setError(
        `单次导入总大小不能超过 100MB（当前合计 ${(totalBytes / 1024 / 1024).toFixed(1)}MB），不支持大文件超限上传`,
      );
      return;
    }
    setFiles(merged);
  };

  const removeFileAt = (index: number) => {
    setError('');
    setDuplicateId(null);
    setFiles((prev) => prev.filter((_, i) => i !== index));
  };

  const totalBytes = files.reduce((sum, f) => sum + f.size, 0);

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (files.length === 0) {
      setError('请先选择本地 PDF 文件');
      return;
    }
    if (files.length > MAX_BATCH_FILES) {
      setError(`单次最多批量导入 ${MAX_BATCH_FILES} 个文件`);
      return;
    }
    if (totalBytes > MAX_BATCH_TOTAL_BYTES) {
      setError('单次批量导入总大小不能超过 100MB');
      return;
    }
    setError('');
    setDuplicateId(null);
    upload.mutate(files);
  };

  const inputClass =
    'w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-2 text-[12.5px] outline-none focus:border-[var(--primary-navy)]';

  return (
    <Dialog
      open={open}
      onOpenChange={(value) => {
        if (upload.isPending) return;
        if (!value) reset();
        onOpenChange(value);
      }}
    >
      <DialogContent
        title="导入学术论文 PDF（支持批量导入）"
        description="支持单篇或批量选择 PDF 文献：单次最多 10 个文件、总大小不超过 100MB、单文件不超过 32MB，不支持超大文件上传。"
      >
        <form onSubmit={submit} className="space-y-3.5">
          <label
            className="flex cursor-pointer flex-col items-center gap-2 rounded-[8px] border border-dashed border-[var(--line-strong)] bg-[var(--surface-subtle)] px-4 py-5 text-[12.5px]"
            onDragOver={(event) => event.preventDefault()}
            onDrop={(event) => {
              event.preventDefault();
              if (!upload.isPending) addFiles(event.dataTransfer.files);
            }}
          >
            <FileUp className="h-6 w-6 text-[var(--primary-navy)]" />
            <span className="font-medium text-[var(--navy-dark)]">
              {files.length > 0
                ? `已选择 ${files.length} / ${MAX_BATCH_FILES} 个 PDF 文件（点击可继续添加）`
                : '点击选择或拖入本地 PDF 文件（最多 10 篇，合计 ≤ 100MB）'}
            </span>
            <span className="text-[11.5px] text-[var(--muted)]">
              当前总大小：{(totalBytes / 1024 / 1024).toFixed(2)} / 100.00 MB · 单文件上限 32 MB
            </span>
            <input
              type="file"
              multiple
              aria-label="选择 PDF 文件"
              accept=".pdf,application/pdf"
              className="sr-only"
              disabled={upload.isPending}
              onChange={(event) => {
                addFiles(event.target.files);
                event.target.value = '';
              }}
            />
          </label>

          {files.length > 0 && (
            <div className="max-h-[150px] space-y-1.5 overflow-y-auto rounded-[8px] border border-[var(--line)] bg-white p-2.5 text-[12px]">
              {files.map((item, idx) => (
                <div
                  key={`${item.name}-${item.size}-${idx}`}
                  className="flex items-center justify-between gap-2 rounded-[6px] bg-[var(--surface-subtle)] px-2.5 py-1.5"
                >
                  <span className="min-w-0 flex-1 truncate font-medium text-[var(--ink)]">
                    {idx + 1}. {item.name}
                  </span>
                  <span className="shrink-0 font-mono text-[11px] text-[var(--muted)]">
                    {(item.size / 1024 / 1024).toFixed(2)} MB
                  </span>
                  <button
                    type="button"
                    disabled={upload.isPending}
                    onClick={() => removeFileAt(idx)}
                    aria-label={`移除 ${item.name}`}
                    className="rounded p-1 text-[var(--muted)] hover:bg-[#fff1f2] hover:text-[var(--crimson)]"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                </div>
              ))}
            </div>
          )}

          {files.length <= 1 ? (
            <>
              <label className="block text-[12px] font-semibold">
                论文标题（可选）
                <input
                  aria-label="论文标题"
                  value={title}
                  onChange={(event) => setTitle(event.target.value)}
                  placeholder="留空时自动提取或使用文件名"
                  className={inputClass}
                />
              </label>
              <div className="grid grid-cols-2 gap-3">
                <label className="text-[12px]">
                  作者
                  <input
                    aria-label="作者"
                    value={authors}
                    onChange={(event) => setAuthors(event.target.value)}
                    className={inputClass}
                  />
                </label>
                <label className="text-[12px]">
                  年份
                  <input
                    aria-label="年份"
                    value={year}
                    onChange={(event) => setYear(event.target.value)}
                    className={inputClass}
                  />
                </label>
                <label className="text-[12px]">
                  期刊或会议
                  <input
                    aria-label="期刊或会议"
                    value={venue}
                    onChange={(event) => setVenue(event.target.value)}
                    className={inputClass}
                  />
                </label>
                <label className="text-[12px]">
                  分类
                  <input
                    aria-label="分类"
                    value={category}
                    onChange={(event) => setCategory(event.target.value)}
                    className={inputClass}
                  />
                </label>
              </div>
            </>
          ) : (
            <label className="block text-[12px] font-semibold">
              批量导入统一分类（可选）
              <input
                aria-label="分类"
                value={category}
                onChange={(event) => setCategory(event.target.value)}
                placeholder="如：基线方法 / 多模态检索 / 综述"
                className={inputClass}
              />
            </label>
          )}

          {error && (
            <div
              role="alert"
              className="rounded-[8px] bg-[var(--amber-soft)] p-3 text-[12px] text-[var(--amber)]"
            >
              {error}
              {duplicateId && (
                <button
                  type="button"
                  className="ml-3 font-semibold underline"
                  onClick={() => {
                    onOpenChange(false);
                    reset();
                    navigate(`/student/${projectId}/literature/reader/${duplicateId}?page=1`);
                  }}
                >
                  打开已有文献
                </button>
              )}
            </div>
          )}

          <div className="flex justify-end gap-2 pt-2">
            <button
              type="button"
              disabled={upload.isPending}
              onClick={() => {
                reset();
                onOpenChange(false);
              }}
              className="rounded-[7px] border px-3.5 py-2 text-[12.5px]"
            >
              取消
            </button>
            <button
              type="submit"
              disabled={upload.isPending || files.length === 0}
              className="rounded-[7px] bg-[var(--primary-navy)] px-3.5 py-2 text-[12.5px] text-white disabled:opacity-50"
            >
              {upload.isPending
                ? '上传中…'
                : files.length > 1
                  ? `批量导入 ${files.length} 篇文献`
                  : '开始上传解析'}
            </button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}
