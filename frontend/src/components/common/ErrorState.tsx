import { AlertTriangle } from 'lucide-react';

export function ErrorState({
  message,
  traceId,
  onRetry,
}: {
  message: string;
  traceId?: string;
  onRetry?: () => void;
}) {
  return (
    <div className="rounded-[12px] border border-[#f1c8c6] bg-[var(--crimson-soft)] px-5 py-4">
      <div className="flex items-start gap-3">
        <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-[var(--crimson)]" />
        <div className="flex-1">
          <div className="text-[13.5px] font-semibold text-[var(--crimson)]">{message}</div>
          {traceId && (
            <div className="mt-1 font-mono text-[11px] text-[var(--ink-secondary)]">
              trace_id: {traceId}
            </div>
          )}
          {onRetry && (
            <button
              type="button"
              onClick={onRetry}
              className="mt-2.5 rounded-[6px] border border-[var(--line-strong)] bg-white px-3 py-1 text-[12px] font-medium text-[var(--ink)] hover:bg-[var(--surface-hover)]"
            >
              重试
            </button>
          )}
        </div>
      </div>
    </div>
  );
}
