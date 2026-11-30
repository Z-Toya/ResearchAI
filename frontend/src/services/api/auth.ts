import { apiFetch } from '@/services/http';
import type { AuthMeResponse, LoginResponse } from '@/types/domain';

export function login(login_name: string, password: string): Promise<LoginResponse> {
  return apiFetch<LoginResponse>('/api/v1/auth/login', {
    method: 'POST',
    body: { login_name, password },
  });
}

export function demoSwitch(preset: 'student_lin' | 'mentor_zhu' | 'admin'): Promise<LoginResponse> {
  return apiFetch<LoginResponse>('/api/v1/auth/demo-switch', {
    method: 'POST',
    body: { preset },
  });
}

export function fetchMe(): Promise<AuthMeResponse> {
  return apiFetch<AuthMeResponse>('/api/v1/me');
}
