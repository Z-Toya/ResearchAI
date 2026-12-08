import type {
  ExperimentItem,
  MentorOverviewResponse,
  PlanStageItem,
  RouterMetricsResponse,
  RecommendationItem,
  StageDeliverable,
  StageFileItem,
  TopicChangeItem,
  UserProfile,
} from '@/types/domain';
import { MENTOR_OVERVIEW_SEED } from './fixtures/mentor';
import { PROJECT_A_SEED, type ProjectSeed } from './fixtures/projectA';
import { PROJECT_B_SEED } from './fixtures/projectB';
import { ROUTER_METRICS_SEED } from './fixtures/router';
import { usePlanningGenerationStore } from '@/stores/usePlanningGenerationStore';

export interface MockDbState {
  favorites: Record<string, RecommendationItem[]>;
  current_user: UserProfile;
  projects: Record<string, ProjectSeed>;
  mentor_overview: MentorOverviewResponse;
  router_metrics: RouterMetricsResponse;
  in_flight_qa_keys: Set<string>;
  deliverable_blobs: Record<string, { content: string; mime_type: string; filename: string }>;
  stage_files: Record<string, StageFileItem[]>;
  topic_history: Record<string, TopicChangeItem[]>;
}

function deepClone<T>(val: T): T {
  return JSON.parse(JSON.stringify(val)) as T;
}

export const DEMO_USERS: Record<'student_lin' | 'mentor_zhu' | 'admin', UserProfile> = {
  student_lin: {
    id: 'stu-lin',
    login_name: 'student_lin',
    name: '林同学',
    role: 'student',
    grade: '2025级硕士',
    major: '计算机科学与技术',
  },
  mentor_zhu: {
    id: 'mentor-zhu',
    login_name: 'mentor_zhu',
    name: '朱芳',
    role: 'mentor',
  },
  admin: {
    id: 'admin-1',
    login_name: 'admin',
    name: '模型调度中心',
    role: 'admin',
  },
};

function createInitialState(): MockDbState {
  return {
    favorites: {},
    current_user: deepClone(DEMO_USERS.student_lin),
    projects: {
      'proj-a': deepClone(PROJECT_A_SEED),
      'proj-b': deepClone(PROJECT_B_SEED),
    },
    mentor_overview: deepClone(MENTOR_OVERVIEW_SEED),
    router_metrics: deepClone(ROUTER_METRICS_SEED),
    in_flight_qa_keys: new Set<string>(),
    deliverable_blobs: {},
    stage_files: {},
    topic_history: {},
  };
}

export function resolveMockStageDeliverables(
  projectId: string,
  stage: PlanStageItem,
  experiments: ExperimentItem[],
  onlySyncedExps: boolean,
): StageDeliverable[] {
  const db = getMockDb();
  const stageFiles = db.stage_files[`${projectId}:${stage.id}`] ?? [];
  const merged: StageDeliverable[] = [...(stage.deliverables ?? [])];
  const seen = new Set(merged.map((d) => d.id));
  for (const sf of stageFiles) {
    if (seen.has(sf.id)) continue;
    seen.add(sf.id);
    merged.push({
      id: sf.id,
      stage_id: sf.stage_id,
      filename: sf.file_name,
      mime_type: sf.mime_type || 'application/octet-stream',
      size_bytes: sf.size_bytes,
      note: sf.note || undefined,
      source_type: 'upload',
      synced_to_mentor: Boolean(sf.synced_to_mentor),
      synced_at: sf.synced_at,
      uploaded_at: sf.created_at || '刚刚',
      file_url: `/api/v1/projects/${projectId}/schedule/stages/${sf.stage_id}/files/${sf.id}`,
    });
  }
  if (!onlySyncedExps) return merged;
  const syncedExpIds = new Set(
    experiments.filter((exp) => exp.synced_to_mentor).map((exp) => exp.id),
  );
  return merged.filter((d) => {
    const expId = (d.source_exp_id ?? '').trim();
    if (d.source_type === 'archive' || expId !== '') {
      return Boolean(d.synced_to_mentor) || (expId !== '' && syncedExpIds.has(expId));
    }
    return Boolean(d.synced_to_mentor);
  });
}

