import { apiFetch, apiFetchBlob } from '@/services/http';
import type {
  ArchiveMaterialsSummary,
  ArchiveScheduleSlot,
  ExperimentMetric,
  MentorSyncOverview,
  MentorSyncPayload,
  MentorSyncResult,
  PlanStageItem,
  PlanVersionItem,
  ScheduleResponse,
  StageDeliverable,
  StageFileItem,
  SyncArchivesResult,
  TaskStatus,
} from '@/types/domain';

export const ARCHIVE_ACCEPTED_FILE_ACCEPT =
  '.doc,.docx,.wps,.rtf,.pdf,.png,.jpg,.jpeg,.webp,.gif,.bmp,.svg,.tif,.tiff,.xls,.xlsx,.et,.ods,.csv,.tsv,.ppt,.pptx,.md,.txt,.json,.py,.ipynb,.tex,.zip,.log,.yaml,.yml,.html';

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
    reset_locked?: boolean;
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

export function inspectArchiveMaterials(projectId: string): Promise<ArchiveMaterialsSummary> {
  return apiFetch<ArchiveMaterialsSummary>(
    `/api/v1/projects/${projectId}/schedule/archive-materials`,
    {
      projectId,
    },
  );
}

export interface ExternalArchiveMaterialPayload {
  exp_code: string;
  version_tag?: string;
  title: string;
  env_params?: string;
  dataset_version?: string;
  dataset_verified?: boolean;
  summary?: string;
  design_alert?: string;
  metrics?: Array<Omit<ExperimentMetric, 'id'>>;
}

export function syncScheduleFromArchives(
  projectId: string,
  payload?: {
    auto_sync_mentor?: boolean;
    create_missing_stages?: boolean;
    materials?: ExternalArchiveMaterialPayload[];
  },
): Promise<SyncArchivesResult> {
  return apiFetch<SyncArchivesResult>(
    `/api/v1/projects/${projectId}/schedule/sync-archives`,
    {
      method: 'POST',
      projectId,
      body: payload ?? {},
    },
  );
}

export function updateStageDeliverable(
  projectId: string,
  stageId: string,
  deliverableId: string,
  payload: { filename?: string; note?: string; content?: string },
): Promise<{ stage: PlanStageItem; deliverable: StageDeliverable }> {
  return apiFetch<{ stage: PlanStageItem; deliverable: StageDeliverable }>(
    `/api/v1/projects/${projectId}/stages/${stageId}/deliverables/${deliverableId}`,
    {
      method: 'PUT',
      projectId,
      body: payload,
    },
  );
}

export function deleteStageDeliverable(
  projectId: string,
  stageId: string,
  deliverableId: string,
): Promise<{ stage: PlanStageItem }> {
  return apiFetch<{ stage: PlanStageItem }>(
    `/api/v1/projects/${projectId}/stages/${stageId}/deliverables/${deliverableId}`,
    {
      method: 'DELETE',
      projectId,
    },
  );
}

export function downloadStageDeliverable(
  projectId: string,
  stageId: string,
  deliverableId: string,
): Promise<Blob> {
  return apiFetchBlob(
    `/api/v1/projects/${projectId}/stages/${stageId}/deliverables/${deliverableId}/file`,
    projectId,
  );
}

/**
 * Bidirectional integration helper for the Experiment Archives module:
 * Reads current schedule stages, expected deliverables, accepted file types, and upload endpoints.
 */
export async function fetchScheduleSlotsForArchive(
  projectId: string,
): Promise<{
  schedule_version: string;
  accepted_formats: string[];
  stages: ArchiveScheduleSlot[];
}> {
  const summary = await inspectArchiveMaterials(projectId);
  return {
    schedule_version: summary.schedule_version ?? 'v1.0',
    accepted_formats: summary.accepted_formats ?? [
      'word(.doc/.docx)',
      'pdf(.pdf)',
      'image(.png/.jpg/.jpeg/.webp/.gif/.bmp/.svg)',
      'excel(.xls/.xlsx/.csv)',
    ],
    stages: summary.stages ?? [],
  };
}

/**
 * Bidirectional integration helper for the Experiment Archives module:
 * Uploads Word (.doc/.docx), PDF (.pdf), Image (.png/.jpg/...), Excel (.xls/.xlsx/.csv), etc.
 * bound to a schedule stage by either stage_id or task_code (e.g. "E01").
 */
export function uploadArchiveFileToScheduleStage(
  projectId: string,
  stageIdOrTaskCode: string,
  file: File,
  meta?: {
    note?: string;
    source_exp_id?: string;
    version_tag?: string;
    update_status?: TaskStatus;
  },
): Promise<{ stage: PlanStageItem; deliverable: StageDeliverable }> {
  const form = new FormData();
  form.append('file', file);
  form.append('source_type', 'archive');
  if (meta?.note?.trim()) form.append('note', meta.note.trim());
  if (meta?.source_exp_id?.trim()) form.append('source_exp_id', meta.source_exp_id.trim());
  if (meta?.version_tag?.trim()) form.append('version_tag', meta.version_tag.trim());
  if (meta?.update_status) form.append('update_status', meta.update_status);

  const qs = new URLSearchParams({
    filename: file.name,
    source_type: 'archive',
  });
  if (meta?.note?.trim()) qs.set('note', meta.note.trim());
  if (meta?.source_exp_id?.trim()) qs.set('source_exp_id', meta.source_exp_id.trim());
  if (meta?.version_tag?.trim()) qs.set('version_tag', meta.version_tag.trim());
  if (meta?.update_status) qs.set('update_status', meta.update_status);

  return apiFetch<{ stage: PlanStageItem; deliverable: StageDeliverable }>(
    `/api/v1/projects/${projectId}/stages/${encodeURIComponent(stageIdOrTaskCode)}/deliverables?${qs.toString()}`,
    {
      method: 'POST',
      projectId,
      body: form,
    },
  );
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

export interface BatchStageFilesResult {
  uploaded_count: number;
  files: StageFileItem[];
}

export function uploadStageFilesBatch(
  projectId: string,
  stageId: string,
  files: File[],
  note: string,
): Promise<BatchStageFilesResult> {
  const form = new FormData();
  for (const file of files) {
    form.append('files', file);
  }
  const trimmed = note.trim();
  if (trimmed) {
    form.append('note', trimmed);
  }
  return apiFetch<BatchStageFilesResult>(stageFilesUrl(projectId, stageId), {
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

export function getMentorSyncStatus(projectId: string): Promise<MentorSyncOverview> {
  return apiFetch<MentorSyncOverview>(`/api/v1/projects/${projectId}/mentor-sync`, {
    projectId,
  });
}

export function syncProgressToMentor(
  projectId: string,
  payload: MentorSyncPayload,
): Promise<MentorSyncResult> {
  return apiFetch<MentorSyncResult>(`/api/v1/projects/${projectId}/mentor-sync`, {
    method: 'POST',
    projectId,
    body: { ...payload },
  });
}
