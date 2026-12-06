import type { CitationRef, ModelTier, QaDoneStatus } from './domain';

export interface ApiEnvelope<T> {
  code: number;
  message: string;
  trace_id: string;
  data: T;
}

export const API_ERROR_CODES = {
  UNAUTHORIZED: 40101,
  BAD_REQUEST: 40001,
  PLANNING_NOT_READY: 40010,
  DUPLICATE_PAPER: 40011,
  PROJECT_FORBIDDEN: 40301,
  PRIVATE_CONTENT_FORBIDDEN: 40302,
  NOT_FOUND: 40401,
  CONFLICT: 40901,
  INTERNAL_PERSIST_ERROR: 50001,
  NOT_IMPLEMENTED: 50101,
  RAG_UNAVAILABLE: 50201,
  MODEL_UNAVAILABLE: 50301,
} as const;

export class ApiError extends Error {
  public readonly http_status: number;
  public readonly code: number;
  public readonly trace_id: string;
  public readonly data?: unknown;

  constructor(
    http_status: number,
    code: number,
    message: string,
    trace_id: string,
    data?: unknown,
  ) {
    super(message);
    this.name = 'ApiError';
    this.http_status = http_status;
    this.code = code;
    this.trace_id = trace_id;
    this.data = data;
  }
}

export interface QaScopeInput {
  paper_ids?: string[];
  note_ids?: string[];
  experiment_ids?: string[];
  include_conditions?: boolean;
}

export interface QaStreamRequest {
  query: string;
  scope: QaScopeInput;
  model_tier_override: ModelTier | null;
  model_override?: string | null;
  regenerate_message_id?: string | null;
  client_request_id: string;
  session_id?: string | null;
}

export type TraceStepStatus = 'running' | 'done' | 'fallback';

export interface QaTraceEvent {
  session_id?: string;
  message_id?: string;
  step: 1 | 2 | 3 | 4;
  name: string;
  status: TraceStepStatus;
  detail: string;
  cache_hit?: boolean;
  model_tier?: ModelTier;
  model_name?: string;
  latency_ms?: number;
}

export interface QaDeltaEvent {
  text: string;
}

export interface QaCitationsEvent {
  citations: CitationRef[];
}

export interface QaDoneEvent {
  error_message?: string;
  status: QaDoneStatus;
  code?: number;
  session_id: string;
  message_id: string;
  model_tier: ModelTier;
  model_name?: string;
  latency_ms: number;
  tokens_in: number | null;
  tokens_out: number | null;
  cost_cny: number | null;
  cost_complete: boolean;
  is_mock: boolean;
}
