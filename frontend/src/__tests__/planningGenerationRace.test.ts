import { QueryClient } from '@tanstack/react-query';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { analyzeFixedTopic, generateCandidates, generatePlanningStages } from '@/services/api/planning';
import { qk } from '@/services/queryKeys';
import { usePlanningGenerationStore } from '@/stores/usePlanningGenerationStore';
import { useUiStore } from '@/stores/useUiStore';
import type { AIGenerationMeta, FixedTopicAnalysisResult, GenerateCandidatesResult, PlanningStageDraft } from '@/types/domain';

vi.mock('@/services/api/planning', () => ({
  analyzeFixedTopic: vi.fn(),
  generateCandidates: vi.fn(),
  generatePlanningStages: vi.fn(),
}));

// Deliberately settle after abort to exercise the request-owner guard, not just fetch cancellation.
function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (error: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

const projectId = 'proj-a';
const state = usePlanningGenerationStore.getState;
const meta = (model_name: string): AIGenerationMeta => ({ source: 'live', model_name, latency_ms: 1 });
const candidateResult = (model: string): GenerateCandidatesResult => ({ items: [], meta: meta(model) });
const fixedResult = (model: string): FixedTopicAnalysisResult => ({
  meta: meta(model),
  analysis: {
    specified_topic: 'topic', refined_question: '', academic_significance: '',
    practical_significance: '', literature_connection: '', implementation_steps: [],
    key_challenges_and_fixes: '', updated_at: '', model_used: model,
  },
});
const stageResult = (title: string): PlanningStageDraft[] => [{
  id: '1', stage_label: 'Stage 1', task_code: 'A1', title, week_range: '1–2',
  description: '', status: 'pending',
}];

afterEach(() => {
  state().resetAllPlanningGenerationState();
  vi.restoreAllMocks();
  vi.resetAllMocks();
});

describe('planning generation request ownership', () => {
  it('ignores an old candidate success when fixed-topic analysis replaces it', async () => {
    const old = deferred<GenerateCandidatesResult>();
    const current = deferred<FixedTopicAnalysisResult>();
    vi.mocked(generateCandidates).mockReturnValueOnce(old.promise);
    vi.mocked(analyzeFixedTopic).mockReturnValueOnce(current.promise);
    const queryClient = new QueryClient();
    const invalidate = vi.spyOn(queryClient, 'invalidateQueries');
    const toast = vi.spyOn(useUiStore.getState(), 'pushToast').mockImplementation(() => {});
    const oldRun = state().startCandidateGeneration({ projectId, queryClient, mode: 'job', payload: {} });
    const currentRun = state().startFixedTopicAnalysis({ projectId, queryClient, payload: {} });

    expect(vi.mocked(generateCandidates).mock.calls[0]?.[2]?.aborted).toBe(true);
    old.resolve(candidateResult('old'));
    await oldRun;
    expect(state().candidateRunning[projectId]).toBe(true);
    expect(state().lastCandMeta[projectId]).toBeUndefined();
    expect(invalidate).not.toHaveBeenCalled();
    expect(toast).not.toHaveBeenCalled();

    const result = fixedResult('current');
    current.resolve(result);
    await currentRun;
    expect(state().candidateRunning[projectId]).toBe(false);
    expect(state().lastFixedResult[projectId]).toBe(result);
    expect(invalidate).toHaveBeenCalledTimes(2);
    expect(toast).toHaveBeenCalledOnce();
  });

  it('keeps a replacement busy when a canceled fixed-topic request rejects late', async () => {
    const old = deferred<FixedTopicAnalysisResult>();
    const current = deferred<GenerateCandidatesResult>();
    vi.mocked(analyzeFixedTopic).mockReturnValueOnce(old.promise);
    vi.mocked(generateCandidates).mockReturnValueOnce(current.promise);
    const queryClient = new QueryClient();
    const toast = vi.spyOn(useUiStore.getState(), 'pushToast').mockImplementation(() => {});
    const oldRun = state().startFixedTopicAnalysis({ projectId, queryClient, payload: {} });
    state().stopCandidateGeneration(projectId);
    const currentRun = state().startCandidateGeneration({ projectId, queryClient, mode: 'job', payload: {} });

    old.reject(new Error('late network error'));
    await oldRun;
    expect(state().candidateRunning[projectId]).toBe(true);
    expect(toast.mock.calls.map((call) => call[1])).toEqual(['default']);
    current.resolve(candidateResult('current'));
    await currentRun;
    expect(state().lastCandMeta[projectId]?.model_name).toBe('current');
  });

  it('ignores canceled stage success and stale stage failure without replacing cached drafts or finishing a newer run', async () => {
    const stopped = deferred<PlanningStageDraft[]>();
    const superseded = deferred<PlanningStageDraft[]>();
    const current = deferred<PlanningStageDraft[]>();
    vi.mocked(generatePlanningStages).mockReturnValueOnce(stopped.promise)
      .mockReturnValueOnce(superseded.promise).mockReturnValueOnce(current.promise);
    const queryClient = new QueryClient();
    const cached = stageResult('prior drafts');
    queryClient.setQueryData(qk.planningStagesDraft(projectId), cached);
    const toast = vi.spyOn(useUiStore.getState(), 'pushToast').mockImplementation(() => {});
    const args = { projectId, queryClient, payload: {} };
    const stoppedRun = state().startStageGeneration({ ...args, unlocked: true });
    state().stopStageGeneration(projectId);
    const supersededRun = state().startStageGeneration(args);
    const currentRun = state().startStageGeneration(args);

    stopped.resolve(stageResult('canceled'));
    superseded.reject(new Error('late provider error'));
    await Promise.all([stoppedRun, supersededRun]);
    expect(state().stageRunning[projectId]).toBe(true);
    expect(state().generatedStageDrafts[projectId]).toBeUndefined();
    expect(state().stageUnlockedFlag[projectId]).toBeUndefined();
    expect(queryClient.getQueryData(qk.planningStagesDraft(projectId))).toEqual(cached);
    expect(toast.mock.calls.map((call) => call[1])).toEqual(['default']);

    current.resolve(stageResult('current'));
    await currentRun;
    expect(state().stageRunning[projectId]).toBe(false);
    expect(state().stageUnlockedFlag[projectId]).toBe(false);
    expect(queryClient.getQueryData(qk.planningStagesDraft(projectId))).toEqual([
      { ...stageResult('current')[0], deliverable: '' },
    ]);
    expect(toast.mock.calls.map((call) => call[1])).toEqual(['default', 'success']);
  });

  it('does not resurrect cleared records or cache after reset', async () => {
    const fixed = deferred<FixedTopicAnalysisResult>();
    const stages = deferred<PlanningStageDraft[]>();
    vi.mocked(analyzeFixedTopic).mockReturnValueOnce(fixed.promise);
    vi.mocked(generatePlanningStages).mockReturnValueOnce(stages.promise);
    const queryClient = new QueryClient();
    const invalidate = vi.spyOn(queryClient, 'invalidateQueries');
    const toast = vi.spyOn(useUiStore.getState(), 'pushToast').mockImplementation(() => {});
    const args = { projectId, queryClient, payload: {} };
    const fixedRun = state().startFixedTopicAnalysis(args);
    const stageRun = state().startStageGeneration({ ...args, unlocked: true });

    state().resetAllPlanningGenerationState();
    fixed.resolve(fixedResult('old account'));
    stages.resolve(stageResult('old account'));
    await Promise.all([fixedRun, stageRun]);
    expect(state().candidateRunning).toEqual({});
    expect(state().stageRunning).toEqual({});
    expect(state().lastFixedResult).toEqual({});
    expect(state().generatedStageDrafts).toEqual({});
    expect(state().stageUnlockedFlag).toEqual({});
    expect(queryClient.getQueryData(qk.planningStagesDraft(projectId))).toBeUndefined();
    expect(invalidate).not.toHaveBeenCalled();
    expect(toast).not.toHaveBeenCalled();
  });
});
