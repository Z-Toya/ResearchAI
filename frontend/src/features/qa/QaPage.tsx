import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Archive, ArrowRight, CheckCircle2, Send, Sparkles, Square } from 'lucide-react';
import { useEffect, useState, type FormEvent } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { ErrorState } from '@/components/common/ErrorState';
import { StatusTag } from '@/components/common/StatusTag';
import { AnswerBubble } from '@/components/copilot/AnswerBubble';
import { Dialog, DialogContent } from '@/components/ui/Dialog';
import { useProjectId } from '@/hooks/useProjectId';
import { useQaStream } from '@/hooks/useQaStream';
import { listAIModels } from '@/services/api/ai';
import { listAnnotations } from '@/services/api/annotations';
import { listExperiments } from '@/services/api/experiments';
import { listNotes } from '@/services/api/notes';
import { listPapers } from '@/services/api/papers';
import { getPlanningConfig } from '@/services/api/planning';
import {
  convertQaMessage,
  listQaMessages,
  listQaSessions,
  pushQaIdeaToPlanning,
} from '@/services/api/qa';
import { classifyApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { useUiStore } from '@/stores/useUiStore';
import type { QaConvertResult, QaMessage, QaPlanningIdeaPayload } from '@/types/domain';

function cleanQaTextForPlanning(raw: string): string {
  return raw
    .replace(/\[\[(?:paper|exp):[^|\]]+\|([^\]]+)\]\]/g, '[$1]')
    .replace(/^#{1,6}\s*/gm, '')
    .replace(/\*\*/g, '')
    .replace(/`/g, '')
    .replace(/\s+/g, ' ')
    .trim();
}

function suggestIdeaTitleFromTurn(question: string, answer: string, isFixedMode: boolean): string {
  const cleanQ = question
    .trim()
    .replace(/[？?。！!；;\s]+$/g, '')
    .replace(/^(请问|请帮我分析|帮我分析|请分析|如何|怎么|怎样|能否|能不能|结合[^，,：:]*[，,：:])\s*/, '')
    .slice(0, 56);
  const base = cleanQ || cleanQaTextForPlanning(answer).split(/[。；：:\n]/)[0]?.trim().slice(0, 56) || '';
  if (!base) return '';
  if (isFixedMode && !/方法|方案|策略|机制/.test(base)) {
    return `${base} · 实现方案`;
  }
  return base;
}
import { SessionRail } from './SessionRail';

const PRESET_QUESTIONS = [
  '对比论文A和论文B的实验条件，整理公平对比所需的控制变量',
  '根据 E02 结果，加入查询重写后如何把总延迟控制在 80ms 内？',
  '结合 E01、E02 数据生成本周组会汇报要点',
];

export function QaPage() {
  const projectId = useProjectId();
  const { sessionId: paramSessionId } = useParams<{ sessionId?: string }>();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const pushToast = useUiStore((s) => s.pushToast);

  const [queryInput, setQueryInput] = useState('');
  const [showArchived, setShowArchived] = useState(false);
  const [includePapers, setIncludePapers] = useState(true);
  const [includeNotes, setIncludeNotes] = useState(true);
  const [includeExps, setIncludeExps] = useState(true);
  const [includeConditions, setIncludeConditions] = useState(true);
  const [selectedModelId, setSelectedModelId] = useState<string>('');

  // QA -> Research Planning idea dialog & banner state
  const [ideaDialogOpen, setIdeaDialogOpen] = useState(false);
  const [ideaMessageId, setIdeaMessageId] = useState<string>('');
  const [ideaTitle, setIdeaTitle] = useState('');
  const [ideaSummary, setIdeaSummary] = useState('');
  const [ideaKeywords, setIdeaKeywords] = useState('');
  const [ideaAutoSelect, setIdeaAutoSelect] = useState(false);
  const [lastImportedIdea, setLastImportedIdea] = useState<QaConvertResult | null>(null);

  const { data: aiModels = [] } = useQuery({
    queryKey: ['ai-models'],
    queryFn: () => listAIModels(),
  });
  const selectableModels = (() => {
    const liveOnes = aiModels.filter((m) => m.mode === 'live');
    const source = liveOnes.length > 0 ? liveOnes : aiModels;
    const seen = new Set<string>();
    return source.filter((m) => {
      const key = (m.model_name || m.id).toLowerCase();
      if (seen.has(key)) return false;
      seen.add(key);
      return true;
    });
  })();

  const { data: planningConfig } = useQuery({
    queryKey: qk.planningConfig(projectId),
    queryFn: () => getPlanningConfig(projectId),
  });

  const { data: papers = [] } = useQuery({
    queryKey: qk.papers(projectId),
    queryFn: () => listPapers(projectId),
  });
  const { data: notes = [] } = useQuery({
    queryKey: qk.notes(projectId),
    queryFn: () => listNotes(projectId),
  });
  const { data: annotations = [] } = useQuery({
    queryKey: qk.annotations(projectId),
    queryFn: () => listAnnotations(projectId),
  });
  const { data: experiments = [] } = useQuery({
    queryKey: qk.experiments(projectId),
    queryFn: () => listExperiments(projectId),
  });

  const { data: sessions = [], isLoading: sessionsLoading, isError: sessionsFailed, refetch: refetchSessions } = useQuery({
    queryKey: qk.qaSessions(projectId),
    queryFn: () => listQaSessions(projectId),
  });

  const { data: archivedSessions = [], isLoading: archivedLoading, isError: archivedFailed, refetch: refetchArchived } = useQuery({
    queryKey: qk.qaArchivedSessions(projectId), queryFn: () => listQaSessions(projectId, true),
  });
  const activeSessionId = paramSessionId === 'new' ? undefined : paramSessionId || sessions[0]?.id;
  const isArchived = archivedSessions.some((s) => s.id === activeSessionId);

  const {
    data: messages = [],
    error: messagesError,
    refetch,
  } = useQuery({
    queryKey: qk.qaMessages(projectId, activeSessionId ?? 'none'),
    queryFn: () => listQaMessages(projectId, activeSessionId!),
    enabled: Boolean(activeSessionId),
  });

  const { streamState, sendQuery, cancel, regenerate, reset } = useQaStream(projectId, activeSessionId);
  const selectSession = (id?: string) => {
    reset();
    setQueryInput('');
    navigate(`/student/${projectId}/qa/${id ?? 'new'}`);
  };
  useEffect(() => {
    const id = streamState.session_id;
    if (id && (!paramSessionId || paramSessionId === 'new') && streamState.status !== 'streaming') {
      navigate(`/student/${projectId}/qa/${id}`, { replace: true });
    }
  }, [paramSessionId, navigate, projectId, streamState.session_id, streamState.status]);

  const isFixedMode = planningConfig?.mentor_mode === 'fixed';

  const convertMut = useMutation({
    mutationFn: ({ messageId, target }: { messageId: string; target: 'note' | 'task' }) =>
      convertQaMessage(projectId, messageId, target),
    onSuccess: (res) => {
      void queryClient.invalidateQueries({ queryKey: qk.notes(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.schedule(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.scheduleVersions(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.planningStagesDraft(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      pushToast(res.target === 'note' ? '已存入研究笔记' : '已添加至任务列表', 'success');
    },
    onError: (err) => {
      const action = classifyApiError(err);
      pushToast(action.kind === 'error_state' || action.kind === 'toast' || action.kind === 'not_implemented' ? action.message : '转存失败', 'error');
    },
  });

  const importIdeaMut = useMutation({
    mutationFn: async (vars: { messageId?: string; payload: QaPlanningIdeaPayload }) => {
      if (vars.messageId) {
        return convertQaMessage(projectId, vars.messageId, 'planning', vars.payload);
      }
      return pushQaIdeaToPlanning(projectId, vars.payload);
    },
    onSuccess: (res) => {
      void queryClient.invalidateQueries({ queryKey: ['p', projectId, 'candidates'] });
      void queryClient.invalidateQueries({ queryKey: qk.planningConfig(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.planningStagesDraft(projectId) });
      void queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) });
      setLastImportedIdea(res);
      setIdeaDialogOpen(false);
      pushToast(
        res.candidate_kind === 'method'
          ? `已作为具体实现方法输入科研规划：${res.title}`
          : `已将问答灵感输入科研规划：${res.title}`,
        'success',
      );
    },
    onError: (err) => {
      const action = classifyApiError(err);
      pushToast(
        action.kind === 'error_state' || action.kind === 'toast' || action.kind === 'not_implemented'
          ? action.message
          : '输入科研规划失败',
        'error',
      );
    },
  });

  const openPlanningIdeaDialog = (sourceMsg?: QaMessage) => {
    if (sourceMsg) {
      const msgIdx = messages.findIndex((m) => m.id === sourceMsg.id);
      const userQuestion =
        msgIdx > 0
          ? [...messages.slice(0, msgIdx)]
              .reverse()
              .find(
                (m) =>
                  m.role === 'user' &&
                  (!sourceMsg.client_request_id || m.client_request_id === sourceMsg.client_request_id),
              )?.content ?? ''
          : '';
      setIdeaMessageId(sourceMsg.id);
      setIdeaTitle(suggestIdeaTitleFromTurn(userQuestion, sourceMsg.content, isFixedMode));
      setIdeaSummary(cleanQaTextForPlanning(sourceMsg.content).slice(0, 360));
    } else {
      const latestAssistant = [...messages]
        .reverse()
        .find((m) => m.role === 'assistant' && m.status === 'completed');
      const latestUser = [...messages].reverse().find((m) => m.role === 'user');
      setIdeaMessageId('');
      setIdeaTitle(
        latestAssistant
          ? suggestIdeaTitleFromTurn(latestUser?.content ?? '', latestAssistant.content, isFixedMode)
          : '',
      );
      setIdeaSummary(latestAssistant ? cleanQaTextForPlanning(latestAssistant.content).slice(0, 360) : '');
    }
    setIdeaKeywords('');
    setIdeaAutoSelect(false);
    setIdeaDialogOpen(true);
  };

  const handleSubmitIdea = (e: FormEvent) => {
    e.preventDefault();
    const title = ideaTitle.trim();
    const summary = ideaSummary.trim();
    if (!ideaMessageId && !title && !summary) {
      pushToast('请填写要输入科研规划的好想法名称或实现思路', 'error');
      return;
    }
    importIdeaMut.mutate({
      messageId: ideaMessageId || undefined,
      payload: {
        session_id: activeSessionId,
        title: title || undefined,
        idea_summary: summary || undefined,
        keywords: ideaKeywords.trim() || undefined,
        auto_select: ideaAutoSelect,
      },
    });
  };

  const buildScope = () => ({
    paper_ids: includePapers ? papers.filter((p) => p.parse_status === 'ready').map((p) => p.id) : [],
    note_ids: includeNotes ? notes.map((n) => n.id) : [],
    experiment_ids: includeExps ? experiments.map((e) => e.id) : [],
    include_conditions: includeConditions,
  });

  const handleSend = (text?: string, regenMessageId?: string) => {
    const q = (text ?? queryInput).trim();
    if (!q || streamState.status === 'streaming' || isArchived) return;
    if (!text) setQueryInput('');
    void sendQuery({
      query: q,
      scope: buildScope(),
      model_tier_override: null,
      model_override: selectedModelId || null,
      regenerate_message_id: regenMessageId ?? null,
    });
  };

  if (messagesError) {
    const action = classifyApiError(messagesError);
    return (
      <ErrorState
        message={action.kind === 'error_state' ? action.message : '加载问答历史失败'}
        traceId={action.kind === 'error_state' ? action.traceId : undefined}
        onRetry={() => void refetch()}
      />
    );
  }

  const activeCitations =
    streamState.citations.length > 0
      ? streamState.citations
      : [...messages].reverse().find((m) => m.role === 'assistant' && m.citations.length > 0)
          ?.citations ?? [];

  const isStreaming = streamState.status === 'streaming';
  const trackedStreamMsgId = streamState.done_meta?.message_id ?? streamState.message_id;
  const alreadyPersisted = Boolean(
    trackedStreamMsgId && messages.some((m) => m.id === trackedStreamMsgId),
  );

  return (
    <div>
      <div className="mb-[18px] flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="app-page-title text-[20px] font-bold text-[var(--navy-dark)]">科研问答</h1>
          <p className="mt-[3px] text-[12.5px] text-[var(--muted)]">
            支持数学、编程、学术概念解释与写作等通用问答，同时按需结合本课题文献、笔记与实验记录核验引用作答
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={() => openPlanningIdeaDialog()}
            className="inline-flex items-center gap-1.5 rounded-[7px] border border-[#b9d6cf] bg-[#eef8f5] px-[13px] py-[6.5px] text-[12.5px] font-semibold text-[#156352] hover:bg-[#dff2ec]"
          >
            <Sparkles className="h-3.5 w-3.5" />
            好想法输入科研规划
          </button>
          <button
            type="button"
            onClick={() => navigate('/router/pipeline')}
            className="rounded-[7px] border border-[var(--line-strong)] bg-white px-[13px] py-[6.5px] text-[12.5px] font-medium hover:bg-[var(--surface-hover)]"
          >
            模型路由详情
          </button>
        <button type="button" aria-pressed={showArchived} onClick={() => setShowArchived((v) => !v)}
          className="inline-flex items-center gap-1.5 rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-2 text-[12px] hover:bg-[var(--surface-hover)]">
          <Archive className="h-4 w-4" />{showArchived ? '返回最近会话' : '归档会话'}
        </button>
        </div>
      </div>

      {lastImportedIdea && (
        <div className="mb-4 flex flex-wrap items-center justify-between gap-3 rounded-[10px] border border-[#b9d6cf] bg-[#f3faf8] px-4 py-3 text-[12.5px] text-[#145345]">
          <div className="flex items-center gap-2">
            <CheckCircle2 className="h-4 w-4 shrink-0 text-[#156352]" />
            <span>
              已将科研问答想法
              <strong className="mx-1 font-semibold text-[var(--navy-dark)]">「{lastImportedIdea.title}」</strong>
              作为
              {lastImportedIdea.candidate_kind === 'method' ? '具体实现方法' : '候选研究课题'}
              输入科研规划
              {lastImportedIdea.is_selected ? '（已直接设为当前选定方案）' : '（已完成实况三维评分并加入候选池）'}。
            </span>
          </div>
          <button
            type="button"
            onClick={() =>
              navigate(lastImportedIdea.destination_path || `/student/${projectId}/planning/candidates`)
            }
            className="inline-flex items-center gap-1 rounded-[6px] bg-[#156352] px-3 py-1.5 text-[12px] font-medium text-white hover:bg-[#104d40]"
          >
            前往科研规划查看
            <ArrowRight className="h-3.5 w-3.5" />
          </button>
        </div>
      )}

      <div className="grid grid-cols-[230px_minmax(0,1fr)_280px] items-start gap-4">
        <div className="rounded-[12px] border border-[var(--line)] bg-white px-4 py-3.5 shadow-[var(--shadow-sm)]">
          <SessionRail projectId={projectId} sessions={showArchived ? archivedSessions : sessions} activeId={activeSessionId}
            archived={showArchived} disabled={isStreaming} loading={showArchived ? archivedLoading : sessionsLoading}
            failed={showArchived ? archivedFailed : sessionsFailed} onSelect={selectSession}
            onRetry={() => void (showArchived ? refetchArchived() : refetchSessions())} />
          <div className="mb-2.5 text-[13.5px] font-bold text-[var(--navy-dark)]">课题引用范围</div>
          <div className="space-y-2 text-[12px]">
            <label className="flex items-center gap-2">
              <input
                type="checkbox"
                checked={includePapers}
                onChange={(e) => setIncludePapers(e.target.checked)}
              />
              <span>课题文献 ({papers.length}篇)</span>
            </label>
            <label className="flex items-center gap-2">
              <input
                type="checkbox"
                checked={includeNotes}
                onChange={(e) => setIncludeNotes(e.target.checked)}
              />
              <span>批注与笔记 ({annotations.length + notes.length}条)</span>
            </label>
            <label className="flex items-center gap-2">
              <input
                type="checkbox"
                checked={includeExps}
                onChange={(e) => setIncludeExps(e.target.checked)}
              />
              <span>实验记录 ({experiments.length}个版本)</span>
            </label>
            <label
              className="flex items-center gap-2"
              title="自动带入算力、课题要求、已选定课题方案及隐藏的文献精读拆解与研究空白档案"
            >
              <input
                type="checkbox"
                checked={includeConditions}
                onChange={(e) => setIncludeConditions(e.target.checked)}
              />
              <span>算力、课题条件与隐藏选题档案</span>
            </label>
          </div>

          <div className="my-3 h-px bg-[var(--line)]" />

          <label className="mb-1.5 block text-[12px] font-semibold text-[var(--ink-secondary)]">
            模型选用
          </label>
          <select
            aria-label="模型选用"
            value={selectedModelId}
            onChange={(e) => setSelectedModelId(e.target.value)}
            className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-2.5 py-1.5 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
          >
            <option value="">自动选择</option>
            {selectableModels.map((m) => {
              const actualName = m.model_name || m.id;
              return (
                <option key={m.id} value={m.id}>
                  {actualName}
                  {m.mode === 'simulated' ? '（模拟）' : ''}
                </option>
              );
            })}
          </select>
        </div>

        <div className="flex min-h-[520px] flex-col rounded-[12px] border border-[var(--line)] bg-white px-5 py-[18px] shadow-[var(--shadow-sm)]">
          <div className="flex-1">
            {messages.map((m, index) => (
              <AnswerBubble
                key={m.id}
                projectId={projectId}
                role={m.role}
                content={m.content}
                status={m.status}
                trace={m.trace}
                citations={m.citations}
                model_tier={m.model_tier}
                model_name={m.model_name}
                latency_ms={m.latency_ms}
                tokens_in={m.tokens_in}
                tokens_out={m.tokens_out}
                cost_cny={m.cost_cny}
                cost_complete={m.cost_complete}
                is_mock={m.is_mock}
                created_at={m.created_at}
                converting={convertMut.isPending || importIdeaMut.isPending}
                onConvertPlanning={
                  m.role === 'assistant' ? () => openPlanningIdeaDialog(m) : undefined
                }
                error_message={m.error_message}
                onRegenerate={m.role === 'assistant' && (m.status === 'failed' || m.status === 'cancelled') && !isStreaming && !isArchived
                  ? () => {
                    const question = messages.slice(0, index).reverse().find((item) => item.role === 'user');
                    if (question) handleSend(question.content, m.id);
                  } : undefined}
                onConvertNote={
                  m.role === 'assistant'
                    ? () => convertMut.mutate({ messageId: m.id, target: 'note' })
                    : undefined
                }
                onConvertTask={
                  m.role === 'assistant'
                    ? () => convertMut.mutate({ messageId: m.id, target: 'task' })
                    : undefined
                }
              />
            ))}

            {streamState.status !== 'idle' && !alreadyPersisted && (
              <>
                <AnswerBubble
                  projectId={projectId}
                  role="user"
                  content={streamState.query}
                  status="completed"
                  created_at="刚刚"
                />
                <AnswerBubble
                  projectId={projectId}
                  role="assistant"
                  content={streamState.content}
                  status={streamState.status === 'streaming' ? 'running' : streamState.status === 'completed' ? 'completed' : streamState.status === 'cancelled' ? 'cancelled' : 'failed'}
                  trace={streamState.trace}
                  citations={streamState.citations}
                  model_tier={streamState.done_meta?.model_tier}
                  model_name={streamState.done_meta?.model_name ?? streamState.model_name ?? undefined}
                  latency_ms={streamState.done_meta?.latency_ms}
                  tokens_in={streamState.done_meta?.tokens_in}
                  tokens_out={streamState.done_meta?.tokens_out}
                  cost_cny={streamState.done_meta?.cost_cny}
                  cost_complete={streamState.done_meta?.cost_complete}
                  is_mock={streamState.done_meta?.is_mock}
                  error_message={streamState.error_message}
                  converting={importIdeaMut.isPending}
                  onConvertPlanning={
                    streamState.status === 'completed' && streamState.done_meta?.message_id
                      ? () =>
                          openPlanningIdeaDialog({
                            id: streamState.done_meta!.message_id,
                            session_id: streamState.done_meta!.session_id,
                            role: 'assistant',
                            status: 'completed',
                            content: streamState.content,
                            citations: streamState.citations,
                            trace: streamState.trace,
                            created_at: '刚刚',
                          })
                      : undefined
                  }
                  onRegenerate={regenerate}
                />
              </>
            )}
          </div>

          {isArchived ? <p className="mt-3 border-t pt-3 text-xs text-[var(--muted)]">此会话已归档。请在左侧恢复后继续讨论。</p> : <div className="mt-2 border-t border-[var(--line)] pt-3">
            <div className="mb-2.5 flex flex-wrap gap-2">
              {PRESET_QUESTIONS.map((q) => (
                <button
                  key={q}
                  type="button"
                  disabled={isStreaming}
                  onClick={() => handleSend(q)}
                  className="rounded-[6px] border border-[var(--line)] bg-[var(--surface-subtle)] px-2.5 py-1 text-[12px] hover:bg-[var(--surface-hover)]"
                >
                  {q}
                </button>
              ))}
            </div>

            <div className="flex items-center gap-2">
              <input
                value={queryInput}
                onChange={(e) => setQueryInput(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' && !e.shiftKey) {
                    e.preventDefault();
                    handleSend();
                  }
                }}
                placeholder="输入任意通用问题（数学/编程/概念解释）或本课题文献与实验问题…"
                className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-2 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
              />
              {isStreaming ? (
                <button
                  type="button"
                  onClick={cancel}
                  className="inline-flex shrink-0 items-center gap-1 rounded-[7px] bg-[var(--crimson)] px-3.5 py-2 text-[12.5px] font-medium text-white"
                >
                  <Square className="h-3.5 w-3.5" />
                  停止
                </button>
              ) : (
                <button
                  type="button"
                  onClick={() => handleSend()}
                  className="inline-flex shrink-0 items-center gap-1 rounded-[7px] bg-[var(--primary-navy)] px-4 py-2 text-[12.5px] font-medium text-white hover:bg-[#163a69]"
                >
                  <Send className="h-3.5 w-3.5" />
                  发送
                </button>
              )}
            </div>
          </div>}
        </div>

        <div className="rounded-[12px] border border-[var(--line)] bg-white px-4 py-3.5 shadow-[var(--shadow-sm)]">
          <div className="mb-2.5 text-[13.5px] font-bold text-[var(--navy-dark)]">本轮引用来源</div>
          {activeCitations.length === 0 ? (
            <p className="text-[12px] text-[var(--muted)]">提问后将在此展示已核验的原文页码与实验版本。</p>
          ) : (
            <div className="space-y-2.5">
              {activeCitations.map((cit, i) => (
                <button
                  key={`${cit.target_id}-${i}`}
                  type="button"
                  disabled={cit.source_removed || !cit.verified}
                  onClick={() => {
                    if (cit.kind === 'paper') {
                      navigate(
                        `/student/${projectId}/literature/reader/${cit.target_id}?page=${cit.page_no ?? 1}`,
                      );
                    } else if (cit.kind === 'experiment') {
                      navigate(`/student/${projectId}/experiments/archives/${cit.target_id}`);
                    }
                  }}
                  className="block w-full rounded-[10px] border border-[var(--line)] bg-[var(--surface-subtle)] p-3 text-left hover:border-[#93b4dc] disabled:cursor-default disabled:opacity-75"
                >
                  <div className="flex items-center justify-between gap-2">
                    <StatusTag
                      tone={
                        cit.source_removed
                          ? 'neutral'
                          : !cit.verified
                            ? 'amber'
                            : cit.kind === 'experiment'
                              ? 'teal'
                              : 'blue'
                      }
                    >
                      <span className={cit.source_removed ? 'line-through' : ''}>{cit.label}</span>
                    </StatusTag>
                    <span className="text-[11px] font-medium text-[var(--primary-navy)]">
                      {cit.source_removed
                        ? '来源已移除'
                        : !cit.verified
                          ? '待核实'
                          : cit.kind === 'experiment'
                            ? '数据'
                            : '原文'}
                    </span>
                  </div>
                  <p className="mt-1.5 text-[11.5px] text-[var(--ink)]">{cit.excerpt}</p>
                </button>
              ))}
            </div>
          )}
        </div>
      </div>

      <Dialog open={ideaDialogOpen} onOpenChange={setIdeaDialogOpen}>
        <DialogContent
          title={isFixedMode ? '将问答好想法输入科研规划（实现方法）' : '将科研问答好想法输入科研规划'}
          description={
            isFixedMode
              ? '当前为「老师已指定具体课题」模式：该好想法将作为具体实现方法输入科研规划并按课题实况评估适配度，不会覆盖原定课题名称。'
              : '将该好想法直接输入科研规划候选池，系统会自动绑定问答中的核验文献页码并按课题算力、数据与发展倾向计算三维评分。'
          }
          maxWidth="max-w-xl"
        >
          <form onSubmit={handleSubmitIdea} className="space-y-3.5 text-[12.5px]">
            {isFixedMode && planningConfig?.mentor_topic_detail && (
              <div className="rounded-[8px] border border-[var(--line)] bg-[var(--surface-subtle)] px-3 py-2 text-[12px] text-[var(--ink-secondary)]">
                既定课题题目：<strong className="text-[var(--navy-dark)]">{planningConfig.mentor_topic_detail}</strong>
              </div>
            )}

            <div>
              <label
                htmlFor="qa-idea-title"
                className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]"
              >
                {isFixedMode ? '实现方法名称' : '研究想法 / 候选课题名称'}
              </label>
              <input
                id="qa-idea-title"
                value={ideaTitle}
                onChange={(e) => setIdeaTitle(e.target.value)}
                placeholder={
                  isFixedMode
                    ? '例如：基于页面布局感知的动态视觉 Token 预算重排方案'
                    : '例如：面向低延迟单卡环境的两阶段查询重写与轻量重排研究'
                }
                className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-2 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
              />
            </div>

            <div>
              <label
                htmlFor="qa-idea-summary"
                className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]"
              >
                核心思路与实验验证设想
              </label>
              <textarea
                id="qa-idea-summary"
                rows={4}
                value={ideaSummary}
                onChange={(e) => setIdeaSummary(e.target.value)}
                placeholder="简要描述从科研问答中获得的关键改进点、对照实验做法或预期指标收益…"
                className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-2 text-[12.5px] leading-relaxed outline-none focus:border-[var(--primary-navy)]"
              />
            </div>

            <div>
              <label
                htmlFor="qa-idea-keywords"
                className="mb-1 block text-[12px] font-semibold text-[var(--ink-secondary)]"
              >
                补充规划关键词（可选，自动合并至选题分析信息）
              </label>
              <input
                id="qa-idea-keywords"
                value={ideaKeywords}
                onChange={(e) => setIdeaKeywords(e.target.value)}
                placeholder="多个关键词用逗号分隔，例如：查询重写，单变量消融，低延迟"
                className="w-full rounded-[7px] border border-[var(--line-strong)] bg-white px-3 py-2 text-[12.5px] outline-none focus:border-[var(--primary-navy)]"
              />
            </div>

            <label className="flex items-start gap-2 rounded-[8px] border border-[#cde2dc] bg-[#f4faf8] px-3 py-2.5 text-[12px] text-[var(--ink)]">
              <input
                type="checkbox"
                checked={ideaAutoSelect}
                onChange={(e) => setIdeaAutoSelect(e.target.checked)}
                className="mt-0.5"
              />
              <span>
                直接设为当前选定{isFixedMode ? '实现方法' : '课题方向'}（勾选后可在科研规划中直接围绕该方案生成阶段排期；不勾选则先放入比选池对比）
              </span>
            </label>

            <div className="flex items-center justify-end gap-2 pt-1">
              <button
                type="button"
                onClick={() => setIdeaDialogOpen(false)}
                className="rounded-[7px] border border-[var(--line-strong)] bg-white px-3.5 py-1.5 text-[12.5px] font-medium hover:bg-[var(--surface-hover)]"
              >
                取消
              </button>
              <button
                type="submit"
                disabled={importIdeaMut.isPending}
                className="inline-flex items-center gap-1.5 rounded-[7px] bg-[var(--primary-navy)] px-4 py-1.5 text-[12.5px] font-medium text-white hover:bg-[#163a69] disabled:opacity-60"
              >
                <Sparkles className="h-3.5 w-3.5" />
                {importIdeaMut.isPending ? '正在输入规划…' : '确认输入科研规划'}
              </button>
            </div>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  );
}
