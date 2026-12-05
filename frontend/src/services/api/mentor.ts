import { apiFetch } from '@/services/http';
import type {
  ConfirmFeedbackPayload,
  ExperimentItem,
  MentorFeedback,
  MentorInspectResponse,
  MentorOverviewResponse,
  StageReport,
} from '@/types/domain';

export function getMentorOverview(): Promise<MentorOverviewResponse> {
  return apiFetch<MentorOverviewResponse>('/api/v1/mentor/overview');
}

export function getMentorInspect(projectId: string): Promise<MentorInspectResponse> {
  return apiFetch<MentorInspectResponse>(`/api/v1/projects/${projectId}/mentor/experiments`, {
    projectId,
  });
}

export function getMentorExperiments(projectId: string): Promise<ExperimentItem[]> {
  return apiFetch<ExperimentItem[]>(`/api/v1/projects/${projectId}/mentor/experiments?raw=1`, {
    projectId,
  });
}

export function getMentorReports(projectId: string): Promise<StageReport[]> {
  return apiFetch<StageReport[]>(`/api/v1/projects/${projectId}/mentor/reports`, {
    projectId,
  });
}

export function checkMentorPrivateNotes(projectId: string): Promise<unknown> {
  return apiFetch<unknown>(`/api/v1/projects/${projectId}/notes`, {
    projectId,
  });
}

export function listFeedbacks(projectId: string): Promise<MentorFeedback[]> {
  return apiFetch<MentorFeedback[]>(`/api/v1/projects/${projectId}/feedbacks`, {
    projectId,
  });
}

export function createFeedback(
  projectId: string,
  payload: { target_ref: string; category: string; content: string },
): Promise<MentorFeedback> {
  return apiFetch<MentorFeedback>(`/api/v1/projects/${projectId}/feedbacks`, {
    method: 'POST',
    projectId,
    body: payload,
  });
}

export function confirmFeedback(
  projectId: string,
  feedbackId: string,
  options: boolean | ConfirmFeedbackPayload = true,
): Promise<MentorFeedback> {
  const body: ConfirmFeedbackPayload =
    typeof options === 'boolean' ? { create_followup_task: options } : options;
  return apiFetch<MentorFeedback>(
    `/api/v1/projects/${projectId}/feedbacks/${feedbackId}/confirm`,
    {
      method: 'POST',
      projectId,
      body: body as Record<string, unknown>,
    },
  );
}
