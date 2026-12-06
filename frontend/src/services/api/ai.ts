import { apiFetch } from '@/services/http';
import type { SelectableAIModel } from '@/types/domain';

export function listAIModels(): Promise<SelectableAIModel[]> {
  return apiFetch<SelectableAIModel[]>('/api/v1/ai/models');
}
