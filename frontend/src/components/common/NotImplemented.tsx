import { Construction } from 'lucide-react';

export function NotImplemented({
  title = '该功能后端开发中',
  description = '当前接口返回 501 / 50101，待对应后端业务模块上线后自动可用。',
}: {
  title?: string;
  description?: string;
}) {
  return (
    <div className="rounded-[12px] border border-[var(--line)] bg-[var(--surface-subtle)] px-5 py-6 text-center">
      <div className="mx-auto mb-2 flex h-9 w-9 items-center justify-center rounded-full bg-[var(--amber-soft)] text-[var(--amber)]">
        <Construction className="h-4 w-4" />
      </div>
      <div className="text-[13.5px] font-semibold text-[var(--navy-dark)]">{title}</div>
      <p className="mt-1 text-[12px] text-[var(--muted)]">{description}</p>
    </div>
  );
}
