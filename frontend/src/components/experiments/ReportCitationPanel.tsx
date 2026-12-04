import { AlertTriangle, CheckCircle2, FileWarning } from 'lucide-react';
import { StatusTag } from '@/components/common/StatusTag';
import type { StageReport } from '@/types/domain';

export interface ReportCitationPanelProps {
  report: StageReport;
  className?: string;
}

/**
 * 可复用的阶段报告「引用与数据核对」侧栏组件（供 StageReportPage 与成员 2 导师审阅视图共享使用）
 */
export function ReportCitationPanel({ report, className = '' }: ReportCitationPanelProps) {
  const isLocked = report.review_status !== 'draft';
  const citations = report.citations ?? [];

  const verifiedCount = citations.filter((c) => c.verified && !c.source_removed).length;
  const unverifiedCount = citations.filter((c) => !c.verified && !c.source_removed).length;
  const removedCount = citations.filter((c) => Boolean(c.source_removed)).length;

  return (
    <aside
      className={`rounded-[12px] border border-[var(--line)] bg-[var(--surface-subtle)] px-5 py-[18px] ${className}`}
    >
      <div className="mb-3 flex items-center justify-between gap-2">
        <h3 className="text-[14.5px] font-bold text-[var(--navy-dark)]">引用与数据核对</h3>
        <StatusTag tone={isLocked ? 'green' : 'amber'}>
          {report.review_status === 'reviewed'
            ? '导师已审阅'
            : report.review_status === 'submitted'
              ? '已提交至导师端'
              : '草稿未提交'}
        </StatusTag>
      </div>

      {report.submitted_at && (
        <div className="mb-3 text-[11.5px] text-[var(--muted)]">
          提交快照时间：<span className="font-mono">{report.submitted_at}</span>
        </div>
      )}

      <div className="space-y-3 text-[12.5px]">
        <div>
          <div className="mb-1.5 text-[11.5px] font-semibold text-[var(--ink-secondary)]">
            关联文献（{report.bound_paper_labels.length} 篇）
          </div>
          {report.bound_paper_labels.length === 0 ? (
            <div className="text-[12px] text-[var(--muted)]">暂无显式关联文献</div>
          ) : (
            <div className="flex flex-wrap gap-1.5">
              {report.bound_paper_labels.map((label, idx) => {
                const isRemoved = label.includes('已移除');
                return (
                  <StatusTag key={`${label}-${idx}`} tone={isRemoved ? 'red' : 'blue'}>
                    {label}
                  </StatusTag>
                );
              })}
            </div>
          )}
        </div>

        <div>
          <div className="mb-1.5 text-[11.5px] font-semibold text-[var(--ink-secondary)]">
            关联实验版本（{isLocked ? '已冻结快照' : '提交后冻结'}）
          </div>
          {report.bound_exp_versions.length === 0 ? (
            <div className="text-[12px] text-[var(--muted)]">暂无关联实验版本</div>
          ) : (
            <div className="flex flex-wrap gap-1.5">
              {report.bound_exp_versions.map((ver, idx) => (
                <StatusTag key={`${ver}-${idx}`} tone={isLocked ? 'green' : 'teal'}>
                  {ver}
                </StatusTag>
              ))}
            </div>
          )}
        </div>

        {report.pending_exp_note && (
          <div className="flex items-start gap-2 rounded-[8px] border border-[#f3d19e] bg-[var(--amber-soft)] px-3 py-2 text-[12px] leading-[1.55] text-[var(--amber)]">
            <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
            <span>{report.pending_exp_note}</span>
          </div>
        )}

        <div className="border-t border-[var(--line)] pt-3">
          <div className="mb-2 flex items-center justify-between">
            <span className="text-[11.5px] font-semibold text-[var(--ink-secondary)]">
              正文引文核验明细（共 {citations.length} 处）
            </span>
          </div>

          <div className="mb-2.5 grid grid-cols-3 gap-1.5 text-center text-[11px]">
            <div className="rounded-[7px] border border-[#c6eadb] bg-white px-2 py-1.5">
              <div className="font-mono text-[13px] font-bold text-[var(--green)]">
                {verifiedCount}
              </div>
              <div className="text-[var(--muted)]">已核验</div>
            </div>
            <div className="rounded-[7px] border border-[#f3d19e] bg-white px-2 py-1.5">
              <div className="font-mono text-[13px] font-bold text-[var(--amber)]">
                {unverifiedCount}
              </div>
              <div className="text-[var(--muted)]">待核实</div>
            </div>
            <div className="rounded-[7px] border border-[#f5c2c7] bg-white px-2 py-1.5">
              <div className="font-mono text-[13px] font-bold text-[var(--crimson)]">
                {removedCount}
              </div>
              <div className="text-[var(--muted)]">已移除</div>
            </div>
          </div>

          {citations.length === 0 ? (
            <div className="rounded-[7px] border border-dashed border-[var(--line-strong)] bg-white/70 px-3 py-2.5 text-[11.5px] text-[var(--muted)]">
              正文中尚未插入引用锚点。编辑草稿时点击各节下方的「插入引用」，可选择文献、实验版本或阶段文件。
            </div>
          ) : (
            <div className="max-h-[240px] space-y-1.5 overflow-y-auto pr-0.5">
              {citations.map((cit, idx) => {
                const kindLabel =
                  cit.kind === 'paper'
                    ? '文献'
                    : cit.kind === 'experiment'
                      ? '实验'
                      : cit.kind === 'stage_file'
                        ? '阶段文件'
                        : '笔记';
                return (
                  <div
                    key={`${cit.kind}-${cit.target_id}-${cit.page_no ?? cit.version_tag ?? idx}`}
                    className={`rounded-[7px] border px-2.5 py-2 text-[11.5px] ${
                      cit.source_removed
                        ? 'border-[#f5c2c7] bg-[#fff5f5]'
                        : cit.verified
                          ? 'border-[var(--line)] bg-white'
                          : 'border-[#f3d19e] bg-[#fffbeb]'
                    }`}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span className="font-medium text-[var(--navy-dark)]">
                        [{kindLabel}] {cit.label}
                      </span>
                      {cit.source_removed ? (
                        <span className="inline-flex items-center gap-0.5 text-[11px] font-semibold text-[var(--crimson)]">
                          <FileWarning className="h-3 w-3" />
                          来源已移除
                        </span>
                      ) : cit.verified ? (
                        <span className="inline-flex items-center gap-0.5 text-[11px] font-semibold text-[var(--green)]">
                          <CheckCircle2 className="h-3 w-3" />
                          已核验
                        </span>
                      ) : (
                        <span className="inline-flex items-center gap-0.5 text-[11px] font-semibold text-[var(--amber)]">
                          <AlertTriangle className="h-3 w-3" />
                          待核实
                        </span>
                      )}
                    </div>
                    {cit.excerpt && (
                      <div className="mt-1 line-clamp-2 text-[11px] leading-[1.45] text-[var(--muted)]">
                        {cit.excerpt}
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          )}
        </div>
      </div>
    </aside>
  );
}
