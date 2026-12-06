import { apiFetch } from '@/services/http';
import type { RecommendationItem, RecommendationSourceDiagnostic } from '@/types/domain';

export function listFavorites(projectId: string): Promise<RecommendationItem[]> {
  return apiFetch(`/api/v1/projects/${projectId}/favorites`, { projectId });
}

export function favoriteRecommendation(projectId: string, recId: string): Promise<RecommendationItem> {
  return apiFetch(`/api/v1/projects/${projectId}/recommendations/${recId}/favorite`, { method: 'POST', projectId });
}

export function removeFavorite(projectId: string, recId: string) {
  return apiFetch(`/api/v1/projects/${projectId}/favorites/${recId}`, { method: 'DELETE', projectId });
}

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

export interface RecommendationRefresh {
  items: RecommendationItem[];
  status: 'updated' | 'no_results' | 'search_failed' | 'unknown';
  count: number;
  sources?: RecommendationSourceDiagnostic[];
  message?: string;
}

export async function refreshRecommendations(projectId: string): Promise<RecommendationRefresh> {
  // Accept the legacy array during staggered web/backend rollouts. It cannot
  // reliably tell us whether the cards are new, so never show a success count.
  const result = await apiFetch<RecommendationRefresh | RecommendationItem[]>(
    `/api/v1/projects/${projectId}/recommendations?discover=1&refresh_status=1`,
    { projectId },
  );
  return Array.isArray(result) ? { items: result, status: 'unknown', count: 0 } : result;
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

export function deleteRecommendation(
  projectId: string,
  recId: string,
): Promise<{ id: string; deleted: boolean }> {
  return apiFetch<{ id: string; deleted: boolean }>(
    `/api/v1/projects/${projectId}/recommendations/${recId}`,
    {
      method: 'DELETE',
      projectId,
    },
  );
}
