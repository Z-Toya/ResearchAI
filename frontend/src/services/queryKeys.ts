import type { PlanWeightMode } from '@/types/domain';

export const qk = {
  planningMaterials: (projectId: string, selection: string[] | undefined, offset: number) => ['p', projectId, 'planning-materials', selection === undefined ? 'all' : selection.join(','), offset] as const,
  me: () => ['global', 'me'] as const,
  aiModels: () => ['global', 'ai-models'] as const,
  projects: () => ['global', 'projects'] as const,

  // All project-scoped keys start with ['p', projectId, ...]
  projectOverview: (projectId: string) => ['p', projectId, 'overview'] as const,
  papers: (projectId: string) => ['p', projectId, 'papers'] as const,
  paperDetail: (projectId: string, paperId: string) => ['p', projectId, 'paper', paperId] as const,
  paperPages: (projectId: string, paperId: string, rangeKey = 'default') =>
    ['p', projectId, 'paper-pages', paperId, rangeKey] as const,
  paperKeypoints: (projectId: string, paperId: string) => ['p', projectId, 'paper-keypoints', paperId] as const,
  paperCompare: (projectId: string, ids: string[]) => ['p', projectId, 'paper-compare', ids.join(',')] as const,
  search: (projectId: string, query: string, layers: string[]) =>
    ['p', projectId, 'search', query, layers.join(',')] as const,
  annotations: (projectId: string, paperId?: string) =>
    ['p', projectId, 'annotations', paperId ?? 'all'] as const,
  annotationsPrefix: (projectId: string) => ['p', projectId, 'annotations'] as const,
  notes: (projectId: string) => ['p', projectId, 'notes'] as const,
  noteDetail: (projectId: string, noteId: string) => ['p', projectId, 'note', noteId] as const,
  noteDetailPrefix: (projectId: string) => ['p', projectId, 'note'] as const,
  planningConfig: (projectId: string) => ['p', projectId, 'planning-config'] as const,
  candidates: (projectId: string, mode: PlanWeightMode) => ['p', projectId, 'candidates', mode] as const,
  candidatesPrefix: (projectId: string) => ['p', projectId, 'candidates'] as const,
  pendingCandidates: (projectId: string, mode: PlanWeightMode, scope: string) =>
    ['p', projectId, 'candidates', 'pending', mode, scope] as const,
  planningStagesDraft: (projectId: string) => ['p', projectId, 'planning-stages-draft'] as const,
  schedule: (projectId: string) => ['p', projectId, 'schedule'] as const,
  scheduleVersions: (projectId: string) => ['p', projectId, 'schedule-versions'] as const,
  scheduleArchiveMaterials: (projectId: string) => ['p', projectId, 'schedule-archive-materials'] as const,
  stageFiles: (projectId: string, stageId: string) =>
    ['p', projectId, 'stage-files', stageId] as const,
  experiments: (projectId: string) => ['p', projectId, 'experiments'] as const,
  experimentDetail: (projectId: string, expId: string) => ['p', projectId, 'experiment', expId] as const,
  experimentDetailPrefix: (projectId: string) => ['p', projectId, 'experiment'] as const,
  reports: (projectId: string) => ['p', projectId, 'reports'] as const,
  recommendations: (projectId: string) => ['p', projectId, 'recommendations'] as const,
  favorites: (projectId: string) => ['p', projectId, 'favorites'] as const,
  qaArchivedSessions: (projectId: string) => ['p', projectId, 'qa-sessions', 'archived'] as const,
  feedbacks: (projectId: string) => ['p', projectId, 'feedbacks'] as const,
  qaSessions: (projectId: string) => ['p', projectId, 'qa-sessions'] as const,
  qaMessages: (projectId: string, sessionId: string) => ['p', projectId, 'qa-messages', sessionId] as const,

  // Mentor & Router views
  mentorOverview: () => ['mentor', 'overview'] as const,
  mentorInspect: (projectId: string) => ['mentor', 'project-inspect', projectId] as const,
  mentorPrivateCheck: (projectId: string) => ['mentor', 'private-check', projectId] as const,
  mentorFeedbacks: (projectId: string) => ['mentor', 'feedbacks', projectId] as const,
  routerMetrics: (projectId?: string, range?: string) => ['router', 'metrics', projectId ?? 'all', range ?? '30d'] as const,
};
