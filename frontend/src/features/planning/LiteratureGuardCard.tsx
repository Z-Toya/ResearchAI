import { useMutation, useQueryClient } from '@tanstack/react-query';
import {
  BookOpenCheck,
  Compass,
  Download,
  ExternalLink,
  FileSearch,
  Lightbulb,
  Lock,
  Plus,
  SearchCheck,
  ShieldAlert,
  ShieldCheck,
} from 'lucide-react';
import { useState } from 'react';
import { Link } from 'react-router-dom';
import { EvidenceLinksPanel } from '@/components/common/EvidenceLinksPanel';
import { StatusTag } from '@/components/common/StatusTag';
import { Dialog, DialogContent } from '@/components/ui/Dialog';
import { importPlanningPaperToLibrary, inferDirectPdfUrl } from '@/services/api/planning';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';
import type { LiteratureGuardReport } from '@/types/domain';

interface LiteratureGuardCardProps {
  guard: LiteratureGuardReport;
  projectId: string;
  mode?: 'student' | 'mentor';
}

/**
 * Compact literature verification summary shown inline during candidate comparison.
 * Detailed per-paper breakdown (formerly Step 1) and cross-paper Research Gaps (formerly Step 2)
 * are moved into HiddenPlanningArchiveDialog so they are only opened on demand by the student
 * after selecting a topic (and automatically read by Research QA), never cluttering the page or shown to others.
 */
