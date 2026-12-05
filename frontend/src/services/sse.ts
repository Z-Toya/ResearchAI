import { useUiStore } from '@/stores/useUiStore';
import { ApiError, type ApiEnvelope, type QaCitationsEvent, type QaDeltaEvent, type QaDoneEvent, type QaTraceEvent } from '@/types/api';
import { buildApiUrl, clearToken, getToken } from './http';

export interface ParsedSseFrame {
  event: string;
  data: string;
}

export class SseParser {
  private buffer = '';
  private currentEvent = 'message';
  private dataLines: string[] = [];

  feed(chunk: string): ParsedSseFrame[] {
    this.buffer += chunk;
    const frames: ParsedSseFrame[] = [];

    let newlineIndex = this.buffer.indexOf('\n');
    while (newlineIndex !== -1) {
      let line = this.buffer.slice(0, newlineIndex);
      this.buffer = this.buffer.slice(newlineIndex + 1);
      if (line.endsWith('\r')) {
        line = line.slice(0, -1);
      }

      const frame = this.processLine(line);
      if (frame) {
        frames.push(frame);
      }

      newlineIndex = this.buffer.indexOf('\n');
    }

    return frames;
  }

  flush(): ParsedSseFrame[] {
    const frames: ParsedSseFrame[] = [];
    if (this.buffer.length > 0) {
      let line = this.buffer;
      this.buffer = '';
      if (line.endsWith('\r')) {
        line = line.slice(0, -1);
      }
      const f = this.processLine(line);
      if (f) frames.push(f);
    }
    const trailing = this.dispatchFrame();
    if (trailing) frames.push(trailing);
    return frames;
  }

  private processLine(line: string): ParsedSseFrame | null {
    if (line === '') {
      return this.dispatchFrame();
    }
    if (line.startsWith(':')) {
      return null;
    }
    const colonIdx = line.indexOf(':');
    const field = colonIdx === -1 ? line : line.slice(0, colonIdx);
    let value = colonIdx === -1 ? '' : line.slice(colonIdx + 1);
    if (value.startsWith(' ')) {
      value = value.slice(1);
    }

    if (field === 'event') {
      this.currentEvent = value || 'message';
    } else if (field === 'data') {
      this.dataLines.push(value);
    }
    return null;
  }

  private dispatchFrame(): ParsedSseFrame | null {
    if (this.dataLines.length === 0) {
      this.currentEvent = 'message';
      return null;
    }
    const frame: ParsedSseFrame = {
      event: this.currentEvent || 'message',
      data: this.dataLines.join('\n'),
    };
    this.currentEvent = 'message';
    this.dataLines = [];
    return frame;
  }
}

export interface QaStreamHandlers {
  onTrace?: (event: QaTraceEvent) => void;
  onDelta?: (event: QaDeltaEvent) => void;
  onCitations?: (event: QaCitationsEvent) => void;
  onDone?: (event: QaDoneEvent) => void;
  onInterrupted?: (reason: string, code?: number) => void;
}

export async function streamQaSse(
  path: string,
  projectId: string,
  payload: unknown,
  handlers: QaStreamHandlers,
  signal?: AbortSignal,
): Promise<void> {
  const headers = new Headers({
    Accept: 'text/event-stream',
    'Content-Type': 'application/json',
    'X-Project-ID': projectId,
  });
  const token = getToken();
  if (token) {
    headers.set('Authorization', `Bearer ${token}`);
  }
  if (import.meta.env.VITE_API_MODE !== 'real') {
    headers.set('X-Demo-Role', useUiStore.getState().view_mode);
  }

  const response = await fetch(buildApiUrl(path), {
    method: 'POST',
    headers,
    body: JSON.stringify(payload),
    signal,
  });

  if (!response.ok) {
    const contentType = response.headers.get('content-type') || '';
    if (contentType.includes('application/json')) {
      const json = (await response.json()) as ApiEnvelope<unknown>;
      if (response.status === 401 || json.code === 40101) {
        clearToken();
      }
      throw new ApiError(
        response.status,
        json.code ?? response.status * 100,
        json.message ?? '问答请求失败',
        json.trace_id ?? 'req-sse',
        json.data,
      );
    }
    throw new ApiError(response.status, response.status * 100, response.statusText || '问答请求失败', 'req-sse');
  }

  if (!response.body) {
    handlers.onInterrupted?.('流式响应体为空', 50301);
    return;
  }

  const reader = response.body.getReader();
  const decoder = new TextDecoder('utf-8');
  const parser = new SseParser();
  let receivedDone = false;

  const dispatch = (frame: ParsedSseFrame) => {
    if (receivedDone || signal?.aborted) return;
    let parsed: unknown;
    try {
      parsed = JSON.parse(frame.data);
    } catch {
      return;
    }

    switch (frame.event) {
      case 'trace':
        handlers.onTrace?.(parsed as QaTraceEvent);
        break;
      case 'delta':
        handlers.onDelta?.(parsed as QaDeltaEvent);
        break;
      case 'citations':
        handlers.onCitations?.(parsed as QaCitationsEvent);
        break;
      case 'done': {
        receivedDone = true;
        const donePayload = parsed as QaDoneEvent;
        handlers.onDone?.(donePayload);
        break;
      }
      default:
        break;
    }
  };

  try {
    while (true) {
      const { value, done } = await reader.read();
      if (done) break;
      const text = decoder.decode(value, { stream: true });
      const frames = parser.feed(text);
      for (const frame of frames) {
        dispatch(frame);
      }
    }
    const tailText = decoder.decode();
    if (tailText) {
      for (const frame of parser.feed(tailText)) {
        dispatch(frame);
      }
    }
    for (const frame of parser.flush()) {
      dispatch(frame);
    }

    if (!receivedDone && !signal?.aborted) {
      handlers.onInterrupted?.('流式连接意外中断（未收到完成帧）', 50301);
    }
  } catch (err) {
    if (signal?.aborted) {
      return;
    }
    if (receivedDone) return;
    const reason = err instanceof Error ? err.message : '流式连接中断';
    handlers.onInterrupted?.(reason, 50301);
  } finally {
    try {
      reader.releaseLock();
    } catch {
      // reader already released
    }
  }
}
