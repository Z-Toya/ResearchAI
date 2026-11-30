import { describe, expect, it } from 'vitest';
import { classifyApiError } from '@/services/errorHandler';
import { API_ERROR_CODES, ApiError } from '@/types/api';

describe('classifyApiError', () => {
  it('maps all protocol error codes in Doc 01 §5.1', () => {
    expect(
      classifyApiError(new ApiError(401, API_ERROR_CODES.UNAUTHORIZED, 'unauth', 't1')),
    ).toMatchObject({ kind: 'redirect', to: '/login' });

    expect(
      classifyApiError(new ApiError(403, API_ERROR_CODES.PROJECT_FORBIDDEN, 'forbidden', 't2')),
    ).toMatchObject({ kind: 'toast', redirectTo: '/student' });

    expect(
      classifyApiError(
        new ApiError(403, API_ERROR_CODES.PRIVATE_CONTENT_FORBIDDEN, 'private', 't3'),
      ),
    ).toEqual({ kind: 'inline_empty', message: '该内容为学生私有，不可查看' });

    expect(
      classifyApiError(
        new ApiError(400, API_ERROR_CODES.PLANNING_NOT_READY, 'not ready', 't4'),
      ),
    ).toMatchObject({ kind: 'toast', message: '该候选尚未满足前置条件，不能选定' });

    expect(
      classifyApiError(
        new ApiError(409, API_ERROR_CODES.DUPLICATE_PAPER, 'dup', 't5', { paper_id: 'pA' }),
      ),
    ).toEqual({
      kind: 'duplicate_paper',
      message: '该文献已在本课题中',
      existingPaperId: 'pA',
    });

    expect(
      classifyApiError(new ApiError(409, API_ERROR_CODES.CONFLICT, 'conflict', 't6'), {
        scene: 'schedule',
      }),
    ).toMatchObject({ kind: 'toast', message: '计划已被更新，请刷新后再改' });

    expect(
      classifyApiError(new ApiError(501, API_ERROR_CODES.NOT_IMPLEMENTED, 'todo', 't7')),
    ).toEqual({ kind: 'not_implemented', message: '该功能后端开发中' });

    expect(
      classifyApiError(new ApiError(502, API_ERROR_CODES.RAG_UNAVAILABLE, 'rag down', 't8')),
    ).toMatchObject({ kind: 'rag_banner' });

    expect(
      classifyApiError(
        new ApiError(503, API_ERROR_CODES.MODEL_UNAVAILABLE, 'model down', 't9'),
        { scene: 'qa' },
      ),
    ).toMatchObject({ kind: 'qa_interrupted', code: 50301 });
  });
});
