import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Send, Square } from 'lucide-react';
import { useState } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { ErrorState } from '@/components/common/ErrorState';
import { StatusTag } from '@/components/common/StatusTag';
import { AnswerBubble } from '@/components/copilot/AnswerBubble';
import { useProjectId } from '@/hooks/useProjectId';
import { useQaStream } from '@/hooks/useQaStream';
import { listAnnotations } from '@/services/api/annotations';
import { listExperiments } from '@/services/api/experiments';
import { listNotes } from '@/services/api/notes';
import { listPapers } from '@/services/api/papers';
import { convertQaMessage, listQaMessages, listQaSessions } from '@/services/api/qa';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';
import type { ModelTier } from '@/types/domain';

const PRESET_QUESTIONS = [
  '对比论文A和论文B的实验条件，整理公平对比所需的控制变量',
  '根据 E02 结果，加入查询重写后如何把总延迟控制在 80ms 内？',
  '结合 E01、E02 数据生成本周组会汇报要点',
];

export function QaPage() {
  const projectId = useProjectId();
  const { sessionId: paramSessionId } = useParams<{ sessionId?: string }>();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);

  const [queryInput, setQueryInput] = useState('');
  const [includeNotes, setIncludeNotes] = useState(true);
  const [includeExps, setIncludeExps] = useState(true);
  const [includeConditions, setIncludeConditions] = useState(true);
  const [tierOverride, setTierOverride] = useState<ModelTier | ''>('');

  const { data: papers = [] } = useQuery({
    queryKey: qk.papers(projectId),
    queryFn: () => listPapers(projectId),
  });
  const { data: notes = [] } = useQuery({
    queryKey: qk.notes(projectId),
    queryFn: () => listNotes(projectId),
  });
  const { data: annotations = [] } = useQuery({
    queryKey: qk.annotations(projectId),
    queryFn: () => listAnnotations(projectId),
  });
  const { data: experiments = [] } = useQuery({
    queryKey: qk.experiments(projectId),
    queryFn: () => listExperiments(projectId),
  });

  const { data: sessions = [] } = useQuery({
    queryKey: qk.qaSessions(projectId),
    queryFn: () => listQaSessions(projectId),
  });

  const activeSessionId = paramSessionId || sessions[0]?.id;

  const {
    data: messages = [],
    error: messagesError,
    refetch,
  } = useQuery({
    queryKey: qk.qaMessages(projectId, activeSessionId ?? 'none'),
    queryFn: () => listQaMessages(projectId, activeSessionId!),
    enabled: Boolean(activeSessionId),
  });

  const { streamState, sendQuery, cancel, regenerate } = useQaStream(projectId, activeSessionId);

  const convertMut = useMutation({
    mutationFn: ({ messageId, target }: { messageId: string; target: 'note' | 'task' }) =>
      convertQaMessage(projectId, messageId, target),
    onSuccess: (res) => {
      void queryClient.invalidateQueries({ queryKey: qk.notes(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.schedule(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      pushToast(res.target === 'note' ? '已存入研究笔记' : '已添加至任务列表', 'success');
    },
    onError: (err) => {
      const action = classifyApiError(err);
      pushToast(action.kind === 'error_state' ? action.message : '转存失败', 'error');
    },
  });

  const buildScope = () => ({
    paper_ids: papers.filter((p) => p.parse_status === 'ready').map((p) => p.id),
    note_ids: includeNotes ? notes.map((n) => n.id) : [],
    experiment_ids: includeExps ? experiments.map((e) => e.id) : [],
    include_conditions: includeConditions,
  });

  const handleSend = (text?: string) => {
    const q = (text ?? queryInput).trim();
    if (!q) return;
    if (!text) setQueryInput('');
    void sendQuery({
      query: q,
      scope: buildScope(),
      model_tier_override: tierOverride || null,
    });
  };

  if (messagesError) {
    const action = classifyApiError(messagesError);
    return (
      <ErrorState
        message={action.kind === 'error_state' ? action.message : '加载问答历史失败'}
        traceId={action.kind === 'error_state' ? action.traceId : undefined}
        onRetry={() => void refetch()}
      />
    );
  }

  const activeCitations =
    streamState.citations.length > 0
      ? streamState.citations
      : [...messages].reverse().find((m) => m.role === 'assistant' && m.citations.length > 0)
          ?.citations ?? [];

  const isStreaming = streamState.status === 'streaming';
  const alreadyPersisted = Boolean(
    streamState.done_meta?.message_id &&
      messages.some((m) => m.id === streamState.done_meta?.message_id),
  );

  return (
    <div>
      <div className="mb-[18px] flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="app-page-title text-[20px] font-bold text-[var(--navy-dark)]">科研问答</h1>
          <p className="mt-[3px] text-[12.5px] text-[var(--muted)]">
            基于当前课题文献、笔记与实验记录解答问题，回答附带具体页码与实验编号
          </p>
        </div>
        <button
          type="button"
          onClick={() => navigate('/router/pipeline')}
          className="rounded-[7px] border border-[var(--line-strong)] bg-white px-[13px] py-[6.5px] text-[12.5px] font-medium hover:bg-[var(--surface-hover)]"
        >
          模型路由详情
        </button>
      </div>

      <div className="grid grid-cols-[230px_minmax(0,1fr)_280px] items-start gap-4">
        <div className="rounded-[12px] border border-[var(--line)] bg-white px-4 py-3.5 shadow-[var(--shadow-sm)]">
          <div className="mb-2.5 text-[13.5px] font-bold text-[var(--navy-dark)]">课题引用范围</div>
          <div className="space-y-2 text-[12px]">
            <label className="flex items-center gap-2">
              <input type="checkbox" checked disabled />
              <span>课题文献 ({papers.length}篇)</span>
            </label>
            <label className="flex items-center gap-2">
              <input
                type="checkbox"
                checked={includeNotes}
                onChange={(e) => setIncludeNotes(e.target.checked)}
              />
              <span>批注与笔记 ({annotations.length + notes.length}条)</span>
            </label>
            <label className="flex items-center gap-2">
              <input
                type="checkbox"
                checked={includeExps}
                onChange={(e) => setIncludeExps(e.target.checked)}
              />
              <span>实验记录 ({experiments.length}个版本)</span>
            </label>
            <label className="flex items-center gap-2">
              <input
                type="checkbox"
                checked={includeConditions}
                onChange={(e) => setIncludeConditions(e.target.checked)}
              />
              <span>算力与课题条件</span>
            </label>
          </div>

          <div className="my-3 h-px bg-[var(--line)]" />

          <label className="mb-1.5 block text-[12px] font-semibold text-[var(--ink-secondary)]">
            模型选用
          </label>
          <select
            aria-label="模型选用"
            value={tierOverride}
            onChange={(e) => setTierOverride(e.target.value as ModelTier | '')}
            className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-2.5 py-1.5 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
          >
            <option value="">按任务自动选用</option>
            <option value="reasoning">深度推理模型</option>
            <option value="long_context">长文本阅读模型</option>
            <option value="code">代码辅助模型</option>
            <option value="light">轻量快速模型</option>
          </select>
        </div>

        <div className="flex min-h-[520px] flex-col rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
          <div className="flex-1">
            {messages.map((m) => (
              <AnswerBubble
                key={m.id}
                projectId={projectId}
                role={m.role}
                content={m.content}
                status={m.status}
                trace={m.trace}
                citations={m.citations}
                model_tier={m.model_tier}
                latency_ms={m.latency_ms}
                tokens_in={m.tokens_in}
                tokens_out={m.tokens_out}
                cost_cny={m.cost_cny}
                cost_complete={m.cost_complete}
                is_mock={m.is_mock}
                created_at={m.created_at}
                converting={convertMut.isPending}
                onConvertNote={
                  m.role === 'assistant'
                    ? () => convertMut.mutate({ messageId: m.id, target: 'note' })
                    : undefined
                }
                onConvertTask={
                  m.role === 'assistant'
                    ? () => convertMut.mutate({ messageId: m.id, target: 'task' })
                    : undefined
                }
              />
            ))}

            {streamState.status !== 'idle' && !alreadyPersisted && (
              <>
                <AnswerBubble
                  projectId={projectId}
                  role="user"
                  content={streamState.query}
                  status="completed"
                  created_at="刚刚"
                />
                <AnswerBubble
                  projectId={projectId}
                  role="assistant"
                  content={streamState.content}
                  status={streamState.status === 'streaming' ? 'running' : 'failed'}
                  trace={streamState.trace}
                  citations={streamState.citations}
                  model_tier={streamState.done_meta?.model_tier}
                  latency_ms={streamState.done_meta?.latency_ms}
                  tokens_in={streamState.done_meta?.tokens_in}
                  tokens_out={streamState.done_meta?.tokens_out}
                  cost_cny={streamState.done_meta?.cost_cny}
                  cost_complete={streamState.done_meta?.cost_complete}
                  is_mock={streamState.done_meta?.is_mock}
                  error_message={streamState.error_message}
                  onRegenerate={regenerate}
                />
              </>
            )}
          </div>

          <div className="mt-2 border-t border-[var(--line)] pt-3">
            <div className="mb-2.5 flex flex-wrap gap-2">
              {PRESET_QUESTIONS.map((q) => (
                <button
                  key={q}
                  type="button"
                  disabled={isStreaming}
                  onClick={() => handleSend(q)}
                  className="rounded-[6px] border border-[var(--line)] bg-[var(--surface-subtle)] px-2.5 py-1 text-[12px] hover:bg-[var(--surface-hover)]"
                >
                  {q}
                </button>
              ))}
            </div>

            <div className="flex items-center gap-2">
              <input
                value={queryInput}
                onChange={(e) => setQueryInput(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' && !e.shiftKey) {
                    e.preventDefault();
                    handleSend();
                  }
                }}
                placeholder="输入与本课题文献、实验或方法相关的问题…"
                className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-2 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
              />
              {isStreaming ? (
                <button
                  type="button"
                  onClick={cancel}
                  className="inline-flex shrink-0 items-center gap-1 rounded-[7px] bg-[var(--crimson)] px-3.5 py-2 text-[12.5px] font-medium text-white"
                >
                  <Square className="h-3.5 w-3.5" />
                  停止
                </button>
              ) : (
                <button
                  type="button"
                  onClick={() => handleSend()}
                  className="inline-flex shrink-0 items-center gap-1 rounded-[7px] bg-[var(--primary-navy)] px-4 py-2 text-[12.5px] font-medium text-white hover:bg-[#163a69]"
                >
                  <Send className="h-3.5 w-3.5" />
                  发送
                </button>
              )}
            </div>
          </div>
        </div>

        <div className="rounded-[12px] border border-[var(--line)] bg-white px-4 py-3.5 shadow-[var(--shadow-sm)]">
          <div className="mb-2.5 text-[13.5px] font-bold text-[var(--navy-dark)]">本轮引用来源</div>
          {activeCitations.length === 0 ? (
            <p className="text-[12px] text-[var(--muted)]">提问后将在此展示已核验的原文页码与实验版本。</p>
          ) : (
            <div className="space-y-2.5">
              {activeCitations.map((cit, i) => (
                <button
                  key={`${cit.target_id}-${i}`}
                  type="button"
                  disabled={cit.source_removed || !cit.verified}
                  onClick={() => {
                    if (cit.kind === 'paper') {
                      navigate(
                        `/student/${projectId}/literature/reader/${cit.target_id}?page=${cit.page_no ?? 1}`,
                      );
                    } else if (cit.kind === 'experiment') {
                      navigate(`/student/${projectId}/experiments/archives/${cit.target_id}`);
                    }
                  }}
                  className="block w-full rounded-[10px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3 text-left hover:border-[#93b4dc] disabled:cursor-default disabled:opacity-75"
                >
                  <div className="flex items-center justify-between gap-2">
                    <StatusTag
                      tone={
                        cit.source_removed
                          ? 'neutral'
                          : !cit.verified
                            ? 'amber'
                            : cit.kind === 'experiment'
                              ? 'teal'
                              : 'blue'
                      }
                    >
                      <span className={cit.source_removed ? 'line-through' : ''}>{cit.label}</span>
                    </StatusTag>
                    <span className="text-[11px] font-medium text-[var(--primary-navy)]">
                      {cit.source_removed
                        ? '来源已移除'
                        : !cit.verified
                          ? '待核实'
                          : cit.kind === 'experiment'
                            ? '数据'
                            : '原文'}
                    </span>
                  </div>
                  <p className="mt-1.5 text-[11.5px] text-[var(--ink)]">{cit.excerpt}</p>
                </button>
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
