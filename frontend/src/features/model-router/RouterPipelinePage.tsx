import { useMutation } from '@tanstack/react-query';
import { Loader2 } from 'lucide-react';
import { useState, type FormEvent } from 'react';
import { useNavigate } from 'react-router-dom';
import { StatusTag } from '@/components/common/StatusTag';
import { simulateRouter } from '@/services/api/router';
import { classifyApiError } from '@/services/errorHandler';
import type { ModelTier, RouterSimulateRequest } from '@/types/domain';

const SCENARIOS: { key: RouterSimulateRequest['scenario']; title: string; prompt: string }[] = [
  { key: 'case-fast', title: '文献分类与检索词扩展', prompt: '给本课题文献分类，并生成检索词。' },
  { key: 'case-long', title: '多篇论文实验条件提取对比', prompt: '对比论文A和论文B的实验条件，整理控制变量。' },
  { key: 'case-reasoning', title: '实验异常分析与选题可行性评估', prompt: '分析 E02 召回率下降的原因，提出单变量对照方案。' },
  { key: 'case-code', title: '统计检验与实验绘图脚本生成', prompt: '编写 Python 代码，对比实验耗时并生成绘图脚本。' },
];
const TIERS: Record<ModelTier, string> = { light: '轻量快速', long_context: '长文本阅读', reasoning: '深度推理', code: '代码辅助' };
const STEPS = [
  ['隔离与模式', '课题资料隔离，通用问题正常作答'], ['识别任务', '判断问题需要哪类能力'], ['检索证据', '提取相关片段'],
  ['选择模型', '按任务分配模型通道'], ['核验引用', '检查原文与实验来源'],
];

export function RouterPipelinePage() {
  const navigate = useNavigate();
  const [scenario, setScenario] = useState<RouterSimulateRequest['scenario']>('case-reasoning');
  const isRealMode = import.meta.env.VITE_API_MODE === 'real';
  const [prompt, setPrompt] = useState(isRealMode ? '' : SCENARIOS[2]!.prompt);
  const simMut = useMutation({ mutationFn: simulateRouter });
  const result = simMut.data;
  const errorAction = simMut.isError ? classifyApiError(simMut.error) : null;
  const handleSubmit = (event: FormEvent) => {
    event.preventDefault();
    if (!prompt.trim()) return;
    simMut.mutate({ scenario, prompt: prompt.trim(), dry_run: true, planning: { context_tokens: 0, output_tokens: 512, context_window: 8192 } });
  };

  return (
    <div>
      <div className="mb-[18px] flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="app-page-title text-[20px] font-bold text-[var(--navy-dark)]">模型调用流程</h1>
          <p className="mt-1 text-[12.5px] text-[var(--muted)]">了解科研任务如何分配到合适的模型通道。</p>
        </div>
        <button type="button" onClick={() => navigate('/router/metrics')} className="rounded-lg bg-[var(--primary-navy)] px-4 py-2 text-[12.5px] text-white">查看成本测算</button>
      </div>
      <section className="mb-4 rounded-xl border border-[var(--line)] bg-white p-5 shadow-[var(--shadow-sm)]">
        <h2 className="mb-3 text-[14px] font-bold text-[var(--navy-dark)]">任务处理流程</h2>
        <div className="grid grid-cols-1 gap-3 md:grid-cols-5">{STEPS.map(([title, description], index) => (
          <div key={title} className="rounded-lg border border-[var(--line)] bg-[var(--surface-subtle)] p-3">
            <div className="mb-1 text-[12.5px] font-semibold text-[var(--navy-dark)]">{index + 1}. {title}</div>
            <p className="text-[12px] text-[var(--muted)]">{description}</p>
          </div>
        ))}</div>
      </section>
      <form onSubmit={handleSubmit} className="rounded-xl border border-[var(--line)] bg-white p-5 shadow-[var(--shadow-sm)]">
        <fieldset disabled={simMut.isPending}>
          <legend className="mb-3 text-[14px] font-bold text-[var(--navy-dark)]">试一试任务分流</legend>
          <div className="mb-4 grid grid-cols-2 gap-3 xl:grid-cols-4">{SCENARIOS.map((item) => (
            <button key={item.key} type="button" onClick={() => { setScenario(item.key); if (!isRealMode) setPrompt(item.prompt); simMut.reset(); }}
              className={`rounded-lg border p-3 text-left text-[12px] ${scenario === item.key ? 'border-[#93b4dc] bg-[var(--primary-soft)]' : 'border-[var(--line)] bg-[var(--surface-subtle)]'}`}>{item.title}</button>
          ))}</div>
          <label className="mb-3 block text-[12px] font-semibold text-[var(--ink-secondary)]">待分析任务
            <textarea aria-label="待分析任务" value={prompt} maxLength={4000} rows={3} required onChange={(e) => { setPrompt(e.target.value); simMut.reset(); }}
              className="mt-1.5 w-full resize-y rounded-lg border border-[var(--line-strong)] px-3 py-2 text-[13px] font-normal" />
          </label>
          <div className="flex flex-wrap items-center gap-3">
            <button type="submit" className="inline-flex items-center gap-2 rounded-lg bg-[var(--primary-navy)] px-4 py-2 text-[13px] font-medium text-white disabled:opacity-60">
              {simMut.isPending && <Loader2 className="h-4 w-4 animate-spin" />}{simMut.isPending ? '分析中…' : '查看推荐通道'}
            </button>
            <span className="text-[12px] text-[var(--muted)]">根据输入分析任务类型，结果可用于选择模型通道。</span>
          </div>
        </fieldset>
        {simMut.isError && <p role="alert" className="mt-3 text-[12px] text-[var(--crimson)]">{errorAction && 'message' in errorAction ? errorAction.message : '分析失败，请重试。'}</p>}
        {result && <div className="mt-4 rounded-lg border border-[#b7dfd9] bg-[#f4fbfa] p-4" aria-label="任务分流结果">
          <h2 className="mb-2 text-[13px] font-semibold text-[var(--navy-dark)]">推荐通道：{TIERS[result.active_tier]}{result.model_name ? ` · ${result.model_name}` : ''}</h2>
          <p className="text-[12px] text-[var(--ink-secondary)]">{result.analysis?.matched_hits.length
            ? `根据“${result.analysis.matched_hits.slice(0, 3).join('、')}”等任务特征，建议使用${TIERS[result.active_tier]}通道。`
            : `建议先使用${TIERS[result.active_tier]}通道处理此任务。`}</p>
          {result.analysis?.ambiguous && <p className="mt-1 text-[12px] text-[var(--amber)]">任务类型不够明确，可补充具体目标后再试。</p>}
          {!isRealMode && result.is_mock && <div className="mt-2"><StatusTag tone="neutral">演示示例</StatusTag></div>}
        </div>}
      </form>
    </div>
  );
}
