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
  advisor_id?: string | null;
  onboarded?: boolean;
}

export interface MentorOption {
  id: string;
  login_name: string;
  name: string;
  major?: string;
}

export interface AuthMeResponse {
  user: UserProfile;
  demo_quick_switch: boolean;
  app_profile: 'local' | 'demo' | 'production';
  llm_mode?: 'live' | 'mock';
  deepseek_ready?: boolean;
  chat_model?: string;
  reasoner_model?: string;
}

export type DeepSeekModelPreference = 'chat' | 'reasoner';

export interface SelectableAIModel {
  id: string;
  model_name?: string;
  label: string;
  provider: string;
  tier: string;
  specialty: string;
  mode: 'live' | 'simulated';
  endpoint: string;
  is_default: boolean;
}

export interface MockChatCompletionResponse {
  id: string;
  object: string;
  created: number;
  model: string;
  simulated: boolean;
  choices: Array<{
    index: number;
    message: { role: string; content: string };
    finish_reason: string;
  }>;
  usage: {
    prompt_tokens: number;
    completion_tokens: number;
    total_tokens: number;
  };
}

export interface EvidenceLinkItem {
  ref_id: string;
  paper_id?: string;
  title: string;
  page_no?: number;
  excerpt: string;
  why_relevant?: string;
  doi?: string;
  source_type: 'library' | 'keyword_search';
  external_url?: string;
  verified: boolean;
}

export interface StageAcceptanceCriteria {
  baselines?: string[];
  primary_metrics?: string[];
  datasets?: string[];
  compute_budget?: string;
  pass_threshold?: string;
  check_items?: string[];
}

export interface LinkedExperimentRef {
  id: string;
  exp_code: string;
  version_tag: string;
  title: string;
  dataset_verified: boolean;
  synced_to_mentor: boolean;
  summary: string;
  design_alert?: string;
}

export interface MentorStageReview {
  feedback_id?: string;
  mentor_name?: string;
  verdict: 'accepted' | 'needs_revision' | 'pending_review' | 'not_reviewed';
  verdict_note?: string;
  status?: 'unread' | 'confirmed';
  created_at?: string;
}

export interface StageVerificationSummary {
  expected_deliverable: string;
  submitted_count: number;
  submitted_names?: string[];
  linked_experiments?: LinkedExperimentRef[];
  mentor_review: MentorStageReview;
  overall_status: 'accepted' | 'needs_revision' | 'awaiting_review' | 'in_progress' | 'pending_submission';
  next_actions: string[];
}

export interface ScheduleTaskDiffItem {
  stage_id?: string;
  change_type: 'added' | 'removed' | 'delayed' | 'rescheduled' | 'deliverable_changed' | 'status_changed' | 'renumbered';
  task_code: string;
  prev_task_code?: string;
  title: string;
  prev_title?: string;
  old_week_range?: string;
  new_week_range?: string;
  delay_weeks?: number;
  old_deliverable?: string;
  new_deliverable?: string;
  old_status?: TaskStatus;
  new_status?: TaskStatus;
  detail: string;
}

export interface ScheduleVersionDiff {
  from_version: string;
  to_version: string;
  added_count: number;
  removed_count: number;
  delayed_count: number;
  deliverable_changed: number;
  renumbered_count: number;
  status_changed: number;
  summary: string;
  changes: ScheduleTaskDiffItem[];
}

export interface PaperSynthesisItem {
  ref_id: string;
  paper_id?: string;
  title: string;
  venue_year: string;
  core_method: string;
  resource_condition: string;
  key_limitation: string;
  evidence_pages?: number[];
  anchor_citations?: string[];
}

export interface ResearchGapItem {
  gap_id: string;
  gap_type: string;
  title: string;
  analysis: string;
  support_refs: string[];
  support_refs_validated?: boolean;
  evidence_links?: EvidenceLinkItem[];
  suggested_direction: string;
}

export interface VerifiedPaperRef {
  ref_id: string;
  paper_id?: string;
  source_type: 'library' | 'keyword_search';
  title: string;
  authors: string;
  year: string;
  venue: string;
  doi?: string;
  external_url?: string;
  match_reason: string;
  verify_status: 'verified_library' | 'verified_re_search';
  re_search_method: string;
  limitation?: string;
  max_page?: number;
  parsed_pages_count?: number;
  page_summary_excerpt?: string;
}

