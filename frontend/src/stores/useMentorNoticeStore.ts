import { create } from 'zustand';
import type { MentorSubmissionNotification } from '@/types/domain';

const STORAGE_KEY = 'research_ai_mentor_read_notices_v1';

function loadInitialReadIds(): Record<string, boolean> {
  if (typeof window === 'undefined') return {};
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY);
    if (!raw) return {};
    const parsed = JSON.parse(raw) as unknown;
    if (parsed && typeof parsed === 'object') {
      return parsed as Record<string, boolean>;
    }
  } catch {
    // ignore storage errors
  }
  return {};
}

function persistReadIds(readIds: Record<string, boolean>): void {
  if (typeof window === 'undefined') return;
  try {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(readIds));
  } catch {
    // ignore storage errors
  }
}

interface MentorNoticeState {
  readIds: Record<string, boolean>;
  dismissedPopupIds: Record<string, boolean>;
  dismissedStudentFeedbackPopupIds: Record<string, boolean>;
  markNoticeRead: (id: string) => void;
  markProjectNoticesRead: (
    projectId: string,
    notices: MentorSubmissionNotification[],
    studentMatch?: { studentId?: string; studentName?: string },
  ) => void;
  markAllNoticesRead: (notices: MentorSubmissionNotification[]) => void;
  dismissPopup: (id: string) => void;
  dismissPopups: (ids: string[]) => void;
  dismissStudentFeedbackPopup: (id: string) => void;
  dismissStudentFeedbackPopups: (ids: string[]) => void;
  resetNotices: () => void;
}

export const useMentorNoticeStore = create<MentorNoticeState>((set) => ({
  readIds: loadInitialReadIds(),
  dismissedPopupIds: {},
  dismissedStudentFeedbackPopupIds: {},
  markNoticeRead: (id) =>
    set((state) => {
      if (state.readIds[id]) return state;
      const next = { ...state.readIds, [id]: true };
      persistReadIds(next);
      return {
        readIds: next,
        dismissedPopupIds: { ...state.dismissedPopupIds, [id]: true },
      };
    }),
  markProjectNoticesRead: (projectId, notices, studentMatch) =>
    set((state) => {
      const next = { ...state.readIds };
      const nextDismissed = { ...state.dismissedPopupIds };
      const targetStudentIds = new Set<string>();
      const targetStudentNames = new Set<string>();
      if (studentMatch?.studentId) targetStudentIds.add(studentMatch.studentId);
      if (studentMatch?.studentName) targetStudentNames.add(studentMatch.studentName);
      for (const n of notices) {
        if (n.project_id === projectId) {
          if (n.student_id) targetStudentIds.add(n.student_id);
          if (n.student_name) targetStudentNames.add(n.student_name);
        }
      }
      let changed = false;
      for (const n of notices) {
        const matchesStudent =
          n.project_id === projectId ||
          (Boolean(n.student_id) && targetStudentIds.has(n.student_id)) ||
          (Boolean(n.student_name) && targetStudentNames.has(n.student_name));
        if (matchesStudent && !next[n.id]) {
          next[n.id] = true;
          nextDismissed[n.id] = true;
          changed = true;
        }
      }
      if (!changed) return state;
      persistReadIds(next);
      return { readIds: next, dismissedPopupIds: nextDismissed };
    }),
  markAllNoticesRead: (notices) =>
    set((state) => {
      const next = { ...state.readIds };
      const nextDismissed = { ...state.dismissedPopupIds };
      for (const n of notices) {
        next[n.id] = true;
        nextDismissed[n.id] = true;
      }
      persistReadIds(next);
      return { readIds: next, dismissedPopupIds: nextDismissed };
    }),
  dismissPopup: (id) =>
    set((state) => ({
      dismissedPopupIds: { ...state.dismissedPopupIds, [id]: true },
    })),
  dismissPopups: (ids) =>
    set((state) => {
      if (ids.length === 0) return state;
      const nextDismissed = { ...state.dismissedPopupIds };
      let changed = false;
      for (const id of ids) {
        if (!nextDismissed[id]) {
          nextDismissed[id] = true;
          changed = true;
        }
      }
      return changed ? { dismissedPopupIds: nextDismissed } : state;
    }),
  dismissStudentFeedbackPopup: (id) =>
    set((state) => ({
      dismissedStudentFeedbackPopupIds: { ...state.dismissedStudentFeedbackPopupIds, [id]: true },
    })),
  dismissStudentFeedbackPopups: (ids) =>
    set((state) => {
      if (ids.length === 0) return state;
      const nextDismissed = { ...state.dismissedStudentFeedbackPopupIds };
      let changed = false;
      for (const id of ids) {
        if (!nextDismissed[id]) {
          nextDismissed[id] = true;
          changed = true;
        }
      }
      return changed ? { dismissedStudentFeedbackPopupIds: nextDismissed } : state;
    }),
  resetNotices: () => {
    persistReadIds({});
    set({ readIds: {}, dismissedPopupIds: {}, dismissedStudentFeedbackPopupIds: {} });
  },
}));

export function isMentorNoticeUnread(
  notice: MentorSubmissionNotification,
  readIds: Record<string, boolean>,
): boolean {
  return Boolean(notice.unreviewed && !readIds[notice.id]);
}
