import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { ErrorState } from '@/components/common/ErrorState';
import { StatusTag } from '@/components/common/StatusTag';
import { useProjectId } from '@/hooks/useProjectId';
import { getPlanningConfig, listCandidates, selectCandidate } from '@/services/api/planning';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';
import type { PlanWeightMode } from '@/types/domain';

export function PlanningCandidatesPage() {
  const projectId = useProjectId();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);

  const [mode, setMode] = useState<PlanWeightMode>('job');
  const [subQuestionInput, setSubQuestionInput] = useState('');

  const { data: config } = useQuery({
    queryKey: qk.planningConfig(projectId),
    queryFn: () => getPlanningConfig(projectId),
  });

  const {
    data: candidates = [],
    isLoading,
    error,
    refetch,
  } = useQuery({
    queryKey: qk.candidates(projectId, mode),
    queryFn: () => listCandidates(projectId, mode),
    placeholderData: keepPreviousData,
  });

  const selectMut = useMutation({
    mutationFn: ({ candidateId, subQ }: { candidateId: string; subQ?: string }) =>
      selectCandidate(projectId, candidateId, subQ),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: qk.candidates(projectId, mode) });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      pushToast('已更新当前课题研究问题', 'success');
    },
    onError: (err) => {
      const action = classifyApiError(err, { scene: 'planning' });
      pushToast(action.kind === 'toast' ? action.message : '选定方向失败', 'warning');
    },
  });

  if (isLoading && candidates.length === 0) {
    return <div className="py-8 text-[13px] text-[var(--muted)]">正在加载三维比选结果…</div>;
  }

  if (error) {
    const action = classifyApiError(error);
    return (
      <ErrorState
        message={action.kind === 'error_state' ? action.message : '加载候选比选失败'}
        traceId={action.kind === 'error_state' ? action.traceId : undefined}
        onRetry={() => void refetch()}
      />
    );
  }

  const isFixedMode = config?.mentor_mode === 'fixed';

  return (
    <div>
      {isFixedMode && (
        <div className="mb-3.5 rounded-[10px] border border-[#f3d19e] bg-[var(--amber-soft)] px-4 py-3 text-[12.5px] text-[var(--amber)]">
          <div className="font-semibold">当前处于「已指定课题」模式：禁止更换主课题方向</div>
          <div className="mt-1.5 flex items-center gap-2">
            <input
              value={subQuestionInput}
              onChange={(e) => setSubQuestionInput(e.target.value)}
              placeholder="可在此细化子问题与实验方案描述…"
              className="flex-1 rounded-[6px] border border-[#e6c289] bg-white px-3 py-1 text-[12px] text-[var(--ink)] outline-none"
            />
            <button
              type="button"
              onClick={() => {
                const firstSelectable = candidates.find((c) => c.selectable);
                if (firstSelectable && subQuestionInput.trim()) {
                  selectMut.mutate({
                    candidateId: firstSelectable.id,
                    subQ: subQuestionInput.trim(),
                  });
                }
              }}
              className="rounded-[6px] bg-[var(--amber)] px-3 py-1 text-[12px] font-medium text-white"
            >
              保存子问题细化
            </button>
          </div>
        </div>
      )}

      <div className="mb-3.5 flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2">
          <span className="text-[12.5px] text-[var(--ink-secondary)]">排序侧重：</span>
          <button
            type="button"
            onClick={() => setMode('job')}
            className={`rounded-[6px] border px-3 py-1 text-[12px] font-medium ${
              mode === 'job'
                ? 'border-[var(--primary-navy)] bg-[var(--primary-navy)] text-white'
                : 'border-[var(--line-strong)] bg-white hover:bg-[var(--surface-hover)]'
            }`}
          >
            工程就业侧重
          </button>
          <button
            type="button"
            onClick={() => setMode('academic')}
            className={`rounded-[6px] border px-3 py-1 text-[12px] font-medium ${
              mode === 'academic'
                ? 'border-[var(--primary-navy)] bg-[var(--primary-navy)] text-white'
                : 'border-[var(--line-strong)] bg-white hover:bg-[var(--surface-hover)]'
            }`}
          >
            学术深造侧重
          </button>
        </div>
        <span className="text-[12px] text-[var(--muted)]">
          未满足前置条件或资源超限的候选不参与综合分排序
        </span>
      </div>

      <div className="grid grid-cols-2 gap-3.5">
        {candidates.map((c) => {
          const gateBadge =
            c.gate_status === 'ready' ? (
              <StatusTag tone="green">条件满足</StatusTag>
            ) : c.gate_status === 'data_pending' ? (
              <StatusTag tone="amber">数据授权待核实</StatusTag>
            ) : (
              <StatusTag tone="red">超出算力预算</StatusTag>
            );

          return (
            <div
              key={c.id}
              className={`rounded-[12px] border px-5 py-[18px] shadow-[var(--shadow-sm)] ${
                c.is_selected
                  ? 'border-[#93b4dc] bg-[#f8fbff]'
                  : 'border-[var(--line)] bg-white'
              }`}
            >
              <div className="flex items-center justify-between gap-2">
                <span className="text-[11.5px] text-[var(--muted)]">
                  {c.code} · {c.source_tag}
                </span>
                {gateBadge}
              </div>

              <h3 className="mt-2 text-[15px] font-bold text-[var(--navy-dark)]">{c.title}</h3>
              <p className="mt-1 text-[12px] text-[var(--ink-secondary)]">{c.reason}</p>

              <div className="mt-3 grid grid-cols-3 gap-2 rounded-[7px] bg-[var(--surface-subtle)] px-2.5 py-2 text-[12px]">
                <div>
                  研究意义：<strong>{c.score_meaning ?? '—'}</strong>
                </div>
                <div>
                  改进空间：<strong>{c.score_innovation ?? '—'}</strong>
                </div>
                <div>
                  完成条件：<strong>{c.score_feasibility ?? '待核实'}</strong>
                </div>
              </div>

              {!c.selectable && c.gate_reason && (
                <div className="mt-2 text-[11.5px] text-[var(--amber)]">{c.gate_reason}</div>
              )}

              <div className="mt-3 flex items-center justify-between border-t border-[var(--line)] pt-2.5">
                <span className="text-[12.5px]">
                  综合参考分：
                  <strong className="tabular-nums ml-1 text-[17px] text-[var(--primary-navy)]">
                    {c.composite_score !== null ? c.composite_score.toFixed(2) : '—'}
                  </strong>
                </span>

                {c.selectable ? (
                  <button
                    type="button"
                    disabled={isFixedMode || selectMut.isPending}
                    onClick={() => selectMut.mutate({ candidateId: c.id })}
                    className={`rounded-[6px] border px-3 py-1 text-[12px] font-medium ${
                      c.is_selected
                        ? 'border-[var(--teal)] bg-[var(--teal)] text-white'
                        : 'border-[var(--line-strong)] bg-white hover:bg-[var(--surface-hover)]'
                    }`}
                  >
                    {isFixedMode
                      ? '固定课题不可换题'
                      : c.is_selected
                        ? '当前已选定'
                        : '选为此方向'}
                  </button>
                ) : (
                  <button
                    type="button"
                    disabled
                    className="rounded-[6px] border border-[var(--line-strong)] bg-white px-3 py-1 text-[12px] font-medium"
                  >
                    条件未就绪
                  </button>
                )}
              </div>
            </div>
          );
        })}
      </div>
    </div>
  );
}
