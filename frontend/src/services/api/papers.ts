import { apiFetch, apiFetchBlob } from '@/services/http';
import type {
  PaperCompareResponse,
  PaperItem,
  PaperKeypointsResponse,
  PaperPagesResponse,
} from '@/types/domain';

export function listPapers(projectId: string): Promise<PaperItem[]> {
  return apiFetch<PaperItem[]>(`/api/v1/projects/${projectId}/papers`, {
    projectId,
  });
}

export function uploadPaper(
  projectId: string,
  formData: FormData,
): Promise<{ paper_id: string; parse_status: string; paper: PaperItem }> {
  return apiFetch<{ paper_id: string; parse_status: string; paper: PaperItem }>(
    `/api/v1/projects/${projectId}/papers`,
    {
      method: 'POST',
      projectId,
      body: formData,
    },
  );
}

export interface BatchUploadPapersResult {
  uploaded_count: number;
  papers: PaperItem[];
  skipped_duplicates: string[];
  errors: string[];
}

export function uploadPapersBatch(
  projectId: string,
  formData: FormData,
): Promise<BatchUploadPapersResult> {
  return apiFetch<BatchUploadPapersResult>(
    `/api/v1/projects/${projectId}/papers/batch`,
    {
      method: 'POST',
      projectId,
      body: formData,
    },
  );
}

export function getPaperDetail(projectId: string, paperId: string): Promise<PaperItem> {
  return apiFetch<PaperItem>(`/api/v1/projects/${projectId}/papers/${paperId}`, {
    projectId,
  });
}

export function getPaperFileBlob(
  projectId: string,
  paperId: string,
  signal?: AbortSignal,
): Promise<Blob> {
  return apiFetchBlob(`/api/v1/projects/${projectId}/papers/${paperId}/file`, projectId, signal);
}

export function attachPaperPdfFile(
  projectId: string,
  paperId: string,
  file: File,
): Promise<PaperItem> {
  const fd = new FormData();
  fd.append('file', file);
  return apiFetch<PaperItem>(`/api/v1/projects/${projectId}/papers/${paperId}/file`, {
    method: 'POST',
    projectId,
    body: fd,
  });
}

export function getPaperPages(
  projectId: string,
  paperId: string,
  from = 1,
  to = 300,
): Promise<PaperPagesResponse> {
  return apiFetch<PaperPagesResponse>(
    `/api/v1/projects/${projectId}/papers/${paperId}/pages?from=${from}&to=${to}`,
    { projectId },
  );
}

export function reparsePaper(projectId: string, paperId: string): Promise<PaperItem> {
  return apiFetch<PaperItem>(`/api/v1/projects/${projectId}/papers/${paperId}/reparse`, {
    method: 'POST',
    projectId,
    body: {},
  });
}

export function deletePaper(projectId: string, paperId: string): Promise<{ status: string }> {
  return apiFetch<{ status: string }>(`/api/v1/projects/${projectId}/papers/${paperId}`, {
    method: 'DELETE',
    projectId,
  });
}

export function getPaperKeypoints(
  projectId: string,
  paperId: string,
): Promise<PaperKeypointsResponse> {
  return apiFetch<PaperKeypointsResponse>(
    `/api/v1/projects/${projectId}/papers/${paperId}/keypoints`,
    { projectId },
  );
}

export function comparePapers(
  projectId: string,
  paperIds: string[],
): Promise<PaperCompareResponse> {
  return apiFetch<PaperCompareResponse>(`/api/v1/projects/${projectId}/papers/compare`, {
    method: 'POST',
    projectId,
    body: { paper_ids: paperIds },
  });
}
