import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useState, type FormEvent } from 'react';
import { Dialog, DialogContent } from '@/components/ui/Dialog';
import { adjustCandidateScore } from '@/services/api/planning';
import { classifyApiError } from '@/services/errorHandler';
import { useUiStore } from '@/stores/useUiStore';
import type { CandidateTopic } from '@/types/domain';

export function CandidateScoreDialog({ candidate, projectId, close }: {
  candidate: CandidateTopic;
  projectId: string;
  close: () => void;
}) {
  const queryClient = useQueryClient();
  const pushToast = useUiStore((state) => state.pushToast);
  const [meaning, setMeaning] = useState(String(candidate.score_meaning ?? ''));
  const [innovation, setInnovation] = useState(String(candidate.score_innovation ?? ''));
  const [reason, setReason] = useState('');
  const adjust = useMutation({
    mutationFn: () => adjustCandidateScore(projectId, candidate.id, {
      score_meaning: meaning === '' ? undefined : Number(meaning),
      score_innovation: innovation === '' ? undefined : Number(innovation),
      reason: reason.trim(),
    }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['p', projectId, 'candidates'] });
      pushToast('已更新评分并记录调整理由', 'success');
      close();
    },
    onError: (err) => {
      const action = classifyApiError(err, { scene: 'planning' });
      pushToast(action.kind === 'toast' || action.kind === 'error_state' ? action.message : '保存调整失败', 'error');
    },
  });
  const dimensions = [
    { label: '研究意义', suggested: candidate.suggested_score_meaning ?? candidate.score_meaning, value: meaning, set: setMeaning },
    { label: '改进空间', suggested: candidate.suggested_score_innovation ?? candidate.score_innovation, value: innovation, set: setInnovation },
  ];

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    adjust.mutate();
  };

  return (
    <Dialog open onOpenChange={(open) => { if (!open) close(); }}>
      <DialogContent title="调整候选评分" description={candidate.title}>
        <form onSubmit={submit} className="space-y-3 text-[12px]">
          <div className="grid grid-cols-2 gap-3">
            {dimensions.map(({ label, suggested, value, set }) => suggested !== null && (
              <label key={label} className="space-y-1">
                <span className="block font-semibold">{label}</span>
                <input
                  aria-label={label}
                  type="number"
                  step="0.1"
                  min={Math.max(1, Number((suggested - 1).toFixed(1)))}
                  max={Math.min(5, Number((suggested + 1).toFixed(1)))}
                  value={value}
                  onChange={(event) => set(event.target.value)}
                  className="w-full rounded border border-[var(--line-strong)] px-2.5 py-1.5"
                />
                <span className="block text-[var(--muted)]">原始建议分 {suggested} · 可调整 ±1 分</span>
              </label>
            ))}
          </div>
          <label className="block">
            <span className="mb-1 block font-semibold">调整理由</span>
            <textarea
              required
              rows={2}
              maxLength={1000}
              value={reason}
              onChange={(event) => setReason(event.target.value)}
              className="w-full rounded border border-[var(--line-strong)] px-2.5 py-1.5"
            />
          </label>
          <button type="submit" disabled={adjust.isPending || !reason.trim() || (meaning === '' && innovation === '')}
            className="rounded-[6px] bg-[var(--primary-navy)] px-3 py-1.5 font-medium text-white disabled:opacity-50">
            保存评分调整
          </button>
        </form>
        {Boolean(candidate.score_adjustments?.length) && (
          <section aria-label="评分调整记录" className="mt-4 border-t border-[var(--line)] pt-2.5 text-[12px]">
            <h4 className="font-semibold">评分调整记录</h4>
            <ul className="mt-1.5 max-h-48 space-y-2 overflow-y-auto">
              {candidate.score_adjustments?.slice().reverse().map((entry) => (
                <li key={entry.adjusted_at}>
                  <p className="text-[var(--muted)]">
                    {new Date(entry.adjusted_at).toLocaleString('zh-CN')} · 意义 {entry.score_meaning ?? '—'} · 改进 {entry.score_innovation ?? '—'}
                  </p>
                  <p className="break-words">{entry.reason}</p>
                </li>
              ))}
            </ul>
          </section>
        )}
      </DialogContent>
    </Dialog>
  );
}
