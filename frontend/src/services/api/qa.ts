import { apiFetch } from '@/services/http';
import { streamQaSse, type QaStreamHandlers } from '@/services/sse';
import type { QaStreamRequest } from '@/types/api';
import type { QaMessage, QaSession } from '@/types/domain';

export function listQaSessions(projectId: string): Promise<QaSession[]> {
  return apiFetch<QaSession[]>(`/api/v1/projects/${projectId}/qa/sessions`, {
    projectId,
  });
}

export function listQaMessages(projectId: string, sessionId: string): Promise<QaMessage[]> {
  return apiFetch<QaMessage[]>(
    `/api/v1/projects/${projectId}/qa/sessions/${sessionId}/messages`,
    { projectId },
  );
}

export function convertQaMessage(
  projectId: string,
  messageId: string,
  target: 'note' | 'task',
): Promise<{ target: 'note' | 'task'; created_id: string; title: string }> {
  return apiFetch<{ target: 'note' | 'task'; created_id: string; title: string }>(
    `/api/v1/projects/${projectId}/qa/messages/${messageId}/convert`,
    {
      method: 'POST',
      projectId,
      body: { target },
    },
  );
}

export function streamQaAnswer(
  projectId: string,
  request: QaStreamRequest,
  handlers: QaStreamHandlers,
  signal?: AbortSignal,
): Promise<void> {
  return streamQaSse(
    `/api/v1/projects/${projectId}/qa/stream`,
    projectId,
    request,
    handlers,
    signal,
  );
}
