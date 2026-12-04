import { Bar, BarChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts';
import type { ExperimentMetric } from '@/types/domain';

/** 横轴标签去掉括号说明并限长，避免在窄容器里被截成半句。 */
export function chartGroupLabel(groupName: string): string {
  const head = (groupName.split(/（|\(/)[0] ?? '').trim() || groupName;
  return head.length > 12 ? `${head.slice(0, 12)}…` : head;
}

/** 对照组召回率与耗时的柱状图，供实验档案和阶段报告的证据区共用。 */
export function MetricsCompareChart({ metrics }: { metrics: ExperimentMetric[] }) {
  return (
    <div className="h-[170px] rounded-[9px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3">
      <ResponsiveContainer width="100%" height="100%">
        <BarChart
          data={metrics.map((m) => ({
            name: chartGroupLabel(m.group_name),
            召回率: m.recall_at_10,
            耗时ms: m.latency_ms,
          }))}
          margin={{ top: 8, right: 16, left: -12, bottom: 0 }}
        >
          <CartesianGrid strokeDasharray="3 3" stroke="#e2e8f0" />
          <XAxis dataKey="name" tick={{ fontSize: 11, fill: '#4b5c70' }} />
          <YAxis tick={{ fontSize: 11, fill: '#7a8b9e' }} />
          <Tooltip />
          <Bar dataKey="召回率" fill="#0f766e" radius={[4, 4, 0, 0]} />
          <Bar dataKey="耗时ms" fill="#1e4b85" radius={[4, 4, 0, 0]} />
        </BarChart>
      </ResponsiveContainer>
    </div>
  );
}
