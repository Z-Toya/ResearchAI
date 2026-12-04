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
  markNoticeRead: (id: string) => void;
  markProjectNoticesRead: (projectId: string, notices: MentorSubmissionNotification[]) => void;
  markAllNoticesRead: (notices: MentorSubmissionNotification[]) => void;
  dismissPopup: (id: string) => void;
  resetNotices: () => void;
}

export const useMentorNoticeStore = create<MentorNoticeState>((set) => ({
  readIds: loadInitialReadIds(),
  dismissedPopupIds: {},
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
  markProjectNoticesRead: (projectId, notices) =>
    set((state) => {
      const next = { ...state.readIds };
      const nextDismissed = { ...state.dismissedPopupIds };
      let changed = false;
      for (const n of notices) {
        if (n.project_id === projectId && !next[n.id]) {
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
  resetNotices: () => {
    persistReadIds({});
    set({ readIds: {}, dismissedPopupIds: {} });
  },
}));

export function isMentorNoticeUnread(
  notice: MentorSubmissionNotification,
  readIds: Record<string, boolean>,
): boolean {
  return Boolean(notice.unreviewed && !readIds[notice.id]);
}