export interface LiteratureGuardReport {
  topic_summary: string;
  search_queries: string[];
  library_paper_count: number;
  library_pages_read_count?: number;
  keyword_retrieved_count: number;
  re_verified_count: number;
  evidence_anchors_verified?: number;
  hallucination_blocked_count: number;
  invalid_page_anchors_blocked?: number;
  blocked_titles?: string[];
  blocked_page_anchors?: string[];
  paper_syntheses?: PaperSynthesisItem[];
  research_gaps?: ResearchGapItem[];
  synthesis_what: string;
  synthesis_how: string;
  synthesis_innovations: string[];
  verified_papers: VerifiedPaperRef[];
  checked_at: string;
}

export interface AIGenerationMeta {
  source: 'live' | 'simulated' | 'fallback' | 'existing';
  model_name: string;
  model_tier?: string;
  endpoint?: string;
  latency_ms: number;
  tokens_in?: number;
  tokens_out?: number;
  context_summary?: string;
  fallback_reason?: string;
  literature_guard?: LiteratureGuardReport;
}

export interface IdeatedProjectProposal {
  name: string;
  field: string;
  research_question: string;
  mentor_mode: MentorMode;
  gpu_spec: string;
  career_goal: string;
  degree_req: string;
  skill_focus: string;
  rationale: string;
  suggested_datasets: Array<{ name: string; status: 'ready' | 'pending' }>;
  initial_candidates: Array<{ title: string; source_tag: string; reason: string }>;
}

export interface IdeateProjectsResult {
  proposals: IdeatedProjectProposal[];
  meta: AIGenerationMeta;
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
  mentor_id?: string | null;
  mentor_name: string;
  mentor_mode: MentorMode;
  completion_pct: number;
  paper_count: number;
  experiment_count: number;
  schedule_synced_to_mentor?: boolean;
  schedule_synced_version?: string;
  schedule_synced_at?: string;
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
  mentor_id?: string | null;
  mentor_name: string;
  mentor_mode: MentorMode;
  schedule_synced_to_mentor?: boolean;
  schedule_synced_version?: string;
  schedule_synced_at?: string;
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
  tags?: string[];
  tags_ready?: boolean;
  parse_status: ParseStatus;
  page_count: number | null;
  has_file: boolean;
  source_url?: string;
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
  source_removed?: boolean;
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
  removed_paper_refs?: string[];
  source_message_id?: string;
  goal: string;
  setup: string;
  observation: string;
  next_step: string;
  is_private: boolean;
  updated_at: string;
}

export interface SearchHitItem {
  id: string;
  layer: 'paper' | 'annotation' | 'note' | 'tag';
  tags?: string[];
  target_id: string;
  label: string;
  page_no?: number;
  highlight_id?: string;
  source_removed?: boolean;
  excerpt: string;
}

export interface SearchResponse {
  query: string;
  hits: SearchHitItem[];
}

export interface MissingInfoItem {
  field: string;
  label: string;
  hint: string;
  required: boolean;
}

export interface FixedTopicStep {
  step_title: string;
  method: string;
  dataset_plan: string;
  metrics: string;
}

export interface FixedTopicAnalysis {
  specified_topic: string;
  refined_question: string;
  what_to_research?: string;
  how_to_research?: string;
  innovation_points?: string[];
  feasibility_rationale?: string;
  academic_significance: string;
  practical_significance: string;
  literature_connection: string;
  implementation_steps: FixedTopicStep[];
  research_gaps?: ResearchGapItem[];
  key_challenges_and_fixes: string;
  literature_guard?: LiteratureGuardReport;
  updated_at: string;
  model_used: string;
}

export interface FixedTopicAnalysisResult {
  analysis: FixedTopicAnalysis;
  meta: AIGenerationMeta;
}

export interface PlanningConfig {
  project_id: string;
  mentor_mode: MentorMode;
  mentor_topic_detail?: string;
  keywords?: string;
  proposal_deadline: string;
  midterm_deadline: string;
  thesis_deadline: string;
  degree_req: string;
  gpu_spec: string;
  weekly_hours: number;
  datasets: Array<{ name: string; status: 'ready' | 'pending' }>;
  career_goal: string;
  skill_focus: string;
  fixed_analysis?: FixedTopicAnalysis;
  literature_guard?: LiteratureGuardReport;
  missing_fields?: MissingInfoItem[];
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
  score_meaning: number | null;
  score_innovation: number | null;
  score_feasibility: number | null;
  composite_score: number | null;
  is_selected: boolean;
  candidate_kind?: 'topic' | 'method';
  locked_topic_title?: string;
  focus_mode?: PlanWeightMode;
  pending_review?: boolean;
  scope_basis?: string;
  what_to_research?: string;
  how_to_research?: string;
  innovation_point?: string;
  feasibility_rationale?: string;
  derived_from_gap?: string;
  quick_check_hint?: string;
  baseline_methods?: string[];
  primary_metrics?: string[];
  required_datasets?: string[];
  required_compute?: string;
  quick_check_pass_criteria?: string;
  verified_refs?: string[];
  evidence_links?: EvidenceLinkItem[];
  suggested_score_meaning?: number | null;
  suggested_score_innovation?: number | null;
  score_adjustments?: CandidateScoreAdjustment[];
}

