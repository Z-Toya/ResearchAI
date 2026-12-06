import { AlertCircle, BookmarkPlus, ListPlus, RotateCcw, Sparkles } from 'lucide-react';
import type { ReactNode } from 'react';
import ReactMarkdown from 'react-markdown';
import rehypeKatex from 'rehype-katex';
import remarkGfm from 'remark-gfm';
import remarkMath from 'remark-math';
import { CitationBadge, type ParsedCitationAnchor } from '@/components/common/CitationBadge';
import { findCitationMeta, parseCitationSegments } from '@/components/common/CitationText';
import { StatusTag } from '@/components/common/StatusTag';
import type { QaTraceEvent } from '@/types/api';
import type { CitationRef, ModelTier, QaDoneStatus } from '@/types/domain';
import { TraceAccordion } from './TraceAccordion';

function renderWithCitations(
  children: ReactNode,
  projectId: string,
  citations: CitationRef[],
): ReactNode {
  if (typeof children === 'string') {
    const segments = parseCitationSegments(children);
    return segments.map((seg, idx) =>
      seg.type === 'text' ? (
        seg.text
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
      <span key={idx}>{renderWithCitations(child, projectId, citations)}</span>
    ));
  }
  return children;
}

export interface AnswerBubbleProps {
  projectId: string;
  role: 'user' | 'assistant';
  content: string;
  status: 'running' | QaDoneStatus;
  trace?: QaTraceEvent[];
  citations?: CitationRef[];
  model_tier?: ModelTier;
  model_name?: string;
  latency_ms?: number;
  tokens_in?: number | null;
  tokens_out?: number | null;
  cost_cny?: number | null;
  cost_complete?: boolean;
  is_mock?: boolean;
  created_at?: string;
  error_message?: string | null;
  onConvertNote?: () => void;
  onConvertTask?: () => void;
  onConvertPlanning?: () => void;
  onRegenerate?: () => void;
  converting?: boolean;
  compact?: boolean;
}

