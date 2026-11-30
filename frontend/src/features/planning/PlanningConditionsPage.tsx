import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ErrorState } from '@/components/common/ErrorState';
import { StatusTag } from '@/components/common/StatusTag';
import { useProjectId } from '@/hooks/useProjectId';
import { getPlanningConfig, updatePlanningConfig } from '@/services/api/planning';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';
import type { MentorMode } from '@/types/domain';

const MODES: Array<{ key: MentorMode; title: string; desc: string }> = [
  { key: 'fixed', title: '已指定课题', desc: '保持既定题目，细化子问题与实验方案' },
  { key: 'multiple', title: '提供多个候选', desc: '在导师给定范围内比较各自适配度' },
  { key: 'scoped', title: '限定研究方向', desc: '在指定领域方向内提出具体研究问题' },
  { key: 'open', title: '允许自主选题', desc: '结合专业基础与个人目标拟定问题' },
];

export function PlanningConditionsPage() {
  const projectId = useProjectId();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);

  const { data: config, isLoading, error, refetch } = useQuery({
    queryKey: qk.planningConfig(projectId),
    queryFn: () => getPlanningConfig(projectId),
  });

  const updateMut = useMutation({
    mutationFn: (mentorMode: MentorMode) =>
      updatePlanningConfig(projectId, { mentor_mode: mentorMode }),
    onSuccess: (updated) => {
      void queryClient.invalidateQueries({ queryKey: qk.planningConfig(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      const label = MODES.find((m) => m.key === updated.mentor_mode)?.title || updated.mentor_mode;
      pushToast(`已更新导师选题要求：${label}`, 'success');
    },
  });

  if (isLoading) {
    return <div className="py-8 text-[13px] text-[var(--muted)]">正在加载选题条件…</div>;
  }

  if (error || !config) {
    const action = classifyApiError(error);
    return (
      <ErrorState
        message={action.kind === 'error_state' ? action.message : '加载选题条件失败'}
        traceId={action.kind === 'error_state' ? action.traceId : undefined}
        onRetry={() => void refetch()}
      />
    );
  }

  return (
    <div className="space-y-4">
      <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
        <div className="mb-3 flex items-center justify-between">
          <h2 className="text-[14.5px] font-bold text-[var(--navy-dark)]">导师对选题的要求范围</h2>
          {config.mentor_mode === 'fixed' && (
            <StatusTag tone="amber">当前为固定课题模式：候选页仅支持细化子问题</StatusTag>
          )}
        </div>
        <div className="grid grid-cols-4 gap-3.5">
          {MODES.map((m) => {
            const active = config.mentor_mode === m.key;
            return (
              <button
                key={m.key}
                type="button"
                disabled={updateMut.isPending}
                onClick={() => updateMut.mutate(m.key)}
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
      </div>

      <div className="grid grid-cols-3 gap-3.5">
        <div className="rounded-[12px] border border-[var(--line)] bg-white px-4 py-3.5 shadow-[var(--shadow-sm)]">
          <h3 className="mb-2.5 text-[14px] font-bold text-[var(--navy-dark)]">培养节点要求</h3>
          <div className="space-y-1 text-[12.5px] leading-[1.9]">
            <div>开题截止：{config.proposal_deadline}</div>
            <div>中期检查：{config.midterm_deadline}</div>
            <div>论文提交：{config.thesis_deadline}</div>
            <div>成果要求：{config.degree_req}</div>
          </div>
        </div>

        <div className="rounded-[12px] border border-[var(--line)] bg-white px-4 py-3.5 shadow-[var(--shadow-sm)]">
          <h3 className="mb-2.5 text-[14px] font-bold text-[var(--navy-dark)]">实验资源条件</h3>
          <div className="space-y-1 text-[12.5px] leading-[1.9]">
            <div>算力设备：{config.gpu_spec}</div>
            <div>投入时间：每周约 {config.weekly_hours} 小时</div>
            {config.datasets.map((ds) => (
              <div key={ds.name} className="flex items-center gap-2">
                <span>{ds.name}：</span>
                <StatusTag tone={ds.status === 'ready' ? 'green' : 'amber'}>
                  {ds.status === 'ready' ? '已确认可用' : '待确认授权'}
                </StatusTag>
              </div>
            ))}
          </div>
        </div>

        <div className="rounded-[12px] border border-[var(--line)] bg-white px-4 py-3.5 shadow-[var(--shadow-sm)]">
          <h3 className="mb-2.5 text-[14px] font-bold text-[var(--navy-dark)]">个人发展方向</h3>
          <div className="space-y-1 text-[12.5px] leading-[1.9]">
            <div>毕业倾向：{config.career_goal}</div>
            <div>能力侧重：{config.skill_focus}</div>
            <div>预期产出：基准代码与阶段研究报告</div>
          </div>
        </div>
      </div>
    </div>
  );
}
