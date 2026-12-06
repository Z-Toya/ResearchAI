import type { QueryClient } from '@tanstack/react-query';
import { create } from 'zustand';
import {
  analyzeFixedTopic,
  generateCandidates,
  generatePlanningStages,
} from '@/services/api/planning';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';
import type {
  AIGenerationMeta,
  FixedTopicAnalysisResult,
  PlanWeightMode,
  PlanningStageDraft,
} from '@/types/domain';

const candidateControllers = new Map<string, AbortController>();
const stageControllers = new Map<string, AbortController>();

interface PlanningGenerationState {
  candidateRunning: Record<string, boolean>;
  lastFixedResult: Record<string, FixedTopicAnalysisResult | null>;
  lastCandMeta: Record<string, AIGenerationMeta | null>;

  stageRunning: Record<string, boolean>;
  generatedStageDrafts: Record<string, PlanningStageDraft[] | undefined>;
  stageUnlockedFlag: Record<string, boolean>;

  clearGeneratedStageDrafts: (projectId: string) => void;
  resetAllPlanningGenerationState: () => void;

  startCandidateGeneration: (args: {
    projectId: string;
    queryClient: QueryClient;
    mode: PlanWeightMode;
    payload: Parameters<typeof generateCandidates>[1];
  }) => Promise<void>;

  startFixedTopicAnalysis: (args: {
    projectId: string;
    queryClient: QueryClient;
    payload: Parameters<typeof analyzeFixedTopic>[1];
  }) => Promise<void>;

  stopCandidateGeneration: (projectId: string) => void;

  startStageGeneration: (args: {
    projectId: string;
    queryClient: QueryClient;
    fallbackModelLabel?: string;
    unlocked?: boolean;
    payload: NonNullable<Parameters<typeof generatePlanningStages>[1]>;
  }) => Promise<void>;

  stopStageGeneration: (projectId: string) => void;
}

