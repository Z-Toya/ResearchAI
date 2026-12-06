import { CollapsibleAsideLayout } from '@/components/common/CollapsibleAsideLayout';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  AlertTriangle,
  ArrowLeft,
  Check,
  ChevronLeft,
  ChevronRight,
  FileWarning,
  MessageSquare,
  Pencil,
  RefreshCw,
  Trash2,
  X,
} from 'lucide-react';
import { useEffect, useState, type FormEvent } from 'react';
import { useNavigate, useParams, useSearchParams } from 'react-router-dom';
import { ApiErrorFallback } from '@/components/common/ApiErrorFallback';
import { StatusTag } from '@/components/common/StatusTag';
import { useProjectId } from '@/hooks/useProjectId';
import {
  createAnnotation,
  deleteAnnotation,
  listAnnotations,
  updateAnnotation,
} from '@/services/api/annotations';
import { getPaperDetail, getPaperKeypoints, getPaperPages } from '@/services/api/papers';
import {
  extractErrorMessage,
  invalidateM4Downstream,
  isNotFoundError,
  useProjectTaskSuggestions,
} from '@/services/m4CrossModule';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';
import type { AnnotationItem } from '@/types/domain';
import { PdfViewerPane } from './PdfViewerPane';

export function PaperReaderPage() {
  const projectId = useProjectId();
  const { paperId = 'pA' } = useParams<{ paperId: string }>();
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const queryClient = useQueryClient();
  const openQuickQa = useUiStore((s) => s.openQuickQa);
  const pushToast = useUiStore((s) => s.pushToast);

  const rawPageParam = searchParams.get('page');
  const parsedPage = rawPageParam ? Number(rawPageParam) : NaN;
  const requestedPageNo =
    Number.isFinite(parsedPage) && parsedPage > 0 ? Math.floor(parsedPage) : null;
  const highlightId = searchParams.get('hl');

  const [rightTab, setRightTab] = useState<'annotations' | 'summary'>('annotations');
  const [annComment, setAnnComment] = useState('');
  const [selectedQuote, setSelectedQuote] = useState('');
  const [taskRef, setTaskRef] = useState('');

  // 行内编辑与删除确认状态
  const [editingAnnId, setEditingAnnId] = useState<string | null>(null);
  const [editComment, setEditComment] = useState('');
  const [editTaskRef, setEditTaskRef] = useState('');
  const [confirmDeleteAnnId, setConfirmDeleteAnnId] = useState<string | null>(null);

  // 切换课题或切换论文时重置局部表单与编辑确认态，避免残留上一文献状态
  useEffect(() => {
    setAnnComment('');
    setSelectedQuote('');
    setTaskRef('');
    setEditingAnnId(null);
    setEditComment('');
    setEditTaskRef('');
    setConfirmDeleteAnnId(null);
  }, [projectId, paperId]);

  const { tasks: taskSuggestions } = useProjectTaskSuggestions(projectId);
  const taskDatalistId = `reader-task-suggestions-${projectId}`;

  const { data: paper, error: paperError } = useQuery({
    queryKey: qk.paperDetail(projectId, paperId),
    queryFn: () => getPaperDetail(projectId, paperId),
  });

  const isSourceRemoved =
    isNotFoundError(paperError) ||
    paper?.parse_status === 'deleted' ||
    paper?.parse_status === 'deleting';

  const { data: pagesData, error: pagesError } = useQuery({
    queryKey: qk.paperPages(projectId, paperId),
    queryFn: () => getPaperPages(projectId, paperId),
    enabled: paper !== undefined && !paper.has_file && !isSourceRemoved,
  });

  const { data: annotations = [] } = useQuery({
    queryKey: qk.annotations(projectId, paperId),
    queryFn: () => listAnnotations(projectId, paperId),
  });

  const {
    data: keypointsData,
    isLoading: kpLoading,
    error: kpError,
    refetch: refetchKeypoints,
  } = useQuery({
    queryKey: qk.paperKeypoints(projectId, paperId),
    queryFn: () => getPaperKeypoints(projectId, paperId),
    enabled: paper?.parse_status === 'ready' && !isSourceRemoved,
  });

  const jumpToPage = (nextPage: number) => {
    const next = new URLSearchParams(searchParams);
    next.set('page', String(nextPage));
    setSearchParams(next, { replace: true });
  };

  const addAnnMut = useMutation({
    mutationFn: (payload: { page_no: number; quote: string; comment: string; task_ref: string }) =>
      createAnnotation(projectId, {
        paper_id: paperId,
        ...payload,
      }),
    onSuccess: () => {
      setAnnComment('');
      setSelectedQuote('');
      void invalidateM4Downstream(queryClient, projectId, ['annotations', 'overview']);
      pushToast('批注已保存并同步至研究笔记侧栏', 'success');
    },
    onError: (err) => {
      pushToast(extractErrorMessage(err, '保存阅读批注失败'), 'error');
    },
  });

  const updateAnnMut = useMutation({
    mutationFn: (payload: { id: string; comment: string; task_ref: string }) =>
      updateAnnotation(projectId, payload.id, {
        comment: payload.comment,
        task_ref: payload.task_ref,
      }),
    onSuccess: () => {
      setEditingAnnId(null);
      void invalidateM4Downstream(queryClient, projectId, ['annotations']);
      pushToast('批注已更新', 'success');
    },
    onError: (err) => {
      pushToast(extractErrorMessage(err, '更新批注失败'), 'error');
    },
  });

  const deleteAnnMut = useMutation({
    mutationFn: (annotationId: string) => deleteAnnotation(projectId, annotationId),
    onSuccess: () => {
      setConfirmDeleteAnnId(null);
      void invalidateM4Downstream(queryClient, projectId, ['annotations', 'overview']);
      pushToast('已删除该条阅读批注', 'default');
    },
    onError: (err) => {
      pushToast(extractErrorMessage(err, '删除批注失败'), 'error');
    },
  });

  const startEditAnnotation = (ann: AnnotationItem) => {
    setConfirmDeleteAnnId(null);
    setEditingAnnId(ann.id);
    setEditComment(ann.comment);
    setEditTaskRef(ann.task_ref);
  };

  const submitEditAnnotation = (annId: string) => {
    const trimmed = editComment.trim();
    if (!trimmed) {
      pushToast('批注内容不能为空', 'warning');
      return;
    }
    updateAnnMut.mutate({
      id: annId,
      comment: trimmed,
      task_ref: editTaskRef.trim(),
    });
  };

  if ((paperError && !isSourceRemoved) || (pagesError && !isNotFoundError(pagesError))) {
    return (
      <ApiErrorFallback
        error={paperError || pagesError}
        fallbackMessage="无法读取文献正文"
      />
    );
  }

  const pages = pagesData?.pages ?? [];
  const activePage =
    requestedPageNo !== null
      ? pages.find((pg) => pg.page_no === requestedPageNo) || pages[0]
      : pages[0];
  const currentPageNo = paper?.has_file
    ? (requestedPageNo ?? 1)
    : (activePage?.page_no ?? requestedPageNo ?? 1);
  const totalPages = paper?.page_count ?? pagesData?.page_count ?? pages.length;

  // `hl` 指向批注；`q` 是来自对比表等入口的原文片段，直接按文本高亮。
  const highlightQuote = searchParams.get('q');
  const resolvedPdfHighlight = highlightId
    ? (annotations.find((a) => a.id === highlightId)?.quote ?? highlightId)
    : (highlightQuote ?? null);

  const renderHighlightedContent = (content: string) => {
    const hls = activePage?.highlights ?? [];
    const targetHl =
      (highlightId ? hls.find((h) => h.id === highlightId) : undefined) || hls[0];
    if (targetHl && content.includes(targetHl.text)) {
      const idx = content.indexOf(targetHl.text);
      const before = content.slice(0, idx);
      const after = content.slice(idx + targetHl.text.length);
      return (
        <>
          {before}
          <span className="hl-excerpt">{targetHl.text}</span>
          {after}
        </>
      );
    }

    if (resolvedPdfHighlight && content.includes(resolvedPdfHighlight)) {
      const idx = content.indexOf(resolvedPdfHighlight);
      return (
        <>
          {content.slice(0, idx)}
          <span className="hl-excerpt">{resolvedPdfHighlight}</span>
          {content.slice(idx + resolvedPdfHighlight.length)}
        </>
      );
    }

    return content;
  };

  const handleAddAnnotation = (e: FormEvent) => {
    e.preventDefault();
    const comment = annComment.trim();
    if (!comment) {
      pushToast('请输入批注内容', 'warning');
      return;
    }
    const defaultQuote =
      selectedQuote ||
      activePage?.highlights?.[0]?.text ||
      activePage?.content.slice(0, 60) ||
      '原文摘录';
    addAnnMut.mutate({
      page_no: activePage?.page_no ?? currentPageNo,
      quote: defaultQuote,
      comment,
      task_ref: taskRef.trim(),
    });
  };

  return (
    <CollapsibleAsideLayout label="阅读批注与要点提取" columnsClassName="xl:grid-cols-[minmax(0,1.25fr)_minmax(320px,0.75fr)]" header={<h2 className="font-semibold text-[var(--navy-dark)]">阅读批注与要点提取</h2>} aside={<>
        <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
          <div className="inline-flex gap-[3px] rounded-[8px] bg-[#eaeff5] p-[3px]">
            <button
              type="button"
              onClick={() => setRightTab('annotations')}
              className={`rounded-[6px] px-3 py-1 text-[12.5px] font-semibold ${
                rightTab === 'annotations'
                  ? 'bg-white text-[var(--primary-navy)] shadow-[var(--shadow-sm)]'
                  : 'text-[var(--ink-secondary)]'
              }`}
            >
              阅读批注 ({annotations.length})
            </button>
            <button
              type="button"
              onClick={() => setRightTab('summary')}
              className={`rounded-[6px] px-3 py-1 text-[12.5px] font-semibold ${
                rightTab === 'summary'
                  ? 'bg-white text-[var(--primary-navy)] shadow-[var(--shadow-sm)]'
                  : 'text-[var(--ink-secondary)]'
              }`}
            >
              要点提取
            </button>
          </div>

          {!isSourceRemoved && (
            <button
              type="button"
              onClick={() =>
                openQuickQa({
                  paper_id: paperId,
                  paper_code: paper?.code || pagesData?.paper_code || '当前论文',
                  page_no: activePage?.page_no ?? currentPageNo,
                  preset_query: `结合 ${paper?.code || '当前论文'} 第 ${activePage?.page_no ?? currentPageNo} 页内容，分析实验设计对本课题的启发`,
                })
              }
              className="inline-flex items-center gap-1 rounded-[6px] border border-[#c9dbf3] bg-[var(--primary-soft)] px-2.5 py-1 text-[12px] font-medium text-[var(--primary-navy)] hover:bg-[#dce8f8]"
            >
              <MessageSquare className="h-3.5 w-3.5" />
              针对本页提问
            </button>
          )}
        </div>

        {rightTab === 'annotations' ? (
          <div className="space-y-2.5">
            {annotations.length === 0 ? (
              <div className="rounded-[10px] border border-dashed border-[var(--line-strong)] bg-[var(--surface-subtle)] px-3.5 py-5 text-center text-[12px] text-[var(--muted)]">
                暂无阅读批注。阅读左侧论文时可在下方随时记录方法要点与关联任务。
              </div>
            ) : (
              annotations.map((a) => {
                const isEditing = editingAnnId === a.id;
                const isConfirmDelete = confirmDeleteAnnId === a.id;
                const isHighlighted = highlightId === a.id;
                const hasTaskRef = a.task_ref.trim().length > 0;

                return (
                  <div
                    key={a.id}
                    onClick={() => {
                      if (!isEditing && !isConfirmDelete && !isSourceRemoved) {
                        jumpToPage(a.page_no);
                      }
                    }}
                    className={`rounded-[10px] border p-3 transition ${
                      isHighlighted
                        ? 'border-[#93b4dc] bg-[#f4f8ff]'
                        : 'border-[var(--line)] bg-[var(--surface-subtle)] hover:border-[#93b4dc]'
                    } ${!isEditing && !isConfirmDelete && !isSourceRemoved ? 'cursor-pointer' : ''}`}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <StatusTag tone="amber">页码 p.{a.page_no}</StatusTag>
                        {hasTaskRef && <StatusTag tone="blue">关联任务 {a.task_ref}</StatusTag>}
                        <span className="text-[10.5px] text-[var(--muted)]">{a.created_at}</span>
                      </div>

                      {!isEditing && (
                        <div
                          className="flex items-center gap-1"
                          onClick={(e) => e.stopPropagation()}
                        >
                          {isConfirmDelete ? (
                            <>
                              <button
                                type="button"
                                disabled={deleteAnnMut.isPending}
                                onClick={() => deleteAnnMut.mutate(a.id)}
                                className="rounded bg-[var(--crimson)] px-2 py-0.5 text-[11px] font-medium text-white"
                              >
                                确认删除
                              </button>
                              <button
                                type="button"
                                onClick={() => setConfirmDeleteAnnId(null)}
                                className="rounded border border-[var(--line-strong)] bg-white px-2 py-0.5 text-[11px] text-[var(--ink-secondary)]"
                              >
                                取消
                              </button>
                            </>
                          ) : (
                            <>
                              <button
                                type="button"
                                aria-label="编辑批注"
                                title="编辑批注"
                                onClick={() => startEditAnnotation(a)}
                                className="rounded p-1 text-[var(--muted)] hover:bg-white hover:text-[var(--primary-navy)]"
                              >
                                <Pencil className="h-3.5 w-3.5" />
                              </button>
                              <button
                                type="button"
                                aria-label="删除批注"
                                title="删除批注"
                                onClick={() => setConfirmDeleteAnnId(a.id)}
                                className="rounded p-1 text-[var(--muted)] hover:bg-[#fff1f2] hover:text-[var(--crimson)]"
                              >
                                <Trash2 className="h-3.5 w-3.5" />
                              </button>
                            </>
                          )}
                        </div>
                      )}
                    </div>

                    <div className="mt-1.5 text-[11.5px] text-[var(--muted)]">原文：“{a.quote}”</div>

                    {isEditing ? (
                      <div
                        className="mt-2 space-y-2 rounded-[8px] border border-[var(--line)] bg-white p-2.5"
                        onClick={(e) => e.stopPropagation()}
                      >
                        <textarea
                          rows={2}
                          value={editComment}
                          onChange={(e) => setEditComment(e.target.value)}
                          placeholder="修改批注内容…"
                          className="w-full rounded-[6px] border border-[var(--line-strong)] px-2.5 py-1.5 text-[12px] outline-none focus:border-[var(--primary-navy)]"
                        />
                        <div className="flex items-center justify-between gap-2">
                          <div className="flex items-center gap-1.5 text-[11.5px] text-[var(--muted)]">
                            <span>关联任务：</span>
                            <input
                              value={editTaskRef}
                              onChange={(e) => setEditTaskRef(e.target.value)}
                              list={taskSuggestions.length > 0 ? taskDatalistId : undefined}
                              placeholder="可选任务号"
                              className="w-28 rounded border border-[var(--line-strong)] px-2 py-0.5 font-mono text-[11.5px] text-[var(--ink)]"
                            />
                          </div>
                          <div className="flex items-center gap-1.5">
                            <button
                              type="button"
                              onClick={() => setEditingAnnId(null)}
                              className="inline-flex items-center gap-0.5 rounded border border-[var(--line-strong)] bg-white px-2 py-1 text-[11.5px] text-[var(--ink-secondary)]"
                            >
                              <X className="h-3 w-3" />
                              取消
                            </button>
                            <button
                              type="button"
                              disabled={updateAnnMut.isPending}
                              onClick={() => submitEditAnnotation(a.id)}
                              className="inline-flex items-center gap-0.5 rounded bg-[var(--primary-navy)] px-2.5 py-1 text-[11.5px] font-medium text-white"
                            >
                              <Check className="h-3 w-3" />
                              {updateAnnMut.isPending ? '保存中…' : '保存'}
                            </button>
                          </div>
                        </div>
                      </div>
                    ) : (
                      <div className="mt-1.5 text-[12.5px] font-medium text-[var(--ink)]">
                        {a.comment}
                      </div>
                    )}
                  </div>
                );
              })
            )}

            {!isSourceRemoved && (
              <form onSubmit={handleAddAnnotation} className="pt-2">
                <div className="mb-1.5 flex items-center justify-between gap-2">
                  <label className="text-[12px] font-semibold text-[var(--ink-secondary)]">
                    添加批注（定位至 {paper?.code || '论文'} p.{activePage?.page_no ?? currentPageNo}
                    ）
                  </label>
                  <div className="flex items-center gap-1 text-[11px] text-[var(--muted)]">
                    <span>关联任务：</span>
                    <input
                      value={taskRef}
                      onChange={(e) => setTaskRef(e.target.value)}
                      list={taskSuggestions.length > 0 ? taskDatalistId : undefined}
                      placeholder="可选任务号"
                      className="w-24 rounded border border-[var(--line-strong)] px-2 py-0.5 font-mono text-[11px] text-[var(--ink)]"
                      aria-label="关联任务号"
                    />
                  </div>
                </div>
                {selectedQuote && (
                  <div className="mb-2 flex items-center justify-between gap-2 rounded bg-[var(--amber-soft)] px-2.5 py-1 text-[11.5px] text-[var(--amber)]">
                    <span className="truncate">已选摘录：“{selectedQuote.slice(0, 80)}”</span>
                    <button
                      type="button"
                      onClick={() => setSelectedQuote('')}
                      className="shrink-0 text-[11px] underline"
                    >
                      清除
                    </button>
                  </div>
                )}
                <div className="flex items-center gap-2">
                  <input
                    value={annComment}
                    onChange={(e) => setAnnComment(e.target.value)}
                    placeholder="输入阅读记录或实验注意点…"
                    className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
                  />
                  <button
                    type="submit"
                    disabled={addAnnMut.isPending}
                    className="shrink-0 rounded-[7px] bg-[var(--primary-navy)] px-3.5 py-1.5 text-[12.5px] font-medium text-white hover:bg-[#163a69]"
                  >
                    {addAnnMut.isPending ? '保存中…' : '保存'}
                  </button>
                </div>
              </form>
            )}
          </div>
        ) : (
          <div className="space-y-2.5">
            {isSourceRemoved ? (
              <div className="rounded-[10px] border border-dashed border-[var(--line-strong)] bg-[var(--surface-subtle)] p-4 text-center text-[12px] text-[var(--muted)]">
                文献来源已移除，不再生成要点提取结果。
              </div>
            ) : paper && paper.parse_status !== 'ready' ? (
              <div className="rounded-[10px] border border-[#f3d19e] bg-[var(--amber-soft)] p-3.5 text-[12px] text-[var(--amber)]">
                当前文献处于「{paper.parse_status}」状态，待 PDF 分页解析就绪后即可提取带页码核验的结构化要点。
              </div>
            ) : kpLoading ? (
              <div className="py-6 text-center text-[12.5px] text-[var(--muted)]">
                正在基于分页原文提取结构化要点并核验页码摘录…
              </div>
            ) : kpError ? (
              <div className="rounded-[10px] border border-[#f5c2c7] bg-[#fff5f5] p-3.5 text-[12px] text-[var(--crimson)]">
                <div className="font-semibold">提取论文要点失败</div>
                <div className="mt-1">{extractErrorMessage(kpError, '要点提取服务暂不可用')}</div>
                <button
                  type="button"
                  onClick={() => void refetchKeypoints()}
                  className="mt-2.5 inline-flex items-center gap-1 rounded-[6px] border border-[#f5c2c7] bg-white px-2.5 py-1 text-[11.5px] font-medium text-[var(--crimson)] hover:bg-[#fff0f0]"
                >
                  <RefreshCw className="h-3 w-3" />
                  重试提取
                </button>
              </div>
            ) : (
              (keypointsData?.items ?? []).map((kp) => {
                const isExplicitNotMentioned = Boolean(kp.is_not_mentioned);
                const isMissingEvidence = !isExplicitNotMentioned && kp.page_no === null;
                const isUnverifiedPage =
                  !isExplicitNotMentioned && kp.page_no !== null && !kp.verified;
                const needsAttention = isMissingEvidence || isUnverifiedPage;

                return (
                  <div
                    key={kp.key}
                    className={`rounded-[10px] border p-3 ${
                      needsAttention
                        ? 'border-[#f3d19e] bg-[#fffdf5]'
                        : 'border-[var(--line)] bg-[var(--surface-subtle)]'
                    }`}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <strong className="text-[13px] text-[var(--navy-dark)]">{kp.label}</strong>
                      {isExplicitNotMentioned ? (
                        <StatusTag>原文未提及</StatusTag>
                      ) : isMissingEvidence ? (
                        <StatusTag tone="amber">
                          <AlertTriangle className="h-3 w-3" />
                          证据不足 · 待核实
                        </StatusTag>
                      ) : (
                        <button
                          type="button"
                          onClick={() => kp.page_no && jumpToPage(kp.page_no)}
                          className={`inline-flex items-center gap-1 rounded px-1.5 py-0.5 font-mono text-[11px] font-semibold ${
                            isUnverifiedPage
                              ? 'border border-[#f3d19e] bg-[var(--amber-soft)] text-[var(--amber)] hover:bg-[#fce8c3]'
                              : 'bg-[var(--primary-soft)] text-[var(--primary-navy)] hover:bg-[#dce8f8]'
                          }`}
                        >
                          {isUnverifiedPage && <AlertTriangle className="h-3 w-3" />}
                          p.{kp.page_no}
                          {isUnverifiedPage ? ' · 待核实' : ''}
                        </button>
                      )}
                    </div>
                    <p
                      className={`mt-1 text-[12px] leading-[1.6] ${
                        isExplicitNotMentioned ? 'italic text-[var(--muted)]' : 'text-[var(--ink)]'
                      }`}
                    >
                      {kp.value}
                    </p>
                    {isMissingEvidence && (
                      <div className="mt-1.5 text-[11px] text-[var(--amber)]">
                        提示：未定位到具体页码或原文摘录证据，不代表原文未涉及，请结合全文人工核对。
                      </div>
                    )}
                    {isUnverifiedPage && (
                      <div className="mt-1.5 text-[11px] text-[var(--amber)]">
                        提示：缺少匹配原文摘录或摘录与第 {kp.page_no} 页原文不一致，建议点击页码人工核对原页表述。
                      </div>
                    )}
                  </div>
                );
              })
            )}
          </div>
        )}

    </>}>
      {taskSuggestions.length > 0 && (
        <datalist id={taskDatalistId}>
          {taskSuggestions.map((t) => (
            <option key={t.id} value={t.task_code}>
              {t.title}（{t.week_range}）
            </option>
          ))}
        </datalist>
      )}

      {/* 左侧原文阅读窗格 / 来源已移除引导态 */}
      {isSourceRemoved || isNotFoundError(pagesError) ? (
        <div className="rounded-[12px] border border-[var(--line)] bg-white px-6 py-10 text-center shadow-[var(--shadow-sm)]">
          <div className="mx-auto mb-3 flex h-11 w-11 items-center justify-center rounded-full bg-[#fff1f2] text-[var(--crimson)]">
            <FileWarning className="h-5 w-5" />
          </div>
          <h2 className="text-[15.5px] font-bold text-[var(--navy-dark)]">文献来源已移除</h2>
          <p className="mx-auto mt-1.5 max-w-md text-[12.5px] leading-[1.65] text-[var(--muted)]">
            该文献原件已从当前课题文献库中移除，无法继续浏览分页原文或新增批注；右侧仍保留您此前记录的历史批注供查阅或清理。
          </p>
          <button
            type="button"
            onClick={() => navigate(`/student/${projectId}/literature`)}
            className="mt-4 inline-flex items-center gap-1.5 rounded-[7px] border border-[var(--line-strong)] bg-white px-3.5 py-1.5 text-[12.5px] font-medium text-[var(--navy-dark)] hover:bg-[var(--surface-hover)]"
          >
            <ArrowLeft className="h-3.5 w-3.5" />
            返回课题文献列表
          </button>
        </div>
      ) : paper?.has_file && paper.parse_status === 'ready' ? (
        <PdfViewerPane
          projectId={projectId}
          paperId={paperId}
          pageNo={currentPageNo}
          highlightText={resolvedPdfHighlight}
          onPageChange={jumpToPage}
          onSelectQuote={setSelectedQuote}
        />
      ) : (
        <div className="paper-sheet">
          <div className="mb-4 flex items-center justify-between border-b border-[var(--line)] pb-2 font-sans text-[11.5px] text-[var(--muted)]">
            <span>
              {paper?.is_sample && '演示样例 · '}
              {paper?.code || pagesData?.paper_code} · {paper?.venue || pagesData?.venue}{' '}
              {paper?.year || pagesData?.year}
            </span>
            <div className="flex items-center gap-2">
              {pages.map((pg) => (
                <button
                  key={pg.page_no}
                  type="button"
                  onClick={() => jumpToPage(pg.page_no)}
                  className={`rounded px-1.5 py-0.5 font-mono text-[11px] ${
                    (activePage?.page_no ?? currentPageNo) === pg.page_no
                      ? 'bg-[var(--primary-soft)] font-semibold text-[var(--primary-navy)]'
                      : 'hover:bg-[var(--surface-hover)]'
                  }`}
                >
                  p.{pg.page_no}
                </button>
              ))}
              <button
                type="button"
                disabled={currentPageNo <= 1}
                onClick={() => jumpToPage(Math.max(1, currentPageNo - 1))}
                className="rounded border border-[var(--line)] p-0.5 disabled:opacity-40"
                aria-label="上一页"
              >
                <ChevronLeft className="h-3.5 w-3.5" />
              </button>
              <span className="font-mono tabular-nums">
                第 {activePage?.page_no ?? currentPageNo} / {totalPages || 1} 页
              </span>
              <button
                type="button"
                disabled={Boolean(totalPages && currentPageNo >= totalPages)}
                onClick={() => {
                  const nextIdx = pages.findIndex((p) => p.page_no > (activePage?.page_no ?? 0));
                  const nextPg = nextIdx >= 0 ? pages[nextIdx]?.page_no : currentPageNo + 1;
                  if (nextPg) jumpToPage(nextPg);
                }}
                className="rounded border border-[var(--line)] p-0.5 disabled:opacity-40"
                aria-label="下一页"
              >
                <ChevronRight className="h-3.5 w-3.5" />
              </button>
            </div>
          </div>

          <h2 className="mb-1.5 text-center text-[16.5px] font-bold text-[var(--navy-dark)]">
            {paper?.title || pagesData?.title}
          </h2>
          <p className="mb-4 text-center text-[11.5px] text-[var(--muted)]">
            {paper?.authors || pagesData?.authors}
          </p>

          {activePage ? (
            <div>
              {activePage.heading && (
                <h4 className="mb-2 text-[13.5px] font-bold text-[var(--navy-dark)]">
                  {activePage.heading}
                </h4>
              )}
              <p className="mb-3 text-[12.5px] leading-[1.85] text-[var(--ink)]">
                {renderHighlightedContent(activePage.content)}
              </p>
              <p className="text-[12px] text-[var(--ink-secondary)]">
                提示：当前为演示样例纸面降级视图；上传真实 PDF 原件后将自动启用逐页 Canvas 渲染与选区摘录。
              </p>
            </div>
          ) : (
            <p className="text-center text-[12.5px] text-[var(--muted)]">
              暂无第 {currentPageNo} 页文本，请点击上方页码切换。
            </p>
          )}
        </div>
      )}

    </CollapsibleAsideLayout>
  );
}
