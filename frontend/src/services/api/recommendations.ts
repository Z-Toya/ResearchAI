import { apiFetch } from '@/services/http';
import type { RecommendationItem } from '@/types/domain';

export function listRecommendations(
  projectId: string,
  options?: { discover?: boolean },
): Promise<RecommendationItem[]> {
  const query = options?.discover ? '?discover=1' : '';
  return apiFetch<RecommendationItem[]>(
    `/api/v1/projects/${projectId}/recommendations${query}`,
    {
      projectId,
    },
  );
}

export function adoptRecommendation(
  projectId: string,
  recId: string,
  target: 'literature' | 'compare' | 'schedule',
): Promise<RecommendationItem> {
  return apiFetch<RecommendationItem>(
    `/api/v1/projects/${projectId}/recommendations/${recId}/adopt`,
    {
      method: 'POST',
      projectId,
      body: { target },
    },
  );
}
