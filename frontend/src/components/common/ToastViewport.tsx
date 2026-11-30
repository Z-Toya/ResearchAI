import { X } from 'lucide-react';
import { useUiStore } from '@/stores/useUiStore';

export function ToastViewport() {
  const toasts = useUiStore((s) => s.toasts);
  const dismissToast = useUiStore((s) => s.dismissToast);

  if (toasts.length === 0) return null;

  return (
    <div className="fixed bottom-[22px] right-[26px] z-[120] flex flex-col gap-2">
      {toasts.map((t) => {
        const bg =
          t.tone === 'error'
            ? 'bg-[var(--crimson)]'
            : t.tone === 'warning'
              ? 'bg-[var(--amber)]'
              : t.tone === 'success'
                ? 'bg-[var(--teal)]'
                : 'bg-[var(--navy-dark)]';
        return (
          <div
            key={t.id}
            role="status"
            className={`flex items-center gap-2.5 rounded-[8px] px-4 py-2.5 text-[12.5px] text-white shadow-[var(--shadow-lg)] ${bg}`}
          >
            <span>{t.message}</span>
            <button
              type="button"
              onClick={() => dismissToast(t.id)}
              aria-label="关闭提示"
              className="rounded p-0.5 opacity-75 hover:opacity-100"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          </div>
        );
      })}
    </div>
  );
}
