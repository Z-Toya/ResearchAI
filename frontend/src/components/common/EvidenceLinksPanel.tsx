import { BookOpen, ExternalLink, FileText } from 'lucide-react';
import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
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
  const [activeKey, setActiveKey] = useState<string | null>(null);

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
