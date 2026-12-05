import { BookOpen, ChevronDown, FileSpreadsheet, FlaskConical, Paperclip, Plus } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import type { ExperimentItem, PaperItem, StageFileItem } from '@/types/domain';

export interface CitationSources {
  papers: PaperItem[];
  experiments: ExperimentItem[];
  files: StageFileItem[];
}

interface InsertCitationMenuProps extends CitationSources {
  /** 当前正在编辑的小节，仅用于无障碍标签 */
  sectionLabel: string;
  onInsert: (anchorText: string) => void;
}

// 每一节末尾的「插入引用」：从本课题的文献、实验版本和阶段文件中选一项，锚点追加到该节末尾。
export function InsertCitationMenu({ papers, experiments, files, sectionLabel, onInsert }: InsertCitationMenuProps) {
  const [open, setOpen] = useState(false);
  const [pageNo, setPageNo] = useState('1');
  const rootRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (!open) return;
    const onPointerDown = (event: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(event.target as Node)) setOpen(false);
    };
    document.addEventListener('mousedown', onPointerDown);
    return () => document.removeEventListener('mousedown', onPointerDown);
  }, [open]);

  const insert = (anchorText: string) => {
    onInsert(anchorText);
    setOpen(false);
  };

  const hasNothing = papers.length === 0 && experiments.length === 0 && files.length === 0;

  return (
    <div ref={rootRef} className="relative inline-block">
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        aria-expanded={open}
        aria-label={`为${sectionLabel}插入引用`}
        className="inline-flex items-center gap-1 rounded-[6px] border border-[var(--line-strong)] bg-white px-2 py-0.5 text-[11.5px] font-medium text-[var(--ink-secondary)] hover:bg-[var(--surface-hover)] hover:text-[var(--navy-dark)]"
      >
        <Plus className="h-3 w-3" />
        插入引用
        <ChevronDown className="h-3 w-3" />
      </button>

      {open && (
        <div className="absolute left-0 top-full z-20 mt-1 w-[320px] rounded-[9px] border border-[var(--line)] bg-white p-3 shadow-[var(--shadow-lg)]">
          {hasNothing ? (
            <p className="text-[12px] text-[var(--muted)]">本课题还没有可引用的文献、实验或阶段文件。</p>
          ) : (
            <div className="max-h-[320px] space-y-3 overflow-y-auto text-[12px]">
              {papers.length > 0 && (
                <div>
                  <div className="mb-1.5 flex items-center justify-between gap-2">
                    <span className="inline-flex items-center gap-1 font-semibold text-[var(--ink-secondary)]">
                      <BookOpen className="h-3 w-3 text-[var(--primary-navy)]" />
                      文献
                    </span>
                    <label className="flex items-center gap-1 text-[11px] text-[var(--muted)]">
                      页码
                      <input
                        type="number"
                        min={1}
                        value={pageNo}
                        onChange={(e) => setPageNo(e.target.value)}
                        aria-label="引用文献页码"
                        className="w-[52px] rounded-[5px] border border-[var(--line-strong)] px-1.5 py-0.5 font-mono text-[11px]"
                      />
                    </label>
                  </div>
                  <ul className="space-y-0.5">
                    {papers.map((p) => (
                      <li key={p.id}>
                        <button
                          type="button"
                          onClick={() => {
                            const page = Math.max(1, Math.floor(Number(pageNo) || 1));
                            insert(`[[paper:${p.id}:${page}|${p.code} p.${page}]]`);
                          }}
                          className="w-full truncate rounded-[5px] px-2 py-1 text-left hover:bg-[var(--primary-soft)]"
                        >
                          <span className="font-mono text-[11px] text-[var(--primary-navy)]">{p.code}</span>
                          <span className="ml-1.5 text-[var(--ink)]">{p.title}</span>
                        </button>
                      </li>
                    ))}
                  </ul>
                </div>
              )}

              {experiments.length > 0 && (
                <div>
                  <span className="mb-1.5 inline-flex items-center gap-1 font-semibold text-[var(--ink-secondary)]">
                    <FlaskConical className="h-3 w-3 text-[var(--teal)]" />
                    实验版本
                  </span>
                  <ul className="space-y-0.5">
                    {experiments.map((e) => (
                      <li key={e.id}>
                        <button
                          type="button"
                          onClick={() => insert(`[[exp:${e.id}:${e.version_tag}|实验 ${e.exp_code} ${e.version_tag}]]`)}
                          className="w-full truncate rounded-[5px] px-2 py-1 text-left hover:bg-[var(--teal-soft)]"
                        >
                          <span className="font-mono text-[11px] text-[var(--teal)]">
                            {e.exp_code} {e.version_tag}
                          </span>
                          <span className="ml-1.5 text-[var(--ink)]">{e.title}</span>
                        </button>
                      </li>
                    ))}
                  </ul>
                </div>
              )}

              {files.length > 0 && (
                <div>
                  <span className="mb-1.5 inline-flex items-center gap-1 font-semibold text-[var(--ink-secondary)]">
                    <FileSpreadsheet className="h-3 w-3 text-[#9a5b13]" />
                    阶段文件
                  </span>
                  <ul className="space-y-0.5">
                    {files.map((f) => (
                      <li key={f.id}>
                        <button
                          type="button"
                          onClick={() => insert(`[[file:${f.id}|${f.file_name}]]`)}
                          className="w-full truncate rounded-[5px] px-2 py-1 text-left hover:bg-[#fdf1e3]"
                        >
                          <Paperclip className="mr-1 inline h-3 w-3 text-[#9a5b13]" />
                          <span className="text-[var(--ink)]">{f.file_name}</span>
                          {f.note && <span className="ml-1.5 text-[11px] text-[var(--muted)]">{f.note}</span>}
                        </button>
                      </li>
                    ))}
                  </ul>
                </div>
              )}
            </div>
          )}
        </div>
      )}
    </div>
  );
}
