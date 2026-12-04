import type { ScheduleVersionDiff } from '@/types/domain';
import { StatusTag } from './StatusTag';

interface VersionDiffSummaryBoxProps {
  diff?: ScheduleVersionDiff;
}

function diffTone(
  changeType: ScheduleVersionDiff['changes'][number]['change_type'],
): 'green' | 'amber' | 'blue' | 'red' | 'neutral' {
  switch (changeType) {
    case 'added':
      return 'green';
    case 'removed':
      return 'red';
    case 'delayed':
      return 'amber';
    case 'deliverable_changed':
    case 'renumbered':
      return 'blue';
    default:
      return 'neutral';
  }
}

function diffLabel(changeType: ScheduleVersionDiff['changes'][number]['change_type']): string {
  switch (changeType) {
    case 'added':
      return '新增任务';
    case 'removed':
      return '移除任务';
    case 'delayed':
      return '周期延期';
    case 'rescheduled':
      return '周期调整';
    case 'deliverable_changed':
      return '交付物变更';
    case 'renumbered':
      return '重新编号';
    case 'status_changed':
      return '状态更新';
  }
}

export function VersionDiffSummaryBox({ diff }: VersionDiffSummaryBoxProps) {
  if (!diff) {
    return null;
  }

  return (
    <div className="mt-2 rounded-[8px] border border-[#dce6f2] bg-white p-2.5 text-[11.5px]">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="font-semibold text-[var(--primary-navy)]">
          版本变更对比（{diff.from_version} → {diff.to_version}）
        </span>
        <span className="text-[11px] text-[var(--ink-secondary)]">{diff.summary}</span>
      </div>

      {diff.changes.length > 0 && (
        <ul className="mt-1.5 space-y-1 border-t border-[var(--line)] pt-1.5">
          {diff.changes.map((ch, idx) => (
            <li
              key={`${ch.change_type}-${ch.stage_id ?? ch.task_code}-${idx}`}
              className="flex flex-wrap items-center gap-1.5 text-[11px] text-[var(--ink-secondary)]"
            >
              <StatusTag tone={diffTone(ch.change_type)}>{diffLabel(ch.change_type)}</StatusTag>
              <span className="text-[var(--ink)]">{ch.detail}</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
