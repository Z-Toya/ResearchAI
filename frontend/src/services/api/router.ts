import { apiFetch } from '@/services/http';
import type {
  RouterMetricsResponse,
  RouterSimulateRequest,
  RouterSimulateResponse,
} from '@/types/domain';

export function simulateRouter(payload: RouterSimulateRequest): Promise<RouterSimulateResponse> {
  return apiFetch<RouterSimulateResponse>('/api/v1/router/simulate', {
    method: 'POST',
    body: {
      scenario: payload.scenario,
      dry_run: payload.dry_run,
      prompt: payload.prompt,
      planning: payload.planning,
    },
  });
}

export function getRouterMetrics(
  projectId?: string,
  range = '30d',
): Promise<RouterMetricsResponse> {
  const params = new URLSearchParams();
  if (projectId) params.set('project_id', projectId);
  if (range) params.set('range', range);
  return apiFetch<RouterMetricsResponse>(`/api/v1/router/metrics?${params.toString()}`);
}
