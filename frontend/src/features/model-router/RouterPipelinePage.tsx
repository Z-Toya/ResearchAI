import { useMutation } from '@tanstack/react-query';
import { useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { StatusTag } from '@/components/common/StatusTag';
import { simulateRouter } from '@/services/api/router';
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
  const [scenario, setScenario] = useState<RouterSimulateRequest['scenario']>('case-reasoning');
  const [dryRun, setDryRun] = useState(true);
  const [result, setResult] = useState<RouterSimulateResponse | null>(null);

  const simMut = useMutation({
    mutationFn: (req: RouterSimulateRequest) => simulateRouter(req),
    onSuccess: (data) => setResult(data),
  });

  useEffect(() => {
    simMut.mutate({ scenario, dry_run: dryRun });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [scenario, dryRun]);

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
          {result && (
            <div className="flex items-center gap-2">
              <StatusTag tone="green">{result.speed_label}</StatusTag>
              <StatusTag tone="blue">{result.price_ratio_label}</StatusTag>
              <StatusTag>{result.dry_run ? 'Dry Run 演练' : '实测触发'}</StatusTag>
            </div>
          )}
        </div>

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
            </div>
          </>
        )}
      </div>
    </div>
  );
}
