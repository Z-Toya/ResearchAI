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
    stage_id?: string;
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

export type ExpectedReportDraftPayload = {
  expected_stage_id?: string;
  expected_title?: string;
  expected_background_md?: string;
  expected_results_md?: string;
  expected_next_plan_md?: string;
  expected_bound_paper_ids?: string[];
  expected_bound_exp_versions?: string[];
};

export type UpdateReportPayload = Partial<
  Pick<
    StageReport,
    'stage_id' | 'title' | 'background_md' | 'results_md' | 'next_plan_md' | 'bound_paper_ids' | 'bound_exp_versions'
  >
> &
  ExpectedReportDraftPayload;

export type SubmitReportPayload = ExpectedReportDraftPayload;

export function toExpectedReportDraft(
  report: Pick<
    StageReport,
    'stage_id' | 'title' | 'background_md' | 'results_md' | 'next_plan_md' | 'bound_paper_ids' | 'bound_exp_versions'
  >,
): ExpectedReportDraftPayload {
  return {
    expected_stage_id: report.stage_id ?? '',
    expected_title: report.title,
    expected_background_md: report.background_md,
    expected_results_md: report.results_md,
    expected_next_plan_md: report.next_plan_md,
    expected_bound_paper_ids: [...report.bound_paper_ids],
    expected_bound_exp_versions: [...report.bound_exp_versions],
  };
}

export function updateReport(
  projectId: string,
  reportId: string,
  payload: UpdateReportPayload,
): Promise<StageReport> {
  return apiFetch<StageReport>(`/api/v1/projects/${projectId}/reports/${reportId}`, {
    method: 'PUT',
    projectId,
    body: payload,
  });
}

export function generateReport(
  projectId: string,
  payload: { stage_id?: string; paper_ids?: string[]; experiment_ids?: string[] },
): Promise<StageReport> {
  return apiFetch<StageReport>(`/api/v1/projects/${projectId}/reports/generate`, {
    method: 'POST',
    projectId,
    body: payload,
  });
}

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

export function freezeReport(
  projectId: string,
  reportId: string,
  payload: SubmitReportPayload = {},
): Promise<StageReport> {
  return apiFetch<StageReport>(`/api/v1/projects/${projectId}/reports/${reportId}/freeze`, {
    method: 'POST',
    projectId,
    body: payload,
  });
}

export function unfreezeReport(projectId: string, reportId: string): Promise<StageReport> {
  return apiFetch<StageReport>(`/api/v1/projects/${projectId}/reports/${reportId}/unfreeze`, {
    method: 'POST',
    projectId,
    body: {},
  });
}

export function syncReportToMentor(projectId: string, reportId: string): Promise<StageReport> {
  return apiFetch<StageReport>(`/api/v1/projects/${projectId}/reports/${reportId}/sync`, {
    method: 'POST',
    projectId,
    body: {},
  });
}
