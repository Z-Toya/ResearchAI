import { apiFetch } from '@/services/http';
import type {
  CandidateTopic,
  DeepSeekModelPreference,
  FixedTopicAnalysis,
  FixedTopicAnalysisResult,
  GenerateCandidatesResult,
  ManualSelectedTopicPayload,
  MentorMode,
  PlanningConfig,
  PlanningStageDraft,
  PlanWeightMode,
  QaPlanningIdeaPayload,
  QaPlanningIdeaResult,
  UnselectCandidateResult,
} from '@/types/domain';

export function getPlanningConfig(projectId: string): Promise<PlanningConfig> {
  return apiFetch<PlanningConfig>(`/api/v1/projects/${projectId}/planning/config`, {
    projectId,
  });
}

export function updatePlanningConfig(
  projectId: string,
  payload: Partial<PlanningConfig> & {
    mentor_mode?: MentorMode;
    clear_old_candidates?: boolean;
    fixed_analysis?: FixedTopicAnalysis;
    manual_selected_topic?: ManualSelectedTopicPayload;
  },
): Promise<PlanningConfig> {
  return apiFetch<PlanningConfig>(`/api/v1/projects/${projectId}/planning/config`, {
    method: 'PUT',
    projectId,
    body: payload,
  });
}

export function listCandidates(projectId: string, mode: PlanWeightMode, pending = false): Promise<CandidateTopic[]> {
  return apiFetch<CandidateTopic[]>(
    `/api/v1/projects/${projectId}/planning/candidates?mode=${encodeURIComponent(mode)}${pending ? '&pending=true' : ''}`,
    { projectId },
  );
}

export function approveCandidate(projectId: string, candidateId: string): Promise<CandidateTopic> {
  return apiFetch<CandidateTopic>(`/api/v1/projects/${projectId}/planning/candidates/${candidateId}/approve`, {
    method: 'POST',
    projectId,
  });
}

export function adjustCandidateScore(
  projectId: string,
  candidateId: string,
  body: { score_meaning?: number; score_innovation?: number; reason: string },
): Promise<CandidateTopic> {
  return apiFetch<CandidateTopic>(`/api/v1/projects/${projectId}/planning/candidates/${candidateId}/score-adjustments`, {
    method: 'POST',
    projectId,
    body,
  });
}

export function createCandidate(
  projectId: string,
  payload: { title: string; source_tag: string; reason: string; focus_mode?: PlanWeightMode },
): Promise<CandidateTopic> {
  return apiFetch<CandidateTopic>(`/api/v1/projects/${projectId}/planning/candidates`, {
    method: 'POST',
    projectId,
    body: payload,
  });
}

export function deleteCandidate(
  projectId: string,
  candidateId: string,
): Promise<{ deleted: boolean }> {
  return apiFetch<{ deleted: boolean }>(
    `/api/v1/projects/${projectId}/planning/candidates/${candidateId}`,
    {
      method: 'DELETE',
      projectId,
    },
  );
}

export function generateCandidates(
  projectId: string,
  payload: {
    prompt?: string;
    mentor_topic_detail?: string;
    keywords?: string;
    target_type?: 'topic' | 'method';
    count?: number;
    include_papers?: boolean;
    include_notes?: boolean;
    replace_existing?: boolean;
    mode?: PlanWeightMode;
    model?: string;
    model_preference?: DeepSeekModelPreference;
  },
): Promise<GenerateCandidatesResult> {
  return apiFetch<GenerateCandidatesResult>(
    `/api/v1/projects/${projectId}/planning/candidates/generate`,
    {
      method: 'POST',
      projectId,
      body: payload,
    },
  );
}

export function analyzeFixedTopic(
  projectId: string,
  payload: {
    mentor_topic_detail?: string;
    keywords?: string;
    prompt?: string;
    include_papers?: boolean;
    include_notes?: boolean;
    model?: string;
    model_preference?: DeepSeekModelPreference;
  },
): Promise<FixedTopicAnalysisResult> {
  return apiFetch<FixedTopicAnalysisResult>(
    `/api/v1/projects/${projectId}/planning/fixed-analysis`,
    {
      method: 'POST',
      projectId,
      body: payload,
    },
  );
}

export function importQaIdeaToPlanning(
  projectId: string,
  payload: QaPlanningIdeaPayload,
): Promise<QaPlanningIdeaResult> {
  return apiFetch<QaPlanningIdeaResult>(
    `/api/v1/projects/${projectId}/planning/qa-ideas`,
    {
      method: 'POST',
      projectId,
      body: { ...payload },
    },
  );
}

export function selectCandidate(
  projectId: string,
  candidateId: string,
  subQuestion?: string,
  options?: { select_as_method?: boolean },
): Promise<{ selected_candidate_id: string; research_question: string }> {
  const body: Record<string, unknown> = {};
  if (subQuestion) body.sub_question = subQuestion;
  if (options?.select_as_method) body.select_as_method = true;
  return apiFetch<{ selected_candidate_id: string; research_question: string }>(
    `/api/v1/projects/${projectId}/planning/candidates/${candidateId}/select`,
    {
      method: 'POST',
      projectId,
      body,
    },
  );
}

export function unselectCandidate(
  projectId: string,
  candidateId: string,
): Promise<UnselectCandidateResult> {
  return apiFetch<UnselectCandidateResult>(
    `/api/v1/projects/${projectId}/planning/candidates/${candidateId}/unselect`,
    {
      method: 'POST',
      projectId,
      body: {},
    },
  );
}

export function generatePlanningStages(
  projectId: string,
  payload?: {
    prompt?: string;
    total_weeks?: number;
    stage_count?: number;
    include_papers?: boolean;
    include_notes?: boolean;
    include_quick_validation_phase?: boolean;
    model?: string;
    model_preference?: DeepSeekModelPreference;
    force_regenerate?: boolean;
    reset_locked?: boolean;
  },
): Promise<PlanningStageDraft[]> {
  return apiFetch<PlanningStageDraft[]>(`/api/v1/projects/${projectId}/planning/stages/generate`, {
    method: 'POST',
    projectId,
    body: payload ?? {},
  });
}

export function confirmPlanningStages(
  projectId: string,
  drafts: PlanningStageDraft[],
  options?: { reset_locked?: boolean; replace_stages?: boolean },
): Promise<{ version_tag: string; count: number }> {
  return apiFetch<{ version_tag: string; count: number }>(
    `/api/v1/projects/${projectId}/planning/stages/confirm`,
    {
      method: 'POST',
      projectId,
      body: {
        base_version: drafts[0]?.base_version,
        reset_locked: options?.reset_locked,
        replace_stages: options?.replace_stages,
        stages: drafts,
      },
    },
  );
}
