import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, cleanup, renderHook } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { useQaStream } from '@/hooks/useQaStream';
import { abortAllActiveQaStreams } from '@/hooks/useProjectId';
import { streamQaAnswer } from '@/services/api/qa';
import { streamQaSse, type QaStreamHandlers } from '@/services/sse';
import type { QaDoneEvent } from '@/types/api';

vi.mock('@/services/api/qa', () => ({ streamQaAnswer: vi.fn() }));
const done: QaDoneEvent = { status: 'completed', session_id: 'new-session', message_id: 'answer', model_tier: 'light', latency_ms: 1, tokens_in: null, tokens_out: null, cost_cny: null, cost_complete: false, is_mock: true };
afterEach(() => { cleanup(); vi.restoreAllMocks(); vi.unstubAllGlobals(); abortAllActiveQaStreams(); });

describe('QA stream lifecycle', () => {
  it('ignores stale callbacks and keeps the current stream registered when an earlier request finishes', async () => {
    const calls: { handlers: QaStreamHandlers; signal?: AbortSignal; finish: () => void }[] = [];
    vi.mocked(streamQaAnswer).mockImplementation((_p, _r, handlers, signal) => new Promise<void>((finish) => { calls.push({ handlers, signal, finish }); }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    const { result } = renderHook(() => useQaStream('proj-a'), { wrapper });
    let first: Promise<void>; let second: Promise<void>;
    act(() => { first = result.current.sendQuery({ query: 'first', scope: {}, model_tier_override: null }); });
    act(() => { second = result.current.sendQuery({ query: 'second', scope: {}, model_tier_override: null }); });
    const previousCall = calls[0]!, currentCall = calls[1]!;
    expect(previousCall.signal?.aborted).toBe(true);
    await act(async () => {
      previousCall.handlers.onDone?.(done);
      previousCall.handlers.onDelta?.({ text: 'stale text' });
      previousCall.finish(); await first!;
    });
    expect(result.current.streamState.query).toBe('second');
    expect(result.current.streamState.status).toBe('streaming');
    expect(result.current.streamState.content).toBe('');
    abortAllActiveQaStreams();
    expect(currentCall.signal?.aborted).toBe(true);
    await act(async () => { currentCall.finish(); await second!; });
  });

  it('keeps the final text and reuses the created session for the next question', async () => {
    vi.mocked(streamQaAnswer).mockImplementation(async (_p, _r, handlers) => {
      handlers.onDelta?.({ text: '完整回答' }); handlers.onDone?.(done);
    });
    const client = new QueryClient();
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    const { result } = renderHook(() => useQaStream('proj-a'), { wrapper });
    await act(() => result.current.sendQuery({ query: 'new', scope: {}, model_tier_override: null }));
    expect(result.current.streamState.status).toBe('completed');
    expect(result.current.streamState.content).toBe('完整回答');
    await act(() => result.current.sendQuery({ query: 'followup', scope: {}, model_tier_override: null }));
    expect(vi.mocked(streamQaAnswer).mock.lastCall?.[1].session_id).toBe('new-session');
  });

  it('keeps the early session ID when stopping the first answer and regenerating before done', async () => {
    const calls: { handlers: QaStreamHandlers; finish: () => void }[] = [];
    vi.mocked(streamQaAnswer).mockImplementation((_p, _r, handlers) => new Promise<void>((finish) => { calls.push({ handlers, finish }); }));
    const client = new QueryClient();
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    const { result, rerender } = renderHook(({ sid }: { sid?: string }) => useQaStream('proj-a', sid), { wrapper, initialProps: {} });
    let first: Promise<void>;
    act(() => { first = result.current.sendQuery({ query: 'first answer', scope: {}, model_tier_override: null }); });
    act(() => {
      calls[0]!.handlers.onTrace?.({ step: 1, name: '任务识别', status: 'done', detail: '', session_id: 'early-session', message_id: 'first-message' });
      calls[0]!.handlers.onDelta?.({ text: 'partial answer' });
      result.current.cancel();
    });
    expect(result.current.streamState.session_id).toBe('early-session');
    expect(result.current.streamState.status).toBe('cancelled');
    expect(result.current.streamState.content).toBe('partial answer');
    act(() => rerender({ sid: 'early-session' }));
    expect(result.current.streamState.status).toBe('cancelled');
    act(() => result.current.regenerate());
    const requests = vi.mocked(streamQaAnswer).mock.calls;
    expect(requests[1]![1].session_id).toBe('early-session');
    expect(requests[1]![1].client_request_id).not.toBe(requests[0]![1].client_request_id);
    await act(async () => { calls[0]!.finish(); calls[1]!.finish(); await first!; });
  });

  it('does not overwrite a received done event when the transport errors during teardown', async () => {
    const bytes = new TextEncoder().encode(`event: done\ndata: ${JSON.stringify(done)}\n\n`);
    const read = vi.fn().mockResolvedValueOnce({ value: bytes, done: false }).mockRejectedValueOnce(new Error('socket closed'));
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: true, body: { getReader: () => ({ read, releaseLock: vi.fn() }) } }));
    const onDone = vi.fn(), onInterrupted = vi.fn();
    await streamQaSse('/qa', 'proj-a', {}, { onDone, onInterrupted });
    expect(onDone).toHaveBeenCalledOnce();
    expect(onInterrupted).not.toHaveBeenCalled();
  });
});
