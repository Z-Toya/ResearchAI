import type { QaTraceEvent } from './api';

export type Role = 'student' | 'mentor' | 'admin';
export type ViewMode = 'student' | 'mentor' | 'router';
export type MentorMode = 'fixed' | 'multiple' | 'scoped' | 'open';
export type PlanWeightMode = 'job' | 'academic';
export type ModelTier = 'light' | 'long_context' | 'reasoning' | 'code';
export type ParseStatus = 'pending' | 'processing' | 'ready' | 'failed' | 'deleting' | 'deleted';
export type GateStatus = 'ready' | 'data_pending' | 'over_budget';
export type QaDoneStatus = 'completed' | 'failed' | 'cancelled';
export type RiskLevel = 'lagging' | 'tuning' | 'normal';
export type TaskStatus = 'done' | 'in_progress' | 'refining' | 'pending';
export type FeedbackStatus = 'unread' | 'confirmed';
export type RecommendationType = 'frontier' | 'similar' | 'skill';

export interface UserProfile {
  id: string;
  login_name: string;
  name: string;
  role: Role;
  grade?: string;
  major?: string;
}

export interface AuthMeResponse {
  user: UserProfile;
  demo_quick_switch: boolean;
  app_profile: 'local' | 'demo' | 'production';
}

export interface LoginResponse {
  token: string;
  user: UserProfile;
  demo_quick_switch: boolean;
}

export interface ProjectSummary {
  id: string;
  code: string;
  name: string;
  field: string;
  mentor_name: string;
  mentor_mode: MentorMode;
  completion_pct: number;
  paper_count: number;
  experiment_count: number;
}

export interface ProjectTaskSummary {
  id: string;
  task_code: string;
  title: string;
  week_range: string;
  status: TaskStatus;
  verdict: string;
  deliverable: string;
}

export interface ProjectOverview {
  id: string;
  code: string;
  name: string;
  field: string;
  mentor_name: string;
  mentor_mode: MentorMode;
  gpu_spec: string;
  career_goal: string;
  current_stage_idx: number;
  completion_pct: number;
  research_question: string;
  stats: {
    paper_count: number;
    annotation_count: number;
    note_count: number;
    experiment_count: number;
    unread_feedback_count: number;
  };
  recent_tasks: ProjectTaskSummary[];
  feedbacks: MentorFeedback[];
}

export interface PaperItem {
  id: string;
  code: string;
  title: string;
  authors: string;
  year: string;
  venue: string;
  category: string;
  parse_status: ParseStatus;
  page_count: number | null;
  has_file: boolean;
  is_sample?: boolean;
  dataset_info: string;
  compute_info: string;
  focus: string;
  limitation: string;
  last_error?: string;
  index_version?: number;
}

export interface PaperPage {
  page_no: number;
  heading?: string;
  content: string;
  highlights?: Array<{ id: string; text: string }>;
}

export interface PaperPagesResponse {
  paper_id: string;
  paper_code: string;
  title: string;
  authors: string;
  venue: string;
  year: string;
  page_count: number;
  pages: PaperPage[];
}

export interface PaperKeypointItem {
  key: string;
  label: string;
  value: string;
  page_no: number | null;
  verified: boolean;
  is_not_mentioned?: boolean;
}

export interface PaperKeypointsResponse {
  paper_id: string;
  items: PaperKeypointItem[];
}

export interface PaperCompareColumn {
  paper_id: string;
  paper_code: string;
  title: string;
  venue: string;
  year: string;
}

export interface PaperCompareDimension {
  dimension: string;
  cells: Array<{
    paper_id: string;
    text: string;
    /** 该格对应的原文摘录（已定位到有效页码时返回）。 */
    excerpt?: string;
    page_no?: number;
    verified: boolean;
  }>;
  insight: string;
}

export interface PaperCompareResponse {
  papers: PaperCompareColumn[];
  rows: PaperCompareDimension[];
  suggested_topic: string;
}

export interface AnnotationItem {
  id: string;
  project_id: string;
  paper_id: string;
  paper_code: string;
  page_no: number;
  quote: string;
  comment: string;
  task_ref: string;
  created_at: string;
}

export interface NoteItem {
  id: string;
  project_id: string;
  note_type: 'experiment' | 'reading';
  title: string;
  task_ref: string;
  paper_refs: string[];
  goal: string;
  setup: string;
  observation: string;
  next_step: string;
  is_private: boolean;
  updated_at: string;
}

export interface SearchHitItem {
  id: string;
  layer: 'paper' | 'annotation' | 'note';
  target_id: string;
  label: string;
  page_no?: number;
  highlight_id?: string;
  excerpt: string;
}

export interface SearchResponse {
  query: string;
  hits: SearchHitItem[];
}

export interface PlanningConfig {
  project_id: string;
  mentor_mode: MentorMode;
  proposal_deadline: string;
  midterm_deadline: string;
  thesis_deadline: string;
  degree_req: string;
  gpu_spec: string;
  weekly_hours: number;
  datasets: Array<{ name: string; status: 'ready' | 'pending' }>;
  career_goal: string;
  skill_focus: string;
}

export interface CandidateTopic {
  id: string;
  code: string;
  title: string;
  source_tag: string;
  reason: string;
  gate_status: GateStatus;
  gate_reason?: string;
  selectable: boolean;
  score_meaning: number;
  score_innovation: number;
  score_feasibility: number | null;
  composite_score: number | null;
  is_selected: boolean;
}

export interface PlanningStageDraft {
  id: string;
  stage_label: string;
  task_code: string;
  title: string;
  week_range: string;
  description: string;
  status: TaskStatus;
}

