import { ChevronDown, ChevronRight } from 'lucide-react';
import { useState } from 'react';
import type { QaTraceEvent } from '@/types/api';

export function TraceAccordion({
  trace,
  defaultOpen = true,
}: {
  trace: QaTraceEvent[];
  defaultOpen?: boolean;
}) {
  const [open, setOpen] = useState(defaultOpen);

  if (trace.length === 0) return null;

  const hasFallback = trace.some((t) => t.step === 3 && t.status === 'fallback');

  return (
    <div className="mt-2.5 rounded-[7px] border border-[var(--line)] bg-[var(--surface-subtle)] px-2.5 py-2 text-[11.5px]">
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        className="flex w-full items-center justify-between text-left text-[var(--ink-secondary)]"
      >
        <span className="flex items-center gap-1.5">
          {open ? <ChevronDown className="h-3.5 w-3.5" /> : <ChevronRight className="h-3.5 w-3.5" />}
          <span>模型调用过程（{trace.length}步）</span>
          {hasFallback && (
            <span className="rounded bg-[var(--amber-soft)] px-1.5 py-0.5 text-[10.5px] font-semibold text-[var(--amber)]">
              已切换同级备用通道
            </span>
          )}
        </span>
        <span className="font-medium text-[var(--primary-navy)]">{open ? '收起' : '展开'}</span>
      </button>

      {open && (
        <div className="mt-1.5 flex flex-wrap gap-1.5">
          {trace.map((step) => {
            const isFallback = step.status === 'fallback';
            const isRunning = step.status === 'running';
            return (
              <span
                key={step.step}
                className={`inline-flex items-center gap-1 rounded-[5px] border px-2 py-0.5 text-[11px] ${
                  isFallback
                    ? 'border-[#f3d19e] bg-[var(--amber-soft)] text-[var(--amber)]'
                    : isRunning
                      ? 'border-[#a3c2e8] bg-[var(--primary-soft)] text-[var(--primary-navy)]'
                      : 'border-[var(--line)] bg-white text-[var(--ink)]'
                }`}
              >
                <strong>{step.step}. {step.name}</strong>
                <span>{isFallback ? '已切换同级备用通道' : step.detail}</span>
                {step.latency_ms !== undefined && (
                  <span className="tabular-nums text-[var(--muted)]">({step.latency_ms}ms)</span>
                )}
              </span>
            );
          })}
        </div>
      )}
    </div>
  );
}
