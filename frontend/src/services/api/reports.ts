import { apiFetch } from '@/services/http';
import type { StageReport } from '@/types/domain';

export function listReports(projectId: string): Promise<StageReport[]> {
  return apiFetch<StageReport[]>(`/api/v1/projects/${projectId}/reports`, {
    projectId,
  });
}

export function createReport(
  projectId: string,
  payload: {
    title: string;
    background_md: string;
    results_md: string;
    next_plan_md: string;
    bound_paper_ids?: string[];
    bound_exp_versions?: string[];
  },
): Promise<StageReport> {
  return apiFetch<StageReport>(`/api/v1/projects/${projectId}/reports`, {
    method: 'POST',
    projectId,
    body: payload,
  });
}

export function updateReport(
  projectId: string,
  reportId: string,
  payload: Partial<
    Pick<
      StageReport,
      'title' | 'background_md' | 'results_md' | 'next_plan_md' | 'bound_paper_ids' | 'bound_exp_versions'
    >
  >,
): Promise<StageReport> {
  return apiFetch<StageReport>(`/api/v1/projects/${projectId}/reports/${reportId}`, {
    method: 'PUT',
    projectId,
    body: payload,
  });
}

export function generateReport(
  projectId: string,
  payload: { paper_ids?: string[]; experiment_ids?: string[] },
): Promise<StageReport> {
  return apiFetch<StageReport>(`/api/v1/projects/${projectId}/reports/generate`, {
    method: 'POST',
    projectId,
    body: payload,
  });
}

export type SubmitReportPayload = {
  expected_title?: string;
  expected_background_md?: string;
  expected_results_md?: string;
  expected_next_plan_md?: string;
};

export function submitReport(
  projectId: string,
  reportId: string,
  payload: SubmitReportPayload = {},
): Promise<StageReport> {
  return apiFetch<StageReport>(`/api/v1/projects/${projectId}/reports/${reportId}/submit`, {
    method: 'POST',
    projectId,
    body: payload,
  });
}
