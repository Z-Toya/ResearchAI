import { apiFetch } from '@/services/http';
import type {
  CandidateTopic,
  MentorMode,
  PlanningConfig,
  PlanningStageDraft,
  PlanWeightMode,
} from '@/types/domain';

export function getPlanningConfig(projectId: string): Promise<PlanningConfig> {
  return apiFetch<PlanningConfig>(`/api/v1/projects/${projectId}/planning/config`, {
    projectId,
  });
}

export function updatePlanningConfig(
  projectId: string,
  payload: Partial<PlanningConfig> & { mentor_mode?: MentorMode },
): Promise<PlanningConfig> {
  return apiFetch<PlanningConfig>(`/api/v1/projects/${projectId}/planning/config`, {
    method: 'PUT',
    projectId,
    body: payload,
  });
}

export function listCandidates(projectId: string, mode: PlanWeightMode): Promise<CandidateTopic[]> {
  return apiFetch<CandidateTopic[]>(
    `/api/v1/projects/${projectId}/planning/candidates?mode=${encodeURIComponent(mode)}`,
    { projectId },
  );
}

export function createCandidate(
  projectId: string,
  payload: { title: string; source_tag: string; reason: string },
): Promise<CandidateTopic> {
  return apiFetch<CandidateTopic>(`/api/v1/projects/${projectId}/planning/candidates`, {
    method: 'POST',
    projectId,
    body: payload,
  });
}

export function selectCandidate(
  projectId: string,
  candidateId: string,
  subQuestion?: string,
): Promise<{ selected_candidate_id: string; research_question: string }> {
  return apiFetch<{ selected_candidate_id: string; research_question: string }>(
    `/api/v1/projects/${projectId}/planning/candidates/${candidateId}/select`,
    {
      method: 'POST',
      projectId,
      body: subQuestion ? { sub_question: subQuestion } : {},
    },
  );
}

export function generatePlanningStages(projectId: string): Promise<PlanningStageDraft[]> {
  return apiFetch<PlanningStageDraft[]>(`/api/v1/projects/${projectId}/planning/stages/generate`, {
    method: 'POST',
    projectId,
    body: {},
  });
}

export function confirmPlanningStages(
  projectId: string,
  drafts: PlanningStageDraft[],
): Promise<{ version_tag: string; count: number }> {
  return apiFetch<{ version_tag: string; count: number }>(
    `/api/v1/projects/${projectId}/planning/stages/confirm`,
    {
      method: 'POST',
      projectId,
      body: { stages: drafts },
    },
  );
}
