import { apiFetch } from '@/services/http';
import type { PaperItem } from '@/types/domain';

export interface PlanningMaterial {
  paper: PaperItem;
  pages: Array<{ page_no: number; excerpt: string; index_version: number; truncated: boolean }>;
}
export interface PlanningMaterialsResponse {
  project_id: string; total: number; offset: number; limit: number; materials: PlanningMaterial[];
}
export function getPlanningMaterials(projectId: string, options: { paperIds?: string[]; offset?: number } = {}) {
  const params = new URLSearchParams({ limit: '20', pages_per_paper: '3', offset: String(options.offset ?? 0) });
  if (options.paperIds !== undefined) params.set('paper_ids', options.paperIds.join(','));
  return apiFetch<PlanningMaterialsResponse>(`/api/v1/projects/${projectId}/papers/planning-materials?${params}`, { projectId });
}
