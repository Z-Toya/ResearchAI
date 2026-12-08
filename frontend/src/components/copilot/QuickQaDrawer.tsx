import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowUpRight, Send, Square } from 'lucide-react';
import { useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Sheet } from '@/components/ui/Sheet';
import { useQaStream } from '@/hooks/useQaStream';
import { listAIModels } from '@/services/api/ai';
import { getProjectOverview } from '@/services/api/projects';
import { convertQaMessage, listQaMessages, listQaSessions } from '@/services/api/qa';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';
import type { QaScopeInput } from '@/types/api';
import { AnswerBubble } from './AnswerBubble';

export function QuickQaDrawer({ projectId }: { projectId: string }) {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const open = useUiStore((s) => s.quick_qa_open);
  const context = useUiStore((s) => s.quick_qa_context);
  const closeQuickQa = useUiStore((s) => s.closeQuickQa);
  const pushToast = useUiStore((s) => s.pushToast);
  const [input, setInput] = useState('');
  const [selectedModelId, setSelectedModelId] = useState<string>('');

  const { data: aiModels = [] } = useQuery({
    queryKey: ['ai-models'],
    queryFn: () => listAIModels(),
    enabled: open,
  });
  const selectableModels = (() => {
    const liveOnes = aiModels.filter((m) => m.mode === 'live');
    const source = liveOnes.length > 0 ? liveOnes : aiModels;
    const seen = new Set<string>();
    return source.filter((m) => {
      const key = (m.model_name || m.id).toLowerCase();
      if (seen.has(key)) return false;
      seen.add(key);
      return true;
    });
  })();

  const { data: overview } = useQuery({
    queryKey: qk.projectOverview(projectId),
    queryFn: () => getProjectOverview(projectId),
    enabled: open,
  });

  const { data: sessions } = useQuery({
    queryKey: qk.qaSessions(projectId),
    queryFn: () => listQaSessions(projectId),
    enabled: open,
  });

  const activeSessionId = sessions?.[0]?.id;

  const { data: messages } = useQuery({
    queryKey: qk.qaMessages(projectId, activeSessionId ?? 'none'),
    queryFn: () => listQaMessages(projectId, activeSessionId!),
    enabled: open && Boolean(activeSessionId),
  });

  const { streamState, sendQuery, cancel, regenerate } = useQaStream(projectId, activeSessionId);

  const importIdeaMut = useMutation({
    mutationFn: (messageId: string) => convertQaMessage(projectId, messageId, 'planning'),
    onSuccess: (res) => {
      void queryClient.invalidateQueries({ queryKey: ['p', projectId, 'candidates'] });
      void queryClient.invalidateQueries({ queryKey: qk.planningConfig(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      pushToast(`已输入科研规划：${res.title}`, 'success');
    },
    onError: (err) => {
      const action = classifyApiError(err);
      pushToast(
        action.kind === 'error_state' || action.kind === 'toast' || action.kind === 'not_implemented'
          ? action.message
          : '输入科研规划失败',
        'error',
      );
    },
  });

  useEffect(() => {
    if (open && context?.preset_query) {
      setInput(context.preset_query);
    }
  }, [open, context?.preset_query]);

  const handleSend = () => {
    const q = input.trim();
    if (!q || streamState.status === 'streaming') return;
    setInput('');
    const scope: QaScopeInput = {};
    if (context?.paper_id) {
      scope.paper_ids = [context.paper_id];
    }
    if (context?.experiment_id) {
      scope.experiment_ids = [context.experiment_id];
    }
    if (context?.note_id) {
      scope.note_ids = [context.note_id];
    }
    void sendQuery({
      query: q,
      scope: { ...scope, include_conditions: true },
      model_tier_override: null,
      model_override: selectedModelId || null,
    });
  };

  const focusTag = context?.paper_code
    ? ` · 聚焦 ${context.paper_code} p.${context.page_no ?? 1}`
    : context?.experiment_label
      ? ` · 聚焦 实验 ${context.experiment_label}`
      : '';

  const recentMessages = (messages ?? []).slice(-2);

  return (
    <Sheet
      open={open}
      onOpenChange={(v) => {
        if (!v) closeQuickQa();
      }}
      title="快捷科研问答"
      subtitle={`当前范围：${overview?.name ?? projectId}${focusTag}`}
    >
      <div className="flex-1 overflow-y-auto px-[18px] py-3.5">
        {recentMessages.map((m) => (
          <AnswerBubble
            key={m.id}
            projectId={projectId}
            role={m.role}
            content={m.content}
            status={m.status}
            trace={m.trace}
            citations={m.citations}
            model_tier={m.model_tier}
            model_name={m.model_name}
            latency_ms={m.latency_ms}
            tokens_in={m.tokens_in}
            tokens_out={m.tokens_out}
            cost_cny={m.cost_cny}
            cost_complete={m.cost_complete}
            is_mock={m.is_mock}
            created_at={m.created_at}
            converting={importIdeaMut.isPending}
            onConvertPlanning={
              m.role === 'assistant' ? () => importIdeaMut.mutate(m.id) : undefined
            }
            error_message={m.error_message}
            compact
          />
        ))}

        {streamState.status !== 'idle' &&
          !messages?.some(
            (m) => m.id === (streamState.done_meta?.message_id ?? streamState.message_id),
          ) && (
          <>
            <AnswerBubble
              projectId={projectId}
              role="user"
              content={streamState.query}
              status="completed"
              created_at="刚刚"
              compact
            />
            <AnswerBubble
              projectId={projectId}
              role="assistant"
              content={streamState.content}
              status={
                streamState.status === 'streaming'
                  ? 'running'
                  : streamState.status === 'completed'
                    ? 'completed'
                    : streamState.status === 'cancelled'
                      ? 'cancelled'
                      : 'failed'
              }
              trace={streamState.trace}
              citations={streamState.citations}
              model_tier={streamState.done_meta?.model_tier}
              model_name={streamState.done_meta?.model_name ?? streamState.model_name ?? undefined}
              latency_ms={streamState.done_meta?.latency_ms}
              tokens_in={streamState.done_meta?.tokens_in}
              tokens_out={streamState.done_meta?.tokens_out}
              cost_cny={streamState.done_meta?.cost_cny}
              cost_complete={streamState.done_meta?.cost_complete}
              is_mock={streamState.done_meta?.is_mock}
              error_message={streamState.error_message}
              onRegenerate={regenerate}
              compact
            />
          </>
        )}
      </div>

      <div className="border-t border-[var(--line)] bg-[var(--surface-subtle)] px-[18px] py-3">
        <div className="mb-2 flex flex-wrap items-center justify-between gap-2 text-[11.5px] text-[var(--muted)]">
          <span>
            {context?.paper_code
              ? `预填范围：${context.paper_code} 第 ${context.page_no ?? 1} 页`
              : context?.experiment_label
                ? `预填范围：实验 ${context.experiment_label}`
                : '通用与课题融合问答'}
          </span>
          <div className="flex items-center gap-2">
            <select
              aria-label="快捷问答模型选用"
              value={selectedModelId}
              onChange={(e) => setSelectedModelId(e.target.value)}
              className="rounded-[6px] border border-[var(--line-strong)] bg-white px-2 py-0.5 text-[11.5px] text-[var(--ink)] outline-none"
            >
              <option value="">自动选择</option>
              {selectableModels.map((m) => {
                const actualName = m.model_name || m.id;
                return (
                  <option key={m.id} value={m.id}>
                    {actualName}
                    {m.mode === 'simulated' ? '（模拟）' : ''}
                  </option>
                );
              })}
            </select>
            <button
              type="button"
              onClick={() => {
                closeQuickQa();
                navigate(`/student/${projectId}/qa`);
              }}
              className="inline-flex items-center gap-0.5 font-medium text-[var(--primary-navy)] hover:underline"
            >
              展开全屏问答
              <ArrowUpRight className="h-3.5 w-3.5" />
            </button>
          </div>
        </div>

        <div className="flex items-center gap-2">
          <input
            value={input}
            onChange={(e) => setInput(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && !e.shiftKey) {
                e.preventDefault();
                handleSend();
              }
            }}
            placeholder="输入与本课题文献、实验或页面相关的问题…"
            className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-2 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
          />
          {streamState.status === 'streaming' ? (
            <button
              type="button"
              onClick={cancel}
              className="inline-flex shrink-0 items-center gap-1 rounded-[7px] bg-[var(--crimson)] px-3 py-2 text-[12.5px] font-medium text-white"
            >
              <Square className="h-3.5 w-3.5" />
              停止
            </button>
          ) : (
            <button
              type="button"
              onClick={handleSend}
              className="inline-flex shrink-0 items-center gap-1 rounded-[7px] bg-[var(--primary-navy)] px-3.5 py-2 text-[12.5px] font-medium text-white hover:bg-[#163a69]"
            >
              <Send className="h-3.5 w-3.5" />
              发送
            </button>
          )}
        </div>
      </div>
    </Sheet>
  );
}
