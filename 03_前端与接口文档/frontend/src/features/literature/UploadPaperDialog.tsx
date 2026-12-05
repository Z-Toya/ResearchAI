import { useMutation, useQueryClient } from '@tanstack/react-query';
import { FileUp } from 'lucide-react';
import { useState, type FormEvent } from 'react';
import { useNavigate } from 'react-router-dom';
import { Dialog, DialogContent } from '@/components/ui/Dialog';
import { uploadPaper } from '@/services/api/papers';
import { classifyApiError } from '@/services/errorHandler';
import { useUiStore } from '@/stores/useUiStore';

const MAX_PDF_BYTES = 32 * 1024 * 1024;

export function UploadPaperDialog({ projectId, open, onOpenChange }: {
  projectId: string; open: boolean; onOpenChange: (open: boolean) => void;
}) {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);
  const [file, setFile] = useState<File | null>(null);
  const [title, setTitle] = useState('');
  const [authors, setAuthors] = useState('');
  const [year, setYear] = useState('');
  const [venue, setVenue] = useState('');
  const [category, setCategory] = useState('');
  const [error, setError] = useState('');
  const [duplicateId, setDuplicateId] = useState<string | null>(null);

  const reset = () => {
    setFile(null); setTitle(''); setAuthors(''); setYear(''); setVenue(''); setCategory('');
    setError(''); setDuplicateId(null);
  };
  const upload = useMutation({
    mutationFn: (body: FormData) => uploadPaper(projectId, body),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['p', projectId] });
      pushToast('PDF 已保存，正在解析正文并建立索引', 'success');
      reset(); onOpenChange(false);
    },
    onError: (err) => {
      const action = classifyApiError(err, { scene: 'upload' });
      setError(action.message);
      if (action.kind === 'duplicate_paper') setDuplicateId(action.existingPaperId ?? null);
    },
  });
  const selectFile = (candidate: File | null) => {
    setDuplicateId(null); setError('');
    if (!candidate) { setFile(null); return; }
    if (!candidate.name.toLowerCase().endsWith('.pdf')) {
      setFile(null); setError('请选择 PDF 文件'); return;
    }
    if (candidate.size > MAX_PDF_BYTES) {
      setFile(null); setError('PDF 文件不能超过 32 MiB'); return;
    }
    setFile(candidate);
  };
  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (!file) { setError('请先选择本地 PDF 文件'); return; }
    const body = new FormData();
    body.append('file', file);
    for (const [key, value] of Object.entries({ title, authors, year, venue, category })) {
      if (value.trim()) body.append(key, value.trim());
    }
    setError(''); setDuplicateId(null); upload.mutate(body);
  };
  const inputClass = 'w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-2 text-[12.5px] outline-none focus:border-[var(--primary-navy)]';
  return (
    <Dialog open={open} onOpenChange={(value) => {
      if (upload.isPending) return;
      if (!value) reset();
      onOpenChange(value);
    }}>
      <DialogContent title="导入学术论文 PDF" description="选择可复制文字的 PDF，单个文件最大 32 MiB。上传后自动解析，重复文件会提示已有记录。">
        <form onSubmit={submit} className="space-y-3.5">
          <label className="flex cursor-pointer flex-col items-center gap-2 rounded-[8px] border border-dashed border-[var(--line-strong)] bg-[var(--surface-subtle)] px-4 py-6 text-[12.5px]"
            onDragOver={(event) => event.preventDefault()}
            onDrop={(event) => { event.preventDefault(); if (!upload.isPending) selectFile(event.dataTransfer.files[0] ?? null); }}>
            <FileUp className="h-6 w-6 text-[var(--primary-navy)]" />
            <span>{file ? file.name : '点击选择或拖入本地 PDF 文件'}</span>
            {file && <span className="text-[var(--muted)]">{(file.size / 1024 / 1024).toFixed(2)} MiB</span>}
            <input type="file" aria-label="选择 PDF 文件" accept=".pdf,application/pdf" className="sr-only" disabled={upload.isPending}
              onChange={(event) => selectFile(event.target.files?.[0] ?? null)} />
          </label>
          <label className="block text-[12px] font-semibold">论文标题（可选）
            <input aria-label="论文标题" value={title} onChange={(event) => setTitle(event.target.value)} placeholder="留空时使用文件名" className={inputClass} />
          </label>
          <div className="grid grid-cols-2 gap-3">
            <label className="text-[12px]">作者<input aria-label="作者" value={authors} onChange={(event) => setAuthors(event.target.value)} className={inputClass} /></label>
            <label className="text-[12px]">年份<input aria-label="年份" value={year} onChange={(event) => setYear(event.target.value)} className={inputClass} /></label>
            <label className="text-[12px]">期刊或会议<input aria-label="期刊或会议" value={venue} onChange={(event) => setVenue(event.target.value)} className={inputClass} /></label>
            <label className="text-[12px]">分类<input aria-label="分类" value={category} onChange={(event) => setCategory(event.target.value)} className={inputClass} /></label>
          </div>
          {error && <div role="alert" className="rounded-[8px] bg-[var(--amber-soft)] p-3 text-[12px] text-[var(--amber)]">
            {error}
            {duplicateId && <button type="button" className="ml-3 font-semibold underline" onClick={() => {
              onOpenChange(false); reset(); navigate(`/student/${projectId}/literature/reader/${duplicateId}?page=1`);
            }}>打开已有文献</button>}
          </div>}
          <div className="flex justify-end gap-2 pt-2">
            <button type="button" disabled={upload.isPending} onClick={() => { reset(); onOpenChange(false); }} className="rounded-[7px] border px-3.5 py-2 text-[12.5px]">取消</button>
            <button type="submit" disabled={upload.isPending || !file} className="rounded-[7px] bg-[var(--primary-navy)] px-3.5 py-2 text-[12.5px] text-white disabled:opacity-50">
              {upload.isPending ? '上传中…' : '开始上传解析'}
            </button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}