export function LiteratureGuardCard({
  guard,
  projectId,
  mode = 'student',
}: LiteratureGuardCardProps) {
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);
  const [inlineAdded, setInlineAdded] = useState<Record<string, boolean>>({});
  const pagesRead = guard.library_pages_read_count ?? 0;
  const anchorsVerified = guard.evidence_anchors_verified ?? 0;
  const blockedPages = guard.blocked_page_anchors ?? [];

  const inlineAddMut = useMutation({
    mutationFn: (payload: {
      title: string;
      authors?: string;
      year?: string;
      venue?: string;
      doi?: string;
      external_url?: string;
      summary?: string;
      limitation?: string;
    }) => importPlanningPaperToLibrary(projectId, payload),
    onSuccess: (res, vars) => {
      setInlineAdded((prev) => ({ ...prev, [vars.title]: true }));
      void queryClient.invalidateQueries({ queryKey: qk.papers(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      pushToast(
        res.already_existed
          ? `《${vars.title}》已在当前课题文献库中`
          : res.downloaded_pdf
            ? `已自动下载《${vars.title}》PDF 原件并加入文献库（${res.paper.code}）`
            : `已将《${vars.title}》加入文献库（${res.paper.code}）；无法直接拉取 PDF，已在文献库附上网址供下载后上传`,
        'success',
      );
    },
    onError: (err) => {
      pushToast(classifyApiError(err).message || '加入文献库失败', 'error');
    },
  });

  return (
    <div className="rounded-[12px] border border-[#c9dbf3] bg-white p-5 shadow-[var(--shadow-sm)]">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <BookOpenCheck className="h-4 w-4 text-[var(--primary-navy)]" />
          <h3 className="text-[14px] font-bold text-[var(--navy-dark)]">
            文献二次复搜防幻觉核验与方向综合摘要
          </h3>
          <StatusTag tone="blue">
            文献库优先 {guard.library_paper_count} 篇
            {pagesRead > 0 ? `（已深读 ${pagesRead} 页正文）` : ''}
          </StatusTag>
          <StatusTag tone="green">
            关键词复搜通过 {guard.keyword_retrieved_count} 篇
          </StatusTag>
          {anchorsVerified > 0 && (
            <StatusTag tone="blue">页码证据核验 {anchorsVerified} 处</StatusTag>
          )}
          {guard.hallucination_blocked_count > 0 ? (
            <StatusTag tone="amber">
              已拦截未核实/越界幻觉 {guard.hallucination_blocked_count} 处
            </StatusTag>
          ) : (
            <StatusTag tone="green">已完成引用检查</StatusTag>
          )}
        </div>
        {guard.checked_at && (
          <span className="text-[11px] text-[var(--muted)]">核验时间：{guard.checked_at}</span>
        )}
      </div>

      {guard.search_queries && guard.search_queries.length > 0 && (
        <div className="mb-3 flex flex-wrap items-center gap-1.5 rounded-[8px] bg-[#f6f9fd] px-3 py-2 text-[11.5px] text-[var(--ink-secondary)]">
          <SearchCheck className="h-3.5 w-3.5 shrink-0 text-[var(--primary-navy)]" />
          <span className="font-semibold text-[var(--navy-dark)]">紧扣选题检索词：</span>
          {guard.search_queries.map((q, idx) => (
            <span
              key={`${q}-${idx}`}
              className="rounded border border-[#d7e3f4] bg-white px-2 py-0.5 font-medium text-[var(--primary-navy)]"
            >
              {q}
            </span>
          ))}
        </div>
      )}

      {guard.hallucination_blocked_count > 0 &&
        ((guard.blocked_titles && guard.blocked_titles.length > 0) || blockedPages.length > 0) && (
          <div className="mb-3 flex items-start gap-2 rounded-[8px] border border-[#f3d19e] bg-[var(--amber-soft)] px-3 py-2 text-[12px] text-[var(--amber)]">
            <ShieldAlert className="mt-0.5 h-4 w-4 shrink-0" />
            <div className="space-y-0.5">
              <div>
                <strong>防幻觉二次复搜与页码拦截生效：</strong>
                {guard.blocked_titles && guard.blocked_titles.length > 0 && (
                  <span>
                    已剥离查无实据论文（{guard.blocked_titles.map((t) => `《${t}》`).join('、')}
                    ）；
                  </span>
                )}
                {blockedPages.length > 0 && (
                  <span>已拦截越界/非白名单页码引用（{blockedPages.join('、')}）。</span>
                )}
              </div>
            </div>
          </div>
        )}

      <div className="mb-3.5">
        <div className="mb-2 flex items-center gap-1.5 text-[12.5px] font-bold text-[var(--navy-dark)]">
          <Lightbulb className="h-3.5 w-3.5 text-[var(--teal)]" />
          研究方向综合界定（做什么 / 怎么做 / 核心创新点）
        </div>
        <div className="grid grid-cols-3 gap-3 text-[12px]">
          <div className="rounded-[9px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3">
            <div className="mb-1 font-bold text-[var(--navy-dark)]">一、做什么研究（问题界定）</div>
            <p className="leading-relaxed text-[var(--ink-secondary)]">{guard.synthesis_what}</p>
          </div>
          <div className="rounded-[9px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3">
            <div className="mb-1 font-bold text-[var(--navy-dark)]">二、怎么做研究（方法路线）</div>
            <p className="leading-relaxed text-[var(--ink-secondary)]">{guard.synthesis_how}</p>
          </div>
          <div className="rounded-[9px] border border-[#b7e4dc] bg-[#f3fbf9] p-3">
            <div className="mb-1 flex items-center gap-1 font-bold text-[var(--teal)]">
              三、结合文献可提出的创新点
            </div>
            <ul className="space-y-1 leading-relaxed text-[var(--ink-secondary)]">
              {(guard.synthesis_innovations ?? []).map((item, idx) => (
                <li key={idx}>
                  {idx + 1}. {item}
                </li>
              ))}
            </ul>
          </div>
        </div>
      </div>

      {guard.verified_papers && guard.verified_papers.length > 0 && (
        <div>
          <div className="mb-2 flex items-center gap-1.5 text-[12px] font-bold text-[var(--navy-dark)]">
            <ShieldCheck className="h-3.5 w-3.5 text-[var(--teal)]" />
            本次分析锚定的真实文献清单（共 {guard.verified_papers.length} 篇，全部通过存在性与页码边界核验）
          </div>
          <div className="grid grid-cols-2 gap-2.5 text-[11.5px]">
            {guard.verified_papers.map((vp) => {
              const isLib = vp.source_type === 'library';
              return (
                <div
                  key={`${vp.ref_id}-${vp.title}`}
                  className="rounded-[8px] border border-[var(--line)] bg-[var(--surface-subtle)] px-3 py-2"
                >
                  <div className="flex items-center justify-between gap-2">
                    <span
                      className={`rounded px-1.5 py-0.5 text-[10.5px] font-semibold ${
                        isLib
                          ? 'bg-[#e8f1fd] text-[var(--primary-navy)]'
                          : 'bg-[#e6f7f4] text-[var(--teal)]'
                      }`}
                    >
                      {isLib ? `第一优先级 · 文献库 ${vp.ref_id}` : `关键词检索 · 复搜核实 ${vp.ref_id}`}
                    </span>
                    <span className="truncate text-[10.5px] text-[var(--muted)]">
                      {vp.venue} {vp.year}
                    </span>
                  </div>
                  <div className="mt-1 font-semibold text-[var(--navy-dark)]">
                    {mode === 'student' && isLib && vp.paper_id ? (
                      <Link
                        to={`/student/${projectId}/literature/reader/${vp.paper_id}?page=1`}
                        className="text-[var(--primary-navy)] hover:underline"
                      >
                        《{vp.title}》
                      </Link>
                    ) : (
                      `《${vp.title}》`
                    )}
                  </div>
                  {vp.authors && (
                    <div className="truncate text-[11px] text-[var(--muted)]">{vp.authors}</div>
                  )}
                  <div className="mt-1 flex flex-wrap items-center justify-between gap-1 border-t border-[var(--line)] pt-1 text-[10.5px] text-[var(--ink-secondary)]">
                    <span>{vp.match_reason}</span>
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="font-medium text-[var(--teal)]">✓ {vp.re_search_method}</span>
                      {mode === 'student' && !isLib && (() => {
                        const directPdf = inferDirectPdfUrl(vp.external_url, vp.doi);
                        return (
                          <>
                            {directPdf ? (
                              <a
                                href={directPdf}
                                target="_blank"
                                rel="noopener noreferrer"
                                className="inline-flex items-center gap-0.5 rounded border border-[#b7e4dc] bg-[#f3fbf9] px-1.5 py-0.5 font-semibold text-[var(--teal)] hover:bg-[#e6f7f4]"
                              >
                                <Download className="h-2.5 w-2.5" />
                                下载 PDF
                              </a>
                            ) : vp.external_url ? (
                              <a
                                href={vp.external_url}
                                target="_blank"
                                rel="noopener noreferrer"
                                className="inline-flex items-center gap-0.5 rounded border border-[var(--line)] bg-white px-1.5 py-0.5 font-medium text-[var(--ink-secondary)] hover:text-[var(--primary-navy)]"
                              >
                                <ExternalLink className="h-2.5 w-2.5" />
                                来源页
                              </a>
                            ) : null}
                            <button
                              type="button"
                              disabled={inlineAddMut.isPending || Boolean(inlineAdded[vp.title])}
                              onClick={() =>
                                inlineAddMut.mutate({
                                  title: vp.title,
                                  authors: vp.authors,
                                  year: vp.year,
                                  venue: vp.venue,
                                  doi: vp.doi,
                                  external_url: vp.external_url,
                                  summary: vp.page_summary_excerpt || vp.match_reason || '科研规划二次复搜核实文献',
                                  limitation: vp.limitation,
                                })
                              }
                              className="inline-flex items-center gap-0.5 rounded border border-[#93b4dc] bg-[#f4f8fe] px-1.5 py-0.5 font-semibold text-[var(--primary-navy)] hover:bg-[#e8f1fd] disabled:opacity-50"
                            >
                              <Plus className="h-2.5 w-2.5" />
                              {inlineAdded[vp.title] ? '已入文献库' : '添加至文献库'}
                            </button>
                          </>
                        );
                      })()}
                    </div>
                  </div>
                </div>
              );
            })}
          </div>
        </div>
      )}
    </div>
  );
}

interface HiddenPlanningArchiveDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  guard: LiteratureGuardReport;
  projectId: string;
  selectedTopicTitle?: string;
}

/**
 * Student-private hidden background archive (per-paper breakdown & cross-paper Research Gaps).
 * Accessible only on demand after selecting a topic, automatically injected into Research QA context,
 * and hidden from mentors/other users.
 */
export function HiddenPlanningArchiveDialog({
  open,
  onOpenChange,
  guard,
  projectId,
  selectedTopicTitle,
}: HiddenPlanningArchiveDialogProps) {
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);
  const [addedTitles, setAddedTitles] = useState<Record<string, boolean>>({});
  const syntheses = guard.paper_syntheses ?? [];
  const gaps = guard.research_gaps ?? [];

  const addPaperMut = useMutation({
    mutationFn: (payload: {
      title: string;
      authors?: string;
      year?: string;
      venue?: string;
      doi?: string;
      external_url?: string;
      summary?: string;
      limitation?: string;
    }) => importPlanningPaperToLibrary(projectId, payload),
    onSuccess: (res, vars) => {
      setAddedTitles((prev) => ({ ...prev, [vars.title]: true }));
      void queryClient.invalidateQueries({ queryKey: qk.papers(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      pushToast(
        res.already_existed
          ? `《${vars.title}》已在当前课题文献库中`
          : res.downloaded_pdf
            ? `已自动下载《${vars.title}》PDF 原件并加入文献库（${res.paper.code}）`
            : `已将《${vars.title}》加入文献库（${res.paper.code}）；无法直接拉取 PDF，已在文献库附上网址供下载后上传`,
        'success',
      );
    },
    onError: (err) => {
      pushToast(classifyApiError(err).message || '加入文献库失败', 'error');
    },
  });

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        title="已选课题隐藏背景分析档案（文献精读拆解与研究空白）"
        description={
          selectedTopicTitle
            ? `绑定已选定方向：「${selectedTopicTitle}」`
            : '学生选定方向后的内部参考资料'
        }
        maxWidth="max-w-[880px]"
      >
        <div className="max-h-[72vh] space-y-4 overflow-y-auto pr-1 text-[12px]">
          <div className="flex items-center gap-2 rounded-[8px] border border-[#c9dbf3] bg-[#f4f8fe] px-3 py-2 text-[11.5px] text-[var(--primary-navy)]">
            <Lock className="h-3.5 w-3.5 shrink-0" />
            <span>
              <strong>后台已执行防幻觉二次复搜核验（页面默认隐藏 · 科研问答自动读取）：</strong>
              文献库优先读取 {guard.library_paper_count} 篇
              {guard.library_pages_read_count ? `（${guard.library_pages_read_count} 页正文）` : ''}
              ，关键词外部检索并经二次复搜核验通过 {guard.keyword_retrieved_count} 篇，页码锚点核验{' '}
              {guard.evidence_anchors_verified ?? 0} 处
              {guard.hallucination_blocked_count > 0
                ? `，已自动剥离拦截未核实引用 ${guard.hallucination_blocked_count} 处`
                : ''}
              。
            </span>
          </div>

          {(guard.synthesis_what || guard.synthesis_how || (guard.verified_papers?.length ?? 0) > 0) && (
            <div className="space-y-2 rounded-[9px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3 text-[11.5px]">
              {(guard.synthesis_what || guard.synthesis_how) && (
                <div className="grid grid-cols-2 gap-2.5">
                  {guard.synthesis_what && (
                    <div>
                      <strong className="text-[var(--navy-dark)]">方向综合界定（做什么）：</strong>
                      <span className="text-[var(--ink-secondary)]">{guard.synthesis_what}</span>
                    </div>
                  )}
                  {guard.synthesis_how && (
                    <div>
                      <strong className="text-[var(--navy-dark)]">方向综合路线（怎么做）：</strong>
                      <span className="text-[var(--ink-secondary)]">{guard.synthesis_how}</span>
                    </div>
                  )}
                </div>
              )}
              {guard.verified_papers && guard.verified_papers.length > 0 && (
                <div className="flex flex-wrap items-center gap-1.5 border-t border-[var(--line)] pt-2 text-[11px]">
                  <ShieldCheck className="h-3.5 w-3.5 shrink-0 text-[var(--green)]" />
                  <strong className="text-[var(--navy-dark)]">二次复搜白名单文献：</strong>
                  {guard.verified_papers.map((vp) => (
                    <span
                      key={`${vp.ref_id}-${vp.title}`}
                      className="inline-flex items-center gap-1.5 rounded border border-[#cfe0f5] bg-white px-2 py-0.5 text-[var(--primary-navy)]"
                    >
                      <span>
                        [{vp.ref_id}] 《{vp.title}》({vp.year})
                      </span>
                      {vp.source_type === 'keyword_search' && (
                        <button
                          type="button"
                          disabled={addPaperMut.isPending || Boolean(addedTitles[vp.title])}
                          onClick={() =>
                            addPaperMut.mutate({
                              title: vp.title,
                              authors: vp.authors,
                              year: vp.year,
                              venue: vp.venue,
                              doi: vp.doi,
                              external_url: vp.external_url,
                              summary: vp.limitation || '科研规划二次复搜核实文献',
                              limitation: vp.limitation,
                            })
                          }
                          className="inline-flex items-center gap-0.5 rounded bg-[var(--primary-soft)] px-1.5 py-0.2 font-semibold text-[var(--primary-navy)] hover:bg-[#dce8f8] disabled:opacity-50"
                        >
                          <Plus className="h-2.5 w-2.5" />
                          {addedTitles[vp.title] ? '已入库' : '加入文献库'}
                        </button>
                      )}
                    </span>
                  ))}
                </div>
              )}
            </div>
          )}

          {syntheses.length > 0 && (
            <div>
              <div className="mb-2 flex items-center gap-1.5 text-[12.5px] font-bold text-[var(--navy-dark)]">
                <FileSearch className="h-3.5 w-3.5 text-[var(--primary-navy)]" />
                文献精读要点拆解汇总（核心方法、数据/算力条件与带页码局限）
              </div>
              <div className="grid grid-cols-2 gap-2.5 text-[11.5px]">
                {syntheses.map((syn, idx) => (
                  <div
                    key={`${syn.ref_id}-${idx}`}
                    className="rounded-[9px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3"
                  >
                    <div className="flex items-center justify-between gap-2">
                      <strong className="truncate text-[var(--navy-dark)]">
                        [{syn.ref_id}] {syn.title ? `《${syn.title}》` : ''}
                      </strong>
                      <span className="shrink-0 text-[10.5px] text-[var(--muted)]">
                        {syn.venue_year}
                      </span>
                    </div>
                    <div className="mt-1.5 space-y-1 text-[var(--ink-secondary)]">
                      <div>
                        <strong className="text-[var(--ink)]">核心方法：</strong>
                        {syn.core_method}
                      </div>
                      {syn.resource_condition && (
                        <div>
                          <strong className="text-[var(--ink)]">数据/算力：</strong>
                          {syn.resource_condition}
                        </div>
                      )}
                      <div className="text-[var(--primary-navy)]">
                        <strong>已知局限与切口：</strong>
                        {syn.key_limitation}
                      </div>
                    </div>
                    {syn.anchor_citations && syn.anchor_citations.length > 0 && (
                      <div className="mt-1.5 flex flex-wrap gap-1">
                        {syn.anchor_citations.map((anc) => (
                          <span
                            key={anc}
                            className="rounded border border-[#cfe0f5] bg-white px-1.5 py-0.5 font-mono text-[10px] text-[var(--primary-navy)]"
                          >
                            {anc}
                          </span>
                        ))}
                      </div>
                    )}
                  </div>
                ))}
              </div>
            </div>
          )}

          {gaps.length > 0 && (
            <div>
              <div className="mb-2 flex items-center gap-1.5 text-[12.5px] font-bold text-[var(--navy-dark)]">
                <Compass className="h-3.5 w-3.5 text-[var(--teal)]" />
                多篇横向对比提炼的研究空白（Research Gaps）
              </div>
              <div className="grid grid-cols-2 gap-2.5 text-[12px]">
                {gaps.map((gap) => (
                  <div
                    key={gap.gap_id}
                    role="group"
                    aria-label={gap.gap_id}
                    className="rounded-[9px] border border-[#b7e4dc] bg-[#f3fbf9] p-3"
                  >
                    <div className="flex flex-wrap items-center justify-between gap-1.5">
                      <span className="font-mono text-[11px] font-bold text-[var(--teal)]">
                        {gap.gap_id}
                      </span>
                      <StatusTag tone="blue">{gap.gap_type}</StatusTag>
                    </div>
                    <div className="mt-1 font-bold text-[var(--navy-dark)]">{gap.title}</div>
                    <p className="mt-1 text-[11.5px] leading-relaxed text-[var(--ink-secondary)]">
                      {gap.analysis}
                    </p>
                    <div className="mt-1.5 flex flex-wrap items-center gap-1 border-t border-[#d8efe9] pt-1.5 text-[10.5px]">
                      <span className="font-semibold text-[var(--teal)]">支撑证据：</span>
                      {gap.support_refs_validated && gap.support_refs?.length ? (
                        gap.support_refs.map((ref) => (
                          <span
                            key={ref}
                            className="rounded border border-[#b7e4dc] bg-white px-1.5 py-0.5 font-mono text-[var(--teal)]"
                          >
                            {ref}
                          </span>
                        ))
                      ) : (
                        <StatusTag tone="amber">待核实</StatusTag>
                      )}
                    </div>
                    {gap.suggested_direction && (
                      <div className="mt-1 text-[11px] font-medium text-[var(--navy-dark)]">
                        → 推导切口：{gap.suggested_direction}
                      </div>
                    )}
                    {gap.evidence_links && gap.evidence_links.length > 0 && (
                      <EvidenceLinksPanel
                        projectId={projectId}
                        links={gap.evidence_links}
                        mode="student"
                        title="直达原文核验依据"
                      />
                    )}
                  </div>
                ))}
              </div>
            </div>
          )}

          {syntheses.length === 0 && gaps.length === 0 && (
            <div className="rounded-[8px] border border-dashed border-[var(--line-strong)] py-6 text-center text-[var(--muted)]">
              当前暂无缓存的文献拆解与研究空白档案。
            </div>
          )}
        </div>
      </DialogContent>
    </Dialog>
  );
}