export interface CandidateScoreAdjustment {
  score_meaning: number | null;
  score_innovation: number | null;
  reason: string;
  adjusted_at: string;
  user_id: string;
}

export interface GenerateCandidatesResult {
  items: CandidateTopic[];
  meta: AIGenerationMeta;
}

export interface UnselectCandidateResult {
  unselected_candidate_id: string;
  research_question: string;
  cleared_stage_count: number;
  schedule_version: string;
}

export interface QaPlanningIdeaPayload {
  message_id?: string;
  session_id?: string;
  title?: string;
  idea_summary?: string;
  what_to_research?: string;
  how_to_research?: string;
  innovation_point?: string;
  feasibility_rationale?: string;
  keywords?: string;
  focus_mode?: PlanWeightMode;
  auto_select?: boolean;
  baseline_methods?: string[];
  primary_metrics?: string[];
  required_datasets?: string[];
  quick_check_pass_criteria?: string;
}

export interface QaPlanningIdeaResult {
  target: 'planning';
  created_id: string;
  title: string;
  candidate_kind: 'topic' | 'method';
  is_selected: boolean;
  focus_mode: PlanWeightMode;
  destination_path: string;
  candidate: CandidateTopic;
}

export interface QaConvertResult {
  target: 'note' | 'task' | 'planning';
  created_id: string;
  title: string;
  candidate_kind?: 'topic' | 'method';
  is_selected?: boolean;
  focus_mode?: PlanWeightMode;
  destination_path?: string;
  candidate?: CandidateTopic;
}

export interface StageDeliverable {
  id: string;
  stage_id: string;
  filename: string;
  mime_type: string;
  size_bytes: number;
  note?: string;
  text_excerpt?: string;
  source_type?: 'archive' | 'upload';
  source_exp_id?: string;
  version_tag?: string;
  synced_to_mentor?: boolean;
  synced_at?: string;
  uploaded_at: string;
  file_url: string;
}

export interface ArchiveMaterialItem {
  experiment_id: string;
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
  metrics: ExperimentMetric[];
  matched_stage_id?: string;
  matched_task_code?: string;
  matched_stage_title?: string;
  determined_status: TaskStatus;
  status_reason: string;
  result_filename: string;
  already_in_schedule: boolean;
}

export interface ArchiveScheduleSlot {
  section_id?: string;
  section_title?: string;
  auto_generated?: boolean;
  stage_id: string;
  task_code: string;
  title: string;
  week_range: string;
  expected_deliverable: string;
  status: TaskStatus;
  upload_endpoint: string;
  accepted_formats: string[];
  deliverables: StageDeliverable[];
}

export interface ArchiveMaterialsSummary {
  project_id: string;
  schedule_version?: string;
  total_archives: number;
  completed_codes: string[];
  pending_sync_count: number;
  accepted_formats?: string[];
  stages?: ArchiveScheduleSlot[];
  items: ArchiveMaterialItem[];
}

export interface SyncArchivesResult {
  schedule: ScheduleResponse;
  synced_count: number;
  completed_codes: string[];
  archive_status: ArchiveMaterialsSummary;
}

export interface PlanningStageDraft {
  id: string;
  stage_id?: string;
  base_version?: string;
  stage_label: string;
  task_code: string;
  title: string;
  week_range: string;
  description: string;
  deliverable?: string;
  planning_basis?: string;
  quick_validation?: string;
  work_milestones?: string[];
  detailed_work?: string;
  acceptance_criteria?: StageAcceptanceCriteria;
  status: TaskStatus;
  deliverables?: StageDeliverable[];
  ai_source?: 'live' | 'simulated' | 'fallback' | 'existing';
  ai_model?: string;
  ai_notice?: string;
  context_summary?: string;
}

export interface PlanStageItem {
  id: string;
  project_id: string;
  task_code: string;
  title: string;
  week_range: string;
  start_slot?: number; // Legacy two-week slots
  span_slots?: number;
  deliverable: string;
  status: TaskStatus;
  progress_note: string;
  plan_version: string;
  planning_basis?: string;
  quick_validation?: string;
  work_milestones?: string[];
  detailed_work?: string;
  acceptance_criteria?: StageAcceptanceCriteria;
  verification?: StageVerificationSummary;
  deliverables?: StageDeliverable[];
}

