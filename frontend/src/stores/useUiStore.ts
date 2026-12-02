import { create } from 'zustand';
import type { ViewMode } from '@/types/domain';

export interface QuickQaContext {
  paper_id?: string;
  paper_code?: string;
  page_no?: number;
  experiment_id?: string;
  experiment_label?: string;
  note_id?: string;
  preset_query?: string;
}

export interface ToastItem {
  id: string;
  message: string;
  tone: 'default' | 'success' | 'warning' | 'error';
}

interface UiState {
  view_mode: ViewMode;
  quick_qa_open: boolean;
  quick_qa_context: QuickQaContext | null;
  toasts: ToastItem[];
  rag_degraded: boolean;
  last_project_id: string | null;
  setViewMode: (mode: ViewMode) => void;
  openQuickQa: (ctx?: QuickQaContext | null) => void;
  closeQuickQa: () => void;
  pushToast: (message: string, tone?: ToastItem['tone']) => void;
  dismissToast: (id: string) => void;
  setRagDegraded: (degraded: boolean) => void;
  setLastProjectId: (projectId: string | null) => void;
}

export const useUiStore = create<UiState>((set) => ({
  view_mode: 'student',
  quick_qa_open: false,
  quick_qa_context: null,
  toasts: [],
  rag_degraded: false,
  last_project_id: null,

  setViewMode: (mode) => set({ view_mode: mode }),

  openQuickQa: (ctx = null) =>
    set({
      quick_qa_open: true,
      quick_qa_context: ctx ?? null,
    }),

  closeQuickQa: () =>
    set({
      quick_qa_open: false,
      quick_qa_context: null,
    }),

  pushToast: (message, tone = 'default') => {
    const id = `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
    set((state) => ({
      toasts: [...state.toasts.slice(-3), { id, message, tone }],
    }));
    if (typeof window !== 'undefined') {
      window.setTimeout(() => {
        set((state) => ({
          toasts: state.toasts.filter((t) => t.id !== id),
        }));
      }, 3200);
    }
  },

  dismissToast: (id) =>
    set((state) => ({
      toasts: state.toasts.filter((t) => t.id !== id),
    })),

  setRagDegraded: (degraded) => set({ rag_degraded: degraded }),

  setLastProjectId: (projectId) => set({ last_project_id: projectId }),
}));
