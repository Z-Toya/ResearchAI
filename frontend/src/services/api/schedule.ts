import { apiFetch, apiFetchBlob } from '@/services/http';
import type { PlanStageItem, PlanVersionItem, ScheduleResponse, StageFileItem } from '@/types/domain';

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

function stageFilesUrl(projectId: string, stageId: string, fileId?: string): string {
  const base = `/api/v1/projects/${projectId}/schedule/stages/${stageId}/files`;
  return fileId ? `${base}/${fileId}` : base;
}

export function listStageFiles(projectId: string, stageId: string): Promise<StageFileItem[]> {
  return apiFetch<StageFileItem[]>(stageFilesUrl(projectId, stageId), { projectId });
}

export function uploadStageFile(
  projectId: string,
  stageId: string,
  file: File,
  note: string,
): Promise<StageFileItem> {
  // FormData must be sent without an explicit Content-Type so the browser adds the multipart boundary.
  const form = new FormData();
  form.append('file', file);
  const trimmed = note.trim();
  if (trimmed) {
    form.append('note', trimmed);
  }
  return apiFetch<StageFileItem>(stageFilesUrl(projectId, stageId), {
    method: 'POST',
    projectId,
    body: form,
  });
}

export function downloadStageFile(
  projectId: string,
  stageId: string,
  fileId: string,
  signal?: AbortSignal,
): Promise<Blob> {
  return apiFetchBlob(stageFilesUrl(projectId, stageId, fileId), projectId, signal);
}

export function deleteStageFile(projectId: string, stageId: string, fileId: string): Promise<void> {
  return apiFetch<void>(stageFilesUrl(projectId, stageId, fileId), {
    method: 'DELETE',
    projectId,
  });
}
