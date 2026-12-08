import { useMutation, useQueryClient } from '@tanstack/react-query';
import { BookOpen, Download, ExternalLink, FileText, Plus } from 'lucide-react';
import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { importPlanningPaperToLibrary, inferDirectPdfUrl } from '@/services/api/planning';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';
import type { EvidenceLinkItem } from '@/types/domain';

interface EvidenceLinksPanelProps {
  projectId: string;
  links?: EvidenceLinkItem[];
  mode?: 'student' | 'mentor';
  title?: string;
  onMentorReviewEvidence?: (ev: EvidenceLinkItem) => void;
}

export function EvidenceLinksPanel({
  projectId,
  links = [],
  mode = 'student',
  title = '可核查原文证据链',
  onMentorReviewEvidence,
}: EvidenceLinksPanelProps) {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);
  const [activeKey, setActiveKey] = useState<string | null>(null);
  const [addedTitles, setAddedTitles] = useState<Record<string, boolean>>({});

  const addPaperMut = useMutation({
    mutationFn: (ev: EvidenceLinkItem) =>
      importPlanningPaperToLibrary(projectId, {
        title: ev.title,
        doi: ev.doi,
        external_url: ev.external_url,
        summary: ev.excerpt,
        limitation: ev.why_relevant,
      }),
    onSuccess: (res, ev) => {
      setAddedTitles((prev) => ({ ...prev, [ev.title]: true }));
      void queryClient.invalidateQueries({ queryKey: qk.papers(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      pushToast(
        res.already_existed
          ? `《${ev.title}》已在当前课题文献库中`
          : res.downloaded_pdf
            ? `已自动下载《${ev.title}》PDF 原件并加入文献库（${res.paper.code}）`
            : `已将《${ev.title}》加入文献库（${res.paper.code}）；无法直接下载 PDF，已在文献库附上网址供下载后上传`,
        'success',
      );
    },
    onError: (err) => {
      pushToast(classifyApiError(err).message || '加入文献库失败', 'error');
    },
  });

  if (links.length === 0) {
    return null;
  }

  const activeEvidence =
    links.find(
      (ev, idx) => `${ev.ref_id}-${ev.page_no ?? 0}-${idx}` === activeKey,
    ) ?? null;

  return (
    <div className="mt-2 rounded-[8px] border border-[#d7e3f4] bg-[#f8fbff] p-2.5 text-[11.5px]">
      <div className="mb-1.5 flex flex-wrap items-center justify-between gap-2">
        <span className="flex items-center gap-1 font-semibold text-[var(--primary-navy)]">
          <BookOpen className="h-3.5 w-3.5" />
          {title}（点击展开原文摘录或直达对应页码）
        </span>
      </div>

      <div className="flex flex-wrap gap-1.5">
        {links.map((ev, idx) => {
          const itemKey = `${ev.ref_id}-${ev.page_no ?? 0}-${idx}`;
          const isOpen = itemKey === activeKey;
          const badgeLabel =
            ev.source_type === 'library' && ev.page_no
              ? `[${ev.ref_id} · p.${ev.page_no}]`
              : `[${ev.ref_id}]`;

          return (
            <button
              key={itemKey}
              type="button"
              onClick={() => setActiveKey(isOpen ? null : itemKey)}
              className={`inline-flex items-center gap-1 rounded-[6px] border px-2 py-0.5 text-[11px] font-medium transition-colors ${
                isOpen
                  ? 'border-[var(--primary-navy)] bg-[var(--primary-navy)] text-white'
                  : 'border-[#c9dbf3] bg-white text-[var(--primary-navy)] hover:bg-[#edf4fd]'
              }`}
            >
              <FileText className="h-3 w-3 shrink-0" />
              <span className="font-mono">{badgeLabel}</span>
              <span className="max-w-[160px] truncate">{ev.title}</span>
            </button>
          );
        })}
      </div>

      {activeEvidence && (
        <div className="mt-2 rounded-[7px] border border-[#c9dbf3] bg-white p-2.5 text-[11.5px]">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <strong className="text-[var(--navy-dark)]">
              [{activeEvidence.ref_id}] 《{activeEvidence.title}》
              {activeEvidence.page_no ? ` · 第 ${activeEvidence.page_no} 页` : ''}
            </strong>
            <div className="flex items-center gap-2">
              {mode === 'student' && activeEvidence.paper_id && activeEvidence.page_no && (
                <button
                  type="button"
                  onClick={() =>
                    navigate(
                      `/student/${projectId}/literature/reader/${activeEvidence.paper_id}?page=${activeEvidence.page_no}`,
                    )
                  }
                  className="inline-flex items-center gap-1 rounded-[5px] bg-[var(--primary-navy)] px-2 py-0.5 text-[11px] font-medium text-white hover:bg-[#193b6b]"
                >
                  <ExternalLink className="h-3 w-3" />
                  直达原文 p.{activeEvidence.page_no}
                </button>
              )}
              {mode === 'student' && !activeEvidence.paper_id && (() => {
                const directPdf = inferDirectPdfUrl(activeEvidence.external_url, activeEvidence.doi);
                return (
                  <>
                    {directPdf && (
                      <a
                        href={directPdf}
                        target="_blank"
                        rel="noopener noreferrer"
                        className="inline-flex items-center gap-1 rounded-[5px] border border-[#b7e4dc] bg-[#f3fbf9] px-2 py-0.5 text-[11px] font-medium text-[var(--teal)] hover:bg-[#e6f7f4]"
                      >
                        <Download className="h-3 w-3" />
                        下载 PDF
                      </a>
                    )}
                    <button
                      type="button"
                      disabled={addPaperMut.isPending || Boolean(addedTitles[activeEvidence.title])}
                      onClick={() => addPaperMut.mutate(activeEvidence)}
                      className="inline-flex items-center gap-1 rounded-[5px] border border-[#93b4dc] bg-[#f4f8fe] px-2 py-0.5 text-[11px] font-medium text-[var(--primary-navy)] hover:bg-[#e8f1fd] disabled:opacity-60"
                    >
                      <Plus className="h-3 w-3" />
                      {addedTitles[activeEvidence.title] ? '已加入文献库' : '添加至文献库'}
                    </button>
                  </>
                );
              })()}
              {activeEvidence.external_url && (
                <a
                  href={activeEvidence.external_url}
                  target="_blank"
                  rel="noreferrer"
                  className="inline-flex items-center gap-1 rounded-[5px] border border-[#b7e4dc] bg-[#f3fbf9] px-2 py-0.5 text-[11px] font-medium text-[var(--teal)] hover:bg-[#e5f6f3]"
                >
                  <ExternalLink className="h-3 w-3" />
                  打开 DOI 来源
                </a>
              )}
              {mode === 'mentor' && onMentorReviewEvidence && (
                <button
                  type="button"
                  onClick={() => onMentorReviewEvidence(activeEvidence)}
                  className="rounded-[5px] border border-[#e6b8b7] bg-[#fff6f6] px-2 py-0.5 text-[11px] font-medium text-[var(--crimson)] hover:bg-[#fdecec]"
                >
                  针对该证据下发意见
                </button>
              )}
            </div>
          </div>
          {activeEvidence.why_relevant && (
            <div className="mt-1 text-[11px] text-[var(--teal)]">
              关联说明：{activeEvidence.why_relevant}
            </div>
          )}
          <blockquote className="mt-1.5 rounded bg-[var(--surface-subtle)] px-2.5 py-1.5 leading-relaxed text-[var(--ink)]">
            “{activeEvidence.excerpt}”
          </blockquote>
        </div>
      )}
    </div>
  );
}
