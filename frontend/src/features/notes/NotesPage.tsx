import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Plus, Search, Trash2, X } from 'lucide-react';
import { useEffect, useMemo, useState, type FormEvent } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { ApiErrorFallback } from '@/components/common/ApiErrorFallback';
import { EmptyState } from '@/components/common/EmptyState';
import { StatusTag } from '@/components/common/StatusTag';
import { Dialog, DialogContent } from '@/components/ui/Dialog';
import { useProjectId } from '@/hooks/useProjectId';
import { deleteAnnotation, listAnnotations } from '@/services/api/annotations';
import { createNote, deleteNote, listNotes, updateNote } from '@/services/api/notes';
import { listPapers } from '@/services/api/papers';
import {
  extractErrorMessage,
  invalidateM4Downstream,
  m4Routes,
  useProjectTaskSuggestions,
} from '@/services/m4CrossModule';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';

type NoteFilterType = 'all' | 'experiment' | 'reading';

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

  const { data: papers = [] } = useQuery({
    queryKey: qk.papers(projectId),
    queryFn: () => listPapers(projectId),
  });

  const { tasks: taskSuggestions } = useProjectTaskSuggestions(projectId);
  const taskDatalistId = `notes-task-suggestions-${projectId}`;

  // 左侧列表筛选与搜索状态
  const [filterType, setFilterType] = useState<NoteFilterType>('all');
  const [searchKeyword, setSearchKeyword] = useState('');
  const [confirmDeleteAnnId, setConfirmDeleteAnnId] = useState<string | null>(null);
  const [confirmDeleteNoteId, setConfirmDeleteNoteId] = useState<string | null>(null);

  const filteredNotes = useMemo(() => {
    const kw = searchKeyword.trim().toLowerCase();
    return notes.filter((n) => {
      if (filterType !== 'all' && n.note_type !== filterType) return false;
      if (!kw) return true;
      return (
        n.title.toLowerCase().includes(kw) ||
        n.task_ref.toLowerCase().includes(kw) ||
        n.observation.toLowerCase().includes(kw) ||
        n.goal.toLowerCase().includes(kw)
      );
    });
  }, [notes, filterType, searchKeyword]);

  const activeNote =
    notes.find((n) => n.id === noteId) || filteredNotes[0] || notes[0];

  // 右侧当前选中笔记编辑态
  const [editNoteType, setEditNoteType] = useState<'experiment' | 'reading'>('experiment');
  const [title, setTitle] = useState('');
  const [editTaskRef, setEditTaskRef] = useState('');
  const [editPaperRefs, setEditPaperRefs] = useState<string[]>([]);
  const [customRefInput, setCustomRefInput] = useState('');
  const [goal, setGoal] = useState('');
  const [setup, setSetup] = useState('');
  const [observation, setObservation] = useState('');
  const [nextStep, setNextStep] = useState('');

  // 新建笔记弹窗状态
  const [createOpen, setCreateOpen] = useState(false);
  const [newNoteType, setNewNoteType] = useState<'experiment' | 'reading'>('experiment');
  const [newTitle, setNewTitle] = useState('');
  const [newTaskRef, setNewTaskRef] = useState('');
  const [newSelectedCodes, setNewSelectedCodes] = useState<string[]>([]);
  const [newExtraRef, setNewExtraRef] = useState('');
  const [newGoal, setNewGoal] = useState('');
  const [newSetup, setNewSetup] = useState('');

  // 切换课题空间时重置筛选、搜索与弹窗状态
  useEffect(() => {
    setFilterType('all');
    setSearchKeyword('');
    setConfirmDeleteAnnId(null);
    setConfirmDeleteNoteId(null);
    setCreateOpen(false);
    setCustomRefInput('');
  }, [projectId]);

  useEffect(() => {
    if (activeNote) {
      setEditNoteType(activeNote.note_type);
      setTitle(activeNote.title);
      setEditTaskRef(activeNote.task_ref);
      setEditPaperRefs(activeNote.paper_refs ?? []);
      setCustomRefInput('');
      setGoal(activeNote.goal);
      setSetup(activeNote.setup);
      setObservation(activeNote.observation);
      setNextStep(activeNote.next_step);
    } else {
      setEditNoteType('experiment');
      setTitle('');
      setEditTaskRef('');
      setEditPaperRefs([]);
      setCustomRefInput('');
      setGoal('');
      setSetup('');
      setObservation('');
      setNextStep('');
    }
  }, [activeNote]);

  const openCreateDialog = () => {
    setNewNoteType('experiment');
    setNewTitle('');
    setNewTaskRef(taskSuggestions[0]?.task_code ?? '');
    setNewSelectedCodes(papers[0] ? [papers[0].code] : []);
    setNewExtraRef('');
    setNewGoal('');
    setNewSetup('');
    setCreateOpen(true);
  };

  const toggleNewPaperCode = (code: string) => {
    setNewSelectedCodes((prev) =>
      prev.includes(code) ? prev.filter((c) => c !== code) : [...prev, code],
    );
  };

  const addEditRef = (refValue: string) => {
    const trimmed = refValue.trim();
    if (!trimmed) return;
    if (!editPaperRefs.includes(trimmed)) {
      setEditPaperRefs([...editPaperRefs, trimmed]);
    }
    setCustomRefInput('');
  };

  const removeEditRef = (refValue: string) => {
    setEditPaperRefs((prev) => prev.filter((item) => item !== refValue));
  };

  const createMut = useMutation({
    mutationFn: () => {
      const mergedRefs = [...newSelectedCodes];
      for (const extra of newExtraRef
        .split(/[，,;；]+/)
        .map((s) => s.trim())
        .filter(Boolean)) {
        if (!mergedRefs.includes(extra)) {
          mergedRefs.push(extra);
        }
      }
      return createNote(projectId, {
        note_type: newNoteType,
        title: newTitle.trim(),
        task_ref: newTaskRef.trim(),
        paper_refs: mergedRefs,
        goal: newGoal.trim(),
        setup: newSetup.trim(),
        observation: '',
        next_step: '',
      });
    },
    onSuccess: (created) => {
      setCreateOpen(false);
      void invalidateM4Downstream(queryClient, projectId, ['notes', 'overview']);
      navigate(m4Routes.note(projectId, created.id));
      pushToast(
        created.note_type === 'reading' ? '已新建文献阅读笔记' : '已新建结构化实验笔记',
        'success',
      );
    },
    onError: (err) => {
      pushToast(extractErrorMessage(err, '新建研究笔记失败'), 'error');
    },
  });

  const saveMut = useMutation({
    mutationFn: () => {
      if (!activeNote) throw new Error('未选中研究笔记');
      const finalRefs = [...editPaperRefs];
      const pendingInput = customRefInput.trim();
      if (pendingInput && !finalRefs.includes(pendingInput)) {
        finalRefs.push(pendingInput);
      }
      return updateNote(projectId, activeNote.id, {
        note_type: editNoteType,
        title: title.trim(),
        task_ref: editTaskRef.trim(),
        paper_refs: finalRefs,
        goal,
        setup,
        observation,
        next_step: nextStep,
      });
    },
    onSuccess: (updated) => {
      setCustomRefInput('');
      setEditPaperRefs(updated.paper_refs);
      void invalidateM4Downstream(queryClient, projectId, ['notes']);
      pushToast('研究笔记已保存', 'success');
    },
    onError: (err) => {
      pushToast(extractErrorMessage(err, '保存研究笔记失败'), 'error');
    },
  });

  const deleteAnnMut = useMutation({
    mutationFn: (annId: string) => deleteAnnotation(projectId, annId),
    onSuccess: () => {
      setConfirmDeleteAnnId(null);
      void invalidateM4Downstream(queryClient, projectId, ['annotations', 'overview']);
      pushToast('已清理该条文献侧栏批注', 'default');
    },
    onError: (err) => {
      pushToast(extractErrorMessage(err, '删除批注失败'), 'error');
    },
  });

  const deleteNoteMut = useMutation({
    mutationFn: (nid: string) => deleteNote(projectId, nid),
    onSuccess: (_res, deletedId) => {
      setConfirmDeleteNoteId(null);
      void invalidateM4Downstream(queryClient, projectId, ['notes', 'overview']);
      const remaining = notes.filter((n) => n.id !== deletedId);
      if (remaining[0]) {
        navigate(m4Routes.note(projectId, remaining[0].id));
      } else {
        navigate(`/student/${projectId}/notes`);
      }
      pushToast('已删除该条研究笔记', 'default');
    },
    onError: (err) => {
      setConfirmDeleteNoteId(null);
      pushToast(extractErrorMessage(err, '删除研究笔记失败'), 'error');
    },
  });

  const handleCreateSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (!newTitle.trim()) {
      pushToast('请输入笔记标题', 'warning');
      return;
    }
    createMut.mutate();
  };

  if (isLoading) {
    return <div className="py-8 text-[13px] text-[var(--muted)]">正在加载研究笔记…</div>;
  }

  if (error) {
    return (
      <ApiErrorFallback
        error={error}
        fallbackMessage="加载研究笔记失败"
        onRetry={() => void refetch()}
      />
    );
  }

  return (
    <div>
      {taskSuggestions.length > 0 && (
        <datalist id={taskDatalistId}>
          {taskSuggestions.map((t) => (
            <option key={t.id} value={t.task_code}>
              {t.title}（{t.week_range}）
            </option>
          ))}
        </datalist>
      )}

      <div className="mb-[18px] flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="app-page-title text-[20px] font-bold text-[var(--navy-dark)]">研究笔记</h1>
          <p className="mt-[3px] text-[12.5px] text-[var(--muted)]">
            集中管理文献阅读批注与结构化实验/阅读记录，并与具体研究任务保持关联（默认学生私有，导师端不可查看）
          </p>
        </div>
        <button
          type="button"
          onClick={openCreateDialog}
          className="inline-flex items-center gap-1.5 rounded-[7px] bg-[var(--primary-navy)] px-[13px] py-[6.5px] text-[12.5px] font-medium text-white hover:bg-[#163a69]"
        >
          <Plus className="h-4 w-4" />
          新建研究笔记
        </button>
      </div>

      <div className="grid grid-cols-[285px_minmax(0,1fr)] items-start gap-4">
        {/* 左侧笔记筛选与侧栏批注联动列表 */}
        <div className="rounded-[12px] border border-[var(--line)] bg-white px-4 py-3.5 shadow-[var(--shadow-sm)]">
          <div className="mb-2.5 flex items-center justify-between">
            <span className="text-[13.5px] font-bold text-[var(--navy-dark)]">笔记与批注列表</span>
            <span className="text-[11px] text-[var(--muted)]">共 {notes.length} 篇</span>
          </div>

          {/* 类型切换与关键词搜索 */}
          <div className="mb-2.5 space-y-2">
            <div className="grid grid-cols-3 gap-1 rounded-[7px] bg-[#edf1f6] p-[3px] text-[11.5px]">
              {(
                [
                  { key: 'all', label: '全部' },
                  { key: 'experiment', label: '实验笔记' },
                  { key: 'reading', label: '阅读笔记' },
                ] as const
              ).map((tab) => (
                <button
                  key={tab.key}
                  type="button"
                  onClick={() => setFilterType(tab.key)}
                  className={`rounded-[5px] py-1 font-semibold transition ${
                    filterType === tab.key
                      ? 'bg-white text-[var(--primary-navy)] shadow-[var(--shadow-sm)]'
                      : 'text-[var(--ink-secondary)] hover:text-[var(--navy-dark)]'
                  }`}
                >
                  {tab.label}
                </button>
              ))}
            </div>

            <div className="relative">
              <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-[var(--muted)]" />
              <input
                value={searchKeyword}
                onChange={(e) => setSearchKeyword(e.target.value)}
                placeholder="搜索标题、任务号或记录内容…"
                className="w-full rounded-[7px] border border-[var(--line)] bg-[var(--surface-subtle)] py-1.5 pl-8 pr-2.5 text-[12px] outline-none focus:border-[var(--primary-navy)] focus:bg-white"
              />
            </div>
          </div>

          <div className="space-y-2">
            {filteredNotes.length === 0 ? (
              <div className="rounded-[8px] border border-dashed border-[var(--line-strong)] px-3 py-4 text-center text-[12px] text-[var(--muted)]">
                无匹配笔记记录
              </div>
            ) : (
              filteredNotes.map((n) => {
                const selected = activeNote?.id === n.id;
                return (
                  <button
                    key={n.id}
                    type="button"
                    onClick={() => navigate(m4Routes.note(projectId, n.id))}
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
                    <div className="mt-0.5 text-[11px] text-[var(--muted)]">
                      {n.task_ref.trim() ? `关联任务：${n.task_ref}` : '未绑定任务'}
                    </div>
                  </button>
                );
              })
            )}

            <div className="my-2.5 h-px bg-[var(--line)]" />
            <div className="flex items-center justify-between text-[12px] text-[var(--muted)]">
              <span>文献侧栏批注</span>
              <span>{annotations.length} 条</span>
            </div>

            {annotations.length === 0 ? (
              <div className="text-[11.5px] text-[var(--muted)]">暂无文献侧栏批注</div>
            ) : (
              annotations.map((a) => {
                const isConfirmDelete = confirmDeleteAnnId === a.id;
                return (
                  <div
                    key={a.id}
                    onClick={() => {
                      if (!isConfirmDelete && !a.source_removed) {
                        navigate(m4Routes.reader(projectId, a.paper_id, a.page_no, a.id));
                      }
                    }}
                    className={`rounded-[10px] border border-[var(--line)] bg-[var(--surface-subtle)] px-3 py-2.5 text-left ${a.source_removed ? '' : 'cursor-pointer hover:border-[#93b4dc]'}`}
                  >
                    <div className="flex items-center justify-between gap-1.5">
                      <div className="flex flex-wrap items-center gap-1">
                        <StatusTag tone="amber">
                          {a.paper_code || '已移除文献'} p.{a.page_no}
                          {a.source_removed && ' · 原文不可用'}
                        </StatusTag>
                        {a.task_ref.trim() && <StatusTag>{a.task_ref}</StatusTag>}
                      </div>

                      <div onClick={(e) => e.stopPropagation()}>
                        {isConfirmDelete ? (
                          <div className="flex items-center gap-1">
                            <button
                              type="button"
                              disabled={deleteAnnMut.isPending}
                              onClick={() => deleteAnnMut.mutate(a.id)}
                              className="rounded bg-[var(--crimson)] px-1.5 py-0.5 text-[10.5px] text-white"
                            >
                              删
                            </button>
                            <button
                              type="button"
                              onClick={() => setConfirmDeleteAnnId(null)}
                              className="rounded border border-[var(--line-strong)] bg-white px-1.5 py-0.5 text-[10.5px] text-[var(--ink-secondary)]"
                            >
                              消
                            </button>
                          </div>
                        ) : (
                          <button
                            type="button"
                            aria-label="删除侧栏批注"
                            title="删除批注"
                            onClick={() => setConfirmDeleteAnnId(a.id)}
                            className="rounded p-0.5 text-[var(--muted)] hover:bg-[#fff1f2] hover:text-[var(--crimson)]"
                          >
                            <Trash2 className="h-3 w-3" />
                          </button>
                        )}
                      </div>
                    </div>
                    {a.source_removed && a.quote && (
                      <blockquote className="mt-1.5 text-[11.5px] text-[var(--muted)]">{a.quote}</blockquote>
                    )}
                    <div className="mt-1.5 text-[11.5px] text-[var(--ink)]">{a.comment}</div>
                  </div>
                );
              })
            )}
          </div>
        </div>

        {/* 右侧结构化研究笔记编辑区 */}
        {activeNote ? (
          <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
            <div className="mb-3.5 flex flex-wrap items-center justify-between gap-2">
              <div className="flex flex-wrap items-center gap-2">
                <StatusTag tone={editNoteType === 'experiment' ? 'teal' : 'blue'}>
                  {editNoteType === 'experiment' ? '实验笔记' : '阅读笔记'}
                </StatusTag>
                {editTaskRef.trim() && <StatusTag tone="teal">任务 {editTaskRef.trim()}</StatusTag>}
                <StatusTag tone="neutral">学生私有</StatusTag>
                <span className="text-[11.5px] text-[var(--muted)]">
                  最近保存：{activeNote.updated_at}
                </span>
              </div>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => navigate(m4Routes.experiment(projectId))}
                  className="rounded-[6px] px-2.5 py-1 text-[12px] font-medium text-[var(--primary-navy)] hover:bg-[var(--primary-soft)]"
                >
                  查看对应实验数据
                </button>
                {confirmDeleteNoteId === activeNote.id ? (
                  <div className="inline-flex items-center gap-1">
                    <button
                      type="button"
                      disabled={deleteNoteMut.isPending}
                      onClick={() => deleteNoteMut.mutate(activeNote.id)}
                      className="rounded-[6px] bg-[var(--crimson)] px-2.5 py-1 text-[12px] font-medium text-white hover:opacity-90 disabled:opacity-50"
                    >
                      {deleteNoteMut.isPending ? '删除中…' : '确认删除'}
                    </button>
                    <button
                      type="button"
                      onClick={() => setConfirmDeleteNoteId(null)}
                      className="rounded-[6px] border border-[var(--line-strong)] bg-white px-2 py-1 text-[12px] text-[var(--ink-secondary)]"
                    >
                      取消
                    </button>
                  </div>
                ) : (
                  <button
                    type="button"
                    onClick={() => setConfirmDeleteNoteId(activeNote.id)}
                    className="inline-flex items-center gap-1 rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[12px] text-[var(--crimson)] hover:bg-[#fff1f2]"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                    删除笔记
                  </button>
                )}
                <button
                  type="button"
                  disabled={saveMut.isPending}
                  onClick={() => {
                    if (!title.trim()) {
                      pushToast('笔记标题不能为空', 'warning');
                      return;
                    }
                    saveMut.mutate();
                  }}
                  className="rounded-[6px] bg-[var(--primary-navy)] px-3.5 py-1 text-[12px] font-medium text-white hover:bg-[#163a69]"
                >
                  {saveMut.isPending ? '保存中…' : '保存记录'}
                </button>
              </div>
            </div>

            <input
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              placeholder="输入研究笔记标题"
              className="mb-3 w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-2 text-[15.5px] font-bold text-[var(--navy-dark)] outline-none focus:border-[var(--primary-navy)]"
            />

            {/* 可编辑元信息与本课题引用管理条 */}
            <div className="mb-3.5 space-y-2.5 rounded-[9px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3 text-[12px]">
              <div className="grid grid-cols-[140px_180px_minmax(0,1fr)] items-center gap-2.5">
                <div>
                  <label className="mb-1 block text-[11px] font-semibold text-[var(--muted)]">
                    笔记类型
                  </label>
                  <select
                    value={editNoteType}
                    onChange={(e) =>
                      setEditNoteType(e.target.value as 'experiment' | 'reading')
                    }
                    className="w-full rounded-[6px] border border-[var(--line-strong)] bg-white px-2 py-1 text-[12px]"
                  >
                    <option value="experiment">实验笔记</option>
                    <option value="reading">阅读笔记</option>
                  </select>
                </div>

                <div>
                  <label className="mb-1 block text-[11px] font-semibold text-[var(--muted)]">
                    关联任务号
                  </label>
                  <input
                    value={editTaskRef}
                    onChange={(e) => setEditTaskRef(e.target.value)}
                    list={taskSuggestions.length > 0 ? taskDatalistId : undefined}
                    placeholder="关联任务号（可留空）"
                    className="w-full rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1 font-mono text-[12px]"
                  />
                </div>

                <div>
                  <label className="mb-1 block text-[11px] font-semibold text-[var(--muted)]">
                    添加关联文献/实验引用（仅限本课题资源）
                  </label>
                  <div className="flex items-center gap-1.5">
                    {papers.length > 0 && (
                      <select
                        defaultValue=""
                        aria-label="快捷添加课题文献引用"
                        onChange={(e) => {
                          if (e.target.value) {
                            addEditRef(e.target.value);
                            e.target.value = '';
                          }
                        }}
                        className="w-[125px] shrink-0 rounded-[6px] border border-[var(--line-strong)] bg-white px-2 py-1 text-[12px]"
                      >
                        <option value="">+ 选课题文献</option>
                        {papers.map((p) => (
                          <option key={p.id} value={p.code}>
                            {p.code}
                          </option>
                        ))}
                      </select>
                    )}
                    <input
                      value={customRefInput}
                      onChange={(e) => setCustomRefInput(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter') {
                          e.preventDefault();
                          addEditRef(customRefInput);
                        }
                      }}
                      placeholder="输入本课题文献页码或实验版本引用"
                      className="w-full rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[12px]"
                    />
                    <button
                      type="button"
                      onClick={() => addEditRef(customRefInput)}
                      className="shrink-0 rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[11.5px] font-medium hover:bg-[var(--surface-hover)]"
                    >
                      添加
                    </button>
                  </div>
                </div>
              </div>

              <div className="flex flex-wrap items-center gap-1.5">
                <span className="text-[11px] text-[var(--muted)]">已关联来源：</span>
                {editPaperRefs.length === 0 ? (
                  <span className="text-[11.5px] text-[var(--muted)]">未关联特定文献（自建记录）</span>
                ) : (
                  editPaperRefs.map((ref) => (
                    <span
                      key={ref}
                      className="inline-flex items-center gap-1 rounded-[5px] border border-[#c9dbf3] bg-white px-2 py-0.5 text-[11.5px] font-medium text-[var(--primary-navy)]"
                    >
                      {ref}
                      {activeNote.removed_paper_refs?.includes(ref) && <span>· 原文不可用</span>}
                      <button
                        type="button"
                        aria-label={`移除引用 ${ref}`}
                        onClick={() => removeEditRef(ref)}
                        className="text-[var(--muted)] hover:text-[var(--crimson)]"
                      >
                        <X className="h-3 w-3" />
                      </button>
                    </span>
                  ))
                )}
              </div>
              {(activeNote.removed_paper_refs ?? []).filter((ref) => !activeNote.paper_refs.includes(ref)).map((ref) => (
                <p key={ref} className="text-[11.5px] text-[var(--muted)]">正文引用：{ref} · 原文不可用</p>
              ))}
            </div>

            <div className="mb-3.5 grid grid-cols-2 gap-3.5">
              <div>
                <label htmlFor="note-goal" className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                  {editNoteType === 'reading' ? '阅读目的与关注问题' : '实验目的'}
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
                <label htmlFor="note-setup" className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                  {editNoteType === 'reading' ? '原文实验条件与背景' : '环境与数据版本'}
                </label>
                <textarea
                  id="note-setup"
                  rows={3}
                  value={setup}
                  onChange={(e) => setSetup(e.target.value)}
                  className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-2 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
                />
              </div>
            </div>

            <div className="mb-3.5">
              <label htmlFor="note-observation" className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                {editNoteType === 'reading' ? '核心要点摘记与方法优劣分析' : '现象观察与问题分析'}
              </label>
              <textarea
                id="note-observation"
                rows={5}
                value={observation}
                onChange={(e) => setObservation(e.target.value)}
                className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-2 text-[12.5px] leading-[1.65] outline-none focus:border-[var(--primary-navy)]"
              />
            </div>

            <div>
              <label htmlFor="note-next-step" className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                后续安排与验证计划
              </label>
              <input
                id="note-next-step"
                value={nextStep}
                onChange={(e) => setNextStep(e.target.value)}
                className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-2 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
              />
            </div>
          </div>
        ) : (
          <EmptyState
            title="暂无研究笔记"
            description="点击右上角「新建研究笔记」创建第一条结构化实验笔记或文献阅读笔记。"
            action={
              <button
                type="button"
                onClick={openCreateDialog}
                className="rounded-[7px] bg-[var(--primary-navy)] px-4 py-2 text-[12.5px] font-medium text-white"
              >
                新建研究笔记
              </button>
            }
          />
        )}
      </div>

      {/* 弹窗：自定义新建实验笔记或阅读笔记 */}
      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent
          title="新建结构化研究笔记"
          description="研究笔记默认仅学生本人可见；系统将自动校验关联文献与实验引用属于当前课题"
          maxWidth="max-w-lg"
        >
          <form onSubmit={handleCreateSubmit} className="space-y-3 text-[12.5px]">
            <div className="grid grid-cols-2 gap-2.5">
              <div>
                <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                  笔记类型
                </label>
                <select
                  value={newNoteType}
                  onChange={(e) => setNewNoteType(e.target.value as 'experiment' | 'reading')}
                  className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-2.5 py-1.5"
                >
                  <option value="experiment">实验笔记（记录假设、参数与现象）</option>
                  <option value="reading">阅读笔记（整理文献方法与启发）</option>
                </select>
              </div>
              <div>
                <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                  关联阶段任务（可选）
                </label>
                <input
                  value={newTaskRef}
                  onChange={(e) => setNewTaskRef(e.target.value)}
                  list={taskSuggestions.length > 0 ? taskDatalistId : undefined}
                  placeholder="如 E01 / M01（可选）"
                  className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5 font-mono"
                />
              </div>
            </div>

            <div>
              <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                笔记标题
              </label>
              <input
                value={newTitle}
                onChange={(e) => setNewTitle(e.target.value)}
                placeholder={
                  newNoteType === 'reading'
                    ? '输入文献方法与实验条件精读标题'
                    : '输入单变量对照或预实验记录标题'
                }
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
              />
            </div>

            {papers.length > 0 && (
              <div>
                <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                  快捷勾选本课题关联文献
                </label>
                <div className="flex flex-wrap gap-1.5 rounded-[8px] border border-[var(--line)] bg-[var(--surface-subtle)] p-2">
                  {papers.map((p) => {
                    const checked = newSelectedCodes.includes(p.code);
                    return (
                      <button
                        key={p.id}
                        type="button"
                        onClick={() => toggleNewPaperCode(p.code)}
                        className={`rounded-[6px] border px-2.5 py-1 text-[11.5px] font-medium ${
                          checked
                            ? 'border-[var(--primary-navy)] bg-[var(--primary-soft)] text-[var(--primary-navy)]'
                            : 'border-[var(--line-strong)] bg-white text-[var(--ink-secondary)]'
                        }`}
                      >
                        {checked ? '✓ ' : '+ '}
                        {p.code}
                      </button>
                    );
                  })}
                </div>
              </div>
            )}

            <div>
              <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                补充精细页码或实验版本引用（可选，逗号分隔）
              </label>
              <input
                value={newExtraRef}
                onChange={(e) => setNewExtraRef(e.target.value)}
                placeholder="如：论文A p.4, E02 v2.1"
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
              />
            </div>

            <div>
              <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                {newNoteType === 'reading' ? '阅读目的与关注问题' : '实验目的'}
              </label>
              <textarea
                rows={2}
                value={newGoal}
                onChange={(e) => setNewGoal(e.target.value)}
                placeholder="简要记录本次实验验证假设或阅读核心关注点…"
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
              />
            </div>

            <div>
              <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                {newNoteType === 'reading' ? '原文实验条件与背景' : '环境与数据版本'}
              </label>
              <input
                value={newSetup}
                onChange={(e) => setNewSetup(e.target.value)}
                placeholder="填写本课题实验环境、数据集协议或文献评测背景"
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5"
              />
            </div>

            <div className="flex justify-end gap-2 pt-1">
              <button
                type="button"
                onClick={() => setCreateOpen(false)}
                className="rounded-[7px] border border-[var(--line-strong)] bg-white px-3.5 py-1.5"
              >
                取消
              </button>
              <button
                type="submit"
                disabled={createMut.isPending}
                className="rounded-[7px] bg-[var(--primary-navy)] px-4 py-1.5 font-medium text-white hover:bg-[#163a69]"
              >
                {createMut.isPending ? '创建中…' : '创建研究笔记'}
              </button>
            </div>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  );
}
