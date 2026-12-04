import { CheckCircle2 } from 'lucide-react';
import type { StageVerificationSummary } from '@/types/domain';
import { StatusTag } from './StatusTag';

interface AcceptanceCriteriaBoxProps {
  verification?: StageVerificationSummary;
}

function overallBadge(
  status: StageVerificationSummary['overall_status'],
): { label: string; tone: 'green' | 'amber' | 'blue' | 'neutral' } {
  switch (status) {
    case 'accepted':
      return { label: '已验收通过', tone: 'green' };
    case 'needs_revision':
      return { label: '需补充修改', tone: 'amber' };
    case 'awaiting_review':
      return { label: '已提交待验收', tone: 'blue' };
    case 'in_progress':
      return { label: '实验推进中', tone: 'blue' };
    default:
      return { label: '待提交成果', tone: 'neutral' };
  }
}

export function AcceptanceCriteriaBox({ verification }: AcceptanceCriteriaBoxProps) {
  if (!verification) {
    return null;
  }

  const badge = overallBadge(verification.overall_status);

  return (
    <div className="rounded-[7px] border border-[var(--line)] bg-white p-2.5 text-[11.5px]">
      <div className="mb-1.5 flex flex-wrap items-center justify-between gap-2">
        <span className="flex items-center gap-1 font-bold text-[var(--navy-dark)]">
          <CheckCircle2 className="h-3.5 w-3.5 text-[var(--teal)]" />
          成果交付与导师验收进展
        </span>
        <StatusTag tone={badge.tone}>{badge.label}</StatusTag>
      </div>

      <div className="space-y-1 text-[11px] text-[var(--ink-secondary)]">
        <div>
          <strong className="text-[var(--ink)]">预期交付物：</strong>
          {verification.expected_deliverable || '待补充'}
        </div>
        <div>
          <strong className="text-[var(--ink)]">实际提交：</strong>
          {verification.submitted_count > 0 ? (
            <span>
              附件 {verification.submitted_names?.length ?? 0} 份
              {verification.submitted_names && verification.submitted_names.length > 0
                ? `（${verification.submitted_names.join('、')}）`
                : ''}
              ；关联实验 {verification.linked_experiments?.length ?? 0} 组
              {verification.linked_experiments && verification.linked_experiments.length > 0
                ? `（${verification.linked_experiments
                    .map((e) => `${e.exp_code} ${e.version_tag}${e.dataset_verified ? '·数据已核验' : ''}`)
                    .join('、')}）`
                : ''}
            </span>
          ) : (
            <span className="text-[var(--muted)]">暂未提交实验或附件</span>
          )}
        </div>
        <div>
          <strong className="text-[var(--ink)]">导师验收：</strong>
          {verification.mentor_review.verdict === 'accepted' ? (
            <span className="font-medium text-[var(--teal)]">
              验收通过
              {verification.mentor_review.verdict_note ? `（${verification.mentor_review.verdict_note}）` : ''}
            </span>
          ) : verification.mentor_review.verdict === 'needs_revision' ? (
            <span className="font-medium text-[var(--crimson)]">
              需补充修改：{verification.mentor_review.verdict_note}
            </span>
          ) : verification.mentor_review.verdict === 'pending_review' ? (
            <span className="text-[var(--primary-navy)]">
              有导师批注（{verification.mentor_review.verdict_note}）
            </span>
          ) : (
            <span className="text-[var(--muted)]">尚未形成导师验收结论</span>
          )}
        </div>
        {verification.next_actions.length > 0 && (
          <div className="mt-1 rounded bg-[var(--surface-subtle)] px-2 py-1 text-[var(--navy-dark)]">
            <strong>下一步待处理：</strong>
            {verification.next_actions.join('；')}
          </div>
        )}
      </div>
    </div>
  );
}
