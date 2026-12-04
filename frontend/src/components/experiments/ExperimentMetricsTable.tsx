import { MetricBar } from '@/components/common/MetricBar';
import { StatusTag } from '@/components/common/StatusTag';
import type { ExperimentMetric } from '@/types/domain';

export interface ExperimentMetricsTableProps {
  metrics: ExperimentMetric[];
  emptyText?: string;
  /** 窄容器（如阶段报告的证据区）下收紧列宽与内边距，避免表格被截断。 */
  compact?: boolean;
}

/**
 * 可复用的只读实验指标对照表（供学生端 ExperimentArchivesPage 与成员 2 导师端 MentorInspectPage 共享使用）
 */
export function ExperimentMetricsTable({
  metrics,
  emptyText = '当前实验版本暂未录入对照指标数据。',
  compact = false,
}: ExperimentMetricsTableProps) {
  if (!metrics || metrics.length === 0) {
    return (
      <div className="rounded-[9px] border border-dashed border-[var(--line-strong)] bg-[var(--surface-subtle)] px-4 py-5 text-center text-[12.5px] text-[var(--muted)]">
        {emptyText}
      </div>
    );
  }

  const cell = compact ? 'px-2.5 py-2' : 'px-3.5 py-2.5';
  const barCol = compact ? 'min-w-[110px]' : 'min-w-[165px]';
  return (
    <div className="overflow-x-auto rounded-[9px] border border-[var(--line)]">
      <table
        className={`w-full border-collapse text-left text-[12.5px] ${compact ? 'min-w-[520px]' : 'min-w-[680px]'}`}
      >
        <thead>
          <tr className="border-b border-[var(--line)] bg-[#f7f9fc] text-[11.5px] font-semibold text-[var(--muted)]">
            <th className={`${compact ? 'min-w-[120px]' : 'min-w-[180px]'} ${cell}`}>对照组设置</th>
            <th className={`${compact ? '' : 'w-[200px]'} ${barCol} ${cell}`}>前10召回率</th>
            <th className={`whitespace-nowrap ${cell}`}>排序准确率</th>
            <th className={`${barCol} ${cell}`}>单次响应耗时</th>
            <th className={`whitespace-nowrap ${cell}`}>标记</th>
          </tr>
        </thead>
        <tbody>
          {metrics.map((m) => {
            const tagLabel = m.remark_tag?.trim() || (m.is_ours ? '本方案' : '对照');
            return (
              <tr
                key={m.id}
                className={`border-b border-[#eef2f6] last:border-b-0 ${
                  m.is_ours ? 'bg-[#f4fbf8] font-semibold' : 'hover:bg-[#fafcfe]'
                }`}
              >
                <td className={`${compact ? 'min-w-[120px]' : 'min-w-[180px]'} break-words ${cell} leading-[1.45] text-[var(--navy-dark)]`}>
                  {m.group_name}
                </td>
                <td className={cell}>
                  <MetricBar
                    value={m.recall_at_10}
                    max={100}
                    label={`${m.recall_at_10}%`}
                    tone="teal"
                  />
                </td>
                <td className={`whitespace-nowrap ${cell} tabular-nums`}>{m.rank_acc}%</td>
                <td className={cell}>
                  <MetricBar
                    value={m.latency_ms}
                    max={400}
                    label={`${m.latency_ms}ms`}
                    isLatencyOverThreshold={m.latency_ms > 200}
                  />
                </td>
                <td className={`whitespace-nowrap ${cell}`}>
                  <StatusTag
                    tone={
                      m.latency_ms > 200
                        ? 'red'
                        : m.is_ours
                          ? 'green'
                          : tagLabel.includes('掉点')
                            ? 'amber'
                            : 'neutral'
                    }
                  >
                    {tagLabel}
                  </StatusTag>
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}
