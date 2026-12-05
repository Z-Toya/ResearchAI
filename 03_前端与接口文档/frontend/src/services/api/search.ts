import { apiFetch } from '@/services/http';
import type { SearchResponse } from '@/types/domain';

export function searchProject(
  projectId: string,
  query: string,
  layers: Array<'paper' | 'annotation' | 'note' | 'tag'> = ['paper', 'annotation', 'note'],
): Promise<SearchResponse> {
  const params = new URLSearchParams({
    q: query,
    layers: layers.join(','),
  });
  return apiFetch<SearchResponse>(`/api/v1/projects/${projectId}/search?${params.toString()}`, {
    projectId,
  });
}
