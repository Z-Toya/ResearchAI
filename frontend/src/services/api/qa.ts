import { apiFetch } from '@/services/http';
import { streamQaSse, type QaStreamHandlers } from '@/services/sse';
import type { QaStreamRequest } from '@/types/api';
import type {
  QaConvertResult,
  QaMessage,
  QaPlanningIdeaPayload,
  QaPlanningIdeaResult,
  QaSession,
} from '@/types/domain';

export function listQaSessions(projectId: string, archived = false): Promise<QaSession[]> {
  return apiFetch<QaSession[]>(`/api/v1/projects/${projectId}/qa/sessions?archived=${archived}`, {
    projectId,
  });
}

export function archiveQaSession(projectId: string, sessionId: string, archived: boolean) {
  return apiFetch(`/api/v1/projects/${projectId}/qa/sessions/${sessionId}`, { method: 'PATCH', projectId, body: { archived } });
}

export function deleteQaSession(projectId: string, sessionId: string) {
  return apiFetch(`/api/v1/projects/${projectId}/qa/sessions/${sessionId}`, { method: 'DELETE', projectId });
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
  target: 'note' | 'task' | 'planning',
  ideaOptions?: QaPlanningIdeaPayload,
): Promise<QaConvertResult> {
  return apiFetch<QaConvertResult>(
    `/api/v1/projects/${projectId}/qa/messages/${messageId}/convert`,
    {
      method: 'POST',
      projectId,
      body: target === 'planning' ? { target, ...(ideaOptions ?? {}) } : { target },
    },
  );
}

export function pushQaIdeaToPlanning(
  projectId: string,
  payload: QaPlanningIdeaPayload,
): Promise<QaPlanningIdeaResult> {
  return apiFetch<QaPlanningIdeaResult>(
    `/api/v1/projects/${projectId}/planning/qa-ideas`,
    {
      method: 'POST',
      projectId,
      body: { ...payload },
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
