import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { AlertTriangle, Check, Copy, Sparkles } from 'lucide-react';
import { useEffect, useMemo, useState, type FormEvent } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { ApiErrorFallback } from '@/components/common/ApiErrorFallback';
import { EmptyState } from '@/components/common/EmptyState';
import { Dialog, DialogContent } from '@/components/ui/Dialog';
import { useProjectId } from '@/hooks/useProjectId';
import { comparePapers, listPapers } from '@/services/api/papers';
import { createCandidate } from '@/services/api/planning';
import {
  extractErrorMessage,
  isNotImplementedError,
  m4Routes,
} from '@/services/m4CrossModule';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';

export function PaperComparePage() {
  const projectId = useProjectId();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();
  const pushToast = useUiStore((s) => s.pushToast);

  const { data: allPapers = [], isLoading: papersLoading } = useQuery({
    queryKey: qk.papers(projectId),
    queryFn: () => listPapers(projectId),
  });

  const readyPapers = useMemo(
    () => allPapers.filter((p) => p.parse_status === 'ready'),
    [allPapers],
  );

  const idsParam = searchParams.get('ids') || '';
  const urlPaperIds = useMemo(
    () =>
      idsParam
        ? idsParam
            .split(',')
            .map((s) => s.trim())
            .filter(Boolean)
        : [],
    [idsParam],
  );

  const effectivePaperIds = useMemo(() => {
    if (urlPaperIds.length >= 2) {
      return urlPaperIds;
    }
    return readyPapers.slice(0, Math.min(3, readyPapers.length)).map((p) => p.id);
  }, [urlPaperIds, readyPapers]);

  const canCompare = effectivePaperIds.length >= 2 || urlPaperIds.length >= 2 || !papersLoading;

  const { data, isLoading, error, refetch } = useQuery({
    queryKey: qk.paperCompare(projectId, effectivePaperIds),
    queryFn: () => comparePapers(projectId, effectivePaperIds),
    enabled: canCompare && (effectivePaperIds.length >= 2 || readyPapers.length >= 2),
  });

  // 转科研规划确认弹窗状态（含成员 2 接口 501 降级保护）
  const [candidateDialogOpen, setCandidateDialogOpen] = useState(false);
  const [candTitle, setCandTitle] = useState('');
  const [candSourceTag, setCandSourceTag] = useState('多篇文献对比衍生');
  const [candReason, setCandReason] = useState('');
  const [planningDegraded501, setPlanningDegraded501] = useState(false);

  useEffect(() => {
    setCandidateDialogOpen(false);
    setPlanningDegraded501(false);
    setCandTitle('');
    setCandSourceTag('多篇文献对比衍生');
    setCandReason('');
  }, [projectId]);

  useEffect(() => {
    if (data?.suggested_topic) {
      setCandTitle(data.suggested_topic);
      const paperCodes = data.papers.map((p) => p.paper_code).join('、');
      setCandReason(
        paperCodes
          ? `基于 ${paperCodes} 在数据集规模、算力约束与方法局限上的条件对比衍生，待科研规划综合比选。`
          : '基于多篇对比条件差异生成，待科研规划比选。',
      );
    }
  }, [data]);

  const handleTogglePaper = (paperId: string) => {
    const current = new Set(effectivePaperIds);
    if (current.has(paperId)) {
      if (current.size <= 2) {
        pushToast('多篇条件对比至少需要保留 2 篇已就绪文献', 'warning');
        return;
      }
      current.delete(paperId);
    } else {
      if (current.size >= 5) {
        pushToast('单次对比最多勾选 5 篇文献，请先取消一篇再切换', 'warning');
        return;
      }
      current.add(paperId);
    }
    const nextIds = readyPapers.map((p) => p.id).filter((id) => current.has(id));
    const finalIds = nextIds.length >= 2 ? nextIds : Array.from(current);
    setSearchParams({ ids: finalIds.join(',') }, { replace: true });
  };

  const addCandidateMut = useMutation({
    mutationFn: () =>
      createCandidate(projectId, {
        title: candTitle.trim(),
        source_tag: candSourceTag.trim() || '多篇文献对比衍生',
        reason: candReason.trim(),
      }),
    onSuccess: () => {
      setPlanningDegraded501(false);
      setCandidateDialogOpen(false);
      void queryClient.invalidateQueries({ queryKey: qk.candidatesPrefix(projectId) });
      pushToast('已将候选研究问题转入科研规划比选池', 'success');
      navigate(`/student/${projectId}/planning/candidates`);
    },
    onError: (err) => {
      if (isNotImplementedError(err)) {
        setPlanningDegraded501(true);
        pushToast(
          '科研规划接口联调中（501），当前候选问题已为您保留在窗口内，可一键复制备用',
          'warning',
        );
        return;
      }
      pushToast(extractErrorMessage(err, '转入科研规划失败'), 'error');
    },
  });

  const handleSubmitCandidate = (e: FormEvent) => {
    e.preventDefault();
    if (!candTitle.trim()) {
      pushToast('候选研究问题标题不能为空', 'warning');
      return;
    }
    addCandidateMut.mutate();
  };

  const handleCopyCandidateText = async () => {
    const text = `候选研究问题：${candTitle}\n来源：${candSourceTag}\n立项依据：${candReason}`;
    try {
      if (navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(text);
        pushToast('已复制候选研究问题内容至剪贴板', 'success');
      } else {
        pushToast('当前浏览器不支持剪贴板写入，请手动选中文本复制', 'default');
      }
    } catch {
      pushToast('复制失败，请手动选中文本复制', 'warning');
    }
  };

  if (papersLoading || isLoading) {
    return (
      <div className="py-8 text-[13px] text-[var(--muted)]">正在生成多篇文献条件对比表…</div>
    );
  }

  if (readyPapers.length < 2 && effectivePaperIds.length < 2) {
    return (
      <EmptyState
        title="可对比的就绪文献不足 2 篇"
        description="请先在文献列表中确保至少有 2 篇文献完成解析（ready），再发起多篇条件对比。"
        action={
          <button
            type="button"
            onClick={() => navigate(`/student/${projectId}/literature`)}
            className="rounded-[7px] bg-[var(--primary-navy)] px-4 py-2 text-[12.5px] font-medium text-white"
          >
            前往文献列表
          </button>
        }
      />
    );
  }

  if (error || !data) {
    return (
      <ApiErrorFallback
        error={error ?? new Error('加载多篇文献对比表失败')}
        fallbackMessage="加载多篇文献对比表失败"
        onRetry={() => void refetch()}
      />
    );
  }

  return (
    <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-[14.5px] font-bold text-[var(--navy-dark)]">多篇文献条件对比表</h2>
          <div className="text-[12px] text-[var(--muted)]">
            对齐数据集规模与算力条件后比较方法优劣（点击页码标签可直达原页核对）
          </div>
        </div>
        <button
          type="button"
          onClick={() => {
            setPlanningDegraded501(false);
            setCandidateDialogOpen(true);
          }}
          className="inline-flex items-center gap-1.5 rounded-[7px] bg-[var(--teal)] px-3.5 py-1.5 text-[12.5px] font-medium text-white hover:bg-[#0d635c]"
        >
          <Sparkles className="h-3.5 w-3.5" />
          将候选问题转入科研规划
        </button>
      </div>

      {/* 页内文献多选切换芯片条（2–5 篇） */}
      {readyPapers.length >= 2 && (
        <div className="mb-3.5 flex flex-wrap items-center gap-2 rounded-[9px] border border-[var(--line)] bg-[var(--surface-subtle)] px-3.5 py-2.5 text-[12px]">
          <span className="font-semibold text-[var(--ink-secondary)]">
            对比文献（勾选 2–5 篇）：
          </span>
          {readyPapers.map((p) => {
            const active = effectivePaperIds.includes(p.id);
            return (
              <button
                key={p.id}
                type="button"
                onClick={() => handleTogglePaper(p.id)}
                aria-pressed={active}
                className={`inline-flex max-w-[260px] items-center gap-1.5 rounded-[7px] border px-2.5 py-1 text-[12px] transition ${
                  active
                    ? 'border-[#1e4b85] bg-[var(--primary-soft)] font-semibold text-[var(--primary-navy)]'
                    : 'border-[var(--line-strong)] bg-white text-[var(--ink-secondary)] hover:border-[#93b4dc]'
                }`}
              >
                <span
                  className={`flex h-3.5 w-3.5 shrink-0 items-center justify-center rounded-[3px] border ${
                    active
                      ? 'border-[var(--primary-navy)] bg-[var(--primary-navy)] text-white'
                      : 'border-[#cbd5e1] bg-white'
                  }`}
                >
                  {active && <Check className="h-2.5 w-2.5" />}
                </span>
                <span className="truncate">
                  {p.code} · {p.title}
                </span>
              </button>
            );
          })}
        </div>
      )}

      <div className="overflow-x-auto rounded-[9px] border border-[var(--line)]">
        <table className="w-full min-w-[720px] border-collapse text-left text-[12.5px]">
          <thead>
            <tr className="border-b border-[var(--line)] bg-[#f7f9fc] text-[11.5px] font-semibold text-[var(--muted)]">
              <th className="w-[125px] min-w-[115px] px-3.5 py-2.5">对比维度</th>
              {data.papers.map((col) => (
                <th key={col.paper_id} className="min-w-[190px] px-3.5 py-2.5">
                  {col.paper_code} · {col.title} ({col.year})
                </th>
              ))}
              <th className="w-[260px] min-w-[220px] px-3.5 py-2.5">条件差异与课题切入点</th>
            </tr>
          </thead>
          <tbody>
            {data.rows.map((row) => (
              <tr key={row.dimension} className="border-b border-[#eef2f6] hover:bg-[#fafcfe]">
                <td className="px-3.5 py-2.5 font-bold text-[var(--navy-dark)]">{row.dimension}</td>
                {row.cells.map((cell) => {
                  const isNotMentioned = cell.text.trim().startsWith('原文未提及');
                  const isUnverified = Boolean(cell.page_no) && !cell.verified;
                  const isMissingEvidence = !cell.page_no && !cell.verified && !isNotMentioned;
                  return (
                    <td key={cell.paper_id} className="px-3.5 py-2.5 leading-[1.6]">
                      <span
                        className={
                          isNotMentioned ? 'italic text-[var(--muted)]' : 'text-[var(--ink)]'
                        }
                      >
                        {cell.text}
                      </span>
                      {cell.page_no ? (
                        <button
                          type="button"
                          onClick={() =>
                            navigate(m4Routes.reader(projectId, cell.paper_id, cell.page_no))
                          }
                          className={`ml-1.5 inline-flex items-center gap-0.5 rounded px-1.5 py-0.5 font-mono text-[11px] font-semibold ${
                            isUnverified
                              ? 'border border-[#f3d19e] bg-[var(--amber-soft)] text-[var(--amber)] hover:bg-[#fce8c3]'
                              : 'bg-[var(--primary-soft)] text-[var(--primary-navy)] hover:bg-[#dce8f8]'
                          }`}
                        >
                          {isUnverified && <AlertTriangle className="h-3 w-3" />}
                          p.{cell.page_no}
                          {isUnverified ? ' · 待核实' : ''}
                        </button>
                      ) : isMissingEvidence ? (
                        <span className="ml-1.5 inline-flex items-center gap-0.5 rounded border border-[#f3d19e] bg-[var(--amber-soft)] px-1.5 py-0.5 text-[11px] font-semibold text-[var(--amber)]">
                          <AlertTriangle className="h-3 w-3" />
                          证据不足 · 待核实
                        </span>
                      ) : null}
                    </td>
                  );
                })}
                <td className="px-3.5 py-2.5 leading-[1.6] text-[var(--ink-secondary)]">
                  {row.insight}
                </td>
              </tr>
            ))}
            <tr className="bg-[#f8fbff]">
              <td className="px-3.5 py-3 font-bold text-[var(--navy-dark)]">候选问题</td>
              <td
                colSpan={data.papers.length + 1}
                className="px-3.5 py-3 font-bold text-[var(--navy-dark)]"
              >
                {data.suggested_topic}
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      {/* 转科研规划确认/编辑弹窗（带 501 优雅降级保留态） */}
      <Dialog open={candidateDialogOpen} onOpenChange={setCandidateDialogOpen}>
        <DialogContent
          title="将衍生候选问题转入科研规划"
          description="确认或微调候选研究问题表述后提交至本课题科研规划比选池"
          maxWidth="max-w-lg"
        >
          <form onSubmit={handleSubmitCandidate} className="space-y-3 text-[12.5px]">
            {planningDegraded501 && (
              <div className="rounded-[8px] border border-[#f3d19e] bg-[var(--amber-soft)] p-3 text-[12px] leading-[1.6] text-[var(--amber)]">
                <div className="flex items-center gap-1.5 font-semibold">
                  <AlertTriangle className="h-4 w-4 shrink-0" />
                  科研规划后端接口联调中（501）
                </div>
                <p className="mt-1">
                  成员 2 负责的候选题目入库接口尚未在当前服务端启用。您微调的候选问题已完整保留在下方，可一键复制备用；待接口上线后无需修改前端即可直接转入。
                </p>
                <button
                  type="button"
                  onClick={() => void handleCopyCandidateText()}
                  className="mt-2 inline-flex items-center gap-1 rounded-[6px] border border-[#e3b977] bg-white px-2.5 py-1 text-[11.5px] font-medium text-[var(--amber)] hover:bg-[#fffaf0]"
                >
                  <Copy className="h-3 w-3" />
                  一键复制候选内容
                </button>
              </div>
            )}

            <div>
              <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                候选研究问题标题
              </label>
              <textarea
                rows={2}
                value={candTitle}
                onChange={(e) => setCandTitle(e.target.value)}
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 text-[12.5px]"
              />
            </div>

            <div>
              <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                来源标签
              </label>
              <input
                value={candSourceTag}
                onChange={(e) => setCandSourceTag(e.target.value)}
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 text-[12.5px]"
              />
            </div>

            <div>
              <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                条件差异与立项理由
              </label>
              <textarea
                rows={3}
                value={candReason}
                onChange={(e) => setCandReason(e.target.value)}
                className="w-full rounded-[7px] border border-[var(--line-strong)] px-3 py-1.5 text-[12.5px]"
              />
            </div>

            <div className="flex justify-end gap-2 pt-1">
              <button
                type="button"
                onClick={() => setCandidateDialogOpen(false)}
                className="rounded-[7px] border border-[var(--line-strong)] bg-white px-3.5 py-1.5 text-[12.5px]"
              >
                关闭
              </button>
              <button
                type="submit"
                disabled={addCandidateMut.isPending}
                className="rounded-[7px] bg-[var(--teal)] px-4 py-1.5 text-[12.5px] font-medium text-white hover:bg-[#0d635c]"
              >
                {addCandidateMut.isPending ? '转入中…' : '确认转入科研规划'}
              </button>
            </div>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  );
}
