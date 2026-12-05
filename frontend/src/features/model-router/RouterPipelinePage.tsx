import { useMutation, useQueryClient } from '@tanstack/react-query';
import { Loader2 } from 'lucide-react';
import { useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { StatusTag } from '@/components/common/StatusTag';
import { simulateRouter } from '@/services/api/router';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import type { RouterSimulateRequest, RouterSimulateResponse } from '@/types/domain';

const SCENARIOS: Array<{
  key: RouterSimulateRequest['scenario'];
  title: string;
  level: string;
}> = [
  { key: 'case-fast', title: '文献分类与检索词扩展', level: '高频轻量任务' },
  { key: 'case-long', title: '多篇论文实验条件提取对比', level: '长文本阅读任务' },
  { key: 'case-reasoning', title: '实验异常分析与选题可行性评估', level: '复杂分析与评估任务' },
  { key: 'case-code', title: '统计检验与实验绘图脚本生成', level: '代码辅助任务' },
];

export function RouterPipelinePage() {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [scenario, setScenario] = useState<RouterSimulateRequest['scenario']>('case-reasoning');
  const [dryRun, setDryRun] = useState(true);
  const [result, setResult] = useState<RouterSimulateResponse | null>(null);

  const simMut = useMutation({
    mutationFn: (req: RouterSimulateRequest) => simulateRouter(req),
    onSuccess: (data) => {
      setResult(data);
      if (!data.dry_run) {
        void queryClient.invalidateQueries({ queryKey: qk.routerMetrics() });
      }
    },
  });

  useEffect(() => {
    simMut.mutate({ scenario, dry_run: dryRun });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [scenario, dryRun]);

  const errorAction = simMut.isError ? classifyApiError(simMut.error) : null;
  const errorMsg =
    errorAction && 'message' in errorAction ? errorAction.message : '路由演练请求失败，请稍后重试';

  return (
    <div>
      <div className="mb-[18px] flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="app-page-title text-[20px] font-bold text-[var(--navy-dark)]">模型调用流程</h1>
          <p className="mt-[3px] text-[12.5px] text-[var(--muted)]">
            根据科研任务类型选用合适模型，结合已读文献缓存兼顾分析质量与调用费用
          </p>
        </div>
        <div className="flex items-center gap-3">
          <label className="flex items-center gap-1.5 text-[12px] text-[var(--ink-secondary)]">
            <input
              type="checkbox"
              checked={dryRun}
              onChange={(e) => setDryRun(e.target.checked)}
            />
            <span>仅演练路由决策（dry_run）</span>
          </label>
          <button
            type="button"
            onClick={() => navigate('/router/metrics')}
            className="rounded-[7px] bg-[var(--primary-navy)] px-[13px] py-[6.5px] text-[12.5px] font-medium text-white hover:bg-[#163a69]"
          >
            查看成本测算
          </button>
        </div>
      </div>

      <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
        <div className="mb-3.5 flex flex-wrap items-center justify-between gap-2">
          <h2 className="text-[14.5px] font-bold text-[var(--navy-dark)]">按任务类型分流示意</h2>
          <div className="flex flex-wrap items-center gap-2">
            {simMut.isPending && (
              <span className="inline-flex items-center gap-1 rounded-[999px] bg-[#edf4fc] px-2.5 py-0.5 text-[11.5px] font-medium text-[var(--primary-navy)]">
                <Loader2 className="h-3 w-3 animate-spin" />
                {dryRun ? '路由演练中…' : '正在触发模型实测…'}
              </span>
            )}
            {result && (
              <>
                <StatusTag tone="green">{result.speed_label}</StatusTag>
                <StatusTag tone="blue">{result.price_ratio_label}</StatusTag>
                <StatusTag tone={result.dry_run ? 'neutral' : 'teal'}>
                  {result.dry_run ? 'Dry Run 演练' : result.is_mock ? 'Mock 实测触发' : '真实模型实测'}
                </StatusTag>
              </>
            )}
          </div>
        </div>

        {simMut.isError && (
          <div className="mb-4 rounded-[8px] border border-[#f5c2c7] bg-[#fdf2f2] px-3.5 py-2.5 text-[12px] text-[#9b1c1c]">
            {errorMsg}
          </div>
        )}

        <div className="mb-4 grid grid-cols-4 gap-3.5">
          {SCENARIOS.map((sc) => {
            const active = scenario === sc.key;
            return (
              <button
                key={sc.key}
                type="button"
                onClick={() => setScenario(sc.key)}
                className={`rounded-[12px] border p-3.5 text-left ${
                  active
                    ? 'border-[#93b4dc] bg-[#f8fbff]'
                    : 'border-[var(--line)] bg-[var(--surface-subtle)] hover:border-[#cbd5e1]'
                }`}
              >
                <div className="text-[12.5px] font-semibold text-[var(--navy-dark)]">{sc.title}</div>
                <div className="mt-1 text-[11.5px] text-[var(--muted)]">{sc.level}</div>
              </button>
            );
          })}
        </div>

        {result && (
          <>
            <div className="grid grid-cols-5 items-stretch gap-2.5">
              {result.steps.map((st) => {
                if (st.step_no === 4) {
                  return (
                    <div
                      key={st.step_no}
                      className="flex flex-col gap-1.5 rounded-[9px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3"
                    >
                      <StatusTag tone="amber">{st.tag}</StatusTag>
                      <div
                        className={`rounded-[6px] border px-2 py-1.5 text-[11.5px] ${
                          result.active_tier === 'light'
                            ? 'border-[var(--teal)] bg-[var(--teal-soft)] font-semibold'
                            : 'border-[var(--line)] bg-white'
                        }`}
                      >
                        轻量快速模型（分类 / 改写）
                      </div>
                      <div
                        className={`rounded-[6px] border px-2 py-1.5 text-[11.5px] ${
                          result.active_tier === 'long_context'
                            ? 'border-[var(--teal)] bg-[var(--teal-soft)] font-semibold'
                            : 'border-[var(--line)] bg-white'
                        }`}
                      >
                        长文本模型（解析 / 对比）
                      </div>
                      <div
                        className={`rounded-[6px] border px-2 py-1.5 text-[11.5px] ${
                          result.active_tier === 'reasoning'
                            ? 'border-[var(--teal)] bg-[var(--teal-soft)] font-semibold'
                            : 'border-[var(--line)] bg-white'
                        }`}
                      >
                        深度推理模型（评估 / 归因）
                      </div>
                      <div
                        className={`rounded-[6px] border px-2 py-1.5 text-[11.5px] ${
                          result.active_tier === 'code'
                            ? 'border-[var(--teal)] bg-[var(--teal-soft)] font-semibold'
                            : 'border-[var(--line)] bg-white'
                        }`}
                      >
                        代码辅助模型（统计 / 绘图）
                      </div>
                    </div>
                  );
                }

                return (
                  <div
                    key={st.step_no}
                    className="flex flex-col gap-1.5 rounded-[9px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3"
                  >
                    <StatusTag
                      tone={st.step_no === 3 ? 'teal' : st.step_no === 5 ? 'green' : 'blue'}
                    >
                      {st.tag}
                    </StatusTag>
                    <strong className="text-[13px] text-[var(--navy-dark)]">{st.title}</strong>
                    <p className="text-[11.5px] text-[var(--ink-secondary)]">{st.detail}</p>
                  </div>
                );
              })}
            </div>

            <div className="mt-4 rounded-[10px] border border-[var(--line)] bg-[var(--surface-subtle)] px-4 py-3 text-[12.5px]">
              <strong>调度说明：</strong>
              <span>{result.description}</span>
              {result.dry_run && (
                <p className="mt-1.5 text-[11.5px] text-[var(--muted)]">
                  提示：当前勾选了「仅演练路由决策」，只演示分流规则、不调用模型也不记账；取消勾选后再点上方任意卡片，即可真实触发模型并更新「查看成本测算」中的累计次数与费用。
                </p>
              )}
            </div>

            {!result.dry_run && (
              <div className="mt-3.5 rounded-[10px] border border-[#b7dfd9] bg-[#f4fbfa] px-4 py-3.5">
                <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
                  <div className="flex flex-wrap items-center gap-2">
                    <strong className="text-[13px] text-[var(--navy-dark)]">实测调用结果</strong>
                    <StatusTag tone={result.is_mock ? 'amber' : 'teal'}>
                      {result.is_mock ? 'Mock 模式响应' : '真实模型响应'}
                    </StatusTag>
                    {typeof result.latency_ms === 'number' && (
                      <StatusTag tone="blue">实测耗时 {result.latency_ms} ms</StatusTag>
                    )}
                    <span className="text-[11.5px] text-[var(--muted)]">
                      已记录至模型调用账单（scene=simulate）
                    </span>
                  </div>
                  <button
                    type="button"
                    onClick={() => navigate('/router/metrics')}
                    className="rounded-[6px] border border-[#96cfc6] bg-white px-2.5 py-1 text-[11.5px] font-medium text-[var(--teal)] hover:bg-[#eaf6f4]"
                  >
                    查看最新成本测算 →
                  </button>
                </div>
                <div className="max-h-[220px] overflow-y-auto whitespace-pre-wrap rounded-[8px] border border-[#d6ebe8] bg-white px-3.5 py-2.5 text-[12.5px] leading-relaxed text-[var(--ink-secondary)]">
                  {result.output_preview?.trim()
                    ? result.output_preview
                    : '本次实测已完成并写入模型调用日志。'}
                </div>
              </div>
            )}
          </>
        )}
      </div>
    </div>
  );
}
