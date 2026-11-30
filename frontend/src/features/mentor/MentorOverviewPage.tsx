import { useQuery } from '@tanstack/react-query';
import { useNavigate } from 'react-router-dom';
import { ErrorState } from '@/components/common/ErrorState';
import { StatCard } from '@/components/common/StatCard';
import { StatusTag } from '@/components/common/StatusTag';
import { getMentorOverview } from '@/services/api/mentor';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import type { RiskLevel } from '@/types/domain';

const RISK_META: Record<RiskLevel, { label: string; tone: 'red' | 'amber' | 'green'; barColor: string }> = {
  lagging: { label: '进度滞后', tone: 'red', barColor: 'bg-[var(--crimson)]' },
  tuning: { label: '指标待调优', tone: 'amber', barColor: 'bg-[#d97706]' },
  normal: { label: '正常', tone: 'green', barColor: 'bg-[var(--primary-navy)]' },
};

export function MentorOverviewPage() {
  const navigate = useNavigate();

  const {
    data: overview,
    isLoading,
    error,
    refetch,
  } = useQuery({
    queryKey: qk.mentorOverview(),
    queryFn: getMentorOverview,
  });

  if (isLoading) {
    return <div className="py-8 text-[13px] text-[var(--muted)]">正在加载课题组学情总览…</div>;
  }

  if (error || !overview) {
    const action = classifyApiError(error);
    return (
      <ErrorState
        message={action.kind === 'error_state' ? action.message : '加载导师总览失败'}
        traceId={action.kind === 'error_state' ? action.traceId : undefined}
        onRetry={() => void refetch()}
      />
    );
  }

  return (
    <div>
      <div className="mb-[18px] flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="app-page-title text-[20px] font-bold text-[var(--navy-dark)]">
            学生进度总览
          </h1>
          <p className="mt-[3px] text-[12.5px] text-[var(--muted)]">
            {overview.group_name} · 跟踪在研课题里程碑、实验更新与滞后风险
          </p>
        </div>
        <button
          type="button"
          onClick={() => navigate('/mentor/projects/proj-a/guidance')}
          className="rounded-[7px] bg-[var(--crimson)] px-[13px] py-[6.5px] text-[12.5px] font-medium text-white hover:bg-[#9e312e]"
        >
          填写指导意见
        </button>
      </div>

      <div className="mb-4 grid grid-cols-4 gap-3.5">
        <StatCard label="指导学生" value={overview.total_students} unit="人" sub="研一至研三在研课题" />
        <StatCard
          label="正常推进"
          value={overview.normal_count}
          unit="人"
          valueColor="var(--green)"
          sub="按计划节点更新记录"
        />
        <StatCard
          label="需重点关注"
          value={overview.attention_count}
          unit="人"
          valueColor="var(--crimson)"
          sub="含指标波动与数据滞后项"
        />
        <StatCard
          label="待审阅材料"
          value={overview.pending_review_count}
          unit="份"
          sub="阶段实验报告与开题方案"
        />
      </div>

      <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
        <div className="mb-3 flex items-center justify-between gap-3">
          <h2 className="text-[14.5px] font-bold text-[var(--navy-dark)]">课题推进明细</h2>
          <span className="text-[12px] text-[var(--muted)]">
            点击查看学生已同步的实验参数、数据集版本与对照结果
          </span>
        </div>

        <div className="overflow-x-auto rounded-[9px] border border-[var(--line)]">
          <table className="w-full border-collapse text-left text-[12.5px]">
            <thead>
              <tr className="border-b border-[var(--line)] bg-[#f7f9fc] text-[11.5px] font-semibold text-[var(--muted)]">
                <th className="px-3.5 py-2.5">学生</th>
                <th className="px-3.5 py-2.5">课题名称</th>
                <th className="px-3.5 py-2.5">阶段进度</th>
                <th className="px-3.5 py-2.5">当前状态说明</th>
                <th className="px-3.5 py-2.5">待办审阅</th>
                <th className="px-3.5 py-2.5">操作</th>
              </tr>
            </thead>
            <tbody>
              {overview.students.map((s) => {
                const risk = RISK_META[s.risk_level];
                return (
                  <tr
                    key={s.student_id}
                    className="border-b border-[#eef2f6] last:border-b-0 hover:bg-[#fafcfe]"
                  >
                    <td className="px-3.5 py-2.5">
                      <strong className="text-[var(--navy-dark)]">{s.student_name}</strong>
                      <div className="text-[11.5px] text-[var(--muted)]">{s.grade}</div>
                    </td>
                    <td className="px-3.5 py-2.5">
                      <div className="font-semibold">{s.project_name}</div>
                      <div className="text-[11.5px] text-[var(--muted)]">{s.latest_update}</div>
                    </td>
                    <td className="w-[165px] px-3.5 py-2.5">
                      <div className="mb-1 flex items-center justify-between text-[11.5px]">
                        <span>{s.stage_name}</span>
                        <strong className="tabular-nums">{s.completion_pct}%</strong>
                      </div>
                      <div className="h-1.5 overflow-hidden rounded-full bg-[#e6ecf2]">
                        <span
                          className={`block h-full rounded-full ${risk.barColor}`}
                          style={{ width: `${s.completion_pct}%` }}
                        />
                      </div>
                    </td>
                    <td className="px-3.5 py-2.5">
                      <StatusTag tone={risk.tone}>{risk.label}</StatusTag>
                      <div className="mt-1 text-[12px]">{s.status_note}</div>
                    </td>
                    <td className="px-3.5 py-2.5">
                      <StatusTag tone="blue">{s.pending_review}</StatusTag>
                    </td>
                    <td className="px-3.5 py-2.5">
                      <div className="flex items-center gap-2">
                        <button
                          type="button"
                          onClick={() => navigate(`/mentor/projects/${s.project_id}/experiments`)}
                          className="rounded-[6px] bg-[var(--primary-navy)] px-2.5 py-1 text-[12px] font-medium text-white hover:bg-[#163a69]"
                        >
                          实验详情
                        </button>
                        <button
                          type="button"
                          onClick={() => navigate(`/mentor/projects/${s.project_id}/guidance`)}
                          className="rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[12px] font-medium hover:bg-[var(--surface-hover)]"
                        >
                          批注
                        </button>
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
}
