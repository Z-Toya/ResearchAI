import type { ReactNode } from 'react';

export function StatCard({
  label,
  value,
  unit,
  sub,
  valueColor,
}: {
  label: string;
  value: ReactNode;
  unit?: string;
  sub?: ReactNode;
  valueColor?: string;
}) {
  return (
    <div className="rounded-[9px] border border-[var(--line)] bg-[var(--surface)] px-4 py-3.5 shadow-[var(--shadow-sm)]">
      <div className="text-[12px] text-[var(--muted)]">{label}</div>
      <div
        className="app-stat-val tabular-nums mt-1 text-[24px] font-bold leading-tight text-[var(--navy-dark)]"
        style={valueColor ? { color: valueColor } : undefined}
      >
        {value}
        {unit && <small className="ml-1 text-[12px] font-normal text-[var(--muted)]">{unit}</small>}
      </div>
      {sub && <div className="mt-1 text-[11.5px] text-[var(--ink-secondary)]">{sub}</div>}
    </div>
  );
}
