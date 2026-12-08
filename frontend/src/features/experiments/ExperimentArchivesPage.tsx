import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { AlertTriangle, Copy, MessageSquare, Plus, Trash2 } from 'lucide-react';
import { useEffect, useState, type FormEvent } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { Bar, BarChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts';
import { ApiErrorFallback } from '@/components/common/ApiErrorFallback';
import { EmptyState } from '@/components/common/EmptyState';
import { StatusTag } from '@/components/common/StatusTag';
import { ExperimentMetricsTable } from '@/components/experiments/ExperimentMetricsTable';
import { Dialog, DialogContent, DialogTrigger } from '@/components/ui/Dialog';
import { useProjectId } from '@/hooks/useProjectId';
import {
  createExperiment,
  listExperiments,
  syncExperimentToMentor,
} from '@/services/api/experiments';
import {
  computeNextExperimentVersion,
  extractErrorMessage,
  invalidateM4Downstream,
  m4Routes,
} from '@/services/m4CrossModule';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';
import type { ExperimentItem, ExperimentMetric } from '@/types/domain';

interface MetricDraftRow {
  key: string;
  group_name: string;
  recall_at_10: string;
  rank_acc: string;
  latency_ms: string;
  remark_tag: string;
  is_ours: boolean;
}

function makeRowKey(): string {
  return `row-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 7)}`;
}

function createBlankMetricRow(
  group_name: string,
  remark_tag = '',
  is_ours = false,
): MetricDraftRow {
  return {
    key: makeRowKey(),
    group_name,
    recall_at_10: '',
    rank_acc: '',
    latency_ms: '',
    remark_tag,
    is_ours,
  };
}

function createBlankMetricRows(codePrefix = ''): MetricDraftRow[] {
  const labelPrefix = codePrefix.trim() ? `${codePrefix.trim()} ` : '';
  return [
    createBlankMetricRow(`${labelPrefix}基线对照`, '基线'),
    createBlankMetricRow(`${labelPrefix}改进方案`, '本方案', true),
  ];
}

type NewMetric = Omit<ExperimentMetric, 'id'>;

export function ExperimentArchivesPage() {
  const projectId = useProjectId();
  const { experimentId } = useParams<{ experimentId?: string }>();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);
  const openQuickQa = useUiStore((s) => s.openQuickQa);

  const [createOpen, setCreateOpen] = useState(false);
  const [expCode, setExpCode] = useState('');
  const [title, setTitle] = useState('');
  const [envParams, setEnvParams] = useState('');
  const [datasetVer, setDatasetVer] = useState('');
  const [summary, setSummary] = useState('');
  const [designAlert, setDesignAlert] = useState('');
  const [metricRows, setMetricRows] = useState<MetricDraftRow[]>(() => createBlankMetricRows());

  // 切换课题空间时强制关闭新建弹窗并清空草稿，杜绝跨课题数据残留
  useEffect(() => {
    setCreateOpen(false);
    setExpCode('');
    setTitle('');
    setEnvParams('');
    setDatasetVer('');
    setSummary('');
    setDesignAlert('');
    setMetricRows(createBlankMetricRows());
  }, [projectId]);

  const {
    data: experiments = [],
    isLoading,
    error,
    refetch,
  } = useQuery({
    queryKey: qk.experiments(projectId),
    queryFn: () => listExperiments(projectId),
  });

  const activeExp =
    experiments.find((e) => e.id === experimentId) || experiments[experiments.length - 1];

  const initFormForCurrentProject = (seedExp?: ExperimentItem) => {
    if (seedExp) {
      setExpCode(seedExp.exp_code);
      setTitle(`${seedExp.exp_code} · 单变量对照新批次`);
      setEnvParams(seedExp.env_params);
      setDatasetVer(seedExp.dataset_version);
      setSummary('');
      setDesignAlert('');
      setMetricRows(createBlankMetricRows(seedExp.exp_code));
    } else {
      setExpCode('');
      setTitle('');
      setEnvParams('');
      setDatasetVer('');
      setSummary('');
      setDesignAlert('');
      setMetricRows(createBlankMetricRows());
    }
  };

  const handleOpenChange = (nextOpen: boolean) => {
    if (nextOpen) {
      initFormForCurrentProject(activeExp ?? experiments[experiments.length - 1]);
    }
    setCreateOpen(nextOpen);
  };

  const trimmedCode = expCode.trim();
  const sameCodeExps = experiments.filter((e) => e.exp_code.trim() === trimmedCode);
  const latestSameCodeExp =
    sameCodeExps.length > 0 ? sameCodeExps[sameCodeExps.length - 1] : undefined;
  const previewNextVersion = computeNextExperimentVersion(
    sameCodeExps.map((e) => e.version_tag),
  );

  const handleCopyFromLatest = () => {
    if (!latestSameCodeExp) return;
    setEnvParams(latestSameCodeExp.env_params);
    setDatasetVer(latestSameCodeExp.dataset_version);
    setDesignAlert(latestSameCodeExp.design_alert ?? '');
    if (latestSameCodeExp.metrics.length > 0) {
      setMetricRows(
        latestSameCodeExp.metrics.map((m) => createBlankMetricRow(m.group_name, '', m.is_ours)),
      );
    }
    pushToast(
      `已复制 ${latestSameCodeExp.exp_code} ${latestSameCodeExp.version_tag} 的参数与分组，指标请重新填写`,
      'default',
    );
  };

  const updateRowField = <K extends keyof MetricDraftRow>(
    rowKey: string,
    field: K,
    val: MetricDraftRow[K],
  ) => {
    setMetricRows((prev) =>
      prev.map((row) => (row.key === rowKey ? { ...row, [field]: val } : row)),
    );
  };

  const addMetricRow = () => {
    setMetricRows((prev) => [
      ...prev,
      createBlankMetricRow(`对照组 ${prev.length + 1}`, '对照消融'),
    ]);
  };

  const removeMetricRow = (rowKey: string) => {
    setMetricRows((prev) => (prev.length <= 1 ? prev : prev.filter((r) => r.key !== rowKey)));
  };

  const createMut = useMutation({
    mutationFn: (metrics: NewMetric[]) => {
      return createExperiment(projectId, {
        exp_code: trimmedCode,
        title: title.trim(),
        env_params: envParams.trim(),
        dataset_version: datasetVer.trim(),
        summary: summary.trim(),
        design_alert: designAlert.trim() || undefined,
        metrics,
      });
    },
    onSuccess: (created) => {
      void invalidateM4Downstream(queryClient, projectId, ['experiments', 'overview', 'reports']);
      setCreateOpen(false);
      pushToast(
        `已新增实验版本 ${created.exp_code} ${created.version_tag}（历史版本保持只读）`,
        'success',
      );
      navigate(m4Routes.experiment(projectId, created.id));
    },
    onError: (err) => {
      pushToast(extractErrorMessage(err, '归档实验版本失败'), 'error');
    },
  });

  const syncMut = useMutation({
    mutationFn: (eid: string) => syncExperimentToMentor(projectId, eid),
    onSuccess: (exp) => {
      void invalidateM4Downstream(queryClient, projectId, ['experiments', 'mentor', 'reports']);
      pushToast(`${exp.exp_code} ${exp.version_tag} 已同步至导师端`, 'success');
    },
    onError: (err) => {
      pushToast(extractErrorMessage(err, '同步实验版本至导师端失败'), 'error');
    },
  });

  if (isLoading) {
    return <div className="py-8 text-[13px] text-[var(--muted)]">正在加载实验档案…</div>;
  }

  if (error) {
    return (
      <ApiErrorFallback
        error={error}
        fallbackMessage="加载实验档案失败"
        onRetry={() => void refetch()}
      />
    );
  }

  const groupedByCode = experiments.reduce<Record<string, typeof experiments>>((acc, item) => {
    const arr = acc[item.exp_code] ?? [];
    arr.push(item);
    acc[item.exp_code] = arr;
    return acc;
  }, {});

  const handleCreate = (e: FormEvent) => {
    e.preventDefault();
    if (!trimmedCode || !title.trim()) {
      pushToast('请填写实验编号与实验标题', 'warning');
      return;
    }
    const metrics: NewMetric[] = [];
    for (const [index, row] of metricRows.entries()) {
      const rawRecall = row.recall_at_10.trim();
      const rawRank = row.rank_acc.trim();
      const rawLatency = row.latency_ms.trim();
      const rawValues = [rawRecall, rawRank, rawLatency];
      // Rows that still contain only a group template aren't measurements.
      if (rawValues.every((value) => value === '')) continue;
      if (rawValues.some((value) => value === '')) {
        pushToast(`第 ${index + 1} 行请填写全部实测指标（召回率、排序准确率和耗时）`, 'warning');
        return;
      }
      const groupName = row.group_name.trim();
      if (!groupName) {
        pushToast(`请填写第 ${index + 1} 行的对照组名称`, 'warning');
        return;
      }
      const recall = Number(rawRecall);
      const rank = Number(rawRank);
      const latency = Number(rawLatency);
      if (
        ![recall, rank, latency].every(Number.isFinite) ||
        recall < 0 || recall > 100 || rank < 0 || rank > 100 || latency < 0
      ) {
        pushToast(`第 ${index + 1} 行的召回率和排序准确率须为 0–100，耗时须为非负数`, 'warning');
        return;
      }
      metrics.push({
        group_name: groupName,
        recall_at_10: recall,
        rank_acc: rank,
        latency_ms: latency,
        remark_tag: row.remark_tag.trim() || (row.is_ours ? '本方案' : '对照'),
        is_ours: row.is_ours,
      });
    }
    if (metrics.length === 0) {
      pushToast('请至少填写一组实测指标', 'warning');
      return;
    }
    createMut.mutate(metrics);
  };

  return (
    <div className="grid grid-cols-[270px_minmax(0,1fr)] items-start gap-4">
      <div className="rounded-[12px] border border-[var(--line)] bg-white px-4 py-3.5 shadow-[var(--shadow-sm)]">
        <div className="mb-2.5 text-[13.5px] font-bold text-[var(--navy-dark)]">实验批次与版本</div>
        <div className="space-y-2.5">
          {Object.entries(groupedByCode).map(([code, versions]) => (
            <div key={code} className="space-y-1.5">
              <div className="text-[11px] font-semibold text-[var(--muted)]">实验组 {code}</div>
              {versions.map((item) => {
                const selected = activeExp?.id === item.id;
                return (
                  <button
                    key={item.id}
                    type="button"
                    onClick={() => navigate(m4Routes.experiment(projectId, item.id))}
                    className={`block w-full rounded-[10px] border px-3 py-2.5 text-left ${
                      selected
                        ? 'border-[#93b4dc] bg-[#f8fbff]'
                        : 'border-[var(--line)] bg-[var(--surface-subtle)] hover:border-[#cbd5e1]'
                    }`}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <StatusTag tone={item.synced_to_mentor ? 'green' : 'blue'}>
                        {item.exp_code}
                      </StatusTag>
                      <span className="font-mono text-[11px] text-[var(--muted)]">
                        {item.version_tag}
                      </span>
                    </div>
                    <div className="mt-1.5 text-[12.5px] font-semibold text-[var(--navy-dark)]">
                      {item.title}
                    </div>
                    <div className="mt-1 flex items-center justify-between text-[11px] text-[var(--muted)]">
                      <span>{item.created_at}</span>
                      <span>{item.synced_to_mentor ? '已同步导师' : '仅本地档案'}</span>
                    </div>
                  </button>
                );
              })}
            </div>
          ))}

          <Dialog open={createOpen} onOpenChange={handleOpenChange}>
            <DialogTrigger asChild>
              <button
                type="button"
                className="flex w-full items-center justify-center gap-1 rounded-[7px] border border-dashed border-[var(--line-strong)] bg-white py-2 text-[12px] font-medium hover:bg-[var(--surface-hover)]"
              >
                <Plus className="h-3.5 w-3.5" />
                新增实验记录
              </button>
            </DialogTrigger>
            <DialogContent
              title="新增实验记录版本"
              description="同实验号新增批次将自动递增版本号，历史版本与其指标保持只读不可覆写"
              maxWidth="max-w-2xl"
            >
              <form
                onSubmit={handleCreate}
                className="max-h-[76vh] space-y-3 overflow-y-auto pr-1"
              >
                <div className="flex flex-wrap items-center justify-between gap-2 rounded-[8px] border border-[#c9dbf3] bg-[var(--primary-soft)] px-3 py-2 text-[12px] text-[var(--primary-navy)]">
                  <span>
                    {sameCodeExps.length > 0 ? (
                      <>
                        同编号已有 {sameCodeExps.length} 个版本，预计生成版本{' '}
                        <strong className="font-mono">
                          {trimmedCode} {previewNextVersion}
                        </strong>
                        （最终版本号以服务端归档结果为准，历史版本保持只读）
                      </>
                    ) : (
                      <>
                        新实验组编号，预计生成版本{' '}
                        <strong className="font-mono">{trimmedCode || '新实验组'} v1.0</strong>
                        （最终版本号以服务端归档结果为准）
                      </>
                    )}
                  </span>
                  {latestSameCodeExp && (
                    <button
                      type="button"
                      onClick={handleCopyFromLatest}
                      className="inline-flex items-center gap-1 rounded-[6px] border border-[#93b4dc] bg-white px-2.5 py-1 text-[11.5px] font-medium text-[var(--primary-navy)] hover:bg-[#f0f6ff]"
                    >
                      <Copy className="h-3 w-3" />
                      复制同编号最新版本参数与分组
                    </button>
                  )}
                </div>

                <div className="grid grid-cols-3 gap-2.5">
                  <div>
                    <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                      实验编号
                    </label>
                    <input
                      value={expCode}
                      onChange={(e) => setExpCode(e.target.value)}
                      placeholder="如 E01 / M01"
                      className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5 font-mono text-[12.5px]"
                    />
                  </div>
                  <div className="col-span-2">
                    <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                      实验标题
                    </label>
                    <input
                      value={title}
                      onChange={(e) => setTitle(e.target.value)}
                      placeholder="概括本批次单变量对照或消融主题"
                      className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5 text-[12.5px]"
                    />
                  </div>
                </div>

                <div className="grid grid-cols-2 gap-2.5">
                  <div>
                    <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                      运行环境参数
                    </label>
                    <input
                      value={envParams}
                      onChange={(e) => setEnvParams(e.target.value)}
                      placeholder="如：PyTorch 2.x · 单卡 GPU · 随机种子 42"
                      className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5 text-[12.5px]"
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                      评测数据集版本
                    </label>
                    <input
                      value={datasetVer}
                      onChange={(e) => setDatasetVer(e.target.value)}
                      placeholder="填写本课题使用的公开或自建评测集版本"
                      className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5 text-[12.5px]"
                    />
                  </div>
                </div>

                <div>
                  <div className="mb-1.5 flex items-center justify-between">
                    <label className="text-[12px] font-semibold text-[var(--ink-secondary)]">
                      对照组指标明细（支持多组基线与消融对比）
                    </label>
                    <button
                      type="button"
                      onClick={addMetricRow}
                      className="inline-flex items-center gap-1 rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[11.5px] font-medium text-[var(--navy-dark)] hover:bg-[var(--surface-hover)]"
                    >
                      <Plus className="h-3 w-3" />
                      添加对照组
                    </button>
                  </div>

                  <div className="space-y-2 rounded-[8px] border border-[var(--line)] bg-[var(--surface-subtle)] p-2.5">
                    {metricRows.map((row, index) => (
                      <div
                        key={row.key}
                        className="grid grid-cols-[minmax(0,1.5fr)_76px_76px_76px_96px_auto_auto] items-center gap-1.5 rounded-[7px] border border-[var(--line)] bg-white p-2 text-[12px]"
                      >
                        <input
                          value={row.group_name}
                          onChange={(e) => updateRowField(row.key, 'group_name', e.target.value)}
                          placeholder={`对照组 ${index + 1} 名称`}
                          aria-label={`第 ${index + 1} 行对照组名称`}
                          className="w-full rounded-[6px] border border-[var(--line-strong)] px-2 py-1 text-[12px]"
                        />
                        <input
                          value={row.recall_at_10}
                          onChange={(e) => updateRowField(row.key, 'recall_at_10', e.target.value)}
                          placeholder="召回%"
                          title="前10召回率 (%)"
                          aria-label={`第 ${index + 1} 行前10召回率 (%)`}
                          inputMode="decimal"
                          className="w-full rounded-[6px] border border-[var(--line-strong)] px-2 py-1 font-mono text-[12px]"
                        />
                        <input
                          value={row.rank_acc}
                          onChange={(e) => updateRowField(row.key, 'rank_acc', e.target.value)}
                          placeholder="排序%"
                          title="排序准确率 (%)"
                          aria-label={`第 ${index + 1} 行排序准确率 (%)`}
                          inputMode="decimal"
                          className="w-full rounded-[6px] border border-[var(--line-strong)] px-2 py-1 font-mono text-[12px]"
                        />
                        <input
                          value={row.latency_ms}
                          onChange={(e) => updateRowField(row.key, 'latency_ms', e.target.value)}
                          placeholder="耗时ms"
                          title="单次响应耗时 (ms)"
                          aria-label={`第 ${index + 1} 行单次响应耗时 (ms)`}
                          inputMode="decimal"
                          className="w-full rounded-[6px] border border-[var(--line-strong)] px-2 py-1 font-mono text-[12px]"
                        />
                        <input
                          value={row.remark_tag}
                          onChange={(e) => updateRowField(row.key, 'remark_tag', e.target.value)}
                          placeholder="标记(如基线)"
                          title="标记说明"
                          className="w-full rounded-[6px] border border-[var(--line-strong)] px-2 py-1 text-[12px]"
                        />
                        <label className="inline-flex cursor-pointer items-center gap-1 whitespace-nowrap px-1 text-[11.5px] text-[var(--ink-secondary)]">
                          <input
                            type="checkbox"
                            checked={row.is_ours}
                            onChange={(e) => updateRowField(row.key, 'is_ours', e.target.checked)}
                            className="rounded border-[var(--line-strong)]"
                          />
                          本方案
                        </label>
                        <button
                          type="button"
                          disabled={metricRows.length <= 1}
                          onClick={() => removeMetricRow(row.key)}
                          aria-label="删除对照行"
                          title="删除此行"
                          className="rounded-[5px] p-1 text-[var(--muted)] hover:bg-[#fff1f2] hover:text-[var(--crimson)] disabled:opacity-35"
                        >
                          <Trash2 className="h-3.5 w-3.5" />
                        </button>
                      </div>
                    ))}
                    <div className="flex justify-between px-1 text-[11px] text-[var(--muted)]">
                      <span>保存前请填全至少一组实测指标，未填写任何数值的行不会保存。</span>
                      <span>耗时 &gt; 200ms 自动触发高延迟红色提示</span>
                    </div>
                  </div>
                </div>

                <div>
                  <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                    结果小结
                  </label>
                  <textarea
                    rows={2}
                    value={summary}
                    onChange={(e) => setSummary(e.target.value)}
                    placeholder="简要归纳本批次对照实验的关键观察与指标变化…"
                    className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5 text-[12.5px]"
                  />
                </div>

                <div>
                  <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                    实验设计提醒（可选）
                  </label>
                  <input
                    value={designAlert}
                    onChange={(e) => setDesignAlert(e.target.value)}
                    placeholder="如：同时变动了两个超参，需在下一版本拆分为单变量消融"
                    className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5 text-[12.5px]"
                  />
                </div>

                <div className="flex justify-end gap-2 pt-2">
                  <button
                    type="button"
                    onClick={() => setCreateOpen(false)}
                    className="rounded-[7px] border border-[var(--line-strong)] bg-white px-3.5 py-1.5 text-[12.5px]"
                  >
                    取消
                  </button>
                  <button
                    type="submit"
                    disabled={createMut.isPending}
                    className="rounded-[7px] bg-[var(--primary-navy)] px-3.5 py-1.5 text-[12.5px] font-medium text-white hover:bg-[#163a69]"
                  >
                    {createMut.isPending ? '归档中…' : '保存新版本'}
                  </button>
                </div>
              </form>
            </DialogContent>
          </Dialog>
        </div>
      </div>

      {activeExp ? (
        <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
          <div className="mb-3.5 flex flex-wrap items-center justify-between gap-3">
            <div>
              <div className="flex items-center gap-2">
                <StatusTag tone="blue">任务 {activeExp.exp_code}</StatusTag>
                <StatusTag>{activeExp.version_tag}</StatusTag>
                {activeExp.synced_to_mentor ? (
                  <StatusTag tone="green">
                    已同步至导师端{activeExp.synced_at ? ` · ${activeExp.synced_at}` : ''}
                  </StatusTag>
                ) : (
                  <StatusTag tone="neutral">未同步导师</StatusTag>
                )}
              </div>
              <h2 className="mt-1.5 text-[16.5px] font-bold text-[var(--navy-dark)]">
                {activeExp.title}
              </h2>
            </div>

            <div className="flex items-center gap-2">
              {!activeExp.synced_to_mentor && (
                <button
                  type="button"
                  disabled={syncMut.isPending}
                  onClick={() => syncMut.mutate(activeExp.id)}
                  className="rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[12px] font-medium hover:bg-[var(--surface-hover)]"
                >
                  {syncMut.isPending ? '同步中…' : '同步此版本'}
                </button>
              )}
              <button
                type="button"
                onClick={() =>
                  openQuickQa({
                    experiment_id: activeExp.id,
                    experiment_label: `${activeExp.exp_code} ${activeExp.version_tag}`,
                    preset_query: `结合 ${activeExp.exp_code} ${activeExp.version_tag} 的对照指标与设计提醒，分析当前瓶颈与下一步消融实验建议`,
                  })
                }
                className="inline-flex items-center gap-1 rounded-[6px] border border-[#c9dbf3] bg-[var(--primary-soft)] px-2.5 py-1 text-[12px] font-medium text-[var(--primary-navy)] hover:bg-[#dce8f8]"
              >
                <MessageSquare className="h-3.5 w-3.5" />
                在问答中分析此结果
              </button>
            </div>
          </div>

          {activeExp.design_alert && (
            <div className="mb-3.5 flex items-start gap-2 rounded-[8px] border border-[#f3d19e] bg-[var(--amber-soft)] px-3.5 py-2.5 text-[12px] text-[var(--amber)]">
              <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
              <span>
                <strong>实验设计提醒：</strong>
                {activeExp.design_alert}
              </span>
            </div>
          )}

          <div className="mb-3.5 grid grid-cols-2 gap-3.5">
            <div className="env-box">
              <div className="text-[11px] text-[var(--muted)]">运行环境与参数</div>
              <div>{activeExp.env_params || '未标注运行环境'}</div>
            </div>
            <div className="env-box">
              <div className="text-[11px] text-[var(--muted)]">评测数据集版本</div>
              <div>{activeExp.dataset_version || '未标注评测数据集'}</div>
            </div>
          </div>

          <div className="mb-3.5">
            <ExperimentMetricsTable metrics={activeExp.metrics} />
          </div>

          {activeExp.metrics.length > 0 && (
            <div className="mb-3.5 h-[180px] rounded-[9px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3">
              <ResponsiveContainer width="100%" height="100%">
                <BarChart
                  data={activeExp.metrics.map((m) => ({
                    name: m.group_name.slice(0, 14),
                    召回率: m.recall_at_10,
                    耗时ms: m.latency_ms,
                  }))}
                  margin={{ top: 8, right: 16, left: -12, bottom: 0 }}
                >
                  <CartesianGrid strokeDasharray="3 3" stroke="#e2e8f0" />
                  <XAxis dataKey="name" tick={{ fontSize: 11, fill: '#4b5c70' }} />
                  <YAxis tick={{ fontSize: 11, fill: '#7a8b9e' }} />
                  <Tooltip />
                  <Bar dataKey="召回率" fill="#0f766e" radius={[4, 4, 0, 0]} />
                  <Bar dataKey="耗时ms" fill="#1e4b85" radius={[4, 4, 0, 0]} />
                </BarChart>
              </ResponsiveContainer>
            </div>
          )}

          <div className="rounded-[10px] border border-[var(--line)] bg-[var(--surface-subtle)] px-4 py-3 text-[12.5px]">
            <strong>结果小结：</strong>
            <span>{activeExp.summary || '暂无结果小结'}</span>
          </div>
        </div>
      ) : (
        <EmptyState
          title="暂无实验档案"
          description="点击左侧「新增实验记录」归档第一组对照数据。"
        />
      )}
    </div>
  );
}
