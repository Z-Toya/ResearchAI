import { useMutation, useQueryClient } from '@tanstack/react-query';
import { FileUp } from 'lucide-react';
import { useState, type FormEvent } from 'react';
import { useNavigate } from 'react-router-dom';
import { Dialog, DialogContent } from '@/components/ui/Dialog';
import { uploadPaper } from '@/services/api/papers';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';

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

  const [selectedFile, setSelectedFile] = useState<File | null>(null);
  const [customTitle, setCustomTitle] = useState('');
  const [duplicatePaperId, setDuplicatePaperId] = useState<string | null>(null);

  const uploadMut = useMutation({
    mutationFn: (fd: FormData) => uploadPaper(projectId, fd),
    onSuccess: () => {
      setDuplicatePaperId(null);
      setSelectedFile(null);
      setCustomTitle('');
      void queryClient.invalidateQueries({ queryKey: qk.papers(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      pushToast('已受理 PDF 上传，正在异步解析文本与索引', 'success');
      onOpenChange(false);
    },
    onError: (err) => {
      const action = classifyApiError(err, { scene: 'upload' });
      if (action.kind === 'duplicate_paper') {
        setDuplicatePaperId(action.existingPaperId ?? 'pA');
      } else if (action.kind === 'not_implemented') {
        pushToast('PDF 导入功能开发中，暂时无法上传文件', 'warning');
      } else {
        pushToast(action.kind === 'error_state' ? action.message : '上传失败', 'error');
      }
    },
  });

  const submitFormData = (fileObj: File, title?: string) => {
    const fd = new FormData();
    fd.append('file', fileObj);
    fd.append('filename', fileObj.name);
    if (title?.trim()) {
      fd.append('title', title.trim());
    }
    setDuplicatePaperId(null);
    uploadMut.mutate(fd);
  };

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    const fileToUpload =
      selectedFile ||
      new File(['%PDF-1.4 mock content'], `${(customTitle || 'research-paper').trim()}.pdf`, {
        type: 'application/pdf',
      });
    submitFormData(fileToUpload, customTitle);
  };

  return (
    <Dialog
      open={open}
      onOpenChange={(v) => {
        if (!v) setDuplicatePaperId(null);
        onOpenChange(v);
      }}
    >
      <DialogContent
        title="导入学术论文 PDF"
        description="同课题内自动执行 SHA-256 去重校验；上传受理后异步解析并建立课题专属索引"
      >
        <form onSubmit={handleSubmit} className="space-y-3.5">
          <div>
            <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
              选择 PDF 文件
            </label>
            <label className="flex cursor-pointer items-center justify-center gap-2 rounded-[8px] border border-dashed border-[var(--line-strong)] bg-[var(--surface-subtle)] px-4 py-5 text-[12.5px] text-[var(--ink-secondary)] hover:bg-[var(--surface-hover)]">
              <FileUp className="h-4 w-4 text-[var(--primary-navy)]" />
              <span>{selectedFile ? selectedFile.name : '点击选择本地 .pdf 文件（支持演示样例）'}</span>
              <input
                type="file"
                accept=".pdf,application/pdf"
                className="hidden"
                onChange={(e) => {
                  const f = e.target.files?.[0] ?? null;
                  setSelectedFile(f);
                  setDuplicatePaperId(null);
                }}
              />
            </label>
          </div>

          <div>
            <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
              论文标题（可选，未选文件时用于生成演示 PDF）
            </label>
            <input
              value={customTitle}
              onChange={(e) => setCustomTitle(e.target.value)}
              placeholder="例如：Listwise Distillation Reranker for Low-Resource RAG"
              className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
            />
          </div>

          {duplicatePaperId && (
            <div className="flex items-center justify-between rounded-[8px] border border-[#f3d19e] bg-[var(--amber-soft)] px-3 py-2.5 text-[12px] text-[var(--amber)]">
              <span>该文献已在本课题中（409 / 40011 重复上传拦截）</span>
              <button
                type="button"
                onClick={() => {
                  onOpenChange(false);
                  navigate(`/student/${projectId}/literature/reader/${duplicatePaperId}?page=1`);
                }}
                className="rounded-[6px] bg-white px-2.5 py-1 text-[11.5px] font-semibold text-[var(--primary-navy)] shadow-xs hover:bg-[var(--primary-soft)]"
              >
                打开已有文献
              </button>
            </div>
          )}

          <div className="flex flex-wrap items-center justify-between gap-2 pt-2">
            <button
              type="button"
              onClick={() => {
                const dupFile = new File(['%PDF-1.4 dup'], 'dense-rerank-2025.pdf', {
                  type: 'application/pdf',
                });
                submitFormData(dupFile, '大规模语料下的多阶段检索增强问答评估');
              }}
              className="text-[11.5px] text-[var(--muted)] underline hover:text-[var(--primary-navy)]"
            >
              测试重复文献拦截 (40011)
            </button>

            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={() => onOpenChange(false)}
                className="rounded-[7px] border border-[var(--line-strong)] bg-white px-3.5 py-1.5 text-[12.5px]"
              >
                取消
              </button>
              <button
                type="submit"
                disabled={uploadMut.isPending}
                className="rounded-[7px] bg-[var(--primary-navy)] px-3.5 py-1.5 text-[12.5px] font-medium text-white hover:bg-[#163a69]"
              >
                {uploadMut.isPending ? '上传受理中…' : '开始上传解析'}
              </button>
            </div>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}
