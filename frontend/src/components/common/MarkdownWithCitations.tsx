import { Fragment, type ReactNode } from 'react';
import ReactMarkdown from 'react-markdown';
import rehypeKatex from 'rehype-katex';
import remarkGfm from 'remark-gfm';
import remarkMath from 'remark-math';
import type { CitationRef } from '@/types/domain';
import { CitationBadge, type ParsedCitationAnchor } from './CitationBadge';
import { findCitationMeta, parseCitationSegments } from './CitationText';

const ESCAPED_OPEN_SENTINEL = '\uE000\uE001';

function restoreEscapedOpen(value: string): string {
  return value.includes(ESCAPED_OPEN_SENTINEL)
    ? value.replaceAll(ESCAPED_OPEN_SENTINEL, '[[')
    : value;
}

function renderChildrenWithCitations(
  children: ReactNode,
  projectId: string,
  citations: CitationRef[] | undefined,
): ReactNode {
  if (typeof children === 'string') {
    const segments = parseCitationSegments(children);
    if (segments.length === 1 && segments[0]?.type === 'text') {
      return restoreEscapedOpen(segments[0].text);
    }
    return segments.map((seg, idx) =>
      seg.type === 'text' ? (
        <Fragment key={idx}>{restoreEscapedOpen(seg.text)}</Fragment>
      ) : (
        <CitationBadge
          key={`${seg.raw}-${idx}`}
          anchor={seg.anchor as ParsedCitationAnchor}
          projectId={projectId}
          citationMeta={findCitationMeta(seg.anchor, citations)}
        />
      ),
    );
  }

  if (Array.isArray(children)) {
    return children.map((child, idx) => (
      <Fragment key={idx}>{renderChildrenWithCitations(child, projectId, citations)}</Fragment>
    ));
  }

  return children;
}

export interface MarkdownWithCitationsProps {
  text: string;
  projectId: string;
  citations?: CitationRef[];
  className?: string;
}

/**
 * 公共 Markdown + GFM 表格/列表 + KaTeX 公式 + 内联 CitationBadge 混合渲染器
 * 供阶段报告 StageReportPage 使用，并留口供成员 2 导师端审阅报告复用。
 */
export function MarkdownWithCitations({
  text,
  projectId,
  citations,
  className = '',
}: MarkdownWithCitationsProps) {
  if (!text) return null;
  const protectedText = text.replaceAll('\\[[', ESCAPED_OPEN_SENTINEL);

  return (
    <div className={`text-[12.5px] leading-[1.8] text-[var(--ink)] ${className}`}>
      <ReactMarkdown
        remarkPlugins={[remarkGfm, remarkMath]}
        rehypePlugins={[rehypeKatex]}
        components={{
          p: ({ children }) => (
            <p className="mb-2 last:mb-0">
              {renderChildrenWithCitations(children, projectId, citations)}
            </p>
          ),
          ul: ({ children }) => <ul className="mb-2 list-disc space-y-1 pl-5">{children}</ul>,
          ol: ({ children }) => <ol className="mb-2 list-decimal space-y-1 pl-5">{children}</ol>,
          li: ({ children }) => (
            <li>{renderChildrenWithCitations(children, projectId, citations)}</li>
          ),
          strong: ({ children }) => (
            <strong className="font-semibold text-[var(--navy-dark)]">
              {renderChildrenWithCitations(children, projectId, citations)}
            </strong>
          ),
          em: ({ children }) => (
            <em className="italic">{renderChildrenWithCitations(children, projectId, citations)}</em>
          ),
          blockquote: ({ children }) => (
            <blockquote className="my-2 border-l-[3px] border-[var(--line-strong)] bg-[var(--surface-subtle)] px-3 py-1.5 text-[var(--ink-secondary)]">
              {renderChildrenWithCitations(children, projectId, citations)}
            </blockquote>
          ),
          table: ({ children }) => (
            <div className="my-2 overflow-x-auto rounded-[7px] border border-[var(--line)]">
              <table className="w-full border-collapse text-left text-[12px]">{children}</table>
            </div>
          ),
          th: ({ children }) => (
            <th className="border-b border-[var(--line)] bg-[#f7f9fc] px-3 py-1.5 font-semibold text-[var(--muted)]">
              {renderChildrenWithCitations(children, projectId, citations)}
            </th>
          ),
          td: ({ children }) => (
            <td className="border-b border-[#eef2f6] px-3 py-1.5">
              {renderChildrenWithCitations(children, projectId, citations)}
            </td>
          ),
          h1: ({ children }) => (
            <h1 className="mb-1.5 text-[15px] font-bold text-[var(--navy-dark)]">
              {renderChildrenWithCitations(children, projectId, citations)}
            </h1>
          ),
          h2: ({ children }) => (
            <h2 className="mb-1.5 text-[14px] font-bold text-[var(--navy-dark)]">
              {renderChildrenWithCitations(children, projectId, citations)}
            </h2>
          ),
          h3: ({ children }) => (
            <h3 className="mb-1 text-[13px] font-bold text-[var(--navy-dark)]">
              {renderChildrenWithCitations(children, projectId, citations)}
            </h3>
          ),
        }}
      >
        {protectedText}
      </ReactMarkdown>
    </div>
  );
}
