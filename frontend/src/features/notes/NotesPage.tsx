import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Plus } from 'lucide-react';
import { useEffect, useState } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { EmptyState } from '@/components/common/EmptyState';
import { ErrorState } from '@/components/common/ErrorState';
import { StatusTag } from '@/components/common/StatusTag';
import { useProjectId } from '@/hooks/useProjectId';
import { listAnnotations } from '@/services/api/annotations';
import { createNote, listNotes, updateNote } from '@/services/api/notes';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';

export function NotesPage() {
  const projectId = useProjectId();
  const { noteId } = useParams<{ noteId?: string }>();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);

  const {
    data: notes = [],
    isLoading,
    error,
    refetch,
  } = useQuery({
    queryKey: qk.notes(projectId),
    queryFn: () => listNotes(projectId),
  });

  const { data: annotations = [] } = useQuery({
    queryKey: qk.annotations(projectId),
    queryFn: () => listAnnotations(projectId),
  });

  const activeNote = notes.find((n) => n.id === noteId) || notes[0];

  const [title, setTitle] = useState('');
  const [goal, setGoal] = useState('');
  const [setup, setSetup] = useState('');
  const [observation, setObservation] = useState('');
  const [nextStep, setNextStep] = useState('');

  useEffect(() => {
    if (activeNote) {
      setTitle(activeNote.title);
      setGoal(activeNote.goal);
      setSetup(activeNote.setup);
      setObservation(activeNote.observation);
      setNextStep(activeNote.next_step);
    }
  }, [activeNote]);

  const createMut = useMutation({
    mutationFn: () =>
      createNote(projectId, {
        note_type: 'experiment',
        title: 'E03 消融实验记录',
        task_ref: 'E03',
        paper_refs: ['论文A/B'],
        goal: '分别测试查询重写与窗口缩减的单变量效果。',
        setup: '中文评测集 v1.2 · RTX 4090',
        observation: '',
        next_step: '',
      }),
    onSuccess: (created) => {
      void queryClient.invalidateQueries({ queryKey: qk.notes(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      navigate(`/student/${projectId}/notes/${created.id}`);
      pushToast('已新建实验笔记', 'success');
    },
  });

  const saveMut = useMutation({
    mutationFn: () => {
      if (!activeNote) throw new Error('no active note');
      return updateNote(projectId, activeNote.id, {
        title,
        goal,
        setup,
        observation,
        next_step: nextStep,
      });
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: qk.notes(projectId) });
      pushToast('笔记已保存', 'success');
    },
  });

  if (isLoading) {
    return <div className="py-8 text-[13px] text-[var(--muted)]">正在加载研究笔记…</div>;
  }

  if (error) {
    const action = classifyApiError(error);
    return (
      <ErrorState
        message={action.kind === 'error_state' ? action.message : '加载研究笔记失败'}
        traceId={action.kind === 'error_state' ? action.traceId : undefined}
        onRetry={() => void refetch()}
      />
    );
  }

  return (
    <div>
      <div className="mb-[18px] flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="app-page-title text-[20px] font-bold text-[var(--navy-dark)]">研究笔记</h1>
          <p className="mt-[3px] text-[12.5px] text-[var(--muted)]">
            集中管理文献阅读批注与独立实验记录，并与具体研究任务保持关联（默认学生私有）
          </p>
        </div>
        <button
          type="button"
          disabled={createMut.isPending}
          onClick={() => createMut.mutate()}
          className="inline-flex items-center gap-1.5 rounded-[7px] bg-[var(--primary-navy)] px-[13px] py-[6.5px] text-[12.5px] font-medium text-white hover:bg-[#163a69]"
        >
          <Plus className="h-4 w-4" />
          新建实验笔记
        </button>
      </div>

      <div className="grid grid-cols-[270px_minmax(0,1fr)] items-start gap-4">
        <div className="rounded-[12px] border border-[var(--line)] bg-white px-4 py-3.5 shadow-[var(--shadow-sm)]">
          <div className="mb-2.5 text-[13.5px] font-bold text-[var(--navy-dark)]">笔记与批注列表</div>
          <div className="space-y-2">
            {notes.map((n) => {
              const selected = activeNote?.id === n.id;
              return (
                <button
                  key={n.id}
                  type="button"
                  onClick={() => navigate(`/student/${projectId}/notes/${n.id}`)}
                  className={`block w-full rounded-[10px] border px-3 py-2.5 text-left ${
                    selected
                      ? 'border-[#93b4dc] bg-[#f8fbff]'
                      : 'border-[var(--line)] bg-[var(--surface-subtle)] hover:border-[#cbd5e1]'
                  }`}
                >
                  <div className="flex items-center justify-between gap-2">
                    <StatusTag tone={n.note_type === 'experiment' ? 'teal' : 'blue'}>
                      {n.note_type === 'experiment' ? '实验笔记' : '阅读笔记'}
                    </StatusTag>
                    <span className="text-[11px] text-[var(--muted)]">{n.updated_at}</span>
                  </div>
                  <div className="mt-1.5 text-[12.5px] font-semibold text-[var(--navy-dark)]">
                    {n.title}
                  </div>
                  {(n.source_message_id || n.task_ref) && (
                    <div className="mt-0.5 text-[11px] text-[var(--muted)]">
                      {n.source_message_id ? '来自科研问答' : `关联：${n.task_ref}`}
                    </div>
                  )}
                </button>
              );
            })}

            <div className="my-2.5 h-px bg-[var(--line)]" />
            <div className="text-[12px] text-[var(--muted)]">文献侧栏批注</div>

            {annotations.map((a) => (
              <button
                key={a.id}
                type="button"
                onClick={() =>
                  navigate(`/student/${projectId}/literature/reader/${a.paper_id}?page=${a.page_no}`)
                }
                className="block w-full rounded-[10px] border border-[var(--line)] bg-[var(--surface-subtle)] px-3 py-2.5 text-left hover:border-[#93b4dc]"
              >
                <div className="flex items-center justify-between gap-2">
                  <StatusTag tone="amber">
                    {a.paper_code} p.{a.page_no}
                  </StatusTag>
                  <StatusTag>{a.task_ref}</StatusTag>
                </div>
                <div className="mt-1.5 text-[11.5px] text-[var(--ink)]">{a.comment}</div>
              </button>
            ))}
          </div>
        </div>

        {activeNote ? (
          <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
            <div className="mb-3.5 flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                {activeNote.task_ref && <StatusTag tone="teal">任务 {activeNote.task_ref}</StatusTag>}
                <StatusTag>来源：{activeNote.paper_refs.join(' / ') || (activeNote.source_message_id ? '科研问答' : '自建')}</StatusTag>
                <StatusTag tone="neutral">学生私有</StatusTag>
              </div>
              <div className="flex items-center gap-2">
                {activeNote.task_ref && (
                  <button
                    type="button"
                    onClick={() => navigate(`/student/${projectId}/experiments/archives`)}
                    className="rounded-[6px] px-2.5 py-1 text-[12px] font-medium text-[var(--primary-navy)] hover:bg-[var(--primary-soft)]"
                  >
                    查看对应实验数据
                  </button>
                )}
                <button
                  type="button"
                  disabled={saveMut.isPending}
                  onClick={() => saveMut.mutate()}
                  className="rounded-[6px] bg-[var(--primary-navy)] px-3 py-1 text-[12px] font-medium text-white hover:bg-[#163a69]"
                >
                  {saveMut.isPending ? '保存中…' : '保存记录'}
                </button>
              </div>
            </div>

            <input
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              className="mb-3.5 w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-2 text-[15.5px] font-bold text-[var(--navy-dark)] outline-none focus:border-[var(--primary-navy)]"
            />

            <div className="mb-3.5 grid grid-cols-2 gap-3.5">
              <div>
                <label htmlFor="note-goal" className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                  {activeNote.source_message_id ? '原始问题' : '实验目的'}
                </label>
                <textarea
                  id="note-goal"
                  rows={3}
                  value={goal}
                  onChange={(e) => setGoal(e.target.value)}
                  className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-2 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
                />
              </div>
              <div>
                <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                  环境与数据版本
                </label>
                <textarea
                  rows={3}
                  value={setup}
                  onChange={(e) => setSetup(e.target.value)}
                  className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-2 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
                />
              </div>
            </div>

            <div className="mb-3.5">
              <label htmlFor="note-observation" className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                {activeNote.source_message_id ? '问答正文' : '现象观察与问题分析'}
              </label>
              <textarea
                id="note-observation"
                rows={4}
                value={observation}
                onChange={(e) => setObservation(e.target.value)}
                className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-2 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
              />
            </div>

            <div>
              <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                后续安排
              </label>
              <input
                value={nextStep}
                onChange={(e) => setNextStep(e.target.value)}
                className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-2 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
              />
            </div>
          </div>
        ) : (
          <EmptyState title="暂无笔记" description="点击右上角新建您的第一条结构化实验笔记。" />
        )}
      </div>
    </div>
  );
}
