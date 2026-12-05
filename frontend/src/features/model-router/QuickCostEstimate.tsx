import { useMutation } from '@tanstack/react-query';
import { useState, type FormEvent } from 'react';
import { simulateRouter } from '@/services/api/router';
import type { RouterSimulateRequest } from '@/types/domain';

const TASKS: { key: RouterSimulateRequest['scenario']; label: string; prompt: string }[] = [
  { key: 'case-fast', label: '分类与检索词整理', prompt: '分类：整理文献标签' },
  { key: 'case-long', label: '文献提取与对比', prompt: '对比：整理实验条件' },
  { key: 'case-reasoning', label: '实验分析与归因', prompt: '归因：分析实验异常' },
  { key: 'case-code', label: '代码与绘图', prompt: '脚本：生成实验绘图' },
];

export function QuickCostEstimate() {
  const [scenario, setScenario] = useState<RouterSimulateRequest['scenario']>('case-fast');
  const [count, setCount] = useState(100);
  const estimate = useMutation({
    mutationFn: async (input: { scenario: RouterSimulateRequest['scenario']; count: number }) => {
      const task = TASKS.find((item) => item.key === input.scenario)!;
      const response = await simulateRouter({ scenario: input.scenario, prompt: task.prompt, dry_run: true,
        planning: { context_tokens: 2000, output_tokens: 512, context_window: 8192 } });
      const price = response.analysis?.cost_estimates.find((item) => item.tier === response.active_tier);
      if (!price || !response.analysis) throw new Error('缺少参考费率');
      return { total: price.cost_cny * input.count, count: input.count, input: response.analysis.estimated_input_tokens, output: response.analysis.planned_output_tokens };
    },
  });
  const submit = (event: FormEvent) => { event.preventDefault(); estimate.mutate({ scenario, count }); };
  return (
    <form onSubmit={submit} aria-label="理论费用估算" className="rounded-[9px] border border-[var(--line)] bg-white px-4 py-3.5 shadow-[var(--shadow-sm)]">
      <div className="text-[12px] text-[var(--muted)]">理论估算</div>
      <div className="mt-1 text-[24px] font-bold tabular-nums text-[var(--primary-navy)]" aria-live="polite">{estimate.data ? `约 ¥${estimate.data.total.toFixed(4)}` : '—'}</div>
      <fieldset disabled={estimate.isPending} className="mt-3 flex flex-wrap items-end gap-2">
        <label className="min-w-0 flex-1 text-[11.5px] text-[var(--muted)]">任务类型
          <select aria-label="估算任务类型" value={scenario} onChange={(e) => { setScenario(e.target.value as RouterSimulateRequest['scenario']); estimate.reset(); }} className="mt-1 w-full rounded border border-[var(--line-strong)] bg-white px-2 py-1.5 text-[12px] text-[var(--ink)]">
            {TASKS.map((task) => <option key={task.key} value={task.key}>{task.label}</option>)}
          </select>
        </label>
        <label className="w-[76px] text-[11.5px] text-[var(--muted)]">调用次数
          <input aria-label="预计调用次数" type="number" min={1} max={1000000} step={1} required value={count} onChange={(e) => { setCount(Number(e.target.value)); estimate.reset(); }} className="mt-1 w-full rounded border border-[var(--line-strong)] px-2 py-1.5 text-[12px] text-[var(--ink)]" />
        </label>
        <button type="submit" className="rounded bg-[var(--primary-navy)] px-3 py-1.5 text-[12px] text-white disabled:opacity-60">{estimate.isPending ? '估算中…' : '估算'}</button>
      </fieldset>
      <p className="mt-2 text-[11px] text-[var(--muted)]">{estimate.data
        ? `${estimate.data.count} 次调用，按每次约 ${estimate.data.input} 输入 / ${estimate.data.output} 输出 Token 和配置费率估算。`
        : '按典型单次用量粗估，仅供参考，不产生模型调用。'}</p>
      {estimate.isError && <p role="alert" className="mt-1 text-[12px] text-[var(--crimson)]">暂时无法估算，请重试。</p>}
    </form>
  );
}
