import { useEffect, useRef } from 'react';
import { useNavigate } from 'react-router-dom';
import { classifyApiError } from '@/services/errorHandler';
import { useUiStore } from '@/stores/useUiStore';
import { EmptyState } from './EmptyState';
import { ErrorState } from './ErrorState';
import { NotImplemented } from './NotImplemented';

export interface ApiErrorFallbackProps {
  error: unknown;
  fallbackMessage?: string;
  scene?: 'qa' | 'schedule' | 'planning' | 'upload' | 'mentor' | 'default';
  onRetry?: () => void;
}

/**
 * 统一接管文档 01 §5.1 错误码 UI 映射：
 * - 401/40101：跳转 /login
 * - 403/40301：弹出无权访问课题提示并跳回 /student
 * - 403/40302：显示锁态 EmptyState（不弹错误框）
 * - 501/50101：显示 NotImplemented 占位卡
 * - 其他：显示带 trace_id 的 ErrorState
 */
export function ApiErrorFallback({
  error,
  fallbackMessage = '加载数据失败',
  scene = 'default',
  onRetry,
}: ApiErrorFallbackProps) {
  const navigate = useNavigate();
  const pushToast = useUiStore((s) => s.pushToast);
  const handledErrorRef = useRef<unknown>(null);
  const action = classifyApiError(error, { scene });

  useEffect(() => {
    if (handledErrorRef.current === error) return;
    if (action.kind === 'redirect') {
      handledErrorRef.current = error;
      pushToast(action.message, 'warning');
      navigate(action.to, { replace: true });
    } else if (action.kind === 'toast' && action.redirectTo) {
      handledErrorRef.current = error;
      pushToast(action.message, action.tone);
      navigate(action.redirectTo, { replace: true });
    }
  }, [action, error, navigate, pushToast]);

  if (action.kind === 'redirect' || (action.kind === 'toast' && action.redirectTo)) {
    return (
      <div className="py-8 text-center text-[12.5px] text-[var(--muted)]">
        {action.message}，正在返回…
      </div>
    );
  }

  if (action.kind === 'inline_empty') {
    return <EmptyState icon="lock" title={action.message} />;
  }

  if (action.kind === 'not_implemented') {
    return <NotImplemented title={action.message} />;
  }

  const message =
    action.kind === 'error_state'
      ? action.message || fallbackMessage
      : action.message || fallbackMessage;
  const traceId = action.kind === 'error_state' ? action.traceId : undefined;

  return <ErrorState message={message} traceId={traceId} onRetry={onRetry} />;
}
