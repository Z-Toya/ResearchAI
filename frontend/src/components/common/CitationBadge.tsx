import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Paperclip } from 'lucide-react';
import { Dialog, DialogContent } from '@/components/ui/Dialog';
import { InfoTooltip } from '@/components/ui/Tooltip';
import type { CitationRef } from '@/types/domain';

export interface ParsedCitationAnchor {
  kind: 'paper' | 'experiment' | 'note' | 'stage_file';
  target_id: string;
  locator?: string; // page_no or version_tag
  label: string;
}

const KIND_LABEL: Record<ParsedCitationAnchor['kind'], string> = {
  paper: '文献',
  experiment: '实验',
  note: '笔记',
  stage_file: '阶段文件',
};

export function CitationBadge({
  anchor,
  projectId,
  citationMeta,
}: {
  anchor: ParsedCitationAnchor;
  projectId: string;
  citationMeta?: CitationRef;
}) {
  const navigate = useNavigate();
  const [removedDialogOpen, setRemovedDialogOpen] = useState(false);

  const isRemoved = citationMeta?.source_removed === true;
  const isVerified = citationMeta ? citationMeta.verified : true;

  if (isRemoved) {
    return (
      <>
        <button
          type="button"
          onClick={() => setRemovedDialogOpen(true)}
          className="mx-0.5 inline-flex items-center rounded-[4px] bg-[#eef2f6] px-1.5 py-0.5 font-sans text-[11px] font-medium text-[var(--muted)] line-through hover:bg-[#e2e8f0]"
          title="来源已移除"
        >
          {anchor.label}
        </button>
        <Dialog open={removedDialogOpen} onOpenChange={setRemovedDialogOpen}>
          <DialogContent title="来源已移除" description={`原${KIND_LABEL[anchor.kind]}或实验记录已被删除，以下为历史摘录备份`}>
            <div className="rounded-[8px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3 text-[12.5px] leading-relaxed text-[var(--ink-secondary)]">
              <div className="mb-1 text-[11.5px] font-semibold text-[var(--muted)]">
                原引用：{anchor.label}
              </div>
              <p>{citationMeta?.excerpt || '暂无保留摘录文本。'}</p>
            </div>
          </DialogContent>
        </Dialog>
      </>
    );
  }

  if (!isVerified) {
    return (
      <InfoTooltip content="未在本次证据中找到对应页或版本（待核实）">
        <button
          type="button"
          className="mx-0.5 inline-flex items-center rounded-[4px] bg-[var(--amber-soft)] px-1.5 py-0.5 font-sans text-[11px] font-semibold text-[var(--amber)]"
        >
          {anchor.label} · 待核实
        </button>
      </InfoTooltip>
    );
  }

  const handleJump = () => {
    if (anchor.kind === 'paper') {
      const page = citationMeta?.page_no ?? (anchor.locator ? Number(anchor.locator) : 1);
      const safePage = Number.isFinite(page) && page > 0 ? page : 1;
      navigate(`/student/${projectId}/literature/reader/${anchor.target_id}?page=${safePage}`);
    } else if (anchor.kind === 'experiment') {
      navigate(`/student/${projectId}/experiments/archives/${anchor.target_id}`);
    } else if (anchor.kind === 'stage_file') {
      // 归档文件按阶段集中展示，点击回到实验档案页的对应阶段卡片。
      navigate(`/student/${projectId}/experiments/archives#${anchor.target_id}`);
    } else {
      navigate(`/student/${projectId}/notes/${anchor.target_id}`);
    }
  };

  const colorClass =
    anchor.kind === 'experiment'
      ? 'bg-[var(--teal-soft)] text-[var(--teal)] hover:bg-[#d5efe9]'
      : anchor.kind === 'stage_file'
        ? 'bg-[#fdf1e3] text-[#9a5b13] hover:bg-[#fbe6c8]'
        : anchor.kind === 'note'
          ? 'bg-[#eef2f6] text-[var(--ink-secondary)] hover:bg-[#e2e8f0]'
          : 'bg-[var(--primary-soft)] text-[var(--primary-navy)] hover:bg-[#dce8f8]';

  return (
    <button
      type="button"
      onClick={handleJump}
      title={`跳转到${KIND_LABEL[anchor.kind]}`}
      className={`mx-0.5 inline-flex items-center gap-1 rounded-[4px] px-1.5 py-0.5 font-sans text-[11px] font-semibold transition-colors ${colorClass}`}
    >
      {anchor.kind === 'stage_file' && <Paperclip className="h-3 w-3" />}
      {anchor.label}
    </button>
  );
}