export function recordMockTopicChange(projectId: string, item: TopicChangeItem): void {
  const db = getMockDb();
  const prev = db.topic_history[projectId] ?? [];
  db.topic_history[projectId] = [item, ...prev].slice(0, 30);
}

let mockDb: MockDbState = createInitialState();

export function getMockDb(): MockDbState {
  return mockDb;
}

export function resetMockDb(): void {
  mockDb = createInitialState();
  usePlanningGenerationStore.getState().resetAllPlanningGenerationState();
}

export function recomputeProjectStats(proj: ProjectSeed): void {
  const activePapers = proj.papers.filter((p) => p.parse_status !== 'deleted');
  const uniqueExpCodes = new Set(proj.experiments.map((e) => e.exp_code));
  const unreadFb = proj.feedbacks.filter((f) => f.status === 'unread').length;

  proj.overview.stats = {
    paper_count: activePapers.length,
    annotation_count: proj.annotations.length,
    note_count: proj.notes.length,
    experiment_count: uniqueExpCodes.size,
    unread_feedback_count: unreadFb,
  };
  proj.overview.feedbacks = proj.feedbacks;
}

function syncMockProjectProgress(project: ProjectSeed) {
  const stages = project.stages;
  project.overview.recent_tasks = stages.map((s) => ({
    id: s.id,
    task_code: s.task_code,
    title: s.title,
    week_range: s.week_range,
    status: s.status,
    verdict: s.progress_note,
    deliverable: s.deliverable,
  }));
  if (stages.length === 0) {
    project.overview.completion_pct = 0;
    project.overview.current_stage_idx = 0;
    return;
  }
  const score = stages.reduce(
    (acc, s) =>
      acc + (s.status === 'done' ? 100 : s.status === 'in_progress' ? 50 : s.status === 'refining' ? 25 : 0),
    0,
  );
  const pct = Math.floor(score / stages.length);
  project.overview.completion_pct = pct;
  project.overview.current_stage_idx =
    pct >= 100 ? 4 : pct >= 75 ? 3 : pct >= 40 ? 2 : pct >= 15 ? 1 : 0;
}

export function saveMockScheduleVersion(
  project: ProjectSeed,
  stages: PlanStageItem[],
  summary: string,
): string {
  const versions = [project.schedule_version, ...project.plan_versions.map((row) => row.version_tag)];
  const version = `v${1 + Math.max(0, ...versions.map((tag) => Number.parseInt(tag.slice(1), 10) || 0))}.0`;
  project.schedule_version = version;
  project.stages = stages.map((task) => ({ ...task, plan_version: version }));
  project.plan_versions.unshift({
    id: `pv-${project.overview.id}-${version}`,
    version_tag: version,
    change_summary: summary,
    created_at: '刚刚',
    snapshot_tasks: stages.map(({ task_code, title, status, week_range, deliverable, progress_note }) => ({
      task_code, title, status, week_range, deliverable, progress_note,
    })),
  });
  syncMockProjectProgress(project);
  return version;
}

export function saveMockSourceTask(
  project: ProjectSeed,
  source: 'qa' | 'rec',
  sourceId: string,
  title: string,
  deliverable: string,
  progressNote: string,
): PlanStageItem {
  const id = `st-src-${source}-${sourceId}`;
  const existing = project.stages.find((task) => task.id === id);
  if (existing) return existing;

  const prefix = source === 'qa' ? 'Q' : 'S';
  const used = new Set(project.stages.map((task) => task.task_code.toUpperCase()));
  let index = 1;
  let code = `${prefix}01`;
  while (used.has(code)) {
    index++;
    code = `${prefix}${String(index).padStart(2, '0')}`;
  }
  const stage: PlanStageItem = {
    id,
    project_id: project.overview.id,
    task_code: code,
    title,
    week_range: '第7—8周',
    start_slot: 3,
    span_slots: 1,
    deliverable,
    status: 'pending',
    progress_note: progressNote,
    plan_version: project.schedule_version,
  };
  stage.plan_version = saveMockScheduleVersion(project, [...project.stages, stage], `新增来源关联任务 ${code}`);
  return stage;
}
