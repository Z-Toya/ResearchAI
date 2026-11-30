import { apiFetch } from '@/services/http';
import type { PlanStageItem, PlanVersionItem, ScheduleResponse } from '@/types/domain';

export function getSchedule(projectId: string): Promise<ScheduleResponse> {
  return apiFetch<ScheduleResponse>(`/api/v1/projects/${projectId}/schedule`, {
    projectId,
  });
}

export function updateSchedule(
  projectId: string,
  payload: {
    base_version: string;
    change_summary: string;
    stages: PlanStageItem[];
  },
): Promise<ScheduleResponse> {
  return apiFetch<ScheduleResponse>(`/api/v1/projects/${projectId}/schedule`, {
    method: 'PUT',
    projectId,
    body: payload,
  });
}

export function listScheduleVersions(projectId: string): Promise<PlanVersionItem[]> {
  return apiFetch<PlanVersionItem[]>(`/api/v1/projects/${projectId}/schedule/versions`, {
    projectId,
  });
}
