export function MetricBar({
  value,
  max = 100,
  label,
  tone = 'navy',
  isLatencyOverThreshold,
}: {
  value: number;
  max?: number;
  label: string;
  tone?: 'navy' | 'teal' | 'warn' | 'danger';
  isLatencyOverThreshold?: boolean;
}) {
  const effectiveTone = isLatencyOverThreshold ? 'danger' : tone;
  const pct = Math.max(2, Math.min(100, (value / max) * 100));

  const fillColor =
    effectiveTone === 'teal'
      ? 'bg-[var(--teal)]'
      : effectiveTone === 'danger'
        ? 'bg-[var(--crimson)]'
        : effectiveTone === 'warn'
          ? 'bg-[#d97706]'
          : 'bg-[var(--primary-navy)]';

  return (
    <div className="flex items-center gap-2">
      <span
        className={`tabular-nums w-12 shrink-0 text-[12px] ${
          effectiveTone === 'danger' ? 'font-semibold text-[var(--crimson)]' : ''
        }`}
      >
        {label}
      </span>
      <div className="h-1.5 flex-1 overflow-hidden rounded-full bg-[#e6ecf2]">
        <span className={`block h-full rounded-full ${fillColor}`} style={{ width: `${pct}%` }} />
      </div>
    </div>
  );
}
