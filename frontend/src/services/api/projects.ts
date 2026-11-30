import { apiFetch } from '@/services/http';
import type { ProjectOverview, ProjectSummary } from '@/types/domain';

export function listProjects(): Promise<ProjectSummary[]> {
  return apiFetch<ProjectSummary[]>('/api/v1/projects');
}

export function createProject(payload: {
  name: string;
  field: string;
  gpu_spec: string;
  career_goal: string;
  research_question: string;
}): Promise<ProjectSummary> {
  return apiFetch<ProjectSummary>('/api/v1/projects', {
    method: 'POST',
    body: payload,
  });
}

export function getProjectOverview(projectId: string): Promise<ProjectOverview> {
  return apiFetch<ProjectOverview>(`/api/v1/projects/${projectId}/overview`, {
    projectId,
  });
}
