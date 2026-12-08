import { apiFetch } from '@/services/http';
import type { AuthMeResponse, LoginResponse, MentorOption, RegisterPayload } from '@/types/domain';

export function login(
  login_name: string,
  password: string,
  portal_role?: 'student' | 'mentor',
): Promise<LoginResponse> {
  return apiFetch<LoginResponse>('/api/v1/auth/login', {
    method: 'POST',
    body: { login_name, password, ...(portal_role ? { portal_role } : {}) },
  });
}

export function registerAccount(payload: RegisterPayload): Promise<LoginResponse> {
  return apiFetch<LoginResponse>('/api/v1/auth/register', {
    method: 'POST',
    body: { ...payload },
  });
}

export function listMentors(): Promise<MentorOption[]> {
  return apiFetch<MentorOption[]>('/api/v1/mentors');
}

export function updateMyMentor(
  mentor_id: string,
  update_projects = true,
): Promise<{ mentor_id: string; mentor_name: string }> {
  return apiFetch<{ mentor_id: string; mentor_name: string }>('/api/v1/me/mentor', {
    method: 'PUT',
    body: { mentor_id, update_projects },
  });
}

export function completeOnboard(): Promise<{ onboarded: boolean }> {
  return apiFetch<{ onboarded: boolean }>('/api/v1/me/onboard', {
    method: 'POST',
    body: {},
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
