import { useCallback, useEffect, useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { registerQaAbortController } from '@/hooks/useProjectId';
import { streamQaAnswer } from '@/services/api/qa';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';
import type { QaDoneEvent, QaScopeInput, QaTraceEvent } from '@/types/api';
import type { CitationRef, ModelTier } from '@/types/domain';

export type QaStreamStatus = 'idle' | 'streaming' | 'completed' | 'interrupted' | 'cancelled';

export interface ActiveQaStreamState {
  status: QaStreamStatus;
  client_request_id: string | null;
  session_id: string | null;
  message_id: string | null;
  query: string;
  scope: QaScopeInput;
  model_tier_override: ModelTier | null;
  model_override: string | null;
  model_name: string | null;
  content: string;
  trace: QaTraceEvent[];
  citations: CitationRef[];
  done_meta: QaDoneEvent | null;
  error_message: string | null;
}

const INITIAL_STATE: ActiveQaStreamState = {
  status: 'idle',
  client_request_id: null,
  session_id: null,
  message_id: null,
  query: '',
  scope: {},
  model_tier_override: null,
  model_override: null,
  model_name: null,
  content: '',
  trace: [],
  citations: [],
  done_meta: null,
  error_message: null,
};

function newClientRequestId(): string {
  if (typeof crypto.randomUUID === 'function') return crypto.randomUUID();
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  return Array.from(bytes, (byte) => byte.toString(16).padStart(2, '0')).join('');
}

export function useQaStream(projectId: string, sessionId?: string | null) {
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);
  const [streamState, setStreamState] = useState<ActiveQaStreamState>(INITIAL_STATE);

  const abortRef = useRef<AbortController | null>(null);
  const unregisterRef = useRef<(() => void) | null>(null);
  const textBufferRef = useRef('');
  const rafIdRef = useRef<number | null>(null);
  const resolvedSessionRef = useRef<string | null>(null);
  const contextRef = useRef({ projectId, sessionId });

  const flushBufferedText = useCallback(() => {
    rafIdRef.current = null;
    const buffered = textBufferRef.current;
    setStreamState((prev) => ({
      ...prev,
      content: buffered,
    }));
  }, []);

  const cancel = useCallback(() => {
    if (abortRef.current) {
      abortRef.current.abort();
      abortRef.current = null;
    }
    unregisterRef.current?.();
    unregisterRef.current = null;
    if (rafIdRef.current !== null) {
      cancelAnimationFrame(rafIdRef.current);
      rafIdRef.current = null;
    }
    setStreamState((prev) =>
      prev.status === 'streaming'
        ? {
            ...prev,
            content: textBufferRef.current,
            status: 'cancelled',
            error_message: '已手动停止生成（已保留已输出内容）',
          }
        : prev,
    );
    const sid = resolvedSessionRef.current;
    window.setTimeout(() => {
      void queryClient.invalidateQueries({ queryKey: qk.qaSessions(projectId) });
      if (sid) {
        void queryClient.invalidateQueries({ queryKey: qk.qaMessages(projectId, sid) });
      }
    }, 120);
  }, [projectId, queryClient]);

  useEffect(() => {
    const previous = contextRef.current;
    if (previous.projectId !== projectId || (previous.sessionId !== sessionId && resolvedSessionRef.current !== (sessionId ?? null))) {
      cancel();
      textBufferRef.current = '';
      setStreamState(INITIAL_STATE);
    }
    contextRef.current = { projectId, sessionId };
    resolvedSessionRef.current = sessionId ?? null;
  }, [cancel, projectId, sessionId]);

  useEffect(() => {
    return () => {
      abortRef.current?.abort();
      unregisterRef.current?.();
      if (rafIdRef.current !== null) {
        cancelAnimationFrame(rafIdRef.current);
      }
    };
  }, [projectId]);

  const sendQuery = useCallback(
    async (opts: {
      query: string;
      scope: QaScopeInput;
      model_tier_override: ModelTier | null;
      model_override?: string | null;
      regenerate_message_id?: string | null;
      reuseRequestId?: string;
    }) => {
      const trimmed = opts.query.trim();
      if (!trimmed) return;

      abortRef.current?.abort();
      unregisterRef.current?.();
      if (rafIdRef.current !== null) {
        cancelAnimationFrame(rafIdRef.current);
        rafIdRef.current = null;
      }

      const controller = new AbortController();
      abortRef.current = controller;
      unregisterRef.current = registerQaAbortController(controller);

      const clientRequestId = opts.reuseRequestId || newClientRequestId();
      textBufferRef.current = '';

      setStreamState({
        status: 'streaming',
        client_request_id: clientRequestId,
        session_id: resolvedSessionRef.current,
        message_id: null,
        query: trimmed,
        scope: opts.scope,
        model_tier_override: opts.model_tier_override,
        model_override: opts.model_override ?? null,
        model_name: opts.model_override ?? null,
        content: '',
        trace: [],
        citations: [],
        done_meta: null,
        error_message: null,
      });

      try {
        await streamQaAnswer(
          projectId,
          {
            query: trimmed,
            scope: opts.scope,
            model_tier_override: opts.model_tier_override,
            model_override: opts.model_override ?? null,
            regenerate_message_id: opts.regenerate_message_id ?? null,
            client_request_id: clientRequestId,
            session_id: resolvedSessionRef.current ?? undefined,
          },
          {
            onTrace: (traceEvent) => {
              if (controller.signal.aborted || abortRef.current !== controller) return;
              if (traceEvent.session_id) resolvedSessionRef.current = traceEvent.session_id;
              setStreamState((prev) => {
                const idx = prev.trace.findIndex((t) => t.step === traceEvent.step);
                const nextTrace = [...prev.trace];
                if (idx >= 0) {
                  nextTrace[idx] = traceEvent;
                } else {
                  nextTrace.push(traceEvent);
                  nextTrace.sort((a, b) => a.step - b.step);
                }
                return {
                  ...prev,
                  session_id: traceEvent.session_id || prev.session_id,
                  message_id: traceEvent.message_id || prev.message_id,
                  model_name: traceEvent.model_name || prev.model_name,
                  trace: nextTrace,
                };
              });
            },
            onDelta: ({ text }) => {
              if (controller.signal.aborted || abortRef.current !== controller) return;
              textBufferRef.current += text;
              if (rafIdRef.current === null && typeof requestAnimationFrame !== 'undefined') {
                rafIdRef.current = requestAnimationFrame(flushBufferedText);
              } else if (typeof requestAnimationFrame === 'undefined') {
                flushBufferedText();
              }
            },
            onCitations: ({ citations }) => {
              if (controller.signal.aborted || abortRef.current !== controller) return;
              setStreamState((prev) => ({
                ...prev,
                citations,
              }));
            },
            onDone: (doneEvent) => {
              if (controller.signal.aborted || abortRef.current !== controller) return;
              resolvedSessionRef.current = doneEvent.session_id;
              if (rafIdRef.current !== null) {
                cancelAnimationFrame(rafIdRef.current);
                rafIdRef.current = null;
              }
              const finalText = textBufferRef.current;
              const nextStatus: QaStreamStatus =
                doneEvent.status === 'completed'
                  ? 'completed'
                  : doneEvent.status === 'cancelled'
                    ? 'cancelled'
                    : 'interrupted';

              setStreamState((prev) => ({
                ...prev,
                status: nextStatus,
                content: finalText,
                session_id: doneEvent.session_id,
                message_id: doneEvent.message_id || prev.message_id,
                model_name: doneEvent.model_name || prev.model_name,
                done_meta: doneEvent,
                error_message:
                  nextStatus === 'interrupted' || nextStatus === 'cancelled'
                    ? doneEvent.error_message ||
                      (nextStatus === 'cancelled'
                        ? '已手动停止生成'
                        : `回答中断（错误码 ${doneEvent.code ?? 50301}）`)
                    : null,
              }));

              void queryClient.invalidateQueries({ queryKey: qk.qaSessions(projectId) });
              if (doneEvent.session_id) {
                void queryClient.invalidateQueries({
                  queryKey: qk.qaMessages(projectId, doneEvent.session_id),
                });
              }
            },
            onInterrupted: (reason) => {
              if (controller.signal.aborted || abortRef.current !== controller) return;
              if (rafIdRef.current !== null) {
                cancelAnimationFrame(rafIdRef.current);
                rafIdRef.current = null;
              }
              setStreamState((prev) => ({
                ...prev,
                status: 'interrupted',
                content: textBufferRef.current,
                error_message: reason,
              }));
            },
          },
          controller.signal,
        );
      } catch (err) {
        if (controller.signal.aborted) {
          return;
        }
        const action = classifyApiError(err, { scene: 'qa' });
        if (action.kind === 'toast') {
          pushToast(action.message, action.tone);
          setStreamState((prev) => ({
            ...prev,
            status: 'idle',
            error_message: action.message,
          }));
        } else {
          setStreamState((prev) => ({
            ...prev,
            status: 'interrupted',
            content: textBufferRef.current,
            error_message:
              action.kind === 'qa_interrupted' || action.kind === 'error_state' || action.kind === 'rag_banner'
                ? action.message
                : '问答请求失败',
          }));
        }
      } finally {
        if (abortRef.current === controller) {
          unregisterRef.current?.();
          unregisterRef.current = null;
          abortRef.current = null;
        }
      }
    },
    [projectId, flushBufferedText, pushToast, queryClient],
  );

  const regenerate = useCallback(() => {
    if (!streamState.query) return;
    void sendQuery({
      query: streamState.query,
      scope: streamState.scope,
      model_tier_override: streamState.model_tier_override,
      model_override: streamState.model_override,
      regenerate_message_id: streamState.done_meta?.message_id ?? streamState.message_id,
    });
  }, [
    sendQuery,
    streamState.done_meta?.message_id,
    streamState.message_id,
    streamState.model_override,
    streamState.model_tier_override,
    streamState.query,
    streamState.scope,
  ]);

  const reset = useCallback(() => {
    cancel();
    resolvedSessionRef.current = sessionId ?? null;
    textBufferRef.current = '';
    setStreamState(INITIAL_STATE);
  }, [cancel, sessionId]);

  return {
    streamState,
    sendQuery,
    regenerate,
    cancel,
    reset,
  };
}
