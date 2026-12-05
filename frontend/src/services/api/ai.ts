import { apiFetch } from '@/services/http';
import type { MockChatCompletionResponse, SelectableAIModel } from '@/types/domain';

export function listAIModels(): Promise<SelectableAIModel[]> {
  return apiFetch<SelectableAIModel[]>('/api/v1/ai/models');
}

export function invokeMockChat(payload: {
  model: string;
  messages: Array<{ role: 'system' | 'user' | 'assistant'; content: string }>;
  stream?: boolean;
}): Promise<MockChatCompletionResponse> {
  return apiFetch<MockChatCompletionResponse>('/api/v1/ai/mock-chat/completions', {
    method: 'POST',
    body: { ...payload, stream: false },
  });
}
