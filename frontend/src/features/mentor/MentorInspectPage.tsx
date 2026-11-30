import { useQuery } from '@tanstack/react-query';
import { ShieldCheck } from 'lucide-react';
import { useState } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { EmptyState } from '@/components/common/EmptyState';
import { ErrorState } from '@/components/common/ErrorState';
import { StatusTag } from '@/components/common/StatusTag';
import { checkMentorPrivateNotes, getMentorInspect } from '@/services/api/mentor';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';

export function MentorInspectPage() {
  const { projectId = 'proj-a', experimentId } = useParams<{
    projectId: string;
    experimentId?: string;
  }>();
  const navigate = useNavigate();
  const [inspectTab, setInspectTab] = useState<'experiments' | 'reports' | 'private'>('experiments');

  const {
    data: inspect,
    isLoading,
    error,
    refetch,
  } = useQuery({
    queryKey: qk.mentorInspect(projectId),
    queryFn: () => getMentorInspect(projectId),
  });

  // Triggered explicitly when viewing the private-notes boundary tab to verify 40302 handling
  const { error: privateError } = useQuery({
    queryKey: qk.mentorPrivateCheck(projectId),
    queryFn: () => checkMentorPrivateNotes(projectId),
    enabled: inspectTab === 'private',
    retry: false,
  });

  if (isLoading) {
    return <div className="py-8 text-[13px] text-[var(--muted)]">正在加载导师核查视图…</div>;
  }

  if (error || !inspect) {
    const action = classifyApiError(error);
    if (action.kind === 'inline_empty') {
      return <EmptyState icon="lock" title={action.message} />;
    }
    return (
      <ErrorState
        message={action.kind === 'error_state' ? action.message : '加载实验核查记录失败'}
        traceId={action.kind === 'error_state' ? action.traceId : undefined}
        onRetry={() => void refetch()}
      />
    );
  }

  const activeExp =
    inspect.experiments.find((e) => e.id === experimentId) ||
    inspect.experiments[inspect.experiments.length - 1];

  const privateAction = privateError ? classifyApiError(privateError) : null;

  return (
    <div>
      <div className="mb-3.5 flex items-center gap-2 rounded-[8px] border border-[#c9dbf3] bg-[var(--primary-soft)] px-3.5 py-2 text-[12px] text-[var(--primary-navy)]">
        <ShieldCheck className="h-4 w-4 shrink-0" />
        <span>
          <strong>权限边界声明：</strong>
          仅显示学生已同步的实验与已提交的报告，导师端不可修改原始记录；学生批注、笔记与草稿对导师不可见。
        </span>
      </div>

      <div className="mb-[18px] flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="app-page-title text-[20px] font-bold text-[var(--navy-dark)]">
            实验记录详情 · {inspect.student_name}
          </h1>
          <p className="mt-[3px] text-[12.5px] text-[var(--muted)]">
            课题：{inspect.project_name} · 最近同步：{inspect.last_synced_at || '暂无'}
          </p>
        </div>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => navigate('/mentor/overview')}
            className="rounded-[7px] border border-[var(--line-strong)] bg-white px-[13px] py-[6.5px] text-[12.5px] font-medium hover:bg-[var(--surface-hover)]"
          >
            返回列表
          </button>
          <button
            type="button"
            onClick={() => navigate(`/mentor/projects/${projectId}/guidance`)}
            className="rounded-[7px] bg-[var(--crimson)] px-[13px] py-[6.5px] text-[12.5px] font-medium text-white hover:bg-[#9e312e]"
          >
            下发指导意见
          </button>
        </div>
      </div>

      <div className="mb-4 inline-flex gap-[3px] rounded-[8px] bg-[#eaeff5] p-[3px]">
        <button
          type="button"
          onClick={() => setInspectTab('experiments')}
          className={`rounded-[6px] px-3.5 py-1.5 text-[12.5px] font-semibold ${
            inspectTab === 'experiments'
              ? 'bg-white text-[var(--primary-navy)] shadow-[var(--shadow-sm)]'
              : 'text-[var(--ink-secondary)]'
          }`}
        >
          已同步实验 ({inspect.experiments.length})
        </button>
        <button
          type="button"
          onClick={() => setInspectTab('reports')}
          className={`rounded-[6px] px-3.5 py-1.5 text-[12.5px] font-semibold ${
            inspectTab === 'reports'
              ? 'bg-white text-[var(--primary-navy)] shadow-[var(--shadow-sm)]'
              : 'text-[var(--ink-secondary)]'
          }`}
        >
          已提交报告 ({inspect.reports.length})
        </button>
        <button
          type="button"
          onClick={() => setInspectTab('private')}
          className={`rounded-[6px] px-3.5 py-1.5 text-[12.5px] font-semibold ${
            inspectTab === 'private'
              ? 'bg-white text-[var(--primary-navy)] shadow-[var(--shadow-sm)]'
              : 'text-[var(--ink-secondary)]'
          }`}
        >
          学生私有笔记/批注
        </button>
      </div>

      {inspectTab === 'private' ? (
        <EmptyState
          icon="lock"
          title={
            privateAction?.kind === 'inline_empty'
              ? privateAction.message
              : '该内容为学生私有，不可查看'
          }
          description="依据师生权限隔离约定，导师端请求学生个人笔记、批注或未提交草稿统一返回 403 / 40302。"
        />
      ) : inspectTab === 'reports' ? (
        inspect.reports.length === 0 ? (
          <EmptyState title="暂无已提交报告" description="学生尚未提交阶段报告供审阅。" />
        ) : (
          <div className="space-y-3.5">
            {inspect.reports.map((rep) => (
              <div
                key={rep.id}
                className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]"
              >
                <div className="mb-2 flex items-center justify-between">
                  <h3 className="text-[15.5px] font-bold text-[var(--navy-dark)]">{rep.title}</h3>
                  <StatusTag tone="green">已提交冻结 · {rep.submitted_at || '只读'}</StatusTag>
                </div>
                <p className="text-[12.5px] text-[var(--ink)]">{rep.results_md}</p>
                <div className="mt-2.5 text-[11.5px] text-[var(--muted)]">
                  冻结实验版本：{rep.bound_exp_versions.join('、') || '无'}
                </div>
              </div>
            ))}
          </div>
        )
      ) : (
        <div className="grid grid-cols-[minmax(0,1.65fr)_minmax(300px,1fr)] items-start gap-4">
          {activeExp ? (
            <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
              <div className="mb-3.5 flex items-center justify-between gap-3">
                <div>
                  <h3 className="text-[16px] font-bold text-[var(--navy-dark)]">{activeExp.title}</h3>
                  <div className="text-[12px] text-[var(--muted)]">
                    {activeExp.version_tag} · 同步于 {activeExp.synced_at || activeExp.created_at}
                  </div>
                </div>
                <StatusTag tone="green">数据集校验一致</StatusTag>
              </div>

              <div className="env-box mb-3.5">
                <div>运行环境：{activeExp.env_params}</div>
                <div>数据版本：{activeExp.dataset_version}</div>
              </div>

              <div className="mb-3.5 overflow-x-auto rounded-[9px] border border-[var(--line)]">
                <table className="w-full border-collapse text-left text-[12.5px]">
                  <thead>
                    <tr className="border-b border-[var(--line)] bg-[#f7f9fc] text-[11.5px] font-semibold text-[var(--muted)]">
                      <th className="px-3.5 py-2.5">对照组设置</th>
                      <th className="px-3.5 py-2.5">前10召回率</th>
                      <th className="px-3.5 py-2.5">排序准确率</th>
                      <th className="px-3.5 py-2.5">响应耗时</th>
                      <th className="px-3.5 py-2.5">备注</th>
                    </tr>
                  </thead>
                  <tbody>
                    {activeExp.metrics.map((m) => (
                      <tr
                        key={m.id}
                        className={`border-b border-[#eef2f6] last:border-b-0 ${
                          m.is_ours ? 'bg-[#f4fbf8] font-semibold' : ''
                        }`}
                      >
                        <td className="px-3.5 py-2.5">{m.group_name}</td>
                        <td className="tabular-nums px-3.5 py-2.5">{m.recall_at_10}%</td>
                        <td className="tabular-nums px-3.5 py-2.5">{m.rank_acc}%</td>
                        <td className="tabular-nums px-3.5 py-2.5">{m.latency_ms} ms</td>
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

              <div className="rounded-[10px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3 text-[12.5px]">
                <strong>关注要点：</strong>
                <span>{activeExp.design_alert || activeExp.summary}</span>
              </div>
            </div>
          ) : (
            <EmptyState title="暂无已同步实验" description="学生尚未将实验档案同步至导师端。" />
          )}

          <div className="space-y-3.5">
            <div className="rounded-[12px] border border-[var(--line)] bg-white px-4 py-3.5 shadow-[var(--shadow-sm)]">
              <h3 className="mb-2.5 text-[14px] font-bold text-[var(--navy-dark)]">课题阶段信息</h3>
              <div className="space-y-1 text-[12.5px] leading-[1.9]">
                <div>选定问题：{inspect.selected_question}</div>
                <div>已读文献：{inspect.paper_count} 篇</div>
                <div>
                  开题节点：{inspect.proposal_deadline}（剩余 {inspect.days_remaining} 天）
                </div>
              </div>
            </div>

            <div className="rounded-[12px] border border-[var(--line)] bg-[var(--surface-subtle)] px-4 py-3.5">
              <h3 className="mb-2 text-[14px] font-bold text-[var(--navy-dark)]">权限说明</h3>
              <p className="text-[12px] leading-[1.7] text-[var(--ink-secondary)]">
                导师端可查看已确认的阶段计划、关联实验档案与提交的报告；学生的个人草稿笔记保持独立，指导批注以独立记录下发，不修改原始实验数据。
              </p>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