export function AnswerBubble({
  projectId,
  role,
  content,
  status,
  trace = [],
  citations = [],
  model_tier: _modelTier,
  model_name,
  latency_ms,
  tokens_in,
  tokens_out,
  cost_cny,
  cost_complete,
  is_mock,
  created_at,
  error_message,
  onConvertNote,
  onConvertTask,
  onConvertPlanning,
  onRegenerate,
  converting,
  compact = false,
}: AnswerBubbleProps) {
  if (role === 'user') {
    return (
      <div
        className={`mb-3 rounded-[10px] bg-[var(--primary-navy)] px-4 py-3 text-white ${
          compact ? '' : 'ml-[52px]'
        }`}
      >
        <div className="mb-1 text-[11px] opacity-80">你 {created_at ? `· ${created_at}` : ''}</div>
        <div className="text-[13px]">{content}</div>
      </div>
    );
  }

  const isCompleted = status === 'completed';
  const isInterrupted = status === 'failed' || status === 'cancelled';
  const resolvedModelName =
    model_name?.trim() ||
    [...trace]
      .reverse()
      .find((t) => typeof t.model_name === 'string' && t.model_name.trim().length > 0)
      ?.model_name?.trim() ||
    '';

  return (
    <div className="mb-3 rounded-[10px] border border-[var(--line)] bg-white px-4 py-3">
      <div className="mb-2.5 flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <StatusTag tone="blue">智能问答助手</StatusTag>
          {status === 'running' && <StatusTag tone="amber">生成中…</StatusTag>}
          {isInterrupted && (
            <StatusTag tone="red">
              <AlertCircle className="h-3 w-3" />
              {status === 'cancelled' ? '已停止（未完成）' : '回答中断（未完成）'}
            </StatusTag>
          )}
          {is_mock && <StatusTag tone="neutral">模拟</StatusTag>}
        </div>
        <div className="flex items-center gap-2 text-[11.5px] text-[var(--muted)]">
          <span className="font-mono text-[var(--ink-secondary)]">
            {resolvedModelName || (status === 'running' ? '正在连接模型…' : '模型信息未记录')}
          </span>
          {latency_ms !== undefined && <span className="tabular-nums">· {(latency_ms / 1000).toFixed(2)}s</span>}
          {typeof tokens_in === 'number' && typeof tokens_out === 'number' && (
            <span className="tabular-nums">· {tokens_in + tokens_out} tok</span>
          )}
          {cost_cny !== undefined && cost_cny !== null && (
            <span className="tabular-nums">· ¥{cost_cny.toFixed(4)}</span>
          )}
          {cost_complete === false && (
            <span className="rounded bg-[var(--amber-soft)] px-1.5 py-0.5 text-[10.5px] text-[var(--amber)]">
              费用不完整
            </span>
          )}
        </div>
      </div>

      <div className="prose prose-sm max-w-none text-[13px] leading-[1.75] text-[var(--ink)]">
        <ReactMarkdown
          remarkPlugins={[remarkGfm, remarkMath]}
          rehypePlugins={[rehypeKatex]}
          components={{
            p: ({ children }) => <p className="mb-2 last:mb-0">{renderWithCitations(children, projectId, citations)}</p>,
            li: ({ children }) => <li className="mb-1">{renderWithCitations(children, projectId, citations)}</li>,
            strong: ({ children }) => (
              <strong className="font-semibold text-[var(--navy-dark)]">
                {renderWithCitations(children, projectId, citations)}
              </strong>
            ),
          }}
        >
          {content || (status === 'running' ? '正在检索当前课题资料并分析…' : '')}
        </ReactMarkdown>
      </div>

      {isInterrupted && (
        <div className="mt-2.5 flex items-center justify-between rounded-[7px] border border-[#f1c8c6] bg-[var(--crimson-soft)] px-3 py-2 text-[12px] text-[var(--crimson)]">
          <span>{error_message || (status === 'cancelled' ? '已停止本次生成，已保留生成内容。' : '本轮回答中途断开，已保留部分生成内容。')}</span>
          {onRegenerate && (
            <button
              type="button"
              onClick={onRegenerate}
              className="inline-flex items-center gap-1 rounded-[6px] border border-[#e3a8a5] bg-white px-2.5 py-1 text-[11.5px] font-medium text-[var(--crimson)] hover:bg-[#fff8f8]"
            >
              <RotateCcw className="h-3 w-3" />
              重新生成
            </button>
          )}
        </div>
      )}

      <TraceAccordion trace={trace} defaultOpen={status === 'running' || trace.some((t) => t.status === 'fallback')} />

      {(citations.length > 0 || isCompleted) && (
        <div className="mt-3 flex flex-wrap items-center justify-between gap-2 border-t border-[var(--line)] pt-2.5">
          <div className="flex flex-wrap items-center gap-1.5">
            {citations.map((c, i) => (
              <StatusTag
                key={`${c.target_id}-${i}`}
                tone={c.source_removed ? 'neutral' : !c.verified ? 'amber' : c.kind === 'experiment' ? 'teal' : 'blue'}
              >
                <span className={c.source_removed ? 'line-through' : ''}>{c.label}</span>
                {!c.verified && !c.source_removed && ' · 待核实'}
              </StatusTag>
            ))}
          </div>

          {(!compact || onConvertPlanning) && (onConvertNote || onConvertTask || onConvertPlanning) && (
            <div className="flex flex-wrap items-center gap-2">
              {onConvertPlanning && (
                <button
                  type="button"
                  disabled={!isCompleted || converting}
                  onClick={onConvertPlanning}
                  className="inline-flex items-center gap-1 rounded-[6px] border border-[#b9d6cf] bg-[#eef8f5] px-2.5 py-1 text-[12px] font-semibold text-[#156352] hover:bg-[#dff2ec]"
                >
                  <Sparkles className="h-3.5 w-3.5" />
                  输入科研规划
                </button>
              )}
              {!compact && onConvertNote && (
                <button
                  type="button"
                  disabled={!isCompleted || converting}
                  onClick={onConvertNote}
                  className="inline-flex items-center gap-1 rounded-[6px] border border-[#c9dbf3] bg-[var(--primary-soft)] px-2.5 py-1 text-[12px] font-medium text-[var(--primary-navy)] hover:bg-[#dce8f8]"
                >
                  <BookmarkPlus className="h-3.5 w-3.5" />
                  存入笔记
                </button>
              )}
              {!compact && onConvertTask && (
                <button
                  type="button"
                  disabled={!isCompleted || converting}
                  onClick={onConvertTask}
                  className="inline-flex items-center gap-1 rounded-[6px] px-2.5 py-1 text-[12px] font-medium text-[var(--primary-navy)] hover:bg-[var(--primary-soft)]"
                >
                  <ListPlus className="h-3.5 w-3.5" />
                  转为任务
                </button>
              )}
            </div>
          )}
        </div>
      )}
    </div>
  );
}
