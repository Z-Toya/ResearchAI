import { useQuery } from '@tanstack/react-query';
import { AlertTriangle } from 'lucide-react';
import { useNavigate } from 'react-router-dom';
import { Bar, BarChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts';
import { ErrorState } from '@/components/common/ErrorState';
import { StatCard } from '@/components/common/StatCard';
import { StatusTag } from '@/components/common/StatusTag';
import { getRouterMetrics } from '@/services/api/router';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { QuickCostEstimate } from './QuickCostEstimate';

function formatCny(value: number): string {
  if (!Number.isFinite(value)) return '¥0.0000';
  return `¥${value.toFixed(4)}`;
}

export function RouterMetricsPage() {
  const navigate = useNavigate();

  const {
    data: metrics,
    isLoading,
    error,
    refetch,
  } = useQuery({
    queryKey: qk.routerMetrics(),
    queryFn: () => getRouterMetrics(),
  });

  if (isLoading) {
    return <div className="py-8 text-[13px] text-[var(--muted)]">正在加载三口径成本看板…</div>;
  }

  if (error || !metrics) {
    const action = classifyApiError(error);
    return (
      <ErrorState
        message={action.kind === 'error_state' ? action.message : '加载成本看板失败'}
        traceId={action.kind === 'error_state' ? action.traceId : undefined}
        onRetry={() => void refetch()}
      />
    );
  }

  const comparisonChartData = [
    {
      name: '同 Token 推理档参考费率',
      费用元: metrics.theoretical_baseline_cost_cny,
    },
    {
      name: '历史调用记录费率折算',
      费用元: metrics.measured_cost_cny,
    },
  ];

  return (
    <div>
      <div className="mb-[18px] flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="app-page-title text-[20px] font-bold text-[var(--navy-dark)]">
            成本测算
          </h1>
          <p className="mt-[3px] text-[12.5px] text-[var(--muted)]">
            实测用量、理论估算与 Mock 分开展示（{metrics.scope_label}）。
          </p>
        </div>
        <button
          type="button"
          onClick={() => navigate('/router/pipeline')}
          className="rounded-[7px] border border-[var(--line-strong)] bg-white px-[13px] py-[6.5px] text-[12.5px] font-medium hover:bg-[var(--surface-hover)]"
        >
          返回调用流程
        </button>
      </div>

      <details className="mb-4 text-[12px] text-[var(--muted)]">
        <summary className="cursor-pointer">计算口径说明</summary>
        <p className="mt-2">
        以下金额按历史调用记录中的配置费率折算，不等于供应商实际账单。本地推理的参考费率不代表 API 支出，硬件与电费未计入；同 Token 基线没有重新执行强模型，也没有测量无缓存输入。真实质量、耗时与降本收益待全员合并后评测。
        </p>
      </details>
      {metrics.unknown_usage_calls > 0 && (
        <div className="mb-4 flex items-center gap-2 rounded-[8px] border border-[#f3d19e] bg-[var(--amber-soft)] px-4 py-2.5 text-[12.5px] text-[var(--amber)]">
          <AlertTriangle className="h-4 w-4 shrink-0" />
          <span>
            <strong>部分调用缺少用量，合计费用不完整：</strong>
            检测到 {metrics.unknown_usage_calls} 次供应商调用未返回 token usage，实测汇总仅统计已返回用量调用。
          </span>
        </div>
      )}

      <div className="mb-4 grid grid-cols-1 gap-3.5 xl:grid-cols-3">
        <StatCard
          label="实测用量折算"
          value={formatCny(metrics.measured_cost_cny)}
          valueColor="var(--teal)"
          sub={`${metrics.measured_calls} 次有完整用量的历史调用，按记录费率折算。`}
        />
        <QuickCostEstimate />
        <StatCard
          label="Mock 模拟调用次数"
          value={metrics.mock_calls}
          unit="次"
          sub="模拟调用独立统计，不计入实测费用。"
        />
      </div>

      <p className="mb-5 text-[12px] text-[var(--muted)]">金额均为参考折算，本地推理不产生云端 Token 账单。</p>
      <details className="rounded-xl border border-[var(--line)] bg-white p-4">
        <summary className="cursor-pointer text-[13px] font-semibold text-[var(--navy-dark)]">查看历史调用明细与参考基线</summary>
      <div className="mt-4 grid grid-cols-1 gap-4 xl:grid-cols-[minmax(0,1.65fr)_minmax(300px,1fr)]">
        <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
          <h2 className="mb-3.5 text-[14.5px] font-bold text-[var(--navy-dark)]">
            科研常见场景模型分工与三口径明细
          </h2>
          <div className="overflow-x-auto rounded-[9px] border border-[var(--line)]">
            <table className="w-full border-collapse text-left text-[12.5px]">
              <thead>
                <tr className="border-b border-[var(--line)] bg-[#f7f9fc] text-[11.5px] font-semibold text-[var(--muted)]">
                  <th className="px-3 py-2.5">任务场景</th>
                  <th className="px-3 py-2.5">预估占比</th>
                  <th className="px-3 py-2.5">优先模型 / 备用</th>
                  <th className="px-3 py-2.5">实测调用 / 费用</th>
                  <th className="px-3 py-2.5">配置费率比例</th>
                </tr>
              </thead>
              <tbody>
                {metrics.tiers.map((t) => (
                  <tr key={t.tier} className="border-b border-[#eef2f6] last:border-b-0">
                    <td className="px-3 py-2.5">
                      <div className="font-semibold text-[var(--navy-dark)]">{t.scene_desc}</div>
                      <div className="text-[11px] text-[var(--muted)]">{t.saving_strategy}</div>
                    </td>
                    <td className="tabular-nums px-3 py-2.5">约 {t.estimated_share_pct}%</td>
                    <td className="px-3 py-2.5">
                      <StatusTag
                        tone={
                          t.tier === 'long_context'
                            ? 'blue'
                            : t.tier === 'reasoning'
                              ? 'teal'
                              : t.tier === 'code'
                                ? 'amber'
                                : 'neutral'
                        }
                      >
                        {t.tier_name}
                      </StatusTag>
                      <div className="mt-1 font-mono text-[11px] text-[var(--muted)]">
                        {t.primary_model} / {t.backup_model}
                      </div>
                    </td>
                    <td className="tabular-nums px-3 py-2.5">
                      <div>{t.measured_calls} 次</div>
                      <div className="text-[11.5px] text-[var(--teal)]">
                        {formatCny(t.measured_cost_cny)}
                      </div>
                    </td>
                    <td className="px-3 py-2.5 font-semibold text-[var(--green)]">{t.price_ratio}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>

        <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
          <h2 className="mb-1 text-[14.5px] font-bold text-[var(--navy-dark)]">
            历史用量折算与参考基线
          </h2>
          <p className="mb-3 text-[11.5px] text-[var(--muted)]">
            注：Benchmark 实测对照报告见仓库 benchmark/ 目录，不与理论估算混算
          </p>
          <div className="h-[220px]">
            <ResponsiveContainer width="100%" height="100%">
              <BarChart data={comparisonChartData} margin={{ top: 10, right: 12, left: 6, bottom: 0 }}>
                <CartesianGrid strokeDasharray="3 3" stroke="#e2e8f0" />
                <XAxis dataKey="name" tick={{ fontSize: 11, fill: '#4b5c70' }} />
                <YAxis
                  width={62}
                  tick={{ fontSize: 11, fill: '#7a8b9e' }}
                  tickFormatter={(v: number) => `¥${Number(v).toFixed(4)}`}
                />
                <Tooltip
                  formatter={(value) => [formatCny(Number(value ?? 0)), '费用']}
                />
                <Bar dataKey="费用元" fill="#0f766e" radius={[6, 6, 0, 0]} />
              </BarChart>
            </ResponsiveContainer>
          </div>
        </div>
      </div>
      </details>
    </div>
  );
}
