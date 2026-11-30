import { apiFetch } from '@/services/http';
import type { ExperimentItem, ExperimentMetric } from '@/types/domain';

export function listExperiments(projectId: string): Promise<ExperimentItem[]> {
  return apiFetch<ExperimentItem[]>(`/api/v1/projects/${projectId}/experiments`, {
    projectId,
  });
}

export function createExperiment(
  projectId: string,
  payload: {
    exp_code: string;
    title: string;
    env_params: string;
    dataset_version: string;
    summary: string;
    design_alert?: string;
    metrics: Array<Omit<ExperimentMetric, 'id'>>;
  },
): Promise<ExperimentItem> {
  return apiFetch<ExperimentItem>(`/api/v1/projects/${projectId}/experiments`, {
    method: 'POST',
    projectId,
    body: payload,
  });
}

export function getExperimentDetail(projectId: string, expId: string): Promise<ExperimentItem> {
  return apiFetch<ExperimentItem>(`/api/v1/projects/${projectId}/experiments/${expId}`, {
    projectId,
  });
}

export function syncExperimentToMentor(projectId: string, expId: string): Promise<ExperimentItem> {
  return apiFetch<ExperimentItem>(`/api/v1/projects/${projectId}/experiments/${expId}/sync`, {
    method: 'POST',
    projectId,
    body: {},
  });
}