export interface PlanStageItem {
  id: string;
  project_id: string;
  task_code: string;
  title: string;
  week_range: string;
  start_slot: number; // 0..5 for timeline columns
  span_slots: number; // 1..6
  deliverable: string;
  status: TaskStatus;
  progress_note: string;
  plan_version: string;
}

export interface PlanVersionItem {
  id: string;
  version_tag: string;
  change_summary: string;
  created_at: string;
  snapshot_tasks: Array<{ task_code: string; title: string; status: TaskStatus }>;
}

export interface ScheduleResponse {
  project_id: string;
  current_version: string;
  stages: PlanStageItem[];
}

// One result file archived under a schedule stage (ExperimentArchives stage board).
export interface StageFileItem {
  id: string;
  project_id: string;
  stage_id: string;
  file_name: string;
  size_bytes: number;
  mime_type: string;
  note: string;
  uploaded_by: string;
  created_at: string;
}

export interface ExperimentMetric {
  id: string;
  group_name: string;
  recall_at_10: number;
  rank_acc: number;
  latency_ms: number;
  remark_tag: string;
  is_ours: boolean;
}

export interface ExperimentItem {
  id: string;
  project_id: string;
  exp_code: string;
  version_tag: string;
  title: string;
  env_params: string;
  dataset_version: string;
  dataset_verified: boolean;
  summary: string;
  design_alert?: string;
  synced_to_mentor: boolean;
  synced_at?: string;
  created_at: string;
  metrics: ExperimentMetric[];
}

export interface StageReport {
  id: string;
  project_id: string;
  /** 所属进度排期阶段；历史报告可能没有 */
  stage_id?: string;
  title: string;
  background_md: string;
  results_md: string;
  next_plan_md: string;
  bound_paper_ids: string[];
  bound_paper_labels: string[];
  bound_exp_versions: string[];
  pending_exp_note?: string;
  review_status: 'draft' | 'submitted' | 'reviewed';
  submitted_at?: string;
  citations: CitationRef[];
}

export type RecommendationContentKind = 'paper' | 'cross_domain_paper' | 'tutorial';

export interface RecommendationItem {
  id: string;
  project_id: string;
  rec_type: RecommendationType;
  title: string;
  source_venue: string;
  pub_date: string;
  source_url?: string;
  summary?: string;
  domain_label?: string;
  is_cross_domain?: boolean;
  tags?: string[];
  content_kind?: RecommendationContentKind;
  reason: string;
  target_task: string;
  adopt_target: 'literature' | 'compare' | 'schedule';
  action_label: string;
  adopted: boolean;
  adopted_at?: string;
}

export interface CitationRef {
  kind: 'paper' | 'experiment' | 'note' | 'stage_file';
  target_id: string;
  label: string;
  page_no?: number;
  version_tag?: string;
  excerpt: string;
  verified: boolean;
  source_removed?: boolean;
}

export interface QaSession {
  id: string;
  project_id: string;
  title: string;
  updated_at: string;
}

export interface QaMessage {
  id: string;
  session_id: string;
  client_request_id?: string;
  role: 'user' | 'assistant';
  status: 'running' | QaDoneStatus;
  content: string;
  citations: CitationRef[];
  trace: QaTraceEvent[];
  model_tier?: ModelTier;
  latency_ms?: number;
  tokens_in?: number | null;
  tokens_out?: number | null;
  cost_cny?: number | null;
  cost_complete?: boolean;
  is_mock?: boolean;
  created_at: string;
}

export interface MentorStudentProgress {
  student_id: string;
  student_name: string;
  grade: string;
  project_id: string;
  project_name: string;
  stage_name: string;
  completion_pct: number;
  latest_update: string;
  risk_level: RiskLevel;
  status_note: string;
  pending_review: string;
}

export interface MentorOverviewResponse {
  group_name: string;
  term: string;
  total_students: number;
  normal_count: number;
  attention_count: number;
  pending_review_count: number;
  students: MentorStudentProgress[];
}

export interface MentorFeedback {
  id: string;
  project_id: string;
  mentor_name: string;
  target_ref: string;
  category: string;
  content: string;
  status: FeedbackStatus;
  created_at: string;
  confirmed_at?: string;
}

export interface MentorInspectResponse {
  project_id: string;
  project_name: string;
  student_name: string;
  last_synced_at?: string;
  selected_question: string;
  paper_count: number;
  proposal_deadline: string;
  days_remaining: number;
  experiments: ExperimentItem[];
  reports: StageReport[];
}

export interface RouterSimulateRequest {
  scenario: 'case-fast' | 'case-long' | 'case-reasoning' | 'case-code';
  dry_run: boolean;
  prompt?: string;
}

export interface RouterSimulateStep {
  step_no: number;
  tag: string;
  title: string;
  detail: string;
  cache_hit?: boolean;
  selected_tier?: ModelTier;
}

export interface RouterSimulateResponse {
  scenario: string;
  title: string;
  level_label: string;
  active_tier: ModelTier;
  price_ratio_label: string;
  speed_label: string;
  dry_run: boolean;
  is_mock: boolean;
  description: string;
  steps: RouterSimulateStep[];
  output_preview?: string;
  latency_ms?: number;
}

export interface RouterTierMetric {
  tier: ModelTier;
  tier_name: string;
  scene_desc: string;
  estimated_share_pct: number;
  primary_model: string;
  backup_model: string;
  price_ratio: string;
  saving_strategy: string;
  measured_calls: number;
  measured_cost_cny: number;
}

export interface RouterMetricsResponse {
  scope_label: string;
  measured_cost_cny: number;
  measured_calls: number;
  theoretical_baseline_cost_cny: number;
  theoretical_saving_pct: number;
  mock_calls: number;
  unknown_usage_calls: number;
  light_task_share_pct: number;
  price_gap_label: string;
  tiers: RouterTierMetric[];
}
