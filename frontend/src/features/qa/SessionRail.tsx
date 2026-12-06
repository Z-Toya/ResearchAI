import { useMutation, useQueryClient } from '@tanstack/react-query';
import { Archive, ArchiveRestore, MessageSquare, Plus, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { Dialog, DialogContent } from '@/components/ui/Dialog';
import { archiveQaSession, deleteQaSession } from '@/services/api/qa';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';
import type { QaSession } from '@/types/domain';

export function SessionRail({ projectId, sessions, activeId, archived, disabled, loading, failed, onSelect, onRetry }: {
  projectId: string; sessions: QaSession[]; activeId?: string; archived: boolean;
  disabled: boolean; loading: boolean; failed: boolean;
  onSelect: (id?: string) => void; onRetry: () => void;
}) {
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);
  const [deleting, setDeleting] = useState<QaSession | null>(null);
  const mut = useMutation({
    mutationFn: ({ id, action }: { id: string; action: 'archive' | 'restore' | 'delete' }) =>
      action === 'delete' ? deleteQaSession(projectId, id) : archiveQaSession(projectId, id, action === 'archive'),
    onSuccess: (_data, vars) => {
      void queryClient.invalidateQueries({ queryKey: qk.qaSessions(projectId) });
      queryClient.removeQueries({ queryKey: qk.qaMessages(projectId, vars.id) });
      if (activeId === vars.id) onSelect();
      setDeleting(null);
      pushToast(vars.action === 'delete' ? '会话已删除' : vars.action === 'archive' ? '会话已归档' : '会话已恢复', 'success');
    },
    onError: () => pushToast('会话操作失败，请重试', 'error'),
  });
  return (
    <section className="mb-4 border-b border-[var(--line)] pb-4" aria-label="会话列表">
      <button type="button" disabled={disabled || mut.isPending} onClick={() => onSelect()}
        className="mb-3 flex w-full items-center justify-center gap-2 rounded-lg bg-[var(--primary-navy)] px-3 py-2 text-[12px] text-white disabled:opacity-50">
        <Plus className="h-4 w-4" />新建会话
      </button>
      <h2 className="mb-2 text-[12px] font-semibold text-[var(--muted)]">{archived ? '已归档会话' : '最近会话'}</h2>
      {loading && <p className="text-xs text-[var(--muted)]">正在加载会话…</p>}
      {failed && <button type="button" onClick={onRetry} className="text-xs text-[var(--crimson)]">加载失败，点击重试</button>}
      {!loading && !failed && sessions.length === 0 && <p className="py-3 text-xs text-[var(--muted)]">{archived ? '暂无归档会话' : '开始一次新的科研讨论'}</p>}
      <div className="max-h-[330px] space-y-1 overflow-y-auto">
        {sessions.map((session) => (
          <div key={session.id} className={`rounded-lg p-2 ${activeId === session.id ? 'bg-[var(--primary-soft)]' : 'hover:bg-[var(--surface-hover)]'}`}>
            <button type="button" disabled={disabled || mut.isPending} onClick={() => onSelect(session.id)}
              aria-current={activeId === session.id ? 'page' : undefined} title={session.title}
              className="flex w-full items-center gap-1.5 text-left text-[12px] text-[var(--navy-dark)] disabled:opacity-50">
              <MessageSquare className="h-3.5 w-3.5 shrink-0" /><span className="truncate">{session.title}</span>
            </button>
            <div className="mt-1.5 flex items-center justify-between text-[10px] text-[var(--muted)]">
              <time>{session.updated_at.slice(0, 10)}</time>
              <span className="flex gap-2">
                <button type="button" disabled={disabled || mut.isPending} aria-label={`${archived ? '恢复' : '归档'}会话：${session.title}`}
                  title={archived ? '恢复会话' : '归档会话'}
                  onClick={() => mut.mutate({ id: session.id, action: archived ? 'restore' : 'archive' })}>
                  {archived ? <ArchiveRestore className="h-3.5 w-3.5" /> : <Archive className="h-3.5 w-3.5" />}
                </button>
                <button type="button" disabled={disabled || mut.isPending} aria-label={`删除会话：${session.title}`} title="删除会话" onClick={() => setDeleting(session)}>
                  <Trash2 className="h-3.5 w-3.5 text-[var(--crimson)]" />
                </button>
              </span>
            </div>
          </div>
        ))}
      </div>
      <Dialog open={Boolean(deleting)} onOpenChange={(open) => { if (!open && !mut.isPending) setDeleting(null); }}>
        <DialogContent title="删除会话" description={`确定删除「${deleting?.title ?? ''}」？删除后将从会话列表中移除。`}>
          <div className="flex justify-end gap-3">
            <button type="button" disabled={mut.isPending} onClick={() => setDeleting(null)} className="rounded border px-3 py-1.5 text-sm">取消</button>
            <button type="button" disabled={mut.isPending} onClick={() => deleting && mut.mutate({ id: deleting.id, action: 'delete' })}
              className="rounded bg-[var(--crimson)] px-3 py-1.5 text-sm text-white">{mut.isPending ? '删除中…' : '确认删除'}</button>
          </div>
        </DialogContent>
      </Dialog>
    </section>
  );
}
