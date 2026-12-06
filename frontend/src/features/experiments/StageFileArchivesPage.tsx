import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowRight, BarChart3, FolderOpen, Paperclip, Trash2, Upload } from 'lucide-react';
import { useEffect, useRef, useState, type ChangeEvent, type DragEvent } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { ErrorState } from '@/components/common/ErrorState';
import { StatusTag, type TagTone } from '@/components/common/StatusTag';
import { ExperimentMetricsTable } from '@/components/experiments/ExperimentMetricsTable';
import { MetricsCompareChart } from '@/components/experiments/MetricsCompareChart';
import { ImagePreviewDialog } from '@/features/experiments/stageFiles/ImagePreviewDialog';
import { StageFileRow } from '@/features/experiments/stageFiles/StageFileRow';
import { useProjectId } from '@/hooks/useProjectId';
import { listExperiments } from '@/services/api/experiments';
import * as scheduleApi from '@/services/api/schedule';
import {
  deleteStageFile,
  downloadStageFile,
  getSchedule,
  listStageFiles,
  uploadStageFile,
} from '@/services/api/schedule';
import { extractErrorMessage, m4Routes } from '@/services/m4CrossModule';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';
import type { PlanStageItem, StageFileItem, TaskStatus } from '@/types/domain';

const ACCEPTED_EXTS = [
  '.doc',
  '.docx',
  '.pdf',
  '.png',
  '.jpg',
  '.jpeg',
  '.webp',
  '.svg',
  '.xls',
  '.xlsx',
  '.csv',
];
const MAX_BATCH_FILES = 10;
const MAX_BATCH_TOTAL_BYTES = 100 * 1024 * 1024;

const STAGE_TONE: Record<TaskStatus, TagTone> = {
  done: 'green',
  in_progress: 'blue',
  refining: 'red',
  pending: 'amber',
};

const STATUS_LABEL: Record<TaskStatus, string> = {
  done: '已完成',
  in_progress: '进行中',
  refining: '按导师意见细化',
  pending: '待开展',
};

function fileExt(name: string): string {
  const dot = name.lastIndexOf('.');
  return dot >= 0 ? name.slice(dot).toLowerCase() : '';
}

