import { HttpResponse } from 'msw';
import type { ProjectSeed } from '@/mocks/fixtures/projectA';
import { getMockDb } from '@/mocks/state';
import { API_ERROR_CODES } from '@/types/api';

let traceSeq = 100;

export function nextTraceId(): string {
  traceSeq += 1;
  return `req-mock-${traceSeq}`;
}

export function ok<T>(data: T, status = 200) {
  return HttpResponse.json(
    {
      code: 0,
      message: 'ok',
      trace_id: nextTraceId(),
      data,
    },
    { status },
  );
}

export function fail(httpStatus: number, code: number, message: string, data?: unknown) {
  return HttpResponse.json(
    {
      code,
      message,
      trace_id: nextTraceId(),
      data: data ?? null,
    },
    { status: httpStatus },
  );
}

export function resolveProjectOrError(
  request: Request,
  projectId: string | undefined,
): { project: ProjectSeed } | { error: Response } {
  const pid = projectId || '';
  const headerPid = request.headers.get('X-Project-ID');
  if (headerPid && headerPid !== pid) {
    return {
      error: fail(403, API_ERROR_CODES.PROJECT_FORBIDDEN, '路径课题标识与 X-Project-ID 不一致'),
    };
  }
  const db = getMockDb();
  const project = db.projects[pid];
  if (!project) {
    return {
      error: fail(403, API_ERROR_CODES.PROJECT_FORBIDDEN, '无权访问该课题或课题不存在'),
    };
  }
  return { project };
}

export function isMentorRequest(request: Request): boolean {
  const demoRole = request.headers.get('X-Demo-Role');
  if (demoRole === 'mentor') return true;
  return getMockDb().current_user.role === 'mentor';
}
