import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { AlertCircle, ArrowRight, Pencil, Plus, Save, Trash2, X } from 'lucide-react';
import { useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { ErrorState } from '@/components/common/ErrorState';
import { NotImplemented } from '@/components/common/NotImplemented';
import { StatusTag } from '@/components/common/StatusTag';
import { useProjectId } from '@/hooks/useProjectId';
import { getPlanningConfig, updatePlanningConfig } from '@/services/api/planning';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';
import type { MentorMode, PlanningConfig } from '@/types/domain';

const MODES: Array<{ key: MentorMode; title: string; desc: string }> = [
  { key: 'fixed', title: '已指定课题', desc: '老师已给定明确题目，直接拆解实现方法与研究意义' },
  { key: 'multiple', title: '提供多个候选', desc: '在老师给定的备选题目中结合文献与资源比选' },
  { key: 'scoped', title: '限定研究方向', desc: '在老师划定的领域边界内结合文献推荐研究方向' },
  { key: 'open', title: '允许自主选题', desc: '综合课题文献、关键词与研究笔记自主探索评分' },
];

function getMentorDetailMeta(mode: MentorMode): {
  label: string;
  placeholder: string;
  required: boolean;
  helper: string;
} {
  switch (mode) {
    case 'fixed':
      return {
        label: '老师指定的课题名称与具体要求（必填）',
        placeholder:
          '请完整填写老师指定的课题题目、技术要求或验收指标（若尚未填写请补全，后续无需多候选风险比选，AI 将直接分析实现方法与研究意义）…',
        required: true,
        helper: '固定课题模式下，AI 将直接围绕此处填写的指定课题给出分步实现方法与研究意义分析。',
      };
    case 'scoped':
      return {
        label: '老师划定的研究方向范围与边界（建议填写）',
        placeholder:
          '请填写老师划定的研究范围、限定场景或不允许偏离的技术边界（可随时补充完善，AI 推荐方向将严格收敛在此范围内）…',
        required: true,
        helper: '限定方向模式下，AI 会结合已放入文献、关键词与研究笔记，在此划定范围内推荐方向并打分。',
      };
    case 'multiple':
      return {
        label: '老师提供的备选方向说明（可补充填写）',
        placeholder: '可补充老师给出的多个备选题目要点、数据集约定或口头偏好说明…',
        required: false,
        helper: '多候选模式下，可补充老师的备选说明，结合文献与笔记做三维评分比选。',
      };
    default:
      return {
        label: '自主选题背景与兴趣说明（选填补充）',
        placeholder: '可补充个人关注的应用场景、论文痛点或希望尝试的方法路线…',
        required: false,
        helper: '自主选题模式下，主要结合已放入文献、关键词与研究笔记推荐研究方向并评估综合分。',
      };
  }
}

type ConditionForm = Omit<
  PlanningConfig,
  'project_id' | 'mentor_mode' | 'fixed_analysis' | 'missing_fields'
>;

function toConditionForm(cfg: PlanningConfig): ConditionForm {
  return {
    mentor_topic_detail: cfg.mentor_topic_detail || '',
    keywords: cfg.keywords || '',
    proposal_deadline: cfg.proposal_deadline || '',
    midterm_deadline: cfg.midterm_deadline || '',
    thesis_deadline: cfg.thesis_deadline || '',
    degree_req: cfg.degree_req || '',
    gpu_spec: cfg.gpu_spec || '',
    weekly_hours: cfg.weekly_hours ?? 0,
    datasets: cfg.datasets.map((d) => ({ ...d })),
    career_goal: cfg.career_goal || '',
    skill_focus: cfg.skill_focus || '',
  };
}

export function PlanningConditionsPage() {
  const projectId = useProjectId();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);

  const [editing, setEditing] = useState(false);
  const [form, setForm] = useState<ConditionForm | null>(null);
  const [newDatasetName, setNewDatasetName] = useState('');
  const [topicDetailInput, setTopicDetailInput] = useState('');
  const [keywordsInput, setKeywordsInput] = useState('');
  const [clearOnScopeChange, setClearOnScopeChange] = useState(true);

  const { data: config, isLoading, error, refetch } = useQuery({
    queryKey: qk.planningConfig(projectId),
    queryFn: () => getPlanningConfig(projectId),
  });

  useEffect(() => {
    setEditing(false);
    setNewDatasetName('');
  }, [projectId]);

  useEffect(() => {
    if (config && !editing) {
      setForm(toConditionForm(config));
    }
    if (config) {
      setTopicDetailInput(config.mentor_topic_detail || '');
      setKeywordsInput(config.keywords || '');
    }
  }, [config, editing]);

  const invalidateRelated = () => {
    void queryClient.invalidateQueries({ queryKey: qk.planningConfig(projectId) });
    void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
    void queryClient.invalidateQueries({ queryKey: ['p', projectId, 'candidates'] });
  };

  const updateModeMut = useMutation({
    mutationFn: (mentorMode: MentorMode) =>
      updatePlanningConfig(projectId, {
        mentor_mode: mentorMode,
        mentor_topic_detail: topicDetailInput,
        keywords: keywordsInput,
      }),
    onSuccess: (updated) => {
      invalidateRelated();
      const label = MODES.find((m) => m.key === updated.mentor_mode)?.title || updated.mentor_mode;
      pushToast(`已更新导师选题要求：${label}`, 'success');
    },
    onError: (err) => {
      const action = classifyApiError(err, { scene: 'planning' });
      pushToast(
        action.kind === 'toast' || action.kind === 'error_state' ? action.message : '更新选题模式失败',
        'error',
      );
    },
  });

  const saveSupplementMut = useMutation({
    mutationFn: () => {
      const nextDetail = topicDetailInput.trim();
      const prevDetail = (config?.mentor_topic_detail || '').trim();
      const shouldClearOld = clearOnScopeChange && nextDetail.length > 0 && nextDetail !== prevDetail;
      return updatePlanningConfig(projectId, {
        mentor_topic_detail: nextDetail,
        keywords: keywordsInput.trim(),
        clear_old_candidates: shouldClearOld,
      });
    },
    onSuccess: (updated, _vars, _ctx) => {
      const prevDetail = (config?.mentor_topic_detail || '').trim();
      const cleared =
        clearOnScopeChange &&
        Boolean(updated.mentor_topic_detail?.trim()) &&
        (updated.mentor_topic_detail || '').trim() !== prevDetail;
      setTopicDetailInput(updated.mentor_topic_detail || '');
      setKeywordsInput(updated.keywords || '');
      if (editing && form) {
        setForm({
          ...form,
          mentor_topic_detail: updated.mentor_topic_detail || '',
          keywords: updated.keywords || '',
        });
      }
      invalidateRelated();
      pushToast(
        cleared
          ? '已保存新范围说明并清理旧候选方向，请前往「候选比选」重新生成'
          : '已保存导师课题/范围说明与研究关键词',
        'success',
      );
    },
    onError: (err) => {
      const action = classifyApiError(err, { scene: 'planning' });
      pushToast(
        action.kind === 'toast' || action.kind === 'error_state' ? action.message : '保存补充内容失败',
        'error',
      );
    },
  });

  const saveFormMut = useMutation({
    mutationFn: (payload: Partial<PlanningConfig>) => updatePlanningConfig(projectId, payload),
    onSuccess: (updated) => {
      setForm(toConditionForm(updated));
      setEditing(false);
      setNewDatasetName('');
      invalidateRelated();
      pushToast('已保存科研规划条件，候选门槛已同步更新', 'success');
    },
    onError: (err) => {
      const action = classifyApiError(err, { scene: 'planning' });
      pushToast(
        action.kind === 'toast' || action.kind === 'error_state' ? action.message : '保存选题条件失败',
        'error',
      );
    },
  });

  if (isLoading) {
    return <div className="py-8 text-[13px] text-[var(--muted)]">正在加载选题条件…</div>;
  }

  if (error || !config) {
    const action = classifyApiError(error);
    if (action.kind === 'not_implemented') {
      return <NotImplemented description={action.message} />;
    }
    return (
      <ErrorState
        message={action.kind === 'error_state' ? action.message : '加载选题条件失败'}
        traceId={action.kind === 'error_state' ? action.traceId : undefined}
        onRetry={() => void refetch()}
      />
    );
  }

  const draft = form ?? toConditionForm(config);
  const detailMeta = getMentorDetailMeta(config.mentor_mode);
  const missingFields = config.missing_fields ?? [];
  const isTopicMissing =
    (config.mentor_mode === 'fixed' || config.mentor_mode === 'scoped') && !topicDetailInput.trim();

  const toggleDatasetStatus = (idx: number) => {
    const nextDatasets = draft.datasets.map((ds, i) =>
      i === idx
        ? { ...ds, status: (ds.status === 'ready' ? 'pending' : 'ready') as 'ready' | 'pending' }
        : ds,
    );
    if (editing) {
      setForm({ ...draft, datasets: nextDatasets });
    } else {
      saveFormMut.mutate({ datasets: nextDatasets });
    }
  };

  const addDataset = () => {
    const name = newDatasetName.trim();
    if (!name) return;
    if (draft.datasets.some((ds) => ds.name === name)) {
      pushToast('该数据集已存在于条件列表中', 'warning');
      return;
    }
    setForm({
      ...draft,
      datasets: [...draft.datasets, { name, status: 'pending' }],
    });
    setNewDatasetName('');
  };

  const removeDataset = (idx: number) => {
    setForm({
      ...draft,
      datasets: draft.datasets.filter((_, i) => i !== idx),
    });
  };

  return (
    <div className="space-y-4">
      <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
        <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
          <h2 className="text-[14.5px] font-bold text-[var(--navy-dark)]">导师对选题的要求范围</h2>
          <div className="flex items-center gap-2">
            {config.mentor_mode === 'fixed' && (
              <StatusTag tone="amber">固定课题模式：直接由 AI 分析实现方法与研究意义</StatusTag>
            )}
            {config.mentor_mode === 'scoped' && (
              <StatusTag tone="blue">限定范围模式：在划定边界内结合文献与关键词推荐</StatusTag>
            )}
          </div>
        </div>

        <div className="grid grid-cols-4 gap-3.5">
          {MODES.map((m) => {
            const active = config.mentor_mode === m.key;
            return (
              <button
                key={m.key}
                type="button"
                disabled={updateModeMut.isPending}
                onClick={() => updateModeMut.mutate(m.key)}
                className={`rounded-[12px] border p-3.5 text-left ${
                  active
                    ? 'border-[#93b4dc] bg-[#f8fbff]'
                    : 'border-[var(--line)] bg-[var(--surface-subtle)] hover:border-[#cbd5e1]'
                }`}
              >
                <div className="flex items-center justify-between">
                  <strong className="text-[13.5px] text-[var(--navy-dark)]">{m.title}</strong>
                  <span className="text-[var(--primary-navy)]">{active ? '●' : '○'}</span>
                </div>
                <p className="mt-1.5 text-[11.5px] text-[var(--muted)]">{m.desc}</p>
              </button>
            );
          })}
        </div>

        {/* Dynamic Missing-Info & Supplement Panel */}
        <div
          className={`mt-4 rounded-[10px] border p-4 ${
            isTopicMissing
              ? 'border-[#f3d19e] bg-[var(--amber-soft)]'
              : 'border-[#d7e3f4] bg-[#f8fbff]'
          }`}
        >
          <div className="mb-2.5 flex flex-wrap items-center justify-between gap-2">
            <div>
              <div className="flex items-center gap-1.5 text-[13.5px] font-bold text-[var(--navy-dark)]">
                {isTopicMissing && <AlertCircle className="h-4 w-4 text-[var(--amber)]" />}
                <span>完善选题分析信息（导师课题/范围与关键词）</span>
              </div>
              <p className="mt-0.5 text-[12px] text-[var(--ink-secondary)]">{detailMeta.helper}</p>
            </div>
            {missingFields.length > 0 && (
              <StatusTag tone="amber">待补充 {missingFields.length} 项分析信息</StatusTag>
            )}
          </div>

          {missingFields.length > 0 && (
            <div className="mb-3 flex flex-wrap gap-2 text-[11.5px]">
              {missingFields.map((item) => (
                <span
                  key={item.field}
                  className="rounded-[6px] border border-[#e6c289] bg-white px-2.5 py-1 text-[var(--amber)]"
                >
                  <strong>{item.required ? '需补全' : '建议补充'}：</strong>
                  {item.label}（{item.hint}）
                </span>
              ))}
            </div>
          )}

          <div className="grid grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)] gap-3 text-[12.5px]">
            <label className="block">
              <span className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                {detailMeta.label}
              </span>
              <textarea
                rows={2}
                value={topicDetailInput}
                onChange={(e) => setTopicDetailInput(e.target.value)}
                placeholder={detailMeta.placeholder}
                className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12.5px] text-[var(--ink)] outline-none focus:border-[var(--primary-navy)]"
              />
            </label>

            <label className="block">
              <span className="mb-1 block font-semibold text-[var(--ink-secondary)]">
                研究关键词（结合已放入文献与研究笔记分析）
              </span>
              <textarea
                rows={2}
                value={keywordsInput}
                onChange={(e) => setKeywordsInput(e.target.value)}
                placeholder="例如：检索增强生成, 分差门控, 单卡低延迟重排, 证据一致性校验…"
                className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12.5px] text-[var(--ink)] outline-none focus:border-[var(--primary-navy)]"
              />
            </label>
          </div>

          <div className="mt-3 flex flex-wrap items-center justify-between gap-2">
            <label className="inline-flex items-center gap-1.5 text-[12px] text-[var(--ink-secondary)]">
              <input
                type="checkbox"
                checked={clearOnScopeChange}
                onChange={(e) => setClearOnScopeChange(e.target.checked)}
              />
              更换课题/限定范围时自动清空旧候选方向
            </label>
            <div className="flex items-center gap-2">
              <button
                type="button"
                disabled={saveSupplementMut.isPending}
                onClick={() => saveSupplementMut.mutate()}
                className="inline-flex items-center gap-1 rounded-[6px] bg-[var(--primary-navy)] px-3 py-1.5 text-[12px] font-medium text-white hover:bg-[#163a69] disabled:opacity-50"
              >
                <Save className="h-3.5 w-3.5" />
                {saveSupplementMut.isPending ? '保存中…' : '保存课题范围与关键词'}
              </button>
              <button
                type="button"
                onClick={() => navigate(`/student/${projectId}/planning/candidates`)}
                className="inline-flex items-center gap-1 rounded-[6px] border border-[var(--line-strong)] bg-white px-3 py-1.5 text-[12px] font-medium text-[var(--primary-navy)] hover:bg-[var(--surface-hover)]"
              >
                {config.mentor_mode === 'fixed'
                  ? '前往分析实现方法与意义'
                  : '前往 AI 推荐研究方向'}
                <ArrowRight className="h-3.5 w-3.5" />
              </button>
            </div>
          </div>
        </div>
      </div>

      <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
        <div className="mb-3.5 flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="text-[14.5px] font-bold text-[var(--navy-dark)]">课题约束与资源条件</h2>
            <p className="text-[12px] text-[var(--muted)]">
              修改算力规格或数据集授权状态后，候选方向硬门槛将同步重算
            </p>
          </div>
          {editing ? (
            <div className="flex items-center gap-2">
              <button
                type="button"
                disabled={saveFormMut.isPending}
                onClick={() => {
                  setForm(toConditionForm(config));
                  setEditing(false);
                }}
                className="inline-flex items-center gap-1 rounded-[6px] border border-[var(--line-strong)] bg-white px-3 py-1 text-[12px] font-medium hover:bg-[var(--surface-hover)]"
              >
                <X className="h-3.5 w-3.5" />
                取消
              </button>
              <button
                type="button"
                disabled={saveFormMut.isPending}
                onClick={() =>
                  saveFormMut.mutate({
                    ...draft,
                    mentor_topic_detail: topicDetailInput.trim(),
                    keywords: keywordsInput.trim(),
                  })
                }
                className="inline-flex items-center gap-1 rounded-[6px] bg-[var(--primary-navy)] px-3 py-1 text-[12px] font-medium text-white hover:bg-[#163a69]"
              >
                <Save className="h-3.5 w-3.5" />
                {saveFormMut.isPending ? '保存中…' : '保存条件'}
              </button>
            </div>
          ) : (
            <button
              type="button"
              onClick={() => {
                setForm(toConditionForm(config));
                setEditing(true);
              }}
              className="inline-flex items-center gap-1 rounded-[6px] border border-[var(--line-strong)] bg-white px-3 py-1 text-[12px] font-medium hover:bg-[var(--surface-hover)]"
            >
              <Pencil className="h-3.5 w-3.5" />
              编辑条件
            </button>
          )}
        </div>

        <div className="grid grid-cols-3 gap-3.5">
          <div className="rounded-[10px] border border-[var(--line)] bg-[var(--surface-subtle)] px-4 py-3.5">
            <h3 className="mb-2.5 text-[14px] font-bold text-[var(--navy-dark)]">培养节点要求</h3>
            {editing ? (
              <div className="space-y-2.5 text-[12px]">
                <label className="block">
                  <span className="mb-1 block text-[var(--ink-secondary)]">开题截止</span>
                  <input
                    type="date"
                    value={draft.proposal_deadline}
                    onChange={(e) => setForm({ ...draft, proposal_deadline: e.target.value })}
                    className="w-full rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[12px]"
                  />
                </label>
                <label className="block">
                  <span className="mb-1 block text-[var(--ink-secondary)]">中期检查</span>
                  <input
                    type="date"
                    value={draft.midterm_deadline}
                    onChange={(e) => setForm({ ...draft, midterm_deadline: e.target.value })}
                    className="w-full rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[12px]"
                  />
                </label>
                <label className="block">
                  <span className="mb-1 block text-[var(--ink-secondary)]">论文提交</span>
                  <input
                    type="date"
                    value={draft.thesis_deadline}
                    onChange={(e) => setForm({ ...draft, thesis_deadline: e.target.value })}
                    className="w-full rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[12px]"
                  />
                </label>
                <label className="block">
                  <span className="mb-1 block text-[var(--ink-secondary)]">成果要求</span>
                  <input
                    value={draft.degree_req}
                    onChange={(e) => setForm({ ...draft, degree_req: e.target.value })}
                    className="w-full rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[12px]"
                  />
                </label>
              </div>
            ) : (
              <div className="space-y-1 text-[12.5px] leading-[1.9]">
                <div>开题截止：{config.proposal_deadline || '未设置'}</div>
                <div>中期检查：{config.midterm_deadline || '未设置'}</div>
                <div>论文提交：{config.thesis_deadline || '未设置'}</div>
                <div>成果要求：{config.degree_req || '未设置'}</div>
              </div>
            )}
          </div>

          <div className="rounded-[10px] border border-[var(--line)] bg-[var(--surface-subtle)] px-4 py-3.5">
            <h3 className="mb-2.5 text-[14px] font-bold text-[var(--navy-dark)]">实验资源条件</h3>
            {editing ? (
              <div className="space-y-2.5 text-[12px]">
                <label className="block">
                  <span className="mb-1 block text-[var(--ink-secondary)]">算力设备</span>
                  <input
                    value={draft.gpu_spec}
                    onChange={(e) => setForm({ ...draft, gpu_spec: e.target.value })}
                    placeholder="如 RTX 4090 (24GB) × 1"
                    className="w-full rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[12px]"
                  />
                </label>
                <label className="block">
                  <span className="mb-1 block text-[var(--ink-secondary)]">每周投入（小时）</span>
                  <input
                    type="number"
                    min={0}
                    max={168}
                    value={draft.weekly_hours}
                    onChange={(e) =>
                      setForm({ ...draft, weekly_hours: Math.max(0, Number(e.target.value) || 0) })
                    }
                    className="w-full rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[12px]"
                  />
                </label>
                <div>
                  <span className="mb-1 block text-[var(--ink-secondary)]">数据集授权状态</span>
                  <div className="space-y-1.5">
                    {draft.datasets.map((ds, idx) => (
                      <div key={ds.name} className="flex items-center justify-between gap-1.5">
                        <span className="truncate text-[12px] text-[var(--ink)]">{ds.name}</span>
                        <div className="flex shrink-0 items-center gap-1">
                          <button
                            type="button"
                            onClick={() => toggleDatasetStatus(idx)}
                            className="rounded border border-[var(--line-strong)] bg-white px-2 py-0.5 text-[11px] hover:bg-[var(--surface-hover)]"
                          >
                            {ds.status === 'ready' ? '已确认可用' : '待确认授权'}
                          </button>
                          <button
                            type="button"
                            aria-label={`移除 ${ds.name}`}
                            onClick={() => removeDataset(idx)}
                            className="rounded p-0.5 text-[var(--muted)] hover:bg-white hover:text-[var(--crimson)]"
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                          </button>
                        </div>
                      </div>
                    ))}
                  </div>
                  <div className="mt-2 flex items-center gap-1.5">
                    <input
                      value={newDatasetName}
                      onChange={(e) => setNewDatasetName(e.target.value)}
                      placeholder="新增数据集名称…"
                      className="flex-1 rounded-[6px] border border-[var(--line-strong)] bg-white px-2 py-1 text-[11.5px]"
                    />
                    <button
                      type="button"
                      onClick={addDataset}
                      className="inline-flex items-center gap-0.5 rounded-[6px] border border-[var(--line-strong)] bg-white px-2 py-1 text-[11.5px] font-medium hover:bg-[var(--surface-hover)]"
                    >
                      <Plus className="h-3 w-3" />
                      添加
                    </button>
                  </div>
                </div>
              </div>
            ) : (
              <div className="space-y-1 text-[12.5px] leading-[1.9]">
                <div>算力设备：{config.gpu_spec || '未填写'}</div>
                <div>投入时间：每周约 {config.weekly_hours} 小时</div>
                {config.datasets.map((ds, idx) => (
                  <div key={ds.name} className="flex items-center justify-between gap-2">
                    <span className="truncate">{ds.name}</span>
                    <button
                      type="button"
                      disabled={saveFormMut.isPending}
                      onClick={() => toggleDatasetStatus(idx)}
                      title="点击切换授权状态"
                      className="shrink-0"
                    >
                      <StatusTag tone={ds.status === 'ready' ? 'green' : 'amber'}>
                        {ds.status === 'ready' ? '已确认可用' : '待确认授权'}
                      </StatusTag>
                    </button>
                  </div>
                ))}
              </div>
            )}
          </div>

          <div className="rounded-[10px] border border-[var(--line)] bg-[var(--surface-subtle)] px-4 py-3.5">
            <h3 className="mb-2.5 text-[14px] font-bold text-[var(--navy-dark)]">个人发展方向</h3>
            {editing ? (
              <div className="space-y-2.5 text-[12px]">
                <label className="block">
                  <span className="mb-1 block text-[var(--ink-secondary)]">毕业倾向</span>
                  <input
                    value={draft.career_goal}
                    onChange={(e) => setForm({ ...draft, career_goal: e.target.value })}
                    placeholder="如 算法工程就业 / 学术深造"
                    className="w-full rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[12px]"
                  />
                </label>
                <label className="block">
                  <span className="mb-1 block text-[var(--ink-secondary)]">能力侧重</span>
                  <textarea
                    rows={3}
                    value={draft.skill_focus}
                    onChange={(e) => setForm({ ...draft, skill_focus: e.target.value })}
                    className="w-full rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[12px]"
                  />
                </label>
              </div>
            ) : (
              <div className="space-y-1 text-[12.5px] leading-[1.9]">
                <div>毕业倾向：{config.career_goal || '未填写'}</div>
                <div>能力侧重：{config.skill_focus || '未填写'}</div>
                <div>预期产出：{config.degree_req || '基准代码与阶段研究报告'}</div>
              </div>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
