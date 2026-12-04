import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { AlertTriangle, FolderOpen, Plus } from 'lucide-react';
import { useState, type FormEvent } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { Bar, BarChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts';
import { EmptyState } from '@/components/common/EmptyState';
import { ErrorState } from '@/components/common/ErrorState';
import { MetricBar } from '@/components/common/MetricBar';
import { StageDeliverablesBox } from '@/components/common/StageDeliverablesBox';
import { StatusTag } from '@/components/common/StatusTag';
import { Dialog, DialogContent, DialogTrigger } from '@/components/ui/Dialog';
import { useProjectId } from '@/hooks/useProjectId';
import { createExperiment, listExperiments, syncExperimentToMentor } from '@/services/api/experiments';
import { inspectArchiveMaterials } from '@/services/api/schedule';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';

export function ExperimentArchivesPage() {
  const projectId = useProjectId();
  const { experimentId } = useParams<{ experimentId?: string }>();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);

  const [createOpen, setCreateOpen] = useState(false);
  const [expCode, setExpCode] = useState('E02');
  const [title, setTitle] = useState('E02 · 仅查询重写单变量对照');
  const [envParams, setEnvParams] = useState('单卡 RTX 4090 · 半精度 · 种子 42');
  const [datasetVer, setDatasetVer] = useState('中文检索评测集 v1.2');
  const [summary, setSummary] = useState('固定候选 20 条，仅启用查询重写后复杂题召回提升至 83.4%，耗时 55ms。');
  const [recallInput, setRecallInput] = useState('83.4');
  const [latencyInput, setLatencyInput] = useState('55');

  const {
    data: experiments = [],
    isLoading,
    error,
    refetch,
  } = useQuery({
    queryKey: qk.experiments(projectId),
    queryFn: () => listExperiments(projectId),
  });

  const {
    data: scheduleArchiveSlots,
    isLoading: scheduleLoading,
    isError: scheduleError,
    refetch: refetchSchedule,
  } = useQuery({
    queryKey: qk.scheduleArchiveMaterials(projectId),
    queryFn: () => inspectArchiveMaterials(projectId),
    refetchOnMount: 'always',
  });

  const activeExp =
    experiments.find((e) => e.id === experimentId) ||
    experiments.find((e) => e.exp_code === 'E02') ||
    experiments[experiments.length - 1];

  const createMut = useMutation({
    mutationFn: () =>
      createExperiment(projectId, {
        exp_code: expCode,
        title,
        env_params: envParams,
        dataset_version: datasetVer,
        summary,
        metrics: [
          {
            group_name: `${expCode} 基线对照`,
            recall_at_10: 78.4,
            rank_acc: 67.9,
            latency_ms: 31,
            remark_tag: '基线',
            is_ours: false,
          },
          {
            group_name: title,
            recall_at_10: Number(recallInput) || 83.4,
            rank_acc: 74.2,
            latency_ms: Number(latencyInput) || 55,
            remark_tag: '新增版本',
            is_ours: true,
          },
        ],
      }),
    onSuccess: (created) => {
      void queryClient.invalidateQueries({ queryKey: qk.experiments(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.scheduleArchiveMaterials(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      setCreateOpen(false);
      pushToast(`已新增实验版本 ${created.exp_code} ${created.version_tag}（历史版本保持只读）`, 'success');
      navigate(`/student/${projectId}/experiments/archives/${created.id}`);
    },
    onError: (err) => pushToast(err instanceof Error ? err.message : '创建实验批次失败', 'error'),
  });

  const syncMut = useMutation({
    mutationFn: (eid: string) => syncExperimentToMentor(projectId, eid),
    onSuccess: (exp) => {
      void queryClient.invalidateQueries({ queryKey: qk.experiments(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.mentorInspect(projectId) });
      pushToast(`${exp.exp_code} ${exp.version_tag} 已同步至导师端`, 'success');
    },
  });

  if (isLoading) {
    return <div className="py-8 text-[13px] text-[var(--muted)]">正在加载实验档案…</div>;
  }

  if (error) {
    const action = classifyApiError(error);
    return (
      <ErrorState
        message={action.kind === 'error_state' ? action.message : '加载实验档案失败'}
        traceId={action.kind === 'error_state' ? action.traceId : undefined}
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
    createMut.mutate();
  };

  const autoScheduleSections = scheduleArchiveSlots?.stages ?? [];

  return (
    <div className="space-y-4">
      {/* Auto-generated File Sections Bound to Current Schedule Stages */}
      <div
        role="region"
        aria-label="排期自动生成的实验档案文件板块"
        className="rounded-[12px] border border-[var(--line)] bg-white p-5 shadow-[var(--shadow-sm)]"
      >
        <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
          <div>
            <div className="flex flex-wrap items-center gap-2">
              <FolderOpen className="h-4 w-4 text-[var(--primary-navy)]" />
              <h2 className="text-[14.5px] font-bold text-[var(--navy-dark)]">
                按进度排期自动生成的阶段文件归档板块
              </h2>
              {scheduleArchiveSlots && (
                <StatusTag tone="blue">
                  读取排期 {scheduleArchiveSlots.schedule_version} · 自动生成{' '}
                  {autoScheduleSections.length} 个阶段文件板块
                </StatusTag>
              )}
              <StatusTag tone="teal">支持 Word / PDF / 图片 / Excel</StatusTag>
            </div>
            <p className="mt-1 text-[12px] text-[var(--muted)]">
              保存排期后，这里会按阶段显示任务、周期和预期交付物。请在对应阶段提交实验成果文件。
            </p>
          </div>
          <button
            type="button"
            onClick={() => navigate(`/student/${projectId}/experiments/schedule`)}
            className="rounded-[6px] border border-[#c9dbf3] bg-[#f8fbff] px-3 py-1 text-[12px] font-medium text-[var(--primary-navy)] hover:bg-[#e8f1fd]"
          >
            前往进度排期调整阶段
          </button>
        </div>

        {scheduleLoading ? (
          <p className="py-3 text-[12px] text-[var(--muted)]">正在读取排期阶段…</p>
        ) : scheduleError && !scheduleArchiveSlots ? (
          <ErrorState message="读取排期阶段失败" onRetry={() => void refetchSchedule()} />
        ) : autoScheduleSections.length === 0 ? (
          <div className="rounded-[9px] border border-dashed border-[var(--line-strong)] bg-[var(--surface-subtle)] px-4 py-6 text-center text-[12.5px] text-[var(--muted)]">
            当前暂无排期阶段，在科研规划或进度排期页新增阶段后将自动生成对应文件归档板块。
          </div>
        ) : (
          <div className="grid grid-cols-2 gap-3.5">
            {autoScheduleSections.map((slot) => (
              <div
                key={slot.section_id || slot.stage_id}
                aria-label={`${slot.task_code} 档案文件板块`}
                className="rounded-[10px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3.5"
              >
                <div className="mb-2 flex items-center justify-between gap-2">
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <StatusTag
                        tone={
                          slot.status === 'done'
                            ? 'green'
                            : slot.status === 'in_progress'
                              ? 'blue'
                              : slot.status === 'refining'
                                ? 'amber'
                                : 'neutral'
                        }
                      >
                        {slot.task_code} · {slot.week_range}
                      </StatusTag>
                      <span className="truncate text-[13px] font-bold text-[var(--navy-dark)]">
                        {slot.section_title || `${slot.task_code} · ${slot.title}`}
                      </span>
                    </div>
                    {slot.expected_deliverable && (
                      <div className="mt-1 truncate text-[11.5px] text-[var(--ink-secondary)]">
                        预期排期交付：{slot.expected_deliverable}
                      </div>
                    )}
                  </div>
                </div>
                <StageDeliverablesBox
                  projectId={projectId}
                  stageId={slot.stage_id}
                  taskCode={slot.task_code}
                  deliverables={slot.deliverables}
                  mode="student"
                  compact
                />
              </div>
            ))}
          </div>
        )}
      </div>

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
                    onClick={() => navigate(`/student/${projectId}/experiments/archives/${item.id}`)}
                    className={`block w-full rounded-[10px] border px-3 py-2.5 text-left ${
                      selected
                        ? 'border-[#93b4dc] bg-[#f8fbff]'
                        : 'border-[var(--line)] bg-[var(--surface-subtle)] hover:border-[#cbd5e1]'
                    }`}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <StatusTag tone={item.exp_code === 'E02' ? 'blue' : 'green'}>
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

          <Dialog open={createOpen} onOpenChange={setCreateOpen}>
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
              description="同实验号新增批次将自动递增版本号，历史版本与其指标保持只读"
            >
              <form onSubmit={handleCreate} className="space-y-3">
                <div className="grid grid-cols-3 gap-2.5">
                  <div>
                    <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                      实验编号
                    </label>
                    <input
                      value={expCode}
                      onChange={(e) => setExpCode(e.target.value)}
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
                      className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5 text-[12.5px]"
                    />
                  </div>
                </div>
                <div>
                  <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                    运行环境参数
                  </label>
                  <input
                    value={envParams}
                    onChange={(e) => setEnvParams(e.target.value)}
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
                    className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5 text-[12.5px]"
                  />
                </div>
                <div className="grid grid-cols-2 gap-2.5">
                  <div>
                    <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                      前10召回率 (%)
                    </label>
                    <input
                      value={recallInput}
                      onChange={(e) => setRecallInput(e.target.value)}
                      className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5 font-mono text-[12.5px]"
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]">
                      单次响应耗时 (ms)
                    </label>
                    <input
                      value={latencyInput}
                      onChange={(e) => setLatencyInput(e.target.value)}
                      className="w-full rounded-[7px] border border-[var(--line-strong)] px-2.5 py-1.5 font-mono text-[12.5px]"
                    />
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
                    className="rounded-[7px] bg-[var(--primary-navy)] px-3.5 py-1.5 text-[12.5px] font-medium text-white"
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
                  <StatusTag tone="green">已同步至导师端 · {activeExp.synced_at}</StatusTag>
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
                  同步此版本
                </button>
              )}
              <button
                type="button"
                onClick={() => navigate(`/student/${projectId}/qa`)}
                className="rounded-[6px] border border-[#c9dbf3] bg-[var(--primary-soft)] px-2.5 py-1 text-[12px] font-medium text-[var(--primary-navy)] hover:bg-[#dce8f8]"
              >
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
              <div>{activeExp.env_params}</div>
            </div>
            <div className="env-box">
              <div className="text-[11px] text-[var(--muted)]">评测数据集版本</div>
              <div>{activeExp.dataset_version}</div>
            </div>
          </div>

          <div className="mb-3.5 overflow-x-auto rounded-[9px] border border-[var(--line)]">
            <table className="w-full border-collapse text-left text-[12.5px]">
              <thead>
                <tr className="border-b border-[var(--line)] bg-[#f7f9fc] text-[11.5px] font-semibold text-[var(--muted)]">
                  <th className="px-3.5 py-2.5">对照组设置</th>
                  <th className="w-[210px] px-3.5 py-2.5">前10召回率</th>
                  <th className="px-3.5 py-2.5">排序准确率</th>
                  <th className="w-[190px] px-3.5 py-2.5">单次响应耗时</th>
                  <th className="px-3.5 py-2.5">标记</th>
                </tr>
              </thead>
              <tbody>
                {activeExp.metrics.map((m) => (
                  <tr
                    key={m.id}
                    className={`border-b border-[#eef2f6] last:border-b-0 ${
                      m.is_ours ? 'bg-[#f4fbf8] font-semibold' : 'hover:bg-[#fafcfe]'
                    }`}
                  >
                    <td className="px-3.5 py-2.5">{m.group_name}</td>
                    <td className="px-3.5 py-2.5">
                      <MetricBar value={m.recall_at_10} max={100} label={`${m.recall_at_10}%`} tone="teal" />
                    </td>
                    <td className="tabular-nums px-3.5 py-2.5">{m.rank_acc}%</td>
                    <td className="px-3.5 py-2.5">
                      <MetricBar
                        value={m.latency_ms}
                        max={400}
                        label={`${m.latency_ms}ms`}
                        isLatencyOverThreshold={m.latency_ms > 200}
                      />
                    </td>
                    <td className="px-3.5 py-2.5">
                      <StatusTag
                        tone={
                          m.latency_ms > 200
                            ? 'red'
                            : m.is_ours
                              ? 'green'
                              : m.remark_tag.includes('掉点')
                                ? 'amber'
                                : 'neutral'
                        }
                      >
                        {m.remark_tag}
                      </StatusTag>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>

          <div className="mb-3.5 h-[180px] rounded-[9px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3">
            <ResponsiveContainer width="100%" height="100%">
              <BarChart
                data={activeExp.metrics.map((m) => ({
                  name: m.group_name.slice(0, 12),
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

          <div className="rounded-[10px] border border-[var(--line)] bg-[var(--surface-subtle)] px-4 py-3 text-[12.5px]">
            <strong>结果小结：</strong>
            <span>{activeExp.summary}</span>
          </div>
        </div>
      ) : (
        <EmptyState title="暂无实验档案" description="点击左侧「新增实验记录」归档第一组对照数据。" />
      )}
      </div>
    </div>
  );
}
