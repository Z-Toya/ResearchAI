import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  History,
  MessageSquarePlus,
  RotateCcw,
  ShieldCheck,
  Target,
  Zap,
} from 'lucide-react';
import { useEffect, useState } from 'react';
import { useNavigate, useParams, useSearchParams } from 'react-router-dom';
import { AcceptanceCriteriaBox } from '@/components/common/AcceptanceCriteriaBox';
import { CitationText } from '@/components/common/CitationText';
import { EmptyState } from '@/components/common/EmptyState';
import { ErrorState } from '@/components/common/ErrorState';
import { EvidenceLinksPanel } from '@/components/common/EvidenceLinksPanel';
import { StageDeliverablesBox } from '@/components/common/StageDeliverablesBox';
import { StatusTag } from '@/components/common/StatusTag';
import { VersionDiffSummaryBox } from '@/components/common/VersionDiffSummaryBox';
import {
  checkMentorPrivateNotes,
  createFeedback,
  getMentorInspect,
  getMentorOverview,
} from '@/services/api/mentor';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useMentorNoticeStore } from '@/stores/useMentorNoticeStore';
import { useUiStore } from '@/stores/useUiStore';
import { ApiError } from '@/types/api';
import type { MentorMode, TaskStatus } from '@/types/domain';

type InspectTab = 'progress' | 'experiments' | 'reports' | 'private';

const MODE_LABELS: Record<MentorMode, string> = {
  fixed: '已指定课题',
  scoped: '限定研究方向',
  multiple: '提供多个候选',
  open: '允许自主选题',
};

function statusBadge(status: TaskStatus): { label: string; tone: 'green' | 'blue' | 'amber' | 'red' } {
  switch (status) {
    case 'done':
      return { label: '已完成', tone: 'green' };
    case 'in_progress':
      return { label: '进行中', tone: 'blue' };
    case 'refining':
      return { label: '修改细化', tone: 'red' };
    default:
      return { label: '待开展', tone: 'amber' };
  }
}

