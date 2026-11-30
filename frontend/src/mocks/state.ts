import type { MentorOverviewResponse, RouterMetricsResponse, UserProfile } from '@/types/domain';
import { MENTOR_OVERVIEW_SEED } from './fixtures/mentor';
import { PROJECT_A_SEED, type ProjectSeed } from './fixtures/projectA';
import { PROJECT_B_SEED } from './fixtures/projectB';
import { ROUTER_METRICS_SEED } from './fixtures/router';

export interface MockDbState {
  current_user: UserProfile;
  projects: Record<string, ProjectSeed>;
  mentor_overview: MentorOverviewResponse;
  router_metrics: RouterMetricsResponse;
  in_flight_qa_keys: Set<string>;
  converted_sources: Set<string>;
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
    current_user: deepClone(DEMO_USERS.student_lin),
    projects: {
      'proj-a': deepClone(PROJECT_A_SEED),
      'proj-b': deepClone(PROJECT_B_SEED),
    },
    mentor_overview: deepClone(MENTOR_OVERVIEW_SEED),
    router_metrics: deepClone(ROUTER_METRICS_SEED),
    in_flight_qa_keys: new Set<string>(),
    converted_sources: new Set<string>(),
  };
}

let mockDb: MockDbState = createInitialState();

export function getMockDb(): MockDbState {
  return mockDb;
}

export function resetMockDb(): void {
  mockDb = createInitialState();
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
