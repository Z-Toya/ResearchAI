import { Loader2 } from 'lucide-react';
import type { ParseStatus } from '@/types/domain';
import { StatusTag } from './StatusTag';

const STATUS_CONFIG: Record<ParseStatus, { label: string; tone: 'neutral' | 'blue' | 'green' | 'red' | 'amber'; spinning?: boolean }> = {
  pending: { label: '排队解析', tone: 'amber', spinning: true },
  processing: { label: '解析中', tone: 'blue', spinning: true },
  ready: { label: '已解析', tone: 'green' },
  failed: { label: '解析失败', tone: 'red' },
  deleting: { label: '删除中', tone: 'neutral', spinning: true },
  deleted: { label: '已移除', tone: 'neutral' },
};

export function ParseStatusTag({ status }: { status: ParseStatus }) {
  const cfg = STATUS_CONFIG[status] ?? { label: status, tone: 'neutral' as const };
  return (
    <StatusTag tone={cfg.tone}>
      {cfg.spinning && <Loader2 className="h-3 w-3 animate-spin" />}
      {cfg.label}
    </StatusTag>
  );
}
