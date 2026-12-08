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

// Controller identity is the request owner. Aborting transport alone cannot
// prevent a response or rejection already queued from settling afterwards.
function beginRequest(controllers: Map<string, AbortController>, projectId: string) {
  const previous = controllers.get(projectId);
  const ctrl = new AbortController();
  controllers.set(projectId, ctrl);
  previous?.abort();
  return ctrl;
}

function retireRequest(controllers: Map<string, AbortController>, projectId: string) {
  const ctrl = controllers.get(projectId);
  controllers.delete(projectId);
  ctrl?.abort();
  return Boolean(ctrl);
}

function ownsRequest(controllers: Map<string, AbortController>, projectId: string, ctrl: AbortController) {
  return controllers.get(projectId) === ctrl && !ctrl.signal.aborted;
}

function finishRequest(controllers: Map<string, AbortController>, projectId: string, ctrl: AbortController) {
  if (controllers.get(projectId) === ctrl) controllers.delete(projectId);
}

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
    const active = [...candidateControllers.values(), ...stageControllers.values()];
    candidateControllers.clear();
    stageControllers.clear();
    for (const ctrl of active) ctrl.abort();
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
    const ctrl = beginRequest(candidateControllers, projectId);
    const isCurrent = () => ownsRequest(candidateControllers, projectId, ctrl);
    set((state) => ({
      candidateRunning: { ...state.candidateRunning, [projectId]: true },
    }));

    try {
      const res = await generateCandidates(projectId, payload, ctrl.signal);
      if (!isCurrent()) return;
      set((state) => ({
        candidateRunning: { ...state.candidateRunning, [projectId]: false },
        lastCandMeta: { ...state.lastCandMeta, [projectId]: res.meta },
      }));
      if (!isCurrent()) return;
      void queryClient.invalidateQueries({ queryKey: ['p', projectId, 'candidates'] });
      if (!isCurrent()) return;
      void queryClient.invalidateQueries({ queryKey: qk.planningConfig(projectId) });
      if (!isCurrent()) return;
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });

      const trackLabel = mode === 'academic' ? '学术深造向' : '工程就业向';
      const isMethodRes = res.items.some((item) => item.candidate_kind === 'method');
      if (!isCurrent()) return;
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
      if (!isCurrent()) return;
      set((state) => ({
        candidateRunning: { ...state.candidateRunning, [projectId]: false },
      }));
      if (!isCurrent() || (err instanceof DOMException && err.name === 'AbortError')) return;
      const action = classifyApiError(err, { scene: 'planning' });
      if (!isCurrent()) return;
      useUiStore
        .getState()
        .pushToast(
          action.kind === 'toast' || action.kind === 'error_state'
            ? action.message
            : 'AI 推荐方案生成失败',
          'error',
        );
    } finally {
      finishRequest(candidateControllers, projectId, ctrl);
    }
  },

  startFixedTopicAnalysis: async ({ projectId, queryClient, payload }) => {
    const ctrl = beginRequest(candidateControllers, projectId);
    const isCurrent = () => ownsRequest(candidateControllers, projectId, ctrl);
    set((state) => ({
      candidateRunning: { ...state.candidateRunning, [projectId]: true },
    }));

    try {
      const res = await analyzeFixedTopic(projectId, payload, ctrl.signal);
      if (!isCurrent()) return;
      set((state) => ({
        candidateRunning: { ...state.candidateRunning, [projectId]: false },
        lastFixedResult: { ...state.lastFixedResult, [projectId]: res },
      }));
      if (!isCurrent()) return;
      void queryClient.invalidateQueries({ queryKey: qk.planningConfig(projectId) });
      if (!isCurrent()) return;
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      if (!isCurrent()) return;
      useUiStore
        .getState()
        .pushToast(
          `模型 ${res.meta.model_name} 已完成指定课题实现方法与研究意义分析`,
          'success',
        );
    } catch (err) {
      if (!isCurrent()) return;
      set((state) => ({
        candidateRunning: { ...state.candidateRunning, [projectId]: false },
      }));
      if (!isCurrent() || (err instanceof DOMException && err.name === 'AbortError')) return;
      const action = classifyApiError(err, { scene: 'planning' });
      if (!isCurrent()) return;
      useUiStore
        .getState()
        .pushToast(
          action.kind === 'toast' || action.kind === 'error_state'
            ? action.message
            : '分析指定课题失败，请先补全老师指定的课题内容',
          'error',
        );
    } finally {
      finishRequest(candidateControllers, projectId, ctrl);
    }
  },

  stopCandidateGeneration: (projectId) => {
    if (retireRequest(candidateControllers, projectId)) {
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
    const ctrl = beginRequest(stageControllers, projectId);
    const isCurrent = () => ownsRequest(stageControllers, projectId, ctrl);
    set((state) => ({
      stageRunning: { ...state.stageRunning, [projectId]: true },
    }));

    try {
      const nextDrafts = await generatePlanningStages(projectId, payload, ctrl.signal);
      if (!isCurrent()) return;
      const normalized = nextDrafts.map((d) => ({ ...d, deliverable: d.deliverable ?? '' }));
      set((state) => ({
        stageRunning: { ...state.stageRunning, [projectId]: false },
        generatedStageDrafts: { ...state.generatedStageDrafts, [projectId]: normalized },
        stageUnlockedFlag: { ...state.stageUnlockedFlag, [projectId]: Boolean(unlocked) },
      }));
      if (!isCurrent()) return;
      queryClient.setQueryData(qk.planningStagesDraft(projectId), normalized);
      const usedModel = normalized[0]?.ai_model || fallbackModelLabel || 'AI';
      if (!isCurrent()) return;
      useUiStore
        .getState()
        .pushToast(
          `AI 智能体 (${usedModel}) 已结合课题方向与时间约束生成 ${normalized.length} 个阶段计划，可直接查看编辑或确认写入排期`,
          'success',
        );
    } catch (err) {
      if (!isCurrent()) return;
      set((state) => ({
        stageRunning: { ...state.stageRunning, [projectId]: false },
      }));
      if (!isCurrent() || (err instanceof DOMException && err.name === 'AbortError')) return;
      const action = classifyApiError(err, { scene: 'planning' });
      if (!isCurrent()) return;
      useUiStore
        .getState()
        .pushToast(
          action.kind === 'toast' || action.kind === 'error_state'
            ? action.message
            : 'AI 生成阶段计划失败',
          'error',
        );
    } finally {
      finishRequest(stageControllers, projectId, ctrl);
    }
  },

  stopStageGeneration: (projectId) => {
    if (retireRequest(stageControllers, projectId)) {
      set((state) => ({
        stageRunning: { ...state.stageRunning, [projectId]: false },
      }));
      useUiStore.getState().pushToast('已停止阶段计划 AI 生成', 'default');
    }
  },
}));