function saveBlob(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement('a');
  anchor.href = url;
  anchor.download = filename;
  document.body.appendChild(anchor);
  anchor.click();
  document.body.removeChild(anchor);
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

// stageTitle drops a repeated leading task code: seeded titles look like "E01 统一评测集与基线".
function stageTitle(stage: PlanStageItem): string {
  const code = stage.task_code.trim();
  const title = stage.title.trim();
  return code && title.startsWith(code) ? title.slice(code.length).trim() : title;
}

interface StageFileCardStage extends PlanStageItem {
  stageTitle: string;
}

function StageFileCard({ projectId, stage }: { projectId: string; stage: StageFileCardStage }) {
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const pushToast = useUiStore((s) => s.pushToast);
  const inputRef = useRef<HTMLInputElement>(null);
  const [selectedFiles, setSelectedFiles] = useState<File[]>([]);
  const [note, setNote] = useState('');
  const [confirmDeleteId, setConfirmDeleteId] = useState<string | null>(null);
  const [versionId, setVersionId] = useState<string | null>(null);
  const [preview, setPreview] = useState<StageFileItem | null>(null);

  const filesKey = qk.stageFiles(projectId, stage.id);
  const { data: files = [], error: filesError, refetch } = useQuery({
    queryKey: filesKey,
    queryFn: () => listStageFiles(projectId, stage.id),
  });

  // 指标表与柱状图来自实验编号与该阶段任务编号相同的实验版本，默认展示最新版本。
  const { data: experiments = [] } = useQuery({
    queryKey: qk.experiments(projectId),
    queryFn: () => listExperiments(projectId),
  });
  const stageExps = experiments.filter((e) => e.exp_code.trim() === stage.task_code.trim());
  const activeExp = stageExps.find((e) => e.id === versionId) ?? stageExps[stageExps.length - 1];

  const uploadMut = useMutation({
    mutationFn: async () => {
      if (selectedFiles.length === 0) throw new Error('请先选择要归档的成果文件');
      if (selectedFiles.length === 1) {
        const created = await uploadStageFile(projectId, stage.id, selectedFiles[0]!, note);
        return [created];
      }
      if (typeof scheduleApi.uploadStageFilesBatch === 'function') {
        const batchRes = await scheduleApi.uploadStageFilesBatch(
          projectId,
          stage.id,
          selectedFiles,
          note,
        );
        return batchRes.files;
      }
      const createdList: StageFileItem[] = [];
      for (const f of selectedFiles) {
        const created = await uploadStageFile(projectId, stage.id, f, note);
        createdList.push(created);
      }
      return createdList;
    },
    onSuccess: (createdList) => {
      void queryClient.invalidateQueries({ queryKey: filesKey });
      setSelectedFiles([]);
      setNote('');
      if (inputRef.current) inputRef.current.value = '';
      if (createdList.length === 1 && createdList[0]) {
        pushToast(`已将「${createdList[0].file_name}」归档到 ${stage.task_code}`, 'success');
      } else {
        pushToast(`已批量归档 ${createdList.length} 份成果文件到 ${stage.task_code}`, 'success');
      }
    },
    onError: (err) => {
      pushToast(extractErrorMessage(err, '提交成果失败'), 'error');
    },
  });

  const deleteMut = useMutation({
    mutationFn: (fileId: string) => deleteStageFile(projectId, stage.id, fileId),
    onSuccess: (_result, fileId) => {
      const removed = files.find((f) => f.id === fileId)?.file_name ?? '文件';
      setConfirmDeleteId(null);
      void queryClient.invalidateQueries({ queryKey: filesKey });
      pushToast(`已删除「${removed}」`, 'default');
    },
    onError: (err) => {
      setConfirmDeleteId(null);
      pushToast(extractErrorMessage(err, '删除成果文件失败'), 'error');
    },
  });

  const appendFiles = (incoming: FileList | File[] | null, clearInput?: HTMLInputElement | null) => {
    const list = incoming ? Array.from(incoming) : [];
    if (clearInput) clearInput.value = '';
    if (list.length === 0) return;

    const invalidFmt = list.find((f) => !ACCEPTED_EXTS.includes(fileExt(f.name)));
    if (invalidFmt) {
      pushToast('仅支持 Word、PDF、图片、Excel、CSV 格式的文件', 'warning');
      return;
    }

    const merged = [...selectedFiles];
    for (const candidate of list) {
      if (!merged.some((prev) => prev.name === candidate.name && prev.size === candidate.size)) {
        merged.push(candidate);
      }
    }

    if (merged.length > MAX_BATCH_FILES) {
      pushToast(`单次最多批量导入 ${MAX_BATCH_FILES} 个文件（当前共选 ${merged.length} 个）`, 'warning');
      return;
    }

    const totalBytes = merged.reduce((acc, f) => acc + f.size, 0);
    if (totalBytes > MAX_BATCH_TOTAL_BYTES) {
      pushToast(
        `单次导入总大小不能超过 100MB（当前合计 ${(totalBytes / (1024 * 1024)).toFixed(1)}MB），请分批导入`,
        'warning',
      );
      return;
    }
    setSelectedFiles(merged);
  };

  const handlePick = (e: ChangeEvent<HTMLInputElement>) => {
    appendFiles(e.target.files, e.target);
  };

  const handleDrop = (e: DragEvent<HTMLDivElement>) => {
    e.preventDefault();
    if (busy) return;
    appendFiles(e.dataTransfer.files);
  };

  const removeSelectedAt = (index: number) => {
    setSelectedFiles((prev) => prev.filter((_, i) => i !== index));
  };

  const handleDownload = async (item: StageFileItem) => {
    try {
      saveBlob(await downloadStageFile(projectId, stage.id, item.id), item.file_name);
    } catch (err) {
      pushToast(extractErrorMessage(err, '下载成果文件失败'), 'error');
    }
  };

  const tone = STAGE_TONE[stage.status];
  const busy = uploadMut.isPending || deleteMut.isPending;

  return (
    <section
      aria-label={`${stage.task_code} 阶段文件归档`}
      className="rounded-[10px] border border-[var(--line)] bg-white px-4 py-3.5 shadow-[var(--shadow-sm)]"
    >
      <div className="flex flex-wrap items-center gap-2">
        <StatusTag tone={tone}>
          {stage.task_code} · {stage.week_range}
        </StatusTag>
        <StatusTag tone={tone}>{STATUS_LABEL[stage.status]}</StatusTag>
      </div>
      <h3 className="mt-2 text-[14px] font-bold leading-snug text-[var(--navy-dark)]">
        {stage.task_code} · {stage.stageTitle}
      </h3>
      <p className="mt-1.5 text-[12px] text-[var(--ink-secondary)]">
        <span className="text-[var(--muted)]">预期排期交付：</span>
        {stage.deliverable || '暂未填写预期交付物'}
        {stage.progress_note && (
          <span className="ml-2 text-[var(--muted)]">进度备注：{stage.progress_note}</span>
        )}
      </p>

      <div
        onDragOver={(e) => e.preventDefault()}
        onDrop={handleDrop}
        className="mt-3 rounded-[8px] border border-[var(--line)] bg-[var(--surface-subtle)] px-3.5 py-3"
      >
        <div className="flex flex-wrap items-center justify-between gap-2 text-[12.5px] font-semibold text-[var(--navy-dark)]">
          <div className="flex items-center gap-1.5">
            <Paperclip className="h-3.5 w-3.5 text-[var(--muted)]" />
            <span>阶段实验成果与结果文件（{files.length} 份）</span>
          </div>
          {selectedFiles.length > 0 && (
            <div className="flex items-center gap-2 text-[11.5px] font-normal text-[var(--ink-secondary)]">
              <span>
                已选 <strong>{selectedFiles.length}</strong> / {MAX_BATCH_FILES} 个 · 合计{' '}
                {(selectedFiles.reduce((a, f) => a + f.size, 0) / (1024 * 1024)).toFixed(2)} / 100 MB
              </span>
              <button
                type="button"
                disabled={busy}
                onClick={() => {
                  setSelectedFiles([]);
                  if (inputRef.current) inputRef.current.value = '';
                }}
                className="text-[var(--crimson)] hover:underline disabled:opacity-50"
              >
                清空已选
              </button>
            </div>
          )}
        </div>

        <div className="mt-2.5 flex flex-wrap items-center gap-2">
          <label className="inline-flex cursor-pointer items-center rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1.5 text-[12px] font-medium text-[var(--ink)] hover:bg-[var(--surface-hover)]">
            <input
              ref={inputRef}
              type="file"
              multiple
              accept={ACCEPTED_EXTS.join(',')}
              aria-label={`为 ${stage.task_code} 选择成果文件`}
              onChange={handlePick}
              className="sr-only"
            />
            {selectedFiles.length > 0 ? '继续添加文件' : '选择文件（可批量）'}
          </label>
          {selectedFiles.length === 0 && (
            <span className="text-[12px] text-[var(--muted)]">未选择任何文件</span>
          )}
          <input
            value={note}
            onChange={(e) => setNote(e.target.value)}
            placeholder="补充成果说明（选填，不限字数，显式上传导师端后可见）…"
            aria-label={`${stage.task_code} 成果说明`}
            className="min-w-[180px] flex-1 rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1.5 text-[12px]"
          />
          <button
            type="button"
            disabled={selectedFiles.length === 0 || busy}
            onClick={() => uploadMut.mutate()}
            className="inline-flex items-center gap-1 rounded-[6px] bg-[var(--teal)] px-3 py-1.5 text-[12px] font-medium text-white hover:brightness-95 disabled:cursor-not-allowed disabled:opacity-50"
          >
            <Upload className="h-3.5 w-3.5" />
            {uploadMut.isPending
              ? '提交中…'
              : selectedFiles.length > 1
                ? `批量提交（${selectedFiles.length}）`
                : '提交成果'}
          </button>
        </div>

        {selectedFiles.length > 0 && (
          <div className="mt-2 max-h-[160px] space-y-1 overflow-y-auto rounded-[7px] border border-[var(--line)] bg-white p-2 text-[12px]">
            {selectedFiles.map((f, idx) => (
              <div
                key={`${f.name}-${f.size}-${idx}`}
                className="flex items-center justify-between gap-2 rounded-[5px] bg-[var(--surface-subtle)] px-2.5 py-1"
              >
                <span className="min-w-0 flex-1 break-all font-medium text-[var(--ink)]">
                  {f.name}
                </span>
                <span className="shrink-0 font-mono text-[11px] text-[var(--muted)]">
                  {f.size >= 1024 * 1024
                    ? `${(f.size / (1024 * 1024)).toFixed(2)} MB`
                    : `${Math.max(0.1, f.size / 1024).toFixed(1)} KB`}
                </span>
                <button
                  type="button"
                  disabled={busy}
                  aria-label={`移除待上传文件 ${f.name}`}
                  onClick={() => removeSelectedAt(idx)}
                  className="shrink-0 rounded p-1 text-[var(--muted)] hover:bg-[#fff1f2] hover:text-[var(--crimson)]"
                >
                  <Trash2 className="h-3.5 w-3.5" />
                </button>
              </div>
            ))}
          </div>
        )}

        <p className="mt-2 text-[11px] text-[var(--muted)]">
          支持批量导入（点击选择累加或直接拖拽至此）：支持 Word (.doc/.docx)、PDF (.pdf)、图片 (.png/.jpg/.webp/.svg)、Excel (.xls/.xlsx/.csv)
          格式；单次最多 10 个文件、总大小不超过 100MB，文件名与成果说明无字符长度限制（归档后默认学生私有，需显式选择上传至导师端）
        </p>

        {filesError ? (
          <div className="mt-2.5 text-[12px] text-[var(--crimson)]">
            成果文件列表加载失败
            <button
              type="button"
              onClick={() => void refetch()}
              className="ml-2 underline underline-offset-2"
            >
              重试
            </button>
          </div>
        ) : (
          files.length > 0 && (
          <ul className="mt-2.5 divide-y divide-[var(--line)] rounded-[6px] border border-[var(--line)] bg-white">
            {files.map((item) => (
              <StageFileRow
                key={item.id}
                projectId={projectId}
                stageId={stage.id}
                item={item}
                busy={busy}
                confirming={confirmDeleteId === item.id}
                onDownload={() => void handleDownload(item)}
                onOpen={() => setPreview(item)}
                onAskDelete={() => setConfirmDeleteId(item.id)}
                onConfirmDelete={() => deleteMut.mutate(item.id)}
                onCancelDelete={() => setConfirmDeleteId(null)}
              />
            ))}
          </ul>
        )
        )}
      </div>

      <ImagePreviewDialog
        projectId={projectId}
        stageId={stage.id}
        item={preview}
        onClose={() => setPreview(null)}
        onDownload={(item) => void handleDownload(item)}
      />

      {activeExp && (
        <div className="mt-3" aria-label={`${stage.task_code} 实验指标`}>
          <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-1.5 text-[12.5px] font-semibold text-[var(--navy-dark)]">
              <BarChart3 className="h-3.5 w-3.5 text-[var(--muted)]" />
              实验指标对照
              <StatusTag tone="blue">
                {activeExp.exp_code} {activeExp.version_tag}
              </StatusTag>
            </div>
            <div className="flex items-center gap-1.5">
              {stageExps.length > 1 &&
                stageExps.map((v) => (
                  <button
                    key={v.id}
                    type="button"
                    onClick={() => setVersionId(v.id)}
                    aria-pressed={v.id === activeExp.id}
                    className={`rounded-[5px] border px-2 py-0.5 font-mono text-[11.5px] ${
                      v.id === activeExp.id
                        ? 'border-[#93b4dc] bg-[#f8fbff] text-[var(--primary-navy)]'
                        : 'border-[var(--line)] text-[var(--ink-secondary)] hover:bg-[var(--surface-hover)]'
                    }`}
                  >
                    {v.version_tag}
                  </button>
                ))}
              <button
                type="button"
                onClick={() => navigate(m4Routes.experiment(projectId, activeExp.id))}
                className="rounded-[5px] border border-[var(--line-strong)] bg-white px-2 py-0.5 text-[11.5px] font-medium text-[var(--ink)] hover:bg-[var(--surface-hover)]"
              >
                实验明细
              </button>
            </div>
          </div>
          <ExperimentMetricsTable metrics={activeExp.metrics} />
          {activeExp.metrics.length > 0 && (
            <div className="mt-2">
              <MetricsCompareChart metrics={activeExp.metrics} />
            </div>
          )}
        </div>
      )}
    </section>
  );
}

export function StageFileArchivesPage() {
  const projectId = useProjectId();
  const navigate = useNavigate();

  const {
    data: schedule,
    isLoading,
    error,
    refetch,
  } = useQuery({
    queryKey: qk.schedule(projectId),
    queryFn: () => getSchedule(projectId),
  });

  // 从阶段报告的引用跳转过来时（地址带 #文件ID），滚动到对应文件所在行
  useEffect(() => {
    const fileId = window.location.hash.slice(1);
    if (!fileId) return;
    let tries = 0;
    const timer = window.setInterval(() => {
      tries += 1;
      const target = document.getElementById(`stage-file-${fileId}`);
      if (target) {
        target.scrollIntoView({ block: 'center', behavior: 'smooth' });
        window.clearInterval(timer);
      } else if (tries > 24) {
        window.clearInterval(timer);
      }
    }, 250);
    return () => window.clearInterval(timer);
  }, [schedule]);

  if (isLoading) {
    return <div className="py-8 text-[13px] text-[var(--muted)]">正在读取进度排期…</div>;
  }

  if (error || !schedule) {
    return (
      <ErrorState
        message={extractErrorMessage(error, '读取进度排期失败，无法生成阶段文件归档板块')}
        onRetry={() => void refetch()}
      />
    );
  }

  const goSchedule = () => navigate(`/student/${projectId}/experiments/schedule`);

  return (
    <div className="rounded-[12px] border border-[var(--line)] bg-[var(--surface-subtle)] p-4 shadow-[var(--shadow-sm)]">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <FolderOpen className="h-5 w-5 text-[var(--primary-navy)]" />
          <h2 className="text-[15px] font-bold text-[var(--navy-dark)]">
            按进度排期自动生成的阶段文件归档板块
          </h2>
          <StatusTag tone="neutral">
            读取排期 {schedule.current_version || '未定版'} · 自动生成 {schedule.stages.length}{' '}
            个阶段文件归档板块
          </StatusTag>
          <StatusTag tone="blue">支持 Word / PDF / 图片 / Excel</StatusTag>
        </div>
        <div className="flex flex-wrap gap-2">
          <Link
            to={`${m4Routes.experiment(projectId)}/records`}
            className="inline-flex items-center gap-1 rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12.5px] font-medium text-[var(--ink)] hover:bg-[var(--surface-hover)]"
          >
            管理实验记录
          </Link>
          <button
            type="button"
            onClick={goSchedule}
            className="inline-flex items-center gap-1 rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12.5px] font-medium text-[var(--ink)] hover:bg-[var(--surface-hover)]"
          >
            前往进度排期调整阶段
            <ArrowRight className="h-3.5 w-3.5" />
          </button>
        </div>
      </div>
      <p className="mt-2 text-[12.5px] text-[var(--ink-secondary)]">
        按时读取「进度排期」中的全部阶段任务，每新增或调整一个排期阶段，即在此处自动生成对应的文件归档板块。可按阶段上传
        Word、PDF、图片、Excel 等实验材料，文件随排期一并保存。
      </p>

      {schedule.stages.length === 0 ? (
        <div className="mt-4">
          <div className="rounded-[10px] border border-dashed border-[var(--line-strong)] bg-white px-5 py-8 text-center">
            <div className="text-[13.5px] font-semibold text-[var(--navy-dark)]">
              进度排期中还没有阶段任务
            </div>
            <p className="mt-1 text-[12.5px] text-[var(--muted)]">
              先在进度排期中确认阶段，这里会自动生成对应的文件归档板块。
            </p>
            <button
              type="button"
              onClick={goSchedule}
              className="mt-3 rounded-[7px] bg-[var(--primary-navy)] px-3.5 py-1.5 text-[12.5px] font-medium text-white hover:bg-[#163a69]"
            >
              前往进度排期
            </button>
          </div>
        </div>
      ) : (
        <div className="mt-4 grid items-start gap-4 2xl:grid-cols-2">
          {schedule.stages.map((stage) => (
            <StageFileCard
              key={stage.id}
              projectId={projectId}
              stage={{ ...stage, stageTitle: stageTitle(stage) }}
            />
          ))}
        </div>
      )}
    </div>
  );
}