export function MentorInspectPage() {
  const { projectId = '', experimentId } = useParams<{
    projectId: string;
    experimentId?: string;
  }>();
  const [searchParams] = useSearchParams();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);
  const markProjectNoticesRead = useMentorNoticeStore((s) => s.markProjectNoticesRead);

  const tabParam = searchParams.get('tab');
  const stageParam = searchParams.get('stage');
  const reportParam = searchParams.get('report');

  const initialTab: InspectTab =
    tabParam === 'progress' ? 'progress' : tabParam === 'reports' ? 'reports' : 'experiments';
  const [inspectTab, setInspectTab] = useState<InspectTab>(initialTab);
  const [selectedExpId, setSelectedExpId] = useState<string>(experimentId || '');

  // Collapsed by default on entry per user requirement ("进去时优先没有不展开就看不到")
  const [rationaleOpen, setRationaleOpen] = useState(false);
  const [versionsOpen, setVersionsOpen] = useState(false);
  const [expandedStageIds, setExpandedStageIds] = useState<Record<string, boolean>>({});

  useEffect(() => {
    setRationaleOpen(false);
    setVersionsOpen(false);
    setExpandedStageIds({});
  }, [projectId]);

  useEffect(() => {
    if (experimentId) {
      setInspectTab('experiments');
      setSelectedExpId(experimentId);
    }
  }, [experimentId]);

  useEffect(() => {
    if (tabParam === 'progress') {
      setInspectTab('progress');
    } else if (tabParam === 'reports') {
      setInspectTab('reports');
    }
    if (stageParam) {
      setInspectTab('progress');
      setExpandedStageIds((prev) => ({ ...prev, [stageParam]: true }));
    }
  }, [tabParam, stageParam]);

  const { data: mentorOverview } = useQuery({
    queryKey: qk.mentorOverview(),
    queryFn: getMentorOverview,
    refetchInterval: 10_000,
    refetchOnWindowFocus: true,
  });

  const {
    data: inspect,
    isLoading,
    error,
    refetch,
  } = useQuery({
    queryKey: qk.mentorInspect(projectId),
    queryFn: () => getMentorInspect(projectId),
    refetchInterval: 10_000,
    refetchOnWindowFocus: true,
    retry: (count, err) => {
      if (err instanceof ApiError && (err.http_status === 404 || err.http_status === 403)) {
        return false;
      }
      return count < 1;
    },
  });

  useEffect(() => {
    if (
      error instanceof ApiError &&
      (error.http_status === 404 || error.http_status === 403) &&
      mentorOverview
    ) {
      const stillExists = mentorOverview.students.some(
        (s) =>
          s.project_id === projectId ||
          s.related_projects?.some((rp) => rp.project_id === projectId),
      );
      if (stillExists) return;
      const fallbackProj = mentorOverview.students[0]?.project_id;
      pushToast('该课题已被学生移除，已自动同步至最新课题列表', 'default');
      if (fallbackProj && fallbackProj !== projectId) {
        navigate(`/mentor/projects/${fallbackProj}/experiments?tab=progress`, { replace: true });
      } else {
        navigate('/mentor/overview', { replace: true });
      }
    }
  }, [error, mentorOverview, projectId, navigate, pushToast]);

  useEffect(() => {
    if (mentorOverview?.notifications) {
      markProjectNoticesRead(projectId, mentorOverview.notifications, {
        studentId: inspect?.student_id,
        studentName: inspect?.student_name,
      });
    }
  }, [
    projectId,
    mentorOverview?.notifications,
    inspect?.student_id,
    inspect?.student_name,
    markProjectNoticesRead,
  ]);

  const verdictMut = useMutation({
    mutationFn: (payload: { target_ref: string; category: string; content: string }) =>
      createFeedback(projectId, payload),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: qk.mentorInspect(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.mentorOverview() });
      void queryClient.invalidateQueries({ queryKey: qk.feedbacks(projectId) });
      pushToast('已提交阶段验收意见，阶段进度视图已更新', 'success');
    },
    onError: (err) => {
      const action = classifyApiError(err, { scene: 'mentor' });
      pushToast(
        action.kind === 'error_state' || action.kind === 'toast'
          ? action.message
          : '提交阶段验收结论失败',
        'error',
      );
    },
  });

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
        message={action.kind === 'error_state' ? action.message : '加载学生选题与实验核查记录失败'}
        traceId={action.kind === 'error_state' ? action.traceId : undefined}
        onRetry={() => void refetch()}
      />
    );
  }

  const activeExp =
    inspect.experiments.find((e) => e.id === (selectedExpId || experimentId)) ||
    inspect.experiments[inspect.experiments.length - 1];

  const privateAction = privateError ? classifyApiError(privateError) : null;
  const stages = inspect.stages ?? [];
  const sharedStageFiles = inspect.shared_stage_files ?? [];
  const modeLabel = inspect.mentor_mode ? MODE_LABELS[inspect.mentor_mode] : '课题规划';
  const hasCollapsibleRationale = Boolean(inspect.selected_candidate || inspect.fixed_analysis);

  const jumpToGuidance = (target: string, category: string) => {
    const qs = new URLSearchParams({ target, category });
    navigate(`/mentor/projects/${projectId}/guidance?${qs.toString()}`);
  };

  const toggleStageDetail = (stageId: string) => {
    setExpandedStageIds((prev) => ({ ...prev, [stageId]: !prev[stageId] }));
  };

  return (
    <div>
      <div className="mb-3.5 flex items-center gap-2 rounded-[8px] border border-[#c9dbf3] bg-[var(--primary-soft)] px-3.5 py-2 text-[12px] text-[var(--primary-navy)]">
        <ShieldCheck className="h-4 w-4 shrink-0" />
        <span>
          <strong>权限边界声明：</strong>
          仅显示学生已同步的实验与已提交的报告，以及已确认的选题与阶段工作进度；导师端不可修改原始记录，学生批注、笔记与草稿对导师不可见。
        </span>
      </div>

      <div className="mb-[18px] flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="app-page-title text-[20px] font-bold text-[var(--navy-dark)]">
            选题进度与实验核查 · {inspect.student_name}
          </h1>
          <p className="mt-[3px] text-[12.5px] text-[var(--muted)]">
            课题：{inspect.project_name} · 完成度 {inspect.completion_pct ?? 0}% · 最近同步：
            {inspect.last_synced_at || '暂无'}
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
            给予指导建议
          </button>
        </div>
      </div>

      <div className="mb-4 inline-flex flex-wrap gap-[3px] rounded-[8px] bg-[#eaeff5] p-[3px]">
        <button
          type="button"
          onClick={() => setInspectTab('progress')}
          className={`rounded-[6px] px-3.5 py-1.5 text-[12.5px] font-semibold ${
            inspectTab === 'progress'
              ? 'bg-white text-[var(--primary-navy)] shadow-[var(--shadow-sm)]'
              : 'text-[var(--ink-secondary)]'
          }`}
        >
          选题与工作进度 ({stages.length})
        </button>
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
      ) : inspectTab === 'progress' ? (
        <div className="space-y-4">
          {/* Student Topic Selection Detail Card (Rationale collapsed by default) */}
          <div className="rounded-[12px] border border-[var(--line)] bg-white p-5 shadow-[var(--shadow-sm)]">
            <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <Target className="h-4 w-4 text-[var(--primary-navy)]" />
                <h2 className="text-[15px] font-bold text-[var(--navy-dark)]">学生选题与方向定位</h2>
                <StatusTag tone="blue">{modeLabel}</StatusTag>
              </div>
              <div className="flex flex-wrap items-center gap-2">
                {hasCollapsibleRationale && (
                  <button
                    type="button"
                    aria-expanded={rationaleOpen}
                    onClick={() => setRationaleOpen((v) => !v)}
                    className="inline-flex items-center gap-1 rounded-[6px] border border-[#93b4dc] bg-[#f4f8fe] px-3 py-1 text-[12px] font-medium text-[var(--primary-navy)] hover:bg-[#e8f1fd]"
                  >
                    {rationaleOpen ? (
                      <>
                        <ChevronUp className="h-3.5 w-3.5" />
                        收起选题依据
                      </>
                    ) : (
                      <>
                        <ChevronDown className="h-3.5 w-3.5" />
                        展开选题依据
                      </>
                    )}
                  </button>
                )}
                <button
                  type="button"
                  onClick={() =>
                    jumpToGuidance(
                      `选题方向：${(inspect.selected_candidate_title || inspect.selected_question).slice(0, 26)}`,
                      '选题建议',
                    )
                  }
                  className="inline-flex items-center gap-1 rounded-[6px] border border-[#e6b8b7] bg-[#fff6f6] px-3 py-1 text-[12px] font-medium text-[var(--crimson)] hover:bg-[#fdecec]"
                >
                  <MessageSquarePlus className="h-3.5 w-3.5" />
                  针对选题给建议
                </button>
              </div>
            </div>

            <div className="grid grid-cols-2 gap-3.5 text-[12.5px]">
              <div className="rounded-[9px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3.5">
                <div className="mb-1 text-[11.5px] font-semibold text-[var(--muted)]">
                  当前核心研究问题 / 选定方向
                </div>
                <div className="font-semibold text-[var(--navy-dark)]">
                  {inspect.selected_candidate_title || inspect.selected_question}
                </div>
                {inspect.selected_candidate_title &&
                  inspect.selected_question !== inspect.selected_candidate_title && (
                    <div className="mt-1 text-[12px] text-[var(--ink-secondary)]">
                      研究问题：{inspect.selected_question}
                    </div>
                  )}
                {inspect.keywords && (
                  <div className="mt-2 text-[11.5px] text-[var(--muted)]">
                    关键词：{inspect.keywords}
                  </div>
                )}
              </div>

              <div className="rounded-[9px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3.5">
                <div className="mb-1 text-[11.5px] font-semibold text-[var(--muted)]">
                  导师课题要求与资源边界
                </div>
                <div className="text-[var(--ink)]">
                  {inspect.mentor_topic_detail || '暂未填写额外导师范围说明'}
                </div>
                <div className="mt-2 flex flex-wrap gap-3 text-[11.5px] text-[var(--muted)]">
                  <span>算力：{inspect.gpu_spec || '未登记'}</span>
                  <span>发展倾向：{inspect.career_goal || '未登记'}</span>
                  <span>已入库文献：{inspect.paper_count} 篇</span>
                </div>
              </div>
            </div>

            {/* Topic Modification & Switching History inside the student's bound page */}
            <div className="mt-3.5 rounded-[9px] border border-[#dce6f2] bg-[#f8fbff] p-3.5 text-[12px]">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <strong className="text-[var(--navy-dark)]">
                  课题修改与切换记录（{inspect.student_name}）
                </strong>
                {(inspect.related_projects?.length ?? 0) > 1 && (
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="text-[11px] text-[var(--muted)]">名下关联课题查看：</span>
                    {inspect.related_projects?.map((rp) => (
                      <button
                        key={rp.project_id}
                        type="button"
                        onClick={() =>
                          navigate(`/mentor/projects/${rp.project_id}/experiments?tab=progress`)
                        }
                        className={`rounded-[5px] border px-2 py-0.5 text-[11px] font-medium ${
                          rp.project_id === projectId
                            ? 'border-[var(--primary-navy)] bg-[var(--primary-navy)] text-white'
                            : 'border-[var(--line-strong)] bg-white text-[var(--ink-secondary)] hover:border-[var(--primary-navy)]'
                        }`}
                      >
                        {rp.project_name}
                      </button>
                    ))}
                  </div>
                )}
              </div>
              {(inspect.topic_history?.length ?? 0) > 0 ? (
                <div className="mt-2 space-y-1.5">
                  {inspect.topic_history?.slice(0, 6).map((tc) => (
                    <div
                      key={tc.id}
                      className="flex flex-wrap items-center justify-between gap-2 rounded-[6px] border border-[var(--line)] bg-white px-2.5 py-1.5 text-[11.5px]"
                    >
                      <div className="min-w-0">
                        <span className="mr-1.5 rounded bg-[var(--primary-soft)] px-1.5 py-0.5 text-[10.5px] font-semibold text-[var(--primary-navy)]">
                          {tc.action === 'switched'
                            ? '课题切换'
                            : tc.action === 'manual_updated'
                              ? '课题修改'
                              : tc.action === 'unselected'
                                ? '取消选题'
                                : tc.action === 'project_created'
                                  ? '新增课题'
                                  : tc.action === 'project_deleted'
                                    ? '移除课题'
                                    : '选定课题'}
                        </span>
                        <strong className="text-[var(--navy-dark)]">{tc.current_title}</strong>
                        {tc.previous_title && tc.previous_title !== tc.current_title && (
                          <span className="ml-1.5 text-[var(--muted)]">
                            （原：{tc.previous_title}）
                          </span>
                        )}
                      </div>
                      <span className="shrink-0 text-[11px] text-[var(--muted)]">
                        {tc.changed_at}
                      </span>
                    </div>
                  ))}
                </div>
              ) : (
                <div className="mt-1 text-[11.5px] text-[var(--muted)]">
                  当前选定方向：{inspect.selected_candidate_title || inspect.selected_question}（暂无换题记录；后续若学生修改或重新选题将在此展示，无需新建外部学生标签）。
                </div>
              )}
            </div>

            {/* Hidden by default until mentor clicks "展开选题依据与实验基准" */}
            {rationaleOpen && (
              <div className="mt-3.5 space-y-3 border-t border-[var(--line)] pt-3.5">
                {inspect.fixed_analysis && (
                  <div className="rounded-[9px] border border-[#d7e3f4] bg-[#f8fbff] p-3.5 text-[12px]">
                    <div className="font-bold text-[var(--navy-dark)]">
                      指定课题实现路线摘要（模型 {inspect.fixed_analysis.model_used}）
                    </div>
                    <p className="mt-1 text-[var(--ink-secondary)]">
                      <strong>研究意义：</strong>
                      {inspect.fixed_analysis.academic_significance}
                    </p>
                    {inspect.fixed_analysis.implementation_steps.length > 0 && (
                      <div className="mt-1.5 text-[var(--ink-secondary)]">
                        <strong>核心实现步骤：</strong>
                        {inspect.fixed_analysis.implementation_steps
                          .map((st) => st.step_title)
                          .join(' → ')}
                      </div>
                    )}
                  </div>
                )}

                {inspect.selected_candidate && (
                  <div className="space-y-2 rounded-[9px] border border-[#dce6f2] bg-[#f8fbff] p-3.5 text-[12px]">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <strong className="text-[var(--navy-dark)]">
                        为什么选该方向 · 选题依据（{inspect.selected_candidate.code}）
                      </strong>
                      {inspect.selected_candidate.composite_score !== null && (
                        <StatusTag tone="blue">
                          综合参考分 {inspect.selected_candidate.composite_score.toFixed(2)}
                        </StatusTag>
                      )}
                    </div>
                    {inspect.selected_candidate.derived_from_gap && (
                      <div className="text-[var(--primary-navy)]">
                        <strong>源自研究空白：</strong>
                        {inspect.selected_candidate.derived_from_gap}
                      </div>
                    )}
                    {inspect.selected_candidate.what_to_research && (
                      <div className="text-[var(--ink-secondary)]">
                        <strong className="text-[var(--ink)]">做什么研究：</strong>
                        {inspect.selected_candidate.what_to_research}
                      </div>
                    )}
                    {inspect.selected_candidate.how_to_research && (
                      <div className="text-[var(--ink-secondary)]">
                        <strong className="text-[var(--ink)]">怎么做研究：</strong>
                        {inspect.selected_candidate.how_to_research}
                      </div>
                    )}
                    {inspect.selected_candidate.evidence_links &&
                      inspect.selected_candidate.evidence_links.length > 0 && (
                        <EvidenceLinksPanel
                          projectId={projectId}
                          links={inspect.selected_candidate.evidence_links}
                          mode="mentor"
                          title="导师可核查原文摘录（判断文献是否支持该选题结论）"
                          onMentorReviewEvidence={(ev) =>
                            jumpToGuidance(
                              `选题依据 ${ev.ref_id}${ev.page_no ? ` p.${ev.page_no}` : ''}`,
                              '选题依据核验',
                            )
                          }
                        />
                      )}
                  </div>
                )}
              </div>
            )}
          </div>

          {/* Stage Work Progress Table (Stage details opened on-demand via 详情 tag) */}
          <div className="rounded-[12px] border border-[var(--line)] bg-white p-5 shadow-[var(--shadow-sm)]">
            <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
              <div>
                <h2 className="text-[15px] font-bold text-[var(--navy-dark)]">
                  阶段工作计划与执行进度{inspect.current_version ? `（版本 ${inspect.current_version}）` : ''}
                </h2>
                <p className="text-[12px] text-[var(--muted)]">
                  {stages.length > 0
                    ? `已共享排期完成度 ${inspect.completion_pct ?? 0}% · 点击「详情」查看工作进度与成果文件`
                    : '仅显示学生明确共享的排期快照'}
                </p>
              </div>
            </div>

            {stages.length === 0 ? (
              <EmptyState
                title="暂无已共享的阶段排期"
                description="学生明确分享排期快照后，将在这里显示；单独分享文件不会公开排期。"
              />
            ) : (
              <div className="overflow-x-auto rounded-[9px] border border-[var(--line)]">
                <table className="w-full border-collapse text-left text-[12.5px]">
                  <thead>
                    <tr className="border-b border-[var(--line)] bg-[#f7f9fc] text-[11.5px] font-semibold text-[var(--muted)]">
                      <th className="px-3.5 py-2.5">阶段编号</th>
                      <th className="px-3.5 py-2.5">阶段目标与预期交付物</th>
                      <th className="px-3.5 py-2.5">计划周期</th>
                      <th className="px-3.5 py-2.5">当前状态</th>
                      <th className="px-3.5 py-2.5">进展说明</th>
                      <th className="px-3.5 py-2.5">指导操作</th>
                    </tr>
                  </thead>
                  <tbody>
                    {stages.map((st) => {
                      const badge = statusBadge(st.status);
                      const isExpanded = Boolean(expandedStageIds[st.id]);
                      const delivCount = st.deliverables?.length ?? 0;
                      return (
                        <tr
                          key={st.id}
                          className="border-b border-[#eef2f6] last:border-b-0 hover:bg-[#fafcfe]"
                        >
                          <td className="px-3.5 py-2.5 align-top font-mono font-semibold text-[var(--navy-dark)]">
                            {st.task_code}
                          </td>
                          <td className="max-w-[450px] px-3.5 py-2.5 align-top">
                            <div className="font-semibold text-[var(--navy-dark)]">{st.title}</div>
                            <div className="mt-0.5 text-[11.5px] text-[var(--muted)]">
                              预期交付物：{st.deliverable}
                            </div>

                            <div className="mt-1.5 flex flex-wrap items-center gap-1.5 text-[11px]">
                              <button
                                type="button"
                                aria-label={`${st.task_code} 详情`}
                                aria-expanded={isExpanded}
                                onClick={() => toggleStageDetail(st.id)}
                                className={`inline-flex items-center gap-1 rounded border px-2 py-0.5 font-semibold transition-colors ${
                                  isExpanded
                                    ? 'border-[var(--primary-navy)] bg-[var(--primary-navy)] text-white'
                                    : 'border-[#93b4dc] bg-[#f4f8fe] text-[var(--primary-navy)] hover:bg-[#e8f1fd]'
                                }`}
                              >
                                {isExpanded ? '收起详情' : '详情'}
                                {delivCount > 0 && (
                                  <span
                                    className={`rounded-full px-1 text-[10px] ${
                                      isExpanded
                                        ? 'bg-white/25 text-white'
                                        : 'bg-[var(--teal)] text-white'
                                    }`}
                                  >
                                    {delivCount}
                                  </span>
                                )}
                              </button>
                              {delivCount > 0 && !isExpanded && (
                                <span className="text-[11px] font-medium text-[var(--teal)]">
                                  已提交：{st.deliverables?.map((d) => d.filename).join('、')}
                                </span>
                              )}
                              {st.quick_validation && !isExpanded && (
                                <span className="inline-flex items-center gap-0.5 rounded bg-[#e6f7f4] px-1.5 py-0.5 text-[10.5px] text-[var(--teal)]">
                                  <Zap className="h-2.5 w-2.5" />
                                  含快检
                                </span>
                              )}
                            </div>

                            {isExpanded && (
                              <div className="mt-2.5 space-y-2 rounded-[8px] border border-[#dce6f2] bg-[#f8fbff] p-2.5">
                                {st.quick_validation && (
                                  <div className="rounded-[6px] border border-[#b7e4dc] bg-[#f3fbf9] px-2.5 py-1.5 text-[11px] text-[var(--ink)]">
                                    <strong className="text-[var(--teal)]">⚡ 可行性快检：</strong>
                                    {st.quick_validation}
                                  </div>
                                )}
                                {st.work_milestones && st.work_milestones.length > 0 && (
                                  <div className="rounded-[6px] border border-[var(--line)] bg-white px-2.5 py-1.5 text-[11px] text-[var(--ink-secondary)]">
                                    <div className="mb-0.5 font-semibold text-[var(--navy-dark)]">
                                      📋 细致工作进程：
                                    </div>
                                    <ul className="space-y-0.5">
                                      {st.work_milestones.map((m, idx) => (
                                        <li key={idx}>• {m}</li>
                                      ))}
                                    </ul>
                                  </div>
                                )}
                                {st.detailed_work && (
                                  <div className="rounded-[6px] border border-[var(--line)] bg-white px-2.5 py-1.5 text-[11px] text-[var(--ink-secondary)]">
                                    <strong className="text-[var(--navy-dark)]">🔬 详细工作内容：</strong>
                                    {st.detailed_work}
                                  </div>
                                )}
                                <AcceptanceCriteriaBox verification={st.verification} />
                                <StageDeliverablesBox
                                  projectId={projectId}
                                  stageId={st.id}
                                  taskCode={st.task_code}
                                  deliverables={st.deliverables}
                                  mode="mentor"
                                  compact
                                />
                              </div>
                            )}
                          </td>
                          <td className="px-3.5 py-2.5 align-top text-[12px]">{st.week_range}</td>
                          <td className="px-3.5 py-2.5 align-top">
                            <StatusTag tone={badge.tone}>{badge.label}</StatusTag>
                          </td>
                          <td className="px-3.5 py-2.5 align-top text-[12px] text-[var(--ink-secondary)]">
                            {st.progress_note || '—'}
                          </td>
                          <td className="px-3.5 py-2.5 align-top">
                            <div className="flex flex-col items-start gap-1.5">
                              <button
                                type="button"
                                disabled={verdictMut.isPending}
                                onClick={() =>
                                  verdictMut.mutate({
                                    target_ref: `阶段验收 ${st.task_code}`,
                                    category: '阶段验收通过',
                                    content: `阶段 ${st.task_code}「${st.title}」交付成果符合验收标准，验收通过，可进入后续阶段。`,
                                  })
                                }
                                className="inline-flex items-center gap-1 rounded-[6px] border border-[#b7e4dc] bg-[#f3fbf9] px-2.5 py-1 text-[11.5px] font-medium text-[var(--teal)] hover:bg-[#e5f6f3]"
                              >
                                <CheckCircle2 className="h-3 w-3" />
                                验收通过
                              </button>
                              <button
                                type="button"
                                disabled={verdictMut.isPending}
                                onClick={() =>
                                  verdictMut.mutate({
                                    target_ref: `阶段验收 ${st.task_code}`,
                                    category: '阶段验收退回',
                                    content: `请对照 ${st.task_code} 验收条件与算力约束补充实验结果并重新提交交付物，修改后复核。`,
                                  })
                                }
                                className="inline-flex items-center gap-1 rounded-[6px] border border-[#f3d19e] bg-[var(--amber-soft)] px-2.5 py-1 text-[11.5px] font-medium text-[var(--amber)] hover:bg-[#fbe8c7]"
                              >
                                <RotateCcw className="h-3 w-3" />
                                要求补充修改
                              </button>
                              <button
                                type="button"
                                onClick={() =>
                                  jumpToGuidance(`计划任务 ${st.task_code}`, '进度提醒')
                                }
                                className="rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[11.5px] font-medium text-[var(--crimson)] hover:bg-[var(--surface-hover)]"
                              >
                                详细建议
                              </button>
                              {delivCount > 0 && (
                                <button
                                  type="button"
                                  onClick={() =>
                                    jumpToGuidance(
                                      `阶段成果 ${st.task_code}（${st.deliverables?.[0]?.filename ?? ''}）`,
                                      '成果审阅',
                                    )
                                  }
                                  className="rounded-[6px] border border-[#93b4dc] bg-[#f4f8fe] px-2.5 py-1 text-[11px] font-medium text-[var(--primary-navy)] hover:bg-[#e8f1fd]"
                                >
                                  针对成果给建议
                                </button>
                              )}
                            </div>
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
            )}
          </div>

          {sharedStageFiles.length > 0 && (
            <section aria-label="单独共享的阶段文件" className="rounded-[12px] border border-[var(--line)] bg-white p-5 shadow-[var(--shadow-sm)]">
              <h2 className="mb-2 text-[15px] font-bold text-[var(--navy-dark)]">单独共享的阶段文件</h2>
              <StageDeliverablesBox
                projectId={projectId}
                taskCode=""
                deliverables={sharedStageFiles}
                mode="mentor"
                compact
              />
            </section>
          )}

          {/* Collapsible Schedule Version History (collapsed by default) */}
          {inspect.schedule_versions && inspect.schedule_versions.length > 0 && (
            <div className="rounded-[12px] border border-[var(--line)] bg-white p-5 shadow-[var(--shadow-sm)]">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <History className="h-4 w-4 text-[var(--primary-navy)]" />
                  <h2 className="text-[15px] font-bold text-[var(--navy-dark)]">
                    排期版本变更追踪（共 {inspect.schedule_versions.length} 个版本）
                  </h2>
                </div>
                <button
                  type="button"
                  aria-expanded={versionsOpen}
                  onClick={() => setVersionsOpen((v) => !v)}
                  className="inline-flex items-center gap-1 rounded-[6px] border border-[var(--line-strong)] bg-white px-3 py-1 text-[12px] font-medium text-[var(--primary-navy)] hover:bg-[var(--surface-hover)]"
                >
                  {versionsOpen ? (
                    <>
                      <ChevronUp className="h-3.5 w-3.5" />
                      收起版本差异
                    </>
                  ) : (
                    <>
                      <ChevronDown className="h-3.5 w-3.5" />
                      展开版本差异
                    </>
                  )}
                </button>
              </div>
              {versionsOpen && (
                <div className="mt-3 space-y-2.5 border-t border-[var(--line)] pt-3">
                  {inspect.schedule_versions.map((ver) => (
                    <div
                      key={ver.id}
                      className="rounded-[9px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3"
                    >
                      <div className="flex flex-wrap items-center justify-between gap-2 text-[12px]">
                        <div className="flex items-center gap-2">
                          <StatusTag tone="blue">{ver.version_tag}</StatusTag>
                          <strong className="text-[var(--navy-dark)]">{ver.change_summary}</strong>
                        </div>
                        <span className="text-[11px] text-[var(--muted)]">{ver.created_at}</span>
                      </div>
                      <VersionDiffSummaryBox diff={ver.diff_from_previous} />
                    </div>
                  ))}
                </div>
              )}
            </div>
          )}
        </div>
      ) : inspectTab === 'reports' ? (
        inspect.reports.length === 0 ? (
          <EmptyState title="暂无已提交报告" description="学生尚未提交阶段报告供审阅。" />
        ) : (
          <div className="space-y-3.5">
            {inspect.reports.map((rep) => {
              const highlighted = reportParam === rep.id;
              return (
                <div
                  key={rep.id}
                  className={`rounded-[12px] border bg-white px-5 py-[18px] shadow-[var(--shadow-sm)] ${
                    highlighted ? 'border-[var(--primary-navy)] ring-2 ring-[#dce8f8]' : 'border-[var(--line)]'
                  }`}
                >
                  <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
                    <div className="flex flex-wrap items-center gap-2">
                      <h3 className="text-[15.5px] font-bold text-[var(--navy-dark)]">{rep.title}</h3>
                      {rep.model_used && <StatusTag tone="blue">模型：{rep.model_used}</StatusTag>}
                    </div>
                    <div className="flex items-center gap-2">
                      <StatusTag tone="green">已提交冻结 · {rep.submitted_at || '只读'}</StatusTag>
                      <button
                        type="button"
                        onClick={() => jumpToGuidance(rep.title, '实验设计')}
                        className="rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[11.5px] font-medium text-[var(--crimson)] hover:bg-[var(--surface-hover)]"
                      >
                        给建议
                      </button>
                    </div>
                  </div>
                  <div className="space-y-2.5 text-[12.5px] leading-[1.75] text-[var(--ink)]">
                    <div>
                      <strong className="text-[var(--navy-dark)]">1. 研究背景与研究方式：</strong>
                      <div className="mt-0.5 whitespace-pre-line">
                        <CitationText
                          text={rep.background_md}
                          projectId={projectId}
                          citations={rep.citations}
                        />
                      </div>
                    </div>
                    <div>
                      <strong className="text-[var(--navy-dark)]">2. 阶段成果与实验结果：</strong>
                      <div className="mt-0.5 whitespace-pre-line">
                        <CitationText
                          text={rep.results_md}
                          projectId={projectId}
                          citations={rep.citations}
                        />
                      </div>
                    </div>
                    <div>
                      <strong className="text-[var(--navy-dark)]">3. 下一步研究计划：</strong>
                      <div className="mt-0.5 whitespace-pre-line">
                        <CitationText
                          text={rep.next_plan_md}
                          projectId={projectId}
                          citations={rep.citations}
                        />
                      </div>
                    </div>
                  </div>
                  <div className="mt-2.5 text-[11.5px] text-[var(--muted)]">
                    冻结实验版本：{rep.bound_exp_versions.join('、') || '无'}
                  </div>
                </div>
              );
            })}
          </div>
        )
      ) : (
        <div className="grid grid-cols-[minmax(0,1.65fr)_minmax(300px,1fr)] items-start gap-4">
          {activeExp ? (
            <div className="rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
              {inspect.experiments.length > 1 && (
                <div className="mb-3 flex flex-wrap items-center gap-1.5 border-b border-[var(--line)] pb-3 text-[12px]">
                  <span className="text-[var(--muted)]">切换学生实验成果批次：</span>
                  {inspect.experiments.map((exp) => (
                    <button
                      key={exp.id}
                      type="button"
                      onClick={() => setSelectedExpId(exp.id)}
                      className={`rounded-[6px] border px-2.5 py-1 font-mono text-[11.5px] font-semibold ${
                        activeExp.id === exp.id
                          ? 'border-[var(--primary-navy)] bg-[var(--primary-soft)] text-[var(--primary-navy)]'
                          : 'border-[var(--line)] bg-white text-[var(--ink-secondary)] hover:bg-[var(--surface-hover)]'
                      }`}
                    >
                      {exp.exp_code} {exp.version_tag}
                    </button>
                  ))}
                </div>
              )}
              <div className="mb-3.5 flex items-center justify-between gap-3">
                <div>
                  <h3 className="text-[16px] font-bold text-[var(--navy-dark)]">{activeExp.title}</h3>
                  <div className="text-[12px] text-[var(--muted)]">
                    {activeExp.version_tag} · 同步于 {activeExp.synced_at || activeExp.created_at}
                  </div>
                </div>
                <div className="flex items-center gap-2">
                  <StatusTag tone="green">数据集校验一致</StatusTag>
                  <button
                    type="button"
                    onClick={() =>
                      jumpToGuidance(
                        `实验 ${activeExp.exp_code} ${activeExp.version_tag}`,
                        '实验设计',
                      )
                    }
                    className="rounded-[6px] border border-[var(--line-strong)] bg-white px-2.5 py-1 text-[11.5px] font-medium text-[var(--crimson)] hover:bg-[var(--surface-hover)]"
                  >
                    对此实验给建议
                  </button>
                </div>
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
              <div className="mb-2 flex items-center justify-between">
                <h3 className="text-[14px] font-bold text-[var(--navy-dark)]">当前选题与进度摘要</h3>
                <button
                  type="button"
                  onClick={() => setInspectTab('progress')}
                  className="text-[11.5px] font-medium text-[var(--primary-navy)] hover:underline"
                >
                  查看全部阶段 →
                </button>
              </div>
              <div className="space-y-1 text-[12.5px] leading-[1.9]">
                <div>选题模式：{modeLabel}</div>
                <div>选定问题：{inspect.selected_question}</div>
                <div>整体进度：{inspect.completion_pct ?? 0}%（{stages.length} 个阶段任务）</div>
                <div>已读文献：{inspect.paper_count} 篇</div>
              </div>
            </div>

            <div className="rounded-[12px] border border-[var(--line)] bg-[var(--surface-subtle)] px-4 py-3.5">
              <h3 className="mb-2 text-[14px] font-bold text-[var(--navy-dark)]">权限说明</h3>
              <p className="text-[12px] leading-[1.7] text-[var(--ink-secondary)]">
                导师端可查看已确认的选题方向、阶段计划、关联实验档案与提交的报告；学生的个人草稿笔记保持独立，指导建议以独立记录下发，不修改原始实验数据。
              </p>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
