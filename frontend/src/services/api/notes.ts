import { apiFetch } from '@/services/http';
import type { NoteItem } from '@/types/domain';

export function listNotes(projectId: string): Promise<NoteItem[]> {
  return apiFetch<NoteItem[]>(`/api/v1/projects/${projectId}/notes`, {
    projectId,
  });
}

export function createNote(
  projectId: string,
  payload: {
    note_type: 'experiment' | 'reading';
    title: string;
    task_ref: string;
    paper_refs: string[];
    goal: string;
    setup: string;
    observation: string;
    next_step: string;
  },
): Promise<NoteItem> {
  return apiFetch<NoteItem>(`/api/v1/projects/${projectId}/notes`, {
    method: 'POST',
    projectId,
    body: payload,
  });
}

export function getNoteDetail(projectId: string, noteId: string): Promise<NoteItem> {
  return apiFetch<NoteItem>(`/api/v1/projects/${projectId}/notes/${noteId}`, {
    projectId,
  });
}

export function updateNote(
  projectId: string,
  noteId: string,
  payload: Partial<
    Pick<
      NoteItem,
      'note_type' | 'title' | 'task_ref' | 'paper_refs' | 'goal' | 'setup' | 'observation' | 'next_step'
    >
  >,
): Promise<NoteItem> {
  return apiFetch<NoteItem>(`/api/v1/projects/${projectId}/notes/${noteId}`, {
    method: 'PUT',
    projectId,
    body: payload,
  });
}

export function deleteNote(projectId: string, noteId: string): Promise<{ deleted: boolean }> {
  return apiFetch<{ deleted: boolean }>(`/api/v1/projects/${projectId}/notes/${noteId}`, {
    method: 'DELETE',
    projectId,
  });
}
