import { ArrowUpRight, FlaskConical, Paperclip } from 'lucide-react';
import { useEffect, useMemo, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { ExperimentMetricsTable } from '@/components/experiments/ExperimentMetricsTable';
import { MetricsCompareChart } from '@/components/experiments/MetricsCompareChart';
import { EmptyState } from '@/components/common/EmptyState';
import { StatusTag } from '@/components/common/StatusTag';
import { toImageBlob } from '@/features/experiments/stageFiles/fileKind';
import { formatSize } from '@/features/experiments/stageFiles/format';
import { useStageFileBlob } from '@/features/experiments/stageFiles/useStageFileBlob';
import type { ExperimentItem, StageFileItem } from '@/types/domain';

interface StageEvidencePanelProps {
  projectId: string;
  stageId: string;
  /** 实验编号与阶段任务编号相同的实验版本 */
  experiments: ExperimentItem[];
  files: StageFileItem[];
  /** 编辑草稿时显示「引用」按钮 */
  onCite?: (anchorText: string) => void;
}

function StageFileThumb({ projectId, stageId, item }: { projectId: string; stageId: string; item: StageFileItem }) {
  const isImage = /\.(png|jpe?g|webp|svg)$/i.test(item.file_name);
  const { data: blob } = useStageFileBlob(projectId, stageId, item.id, isImage);
  const url = useMemo(() => (blob && isImage ? URL.createObjectURL(toImageBlob(blob, item.file_name)) : null), [blob, isImage, item.file_name]);
  useEffect(() => () => {
    if (url) URL.revokeObjectURL(url);
  }, [url]);
  if (url) {
    return <img src={url} alt="" className="h-10 w-10 shrink-0 rounded-[5px] border border-[var(--line)] object-cover" />;
  }
  return (
    <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-[5px] bg-[#fdf1e3] text-[#9a5b13]">
      <Paperclip className="h-4 w-4" />
    </span>
  );
}

// 报告所属阶段的证据汇总：该阶段的实验指标表、柱状图和已归档的成果文件。
export function StageEvidencePanel({ projectId, stageId, experiments, files, onCite }: StageEvidencePanelProps) {
  const navigate = useNavigate();
  const [versionId, setVersionId] = useState<string | null>(null);
  const active = experiments.find((e) => e.id === versionId) ?? experiments[experiments.length - 1];
  const goArchives = (hash?: string) =>
    navigate(`/student/${projectId}/experiments/archives${hash ? `#${hash}` : ''}`);

  return (
    <div className="rounded-[10px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3.5" aria-label="本阶段证据">
      <div className="mb-2.5 flex flex-wrap items-center gap-2">
        <span className="text-[12.5px] font-semibold text-[var(--navy-dark)]">本阶段证据</span>
        <StatusTag tone="teal">实验版本 {experiments.length}</StatusTag>
        <StatusTag tone="amber">归档文件 {files.length}</StatusTag>
        <button
          type="button"
          onClick={() => goArchives()}
          className="ml-auto inline-flex items-center gap-1 text-[11.5px] font-medium text-[var(--primary-navy)] hover:underline"
        >
          查看阶段文件归档
          <ArrowUpRight className="h-3 w-3" />
        </button>
      </div>

      {experiments.length === 0 && files.length === 0 ? (
        <EmptyState
          title="该阶段还没有实验记录或成果文件"
          description="在实验档案中新增实验记录或上传阶段文件后，会自动汇总到这里。"
        />
      ) : (
        <div className="space-y-3">
          {active && (
            <div className="rounded-[8px] border border-[var(--line)] bg-white p-3">
              <div className="mb-2 flex flex-wrap items-center gap-2">
                <FlaskConical className="h-3.5 w-3.5 text-[var(--teal)]" />
                <StatusTag tone="blue">
                  {active.exp_code} {active.version_tag}
                </StatusTag>
                <span className="min-w-0 flex-1 truncate text-[12px] text-[var(--ink-secondary)]">{active.title}</span>
                {experiments.length > 1 && (
                  <span className="flex items-center gap-1">
                    {experiments.map((v) => (
                      <button
                        key={v.id}
                        type="button"
                        onClick={() => setVersionId(v.id)}
                        aria-pressed={v.id === active.id}
                        className={`rounded-[5px] border px-2 py-0.5 font-mono text-[11px] ${
                          v.id === active.id
                            ? 'border-[#93b4dc] bg-[#f8fbff] text-[var(--primary-navy)]'
                            : 'border-[var(--line)] text-[var(--ink-secondary)] hover:bg-[var(--surface-hover)]'
                        }`}
                      >
                        {v.version_tag}
                      </button>
                    ))}
                  </span>
                )}
                {onCite && (
                  <button
                    type="button"
                    onClick={() => onCite(`[[exp:${active.id}:${active.version_tag}|实验 ${active.exp_code} ${active.version_tag}]]`)}
                    className="rounded-[5px] border border-[var(--line-strong)] bg-white px-2 py-0.5 text-[11px] font-medium text-[var(--ink)] hover:bg-[var(--surface-hover)]"
                  >
                    引用
                  </button>
                )}
              </div>
              {active.metrics.length > 0 ? (
                <>
                  <ExperimentMetricsTable metrics={active.metrics} compact />
                  <div className="mt-2">
                    <MetricsCompareChart metrics={active.metrics} />
                  </div>
                </>
              ) : (
                <p className="text-[12px] text-[var(--muted)]">该版本没有登记指标。</p>
              )}
            </div>
          )}

          {files.length > 0 && (
            <ul className="divide-y divide-[var(--line)] rounded-[8px] border border-[var(--line)] bg-white">
              {files.map((f) => (
                <li key={f.id} className="flex items-center gap-3 px-3 py-2 text-[12px]">
                  <StageFileThumb projectId={projectId} stageId={stageId} item={f} />
                  <div className="min-w-0 flex-1">
                    <p className="truncate font-medium text-[var(--navy-dark)]">{f.file_name}</p>
                    <p className="mt-0.5 text-[11px] text-[var(--muted)]">
                      {formatSize(f.size_bytes)}
                      {f.note && <span className="ml-2 text-[var(--ink-secondary)]">{f.note}</span>}
                    </p>
                  </div>
                  {onCite && (
                    <button
                      type="button"
                      onClick={() => onCite(`[[file:${f.id}|${f.file_name}]]`)}
                      className="rounded-[5px] border border-[var(--line-strong)] bg-white px-2 py-0.5 text-[11px] font-medium text-[var(--ink)] hover:bg-[var(--surface-hover)]"
                    >
                      引用
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={() => goArchives(f.id)}
                    className="rounded-[5px] px-2 py-0.5 text-[11px] font-medium text-[var(--primary-navy)] hover:bg-[var(--primary-soft)]"
                  >
                    查看
                  </button>
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </div>
  );
}