export interface PlanVersionItem {
  id: string;
  version_tag: string;
  change_summary: string;
  created_at: string;
  diff_from_previous?: ScheduleVersionDiff;
  snapshot_tasks: Array<{
    stage_id?: string;
    task_code: string;
    title: string;
    status: TaskStatus;
    week_range?: string;
    deliverable?: string;
    progress_note?: string;
    quick_validation?: string;
    work_milestones?: string[];
    acceptance_criteria?: StageAcceptanceCriteria;
  }>;
}

export interface ScheduleResponse {
  project_id: string;
  current_version: string;
  synced_to_mentor?: boolean;
  synced_version?: string;
  synced_at?: string;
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
  synced_to_mentor?: boolean;
  synced_at?: string;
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
  model_used?: string;
  ai_source?: string;
  deliverable_count?: number;
  review_status: 'draft' | 'frozen' | 'submitted' | 'reviewed';
  submitted_at?: string;
  synced_to_mentor?: boolean;
  synced_at?: string;
  citations: CitationRef[];
}

export interface MentorSyncStatus {
  project_id: string;
  mentor_id?: string | null;
  mentor_name: string;
  schedule_current_version: string;
  schedule_synced_to_mentor: boolean;
  schedule_synced_version: string;
  schedule_synced_at?: string;
  stage_count: number;
  stage_files: StageFileItem[];
  experiments: ExperimentItem[];
  reports: StageReport[];
}

export interface RecommendationSourceDiagnostic {
  source: string;
  status: 'ok' | 'rate_limited' | 'timeout' | 'error';
  count: number;
  latency_ms: number;
  error?: string;
}

export type RecommendationContentKind = 'paper' | 'cross_domain_paper' | 'tutorial';

export interface RecommendationItem {
	 favorited?: boolean;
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
  adopted_paper_id?: string;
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
	 archived?: boolean;
	 deleted_at?: string;
  id: string;
  project_id: string;
  title: string;
  updated_at: string;
}

export interface QaMessage {
	 error_message?: string;
  id: string;
  session_id: string;
  client_request_id?: string;
  role: 'user' | 'assistant';
  status: 'running' | QaDoneStatus;
  content: string;
  citations: CitationRef[];
  trace: QaTraceEvent[];
  model_tier?: ModelTier;
  model_name?: string;
  latency_ms?: number;
  tokens_in?: number | null;
  tokens_out?: number | null;
  cost_cny?: number | null;
  cost_complete?: boolean;
  is_mock?: boolean;
  created_at: string;
}

export interface MentorStageSummary {
  id: string;
  task_code: string;
  title: string;
  week_range: string;
  deliverable: string;
  status: TaskStatus;
  progress_note: string;
  deliverables?: StageDeliverable[];
}

export interface ManualSelectedTopicPayload {
  candidate_id?: string;
  title: string;
  research_question?: string;
  what_to_research?: string;
  how_to_research?: string;
  innovation_point?: string;
  feasibility_rationale?: string;
  baseline_methods?: string[];
  primary_metrics?: string[];
  required_datasets?: string[];
  required_compute?: string;
  quick_check_pass_criteria?: string;
  focus_mode?: PlanWeightMode;
}

export interface ConfirmFeedbackPayload {
  create_followup_task?: boolean;
  placement_mode?: 'refine_stage' | 'insert_at' | 'append' | 'acknowledge_only';
  target_stage_id?: string;
  insert_position?: number;
  custom_title?: string;
  custom_week_range?: string;
  custom_deliverable?: string;
}

export interface DeleteProjectResult {
  deleted_project_id: string;
  deleted_project_name: string;
  remaining_project_ids: string[];
  next_project_id: string;
}

export interface TopicChangeItem {
  id: string;
  project_id: string;
  project_name?: string;
  action:
    | 'selected'
    | 'switched'
    | 'unselected'
    | 'manual_updated'
    | 'project_created'
    | 'project_deleted';
  previous_title?: string;
  current_title: string;
  detail?: string;
  changed_at: string;
}

export interface MentorStudentProjectOption {
  project_id: string;
  project_name: string;
  selected_topic_title: string;
  completion_pct: number;
  is_primary: boolean;
}

export interface MentorSubmissionNotification {
  id: string;
  project_id: string;
  project_name: string;
  student_id: string;
  student_name: string;
  kind: 'topic' | 'deliverable' | 'experiment' | 'report';
  title: string;
  detail?: string;
  target_path: string;
  created_at: string;
  unreviewed: boolean;
}

