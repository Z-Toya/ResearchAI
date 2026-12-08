import { apiFetch } from '@/services/http';
import type {
  DeepSeekModelPreference,
  DeleteProjectResult,
  IdeateProjectsResult,
  MentorMode,
  ProjectOverview,
  ProjectSummary,
} from '@/types/domain';

export function listProjects(): Promise<ProjectSummary[]> {
  return apiFetch<ProjectSummary[]>('/api/v1/projects');
}

export function ideateProjects(payload: {
  prompt: string;
  field?: string;
  gpu_spec?: string;
  career_goal?: string;
  mentor_mode?: MentorMode;
  count?: number;
  model?: string;
  model_preference?: DeepSeekModelPreference;
}): Promise<IdeateProjectsResult> {
  return apiFetch<IdeateProjectsResult>('/api/v1/projects/ideate', {
    method: 'POST',
    body: payload,
  });
}

export function createProject(payload: {
  name: string;
  field: string;
  gpu_spec: string;
  career_goal: string;
  research_question: string;
  mentor_mode?: MentorMode;
  mentor_id?: string;
  degree_req?: string;
  skill_focus?: string;
  datasets?: Array<{ name: string; status: 'ready' | 'pending' }>;
  initial_candidates?: Array<{ title: string; source_tag: string; reason: string }>;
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

export function deleteProject(projectId: string): Promise<DeleteProjectResult> {
  return apiFetch<DeleteProjectResult>(`/api/v1/projects/${projectId}`, {
    method: 'DELETE',
    projectId,
  });
}

export function updateProject(
  projectId: string,
  payload: { name?: string; field?: string; mentor_id?: string },
): Promise<ProjectSummary> {
  return apiFetch<ProjectSummary>(`/api/v1/projects/${projectId}`, {
    method: 'PATCH',
    projectId,
    body: payload,
  });
}