export const usePlanningGenerationStore = create<PlanningGenerationState>((set) => ({
  candidateRunning: {},
  lastFixedResult: {},
  lastCandMeta: {},

  stageRunning: {},
  generatedStageDrafts: {},
  stageUnlockedFlag: {},

  clearGeneratedStageDrafts: (projectId) =>
    set((state) => ({
      generatedStageDrafts: { ...state.generatedStageDrafts, [projectId]: undefined },
      stageUnlockedFlag: { ...state.stageUnlockedFlag, [projectId]: false },
    })),

  resetAllPlanningGenerationState: () => {
    for (const ctrl of candidateControllers.values()) ctrl.abort();
    for (const ctrl of stageControllers.values()) ctrl.abort();
    candidateControllers.clear();
    stageControllers.clear();
    set({
      candidateRunning: {},
      lastFixedResult: {},
      lastCandMeta: {},
      stageRunning: {},
      generatedStageDrafts: {},
      stageUnlockedFlag: {},
    });
  },

  startCandidateGeneration: async ({ projectId, queryClient, mode, payload }) => {
    candidateControllers.get(projectId)?.abort();
    const ctrl = new AbortController();
    candidateControllers.set(projectId, ctrl);
    set((state) => ({
      candidateRunning: { ...state.candidateRunning, [projectId]: true },
    }));

    try {
      const res = await generateCandidates(projectId, payload, ctrl.signal);
      if (candidateControllers.get(projectId) === ctrl) {
        candidateControllers.delete(projectId);
      }
      set((state) => ({
        candidateRunning: { ...state.candidateRunning, [projectId]: false },
        lastCandMeta: { ...state.lastCandMeta, [projectId]: res.meta },
      }));
      void queryClient.invalidateQueries({ queryKey: ['p', projectId, 'candidates'] });
      void queryClient.invalidateQueries({ queryKey: qk.planningConfig(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });

      const trackLabel = mode === 'academic' ? '学术深造向' : '工程就业向';
      const isMethodRes = res.items.some((item) => item.candidate_kind === 'method');
      useUiStore
        .getState()
        .pushToast(
          isMethodRes
            ? `模型 ${res.meta.model_name} 已围绕当前具体课题与文献生成 ${res.items.length} 套实现方法方案并完成适配度评分`
            : res.items.some((item) => item.pending_review)
              ? `已生成 ${res.items.length} 个「${trackLabel}」待确认方向（原有卡片已保留）`
              : `模型 ${res.meta.model_name} 已新增 ${res.items.length} 个「${trackLabel}」推荐方向（原有卡片已保留）`,
          'success',
        );
    } catch (err) {
      if (candidateControllers.get(projectId) === ctrl) {
        candidateControllers.delete(projectId);
      }
      set((state) => ({
        candidateRunning: { ...state.candidateRunning, [projectId]: false },
      }));
      if (err instanceof DOMException && err.name === 'AbortError') return;
      const action = classifyApiError(err, { scene: 'planning' });
      useUiStore
        .getState()
        .pushToast(
          action.kind === 'toast' || action.kind === 'error_state'
            ? action.message
            : 'AI 推荐方案生成失败',
          'error',
        );
    }
  },

  startFixedTopicAnalysis: async ({ projectId, queryClient, payload }) => {
    candidateControllers.get(projectId)?.abort();
    const ctrl = new AbortController();
    candidateControllers.set(projectId, ctrl);
    set((state) => ({
      candidateRunning: { ...state.candidateRunning, [projectId]: true },
    }));

    try {
      const res = await analyzeFixedTopic(projectId, payload, ctrl.signal);
      if (candidateControllers.get(projectId) === ctrl) {
        candidateControllers.delete(projectId);
      }
      set((state) => ({
        candidateRunning: { ...state.candidateRunning, [projectId]: false },
        lastFixedResult: { ...state.lastFixedResult, [projectId]: res },
      }));
      void queryClient.invalidateQueries({ queryKey: qk.planningConfig(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      useUiStore
        .getState()
        .pushToast(
          `模型 ${res.meta.model_name} 已完成指定课题实现方法与研究意义分析`,
          'success',
        );
    } catch (err) {
      if (candidateControllers.get(projectId) === ctrl) {
        candidateControllers.delete(projectId);
      }
      set((state) => ({
        candidateRunning: { ...state.candidateRunning, [projectId]: false },
      }));
      if (err instanceof DOMException && err.name === 'AbortError') return;
      const action = classifyApiError(err, { scene: 'planning' });
      useUiStore
        .getState()
        .pushToast(
          action.kind === 'toast' || action.kind === 'error_state'
            ? action.message
            : '分析指定课题失败，请先补全老师指定的课题内容',
          'error',
        );
    }
  },

  stopCandidateGeneration: (projectId) => {
    const ctrl = candidateControllers.get(projectId);
    if (ctrl) {
      ctrl.abort();
      candidateControllers.delete(projectId);
      set((state) => ({
        candidateRunning: { ...state.candidateRunning, [projectId]: false },
      }));
      useUiStore.getState().pushToast('已终止本次 AI 科研规划生成', 'default');
    }
  },

  startStageGeneration: async ({
    projectId,
    queryClient,
    fallbackModelLabel,
    unlocked,
    payload,
  }) => {
    stageControllers.get(projectId)?.abort();
    const ctrl = new AbortController();
    stageControllers.set(projectId, ctrl);
    set((state) => ({
      stageRunning: { ...state.stageRunning, [projectId]: true },
    }));

    try {
      const nextDrafts = await generatePlanningStages(projectId, payload, ctrl.signal);
      if (stageControllers.get(projectId) === ctrl) {
        stageControllers.delete(projectId);
      }
      const normalized = nextDrafts.map((d) => ({ ...d, deliverable: d.deliverable ?? '' }));
      queryClient.setQueryData(qk.planningStagesDraft(projectId), normalized);
      set((state) => ({
        stageRunning: { ...state.stageRunning, [projectId]: false },
        generatedStageDrafts: { ...state.generatedStageDrafts, [projectId]: normalized },
        stageUnlockedFlag: { ...state.stageUnlockedFlag, [projectId]: Boolean(unlocked) },
      }));
      const usedModel = normalized[0]?.ai_model || fallbackModelLabel || 'AI';
      useUiStore
        .getState()
        .pushToast(
          `AI 智能体 (${usedModel}) 已结合课题方向与时间约束生成 ${normalized.length} 个阶段计划，可直接查看编辑或确认写入排期`,
          'success',
        );
    } catch (err) {
      if (stageControllers.get(projectId) === ctrl) {
        stageControllers.delete(projectId);
      }
      set((state) => ({
        stageRunning: { ...state.stageRunning, [projectId]: false },
      }));
      if (err instanceof DOMException && err.name === 'AbortError') return;
      const action = classifyApiError(err, { scene: 'planning' });
      useUiStore
        .getState()
        .pushToast(
          action.kind === 'toast' || action.kind === 'error_state'
            ? action.message
            : 'AI 生成阶段计划失败',
          'error',
        );
    }
  },

  stopStageGeneration: (projectId) => {
    const ctrl = stageControllers.get(projectId);
    if (ctrl) {
      ctrl.abort();
      stageControllers.delete(projectId);
      set((state) => ({
        stageRunning: { ...state.stageRunning, [projectId]: false },
      }));
      useUiStore.getState().pushToast('已停止阶段计划 AI 生成', 'default');
    }
  },
}));