export interface MentorStudentProgress {
  student_id: string;
  student_name: string;
  grade: string;
  project_id: string;
  project_name: string;
  mentor_mode?: MentorMode;
  research_question?: string;
  selected_topic_title?: string;
  mentor_topic_detail?: string;
  stage_name: string;
  completion_pct: number;
  latest_update: string;
  risk_level: RiskLevel;
  status_note: string;
  pending_review: string;
  unread_feedback_count?: number;
  deliverable_count?: number;
  has_unread_submission?: boolean;
  unread_submission_count?: number;
  latest_submission?: MentorSubmissionNotification;
  stages_summary?: MentorStageSummary[];
  topic_history?: TopicChangeItem[];
  related_projects?: MentorStudentProjectOption[];
}

export interface MentorOverviewResponse {
  group_name: string;
  term: string;
  total_students: number;
  normal_count: number;
  attention_count: number;
  pending_review_count: number;
  unread_notification_count?: number;
  notifications?: MentorSubmissionNotification[];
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
  student_id?: string;
  student_name: string;
  student_grade?: string;
  last_synced_at?: string;
  mentor_mode?: MentorMode;
  mentor_topic_detail?: string;
  keywords?: string;
  career_goal?: string;
  gpu_spec?: string;
  selected_question: string;
  selected_candidate_title?: string;
  selected_candidate?: CandidateTopic;
  literature_guard?: LiteratureGuardReport;
  fixed_analysis?: FixedTopicAnalysis;
  topic_history?: TopicChangeItem[];
  related_projects?: MentorStudentProjectOption[];
  completion_pct?: number;
  current_version?: string;
  stages?: PlanStageItem[];
  shared_stage_files?: StageDeliverable[];
  schedule_versions?: PlanVersionItem[];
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
  planning?: { context_tokens: number; output_tokens: number; context_window: number };
}

export interface RouterRouteAnalysis {
  policy_version: string;
  matched_by: string;
  matched_hits: string[];
  scores: Partial<Record<ModelTier, number>>;
  ambiguous: boolean;
  estimated_input_tokens: number;
  planned_output_tokens: number;
  input_budget_tokens: number;
  over_budget: boolean;
  context_action: string;
  warnings: string[];
  price_version: string;
  cost_estimates: { tier: ModelTier; input_price_per_1m: number; output_price_per_1m: number; cost_cny: number }[];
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
  analysis?: RouterRouteAnalysis;
  scenario: string;
  title: string;
  level_label: string;
  active_tier: ModelTier;
  model_name?: string;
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

export interface RegisterPayload {
  login_name: string;
  password: string;
  name?: string;
  role: 'student' | 'mentor';
  grade?: string;
  major?: string;
  mentor_id?: string;
  project_name?: string;
}

export interface AddMentorStudentPayload {
  login_name: string;
  name?: string;
  password?: string;
  grade?: string;
  major?: string;
  project_name?: string;
  mentor_mode?: MentorMode;
  mentor_topic_detail?: string;
}

export interface AddMentorStudentResult {
  student_id: string;
  login_name: string;
  student_name: string;
  grade?: string;
  major?: string;
  project_id: string;
  project_name: string;
  created_new_account: boolean;
}

export interface MentorSyncOverview {
  project_id: string;
  schedule: {
    current_version: string;
    stage_count: number;
    synced_to_mentor: boolean;
    synced_version: string;
    synced_at?: string;
    needs_sync: boolean;
  };
  stage_files: Array<{
    id: string;
    stage_id: string;
    task_code: string;
    filename: string;
    size_bytes: number;
    source_kind: 'stage_file' | 'deliverable';
    synced_to_mentor: boolean;
    synced_at?: string;
    uploaded_at: string;
  }>;
  experiments: Array<{
    id: string;
    exp_code: string;
    version_tag: string;
    title: string;
    synced_to_mentor: boolean;
    synced_at?: string;
  }>;
  reports: Array<{
    id: string;
    stage_id?: string;
    title: string;
    review_status: StageReport['review_status'];
    synced_to_mentor: boolean;
    synced_at?: string;
  }>;
}

export interface MentorSyncPayload {
  sync_schedule?: boolean;
  stage_file_ids?: string[];
  deliverable_ids?: string[];
  experiment_ids?: string[];
  report_ids?: string[];
}

export interface MentorSyncResult {
  synced_schedule: boolean;
  synced_files_count: number;
  synced_exps_count: number;
  synced_report_count: number;
  synced_at: string;
  status: MentorSyncOverview;
}
