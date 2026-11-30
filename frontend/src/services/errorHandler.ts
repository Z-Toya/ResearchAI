import { API_ERROR_CODES, ApiError } from '@/types/api';

export type ErrorUiAction =
  | { kind: 'redirect'; to: string; message: string }
  | { kind: 'toast'; tone: 'warning' | 'error'; message: string; redirectTo?: string }
  | { kind: 'inline_empty'; message: string }
  | { kind: 'duplicate_paper'; message: string; existingPaperId?: string }
  | { kind: 'not_implemented'; message: string }
  | { kind: 'rag_banner'; message: string }
  | { kind: 'qa_interrupted'; message: string; code: number }
  | { kind: 'error_state'; message: string; traceId: string };

export function isApiError(err: unknown): err is ApiError {
  return err instanceof ApiError;
}

export function classifyApiError(
  err: unknown,
  context?: { scene?: 'qa' | 'schedule' | 'planning' | 'upload' | 'mentor' | 'default' },
): ErrorUiAction {
  if (!isApiError(err)) {
    const message = err instanceof Error ? err.message : '网络异常或服务暂不可用';
    return {
      kind: 'error_state',
      message,
      traceId: 'local-err',
    };
  }

  const { http_status, code, message, trace_id, data } = err;

  if (http_status === 401 || code === API_ERROR_CODES.UNAUTHORIZED) {
    return {
      kind: 'redirect',
      to: '/login',
      message: '登录状态已失效，请重新登录',
    };
  }

  if (code === API_ERROR_CODES.PROJECT_FORBIDDEN) {
    return {
      kind: 'toast',
      tone: 'error',
      message: '无权访问该课题',
      redirectTo: '/student',
    };
  }

  if (code === API_ERROR_CODES.PRIVATE_CONTENT_FORBIDDEN) {
    return {
      kind: 'inline_empty',
      message: '该内容为学生私有，不可查看',
    };
  }

  if (code === API_ERROR_CODES.PLANNING_NOT_READY) {
    return {
      kind: 'toast',
      tone: 'warning',
      message: '该候选尚未满足前置条件，不能选定',
    };
  }

  if (code === API_ERROR_CODES.DUPLICATE_PAPER) {
    const existingPaperId =
      data && typeof data === 'object' && 'paper_id' in data && typeof data.paper_id === 'string'
        ? data.paper_id
        : undefined;
    return {
      kind: 'duplicate_paper',
      message: '该文献已在本课题中',
      existingPaperId,
    };
  }

  if (http_status === 409 || code === API_ERROR_CODES.CONFLICT) {
    if (context?.scene === 'qa') {
      return {
        kind: 'toast',
        tone: 'warning',
        message: '同一问题正在处理中，请稍候',
      };
    }
    if (context?.scene === 'schedule') {
      return {
        kind: 'toast',
        tone: 'warning',
        message: '计划已被更新，请刷新后再改',
      };
    }
    return {
      kind: 'toast',
      tone: 'warning',
      message: message || '请求存在冲突，请刷新后重试',
    };
  }

  if (http_status === 501 || code === API_ERROR_CODES.NOT_IMPLEMENTED) {
    return {
      kind: 'not_implemented',
      message: '该功能后端开发中',
    };
  }

  if (http_status === 502 || code === API_ERROR_CODES.RAG_UNAVAILABLE) {
    return {
      kind: 'rag_banner',
      message: '检索服务暂不可用，文献检索与问答暂停，其余功能正常',
    };
  }

  if (
    http_status === 503 ||
    http_status === 500 ||
    code === API_ERROR_CODES.MODEL_UNAVAILABLE ||
    code === API_ERROR_CODES.INTERNAL_PERSIST_ERROR
  ) {
    if (context?.scene === 'qa') {
      return {
        kind: 'qa_interrupted',
        message: '回答中断，请重试或重新生成',
        code,
      };
    }
  }

  return {
    kind: 'error_state',
    message: message || '操作失败',
    traceId: trace_id,
  };
}
