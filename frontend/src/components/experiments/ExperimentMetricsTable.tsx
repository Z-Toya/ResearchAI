import { MetricBar } from '@/components/common/MetricBar';
import { StatusTag } from '@/components/common/StatusTag';
import type { ExperimentMetric } from '@/types/domain';

export interface ExperimentMetricsTableProps {
  metrics: ExperimentMetric[];
  emptyText?: string;
}

/**
 * 可复用的只读实验指标对照表（供学生端 ExperimentArchivesPage 与成员 2 导师端 MentorInspectPage 共享使用）
 */
export function ExperimentMetricsTable({
  metrics,
  emptyText = '当前实验版本暂未录入对照指标数据。',
}: ExperimentMetricsTableProps) {
  if (!metrics || metrics.length === 0) {
    return (
      <div className="rounded-[9px] border border-dashed border-[var(--line-strong)] bg-[var(--surface-subtle)] px-4 py-5 text-center text-[12.5px] text-[var(--muted)]">
        {emptyText}
      </div>
    );
  }

  return (
    <div className="overflow-x-auto rounded-[9px] border border-[var(--line)]">
      <table className="w-full min-w-[680px] border-collapse text-left text-[12.5px]">
        <thead>
          <tr className="border-b border-[var(--line)] bg-[#f7f9fc] text-[11.5px] font-semibold text-[var(--muted)]">
            <th className="min-w-[180px] px-3.5 py-2.5">对照组设置</th>
            <th className="w-[200px] min-w-[175px] px-3.5 py-2.5">前10召回率</th>
            <th className="min-w-[96px] whitespace-nowrap px-3.5 py-2.5">排序准确率</th>
            <th className="w-[185px] min-w-[165px] px-3.5 py-2.5">单次响应耗时</th>
            <th className="min-w-[96px] whitespace-nowrap px-3.5 py-2.5">标记</th>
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
                <td className="min-w-[180px] break-words px-3.5 py-2.5 leading-[1.45] text-[var(--navy-dark)]">
                  {m.group_name}
                </td>
                <td className="px-3.5 py-2.5">
                  <MetricBar
                    value={m.recall_at_10}
                    max={100}
                    label={`${m.recall_at_10}%`}
                    tone="teal"
                  />
                </td>
                <td className="whitespace-nowrap px-3.5 py-2.5 tabular-nums">{m.rank_acc}%</td>
                <td className="px-3.5 py-2.5">
                  <MetricBar
                    value={m.latency_ms}
                    max={400}
                    label={`${m.latency_ms}ms`}
                    isLatencyOverThreshold={m.latency_ms > 200}
                  />
                </td>
                <td className="whitespace-nowrap px-3.5 py-2.5">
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
