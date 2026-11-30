import { apiFetch } from '@/services/http';
import type { AnnotationItem } from '@/types/domain';

export function listAnnotations(projectId: string, paperId?: string): Promise<AnnotationItem[]> {
  const qs = paperId ? `?paper_id=${encodeURIComponent(paperId)}` : '';
  return apiFetch<AnnotationItem[]>(`/api/v1/projects/${projectId}/annotations${qs}`, {
    projectId,
  });
}

export function createAnnotation(
  projectId: string,
  payload: {
    paper_id: string;
    page_no: number;
    quote: string;
    comment: string;
    task_ref: string;
  },
): Promise<AnnotationItem> {
  return apiFetch<AnnotationItem>(`/api/v1/projects/${projectId}/annotations`, {
    method: 'POST',
    projectId,
    body: payload,
  });
}

export function updateAnnotation(
  projectId: string,
  annotationId: string,
  payload: { comment?: string; task_ref?: string },
): Promise<AnnotationItem> {
  return apiFetch<AnnotationItem>(`/api/v1/projects/${projectId}/annotations/${annotationId}`, {
    method: 'PATCH',
    projectId,
    body: payload,
  });
}

export function deleteAnnotation(projectId: string, annotationId: string): Promise<void> {
  return apiFetch<void>(`/api/v1/projects/${projectId}/annotations/${annotationId}`, {
    method: 'DELETE',
    projectId,
  });
}
