import { Inbox, Lock } from 'lucide-react';
import type { ReactNode } from 'react';

export function EmptyState({
  title,
  description,
  icon = 'inbox',
  action,
}: {
  title: string;
  description?: string;
  icon?: 'inbox' | 'lock';
  action?: ReactNode;
}) {
  return (
    <div className="flex flex-col items-center justify-center rounded-[12px] border border-dashed border-[var(--line-strong)] bg-[var(--surface-subtle)] px-6 py-10 text-center">
      <div className="mb-2.5 flex h-10 w-10 items-center justify-center rounded-full bg-white text-[var(--muted)] shadow-[var(--shadow-sm)]">
        {icon === 'lock' ? <Lock className="h-5 w-5" /> : <Inbox className="h-5 w-5" />}
      </div>
      <div className="text-[14px] font-semibold text-[var(--navy-dark)]">{title}</div>
      {description && <p className="mt-1 max-w-md text-[12.5px] text-[var(--muted)]">{description}</p>}
      {action && <div className="mt-3.5">{action}</div>}
    </div>
  );
}
