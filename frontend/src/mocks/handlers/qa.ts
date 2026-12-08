import { http } from 'msw';
import { getMockDb, recomputeProjectStats, saveMockSourceTask } from '@/mocks/state';
import { API_ERROR_CODES, type QaStreamRequest } from '@/types/api';
import type { CitationRef, QaMessage, QaPlanningIdeaPayload } from '@/types/domain';
import { fail, isMentorRequest, ok, resolveProjectOrError } from './common';
import { importMockQaIdeaToPlanning } from './planningAndExec';

function buildSseFrame(event: string, data: unknown): string {
  return `event: ${event}\ndata: ${JSON.stringify(data)}\n\n`;
}

export const qaHandlers = [
  http.get('/api/v1/projects/:id/qa/sessions', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const archived = new URL(request.url).searchParams.get('archived') === 'true';
    return ok(resolved.project.qa_sessions.filter((s) => !s.deleted_at && Boolean(s.archived) === archived));
  }),

  http.patch('/api/v1/projects/:id/qa/sessions/:sid', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const s = resolved.project.qa_sessions.find((s) => s.id === params.sid && !s.deleted_at);
    if (!s) return fail(404, API_ERROR_CODES.NOT_FOUND, '会话不存在');
    const body = await request.json() as { archived: boolean };
    if (typeof body.archived !== 'boolean') return fail(400, API_ERROR_CODES.BAD_REQUEST, '归档参数无效');
    s.archived = body.archived;
    s.updated_at = new Date().toISOString();
    return ok(s);
  }),

  http.delete('/api/v1/projects/:id/qa/sessions/:sid', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const s = resolved.project.qa_sessions.find((s) => s.id === params.sid && !s.deleted_at);
    if (!s) return fail(404, API_ERROR_CODES.NOT_FOUND, '会话不存在');
    s.deleted_at = new Date().toISOString();
    return ok({ id: s.id, deleted: true });
  }),

  http.get('/api/v1/projects/:id/qa/sessions/:sid/messages', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const sid = params.sid as string;
    if (!resolved.project.qa_sessions.some((s) => s.id === sid && !s.deleted_at)) return fail(404, API_ERROR_CODES.NOT_FOUND, '会话不存在');
    return ok(resolved.project.qa_messages[sid] || []);
  }),

  http.post('/api/v1/projects/:id/qa/messages/:mid/convert', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    if (isMentorRequest(request)) return fail(403, 40302, '当前身份无权执行此操作');
    const project = resolved.project;
    const mid = params.mid as string;
    const body = (await request.json()) as { target: 'note' | 'task' | 'planning' } & QaPlanningIdeaPayload;

    if (body.target === 'planning') {
      const imported = importMockQaIdeaToPlanning(project, { ...body, message_id: mid });
      if ('error' in imported) return imported.error;
      return ok(imported.data);
    }

    let targetMsg: QaMessage | undefined;
    for (const msgs of Object.values(project.qa_messages)) {
      targetMsg = msgs.find((m) => m.id === mid);
      if (targetMsg) break;
    }
    if (!targetMsg) return fail(404, API_ERROR_CODES.NOT_FOUND, '问答消息不存在');
    if (targetMsg.role !== 'assistant' || targetMsg.status !== 'completed') {
      return fail(400, API_ERROR_CODES.BAD_REQUEST, '仅已完成的回答可转存');
    }
    const messages = project.qa_messages[targetMsg.session_id] ?? [];
    const question = messages.slice(0, messages.findIndex((msg) => msg.id === mid)).reverse()
      .find((msg) => msg.role === 'user' && (!targetMsg.client_request_id || msg.client_request_id === targetMsg.client_request_id))?.content ?? '';
    const shortQuestion = question.trim().replace(/\s+/g, ' ').slice(0, 64);

    if (body.target === 'task') {
      const title = shortQuestion ? `验证科研问答结论：${shortQuestion}` : '验证科研问答结论';
      const task = saveMockSourceTask(project, 'qa', mid, title, '记录验证过程、指标与结论', '由科研问答转为任务');
      return ok({ target: 'task', created_id: task.id, title: task.title });
    }

    if (body.target === 'note') {
      const noteId = `n-qa-${mid}`;
      const existing = project.notes.find((note) => note.id === noteId);
      if (existing) return ok({ target: 'note', created_id: noteId, title: existing.title });
      const title = shortQuestion ? `问答整理 · ${shortQuestion}` : '科研问答整理';
      const refs = new Set<string>();
      for (const citation of targetMsg.citations) {
        if (citation.kind !== 'paper' || !citation.verified || !citation.page_no) continue;
        const paper = project.papers.find((p) => p.id === citation.target_id && p.parse_status !== 'deleted' && p.parse_status !== 'deleting');
        if (paper) refs.add(`${paper.code} p.${citation.page_no}`);
      }
      project.notes.unshift({
        id: noteId,
        project_id: project.overview.id,
        note_type: 'experiment',
        title,
        source_message_id: mid,
        task_ref: '',
        paper_refs: [...refs],
        goal: question,
        setup: '',
        observation: targetMsg.content,
        next_step: '',
        is_private: true,
        updated_at: '刚刚',
      });
      recomputeProjectStats(project);
      return ok({ target: 'note', created_id: noteId, title });
    }

    return fail(400, API_ERROR_CODES.BAD_REQUEST, '转存目标无效');
  }),

  http.post('/api/v1/projects/:id/qa/stream', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const project = resolved.project;
    const db = getMockDb();

    const body = (await request.json()) as QaStreamRequest;
    const queryText = body.query?.trim() || '';
    if (!queryText) {
      return fail(400, API_ERROR_CODES.BAD_REQUEST, '问题不能为空');
    }

    const requestKey = `${project.overview.id}:${body.client_request_id}`;
    if (queryText.includes('[409]') || db.in_flight_qa_keys.has(requestKey)) {
      return fail(409, API_ERROR_CODES.CONFLICT, '同一请求正在处理中，请稍候');
    }

    if (queryText.includes('[502]')) {
      return fail(502, API_ERROR_CODES.RAG_UNAVAILABLE, '内部检索服务暂不可用');
    }

    db.in_flight_qa_keys.add(requestKey);

    const sessionId = body.session_id || `qs-${crypto.randomUUID()}`;
    if (body.session_id && !project.qa_sessions.some((s) => s.id === sessionId && !s.deleted_at && !s.archived)) {
      db.in_flight_qa_keys.delete(requestKey);
      return fail(404, API_ERROR_CODES.NOT_FOUND, '会话不存在或已归档');
    }
    if (!body.session_id) project.qa_sessions.unshift({ id: sessionId, project_id: project.overview.id, title: queryText.slice(0, 50), updated_at: new Date().toISOString(), archived: false });
    if (!project.qa_messages[sessionId]) {
      project.qa_messages[sessionId] = [];
    }

    const userMsgId = `u-${Date.now().toString(36)}`;
    const assistantMsgId = `a-${Date.now().toString(36)}`;
    const firstPaper = project.papers.find((p) => p.parse_status === 'ready') || project.papers[0];
    const firstExp = project.experiments[0];

    const isFallback = queryText.includes('[fallback]') || queryText.includes('主备切换');
    const isFail = queryText.includes('[fail]') || queryText.includes('中断');
    const isUnverified = queryText.includes('[unverified]') || queryText.includes('未核实');

    const citations: CitationRef[] = [];
    if (firstPaper) {
      citations.push({
        kind: 'paper',
        target_id: firstPaper.id,
        label: `${firstPaper.code} p.4`,
        page_no: 4,
        excerpt: `${firstPaper.focus}（${firstPaper.dataset_info}）`,
        verified: true,
      });
    }
    if (firstExp) {
      citations.push({
        kind: 'experiment',
        target_id: firstExp.id,
        label: `实验 ${firstExp.exp_code} ${firstExp.version_tag}`,
        version_tag: firstExp.version_tag,
        excerpt: firstExp.summary,
        verified: true,
      });
    }
    if (isUnverified && firstPaper) {
      citations.push({
        kind: 'paper',
        target_id: firstPaper.id,
        label: `${firstPaper.code} p.99`,
        page_no: 99,
        excerpt: '未在本次证据中找到第 99 页记录',
        verified: false,
      });
    }

    const tier =
      body.model_tier_override ||
      (queryText.includes('脚本') || queryText.includes('代码')
        ? 'code'
        : queryText.includes('对比')
          ? 'long_context'
          : 'reasoning');

    const modelName =
      body.model_override && body.model_override !== 'auto'
        ? body.model_override
        : tier === 'code'
          ? 'qwen-coder-plus'
          : tier === 'long_context'
            ? 'qwen-long'
            : tier === 'light'
              ? 'deepseek-chat'
              : 'deepseek-reasoner';
    const isGeneralMathOrCode =
      /1\s*\+\s*1|等于几|快速排序|python|fibonacci|hello/i.test(queryText) &&
      !/论文|文献|e01|e02|e03|p\./i.test(queryText);
    if (isGeneralMathOrCode) {
      citations.length = 0;
    }

    const answerMarkdown = isGeneralMathOrCode
      ? /1\s*\+\s*1/.test(queryText)
        ? `1 + 1 = **2**。`
        : `这是通用问题回答示例：可直接依据通用学科与编程知识为你解答「${queryText}」。`
      : isUnverified && firstPaper
        ? `结合 **${project.overview.code}** 已有资料整理如下：\n\n1. 可优先依据 [[paper:${firstPaper.id}:4|${firstPaper.code} p.4]] 固定单条独立测试口径；\n2. 另检测到越界页码示例 [[paper:${firstPaper.id}:99|${firstPaper.code} p.99]]（标记为待核实）。`
        : `结合 **${project.overview.code}** 已有文献与实验记录整理如下：\n\n1. 建议依据 ${
            firstPaper ? `[[paper:${firstPaper.id}:4|${firstPaper.code} p.4]]` : '本课题文献'
          } 统一单条独立测试条件；\n2. 结合 ${
            firstExp ? `[[exp:${firstExp.id}:${firstExp.version_tag}|实验 ${firstExp.exp_code} ${firstExp.version_tag}]]` : '实验基线'
          }，将“查询重写”与“缩减候选数量”拆为两组单变量对照实验，分别评估召回率与耗时变化。`;

    const encoder = new TextEncoder();
    const stream = new ReadableStream<Uint8Array>({
      async start(controller) {
        const push = (event: string, data: unknown) => {
          controller.enqueue(encoder.encode(buildSseFrame(event, data)));
        };
        const delay = (ms: number) => new Promise((r) => setTimeout(r, ms));

        try {
          push('trace', {
            step: 1,
            session_id: sessionId,
            message_id: assistantMsgId,
            name: '任务识别',
            status: 'done',
            detail: `识别通道：${tier}`,
            model_tier: 'light',
            latency_ms: 38,
          });
          await delay(80);

          push('trace', {
            step: 2,
            name: '课题检索',
            status: 'done',
            detail: `${project.overview.code} 独立库 · 命中章节缓存`,
            cache_hit: true,
            latency_ms: 54,
          });
          await delay(80);

          push('trace', {
            step: 3,
            name: '模型分析',
            status: isFallback ? 'fallback' : 'running',
            detail: isFallback ? `主通道超时，已切换备用模型 ${modelName}` : `调用模型 ${modelName}`,
            model_tier: tier,
            model_name: modelName,
          });
          await delay(90);

          const chunks = [
            answerMarkdown.slice(0, Math.floor(answerMarkdown.length / 2)),
            answerMarkdown.slice(Math.floor(answerMarkdown.length / 2)),
          ];

          push('delta', { text: chunks[0] });
          await delay(90);

          if (isFail) {
            push('done', {
              status: 'failed',
              code: 50301,
              session_id: sessionId,
              message_id: assistantMsgId,
              model_tier: tier,
              model_name: modelName,
              latency_ms: 340,
              tokens_in: 540,
              tokens_out: 48,
              cost_cny: null,
              cost_complete: false,
              is_mock: true,
            });
            controller.close();
            return;
          }

          push('delta', { text: chunks[1] });
          await delay(70);

          push('trace', {
            step: 3,
            name: '模型分析',
            status: isFallback ? 'fallback' : 'done',
            detail: isFallback ? `备用模型 ${modelName} 生成完成` : `${modelName} 生成完成`,
            model_tier: tier,
            model_name: modelName,
            latency_ms: 820,
          });
          push('trace', {
            step: 4,
            name: '来源核对',
            status: 'done',
            detail: isUnverified ? '发现 1 条待核实页码' : '页码与实验版本已核验',
            latency_ms: 65,
          });

          push('citations', { citations });

          const donePayload = {
            status: 'completed' as const,
            session_id: sessionId,
            message_id: assistantMsgId,
            model_tier: tier,
            model_name: modelName,
            latency_ms: 1080,
            tokens_in: 1120,
            tokens_out: 260,
            cost_cny: 0.0084,
            cost_complete: true,
            is_mock: true,
          };

          project.qa_messages[sessionId]?.push(
            {
              id: userMsgId,
              session_id: sessionId,
              client_request_id: body.client_request_id,
              role: 'user',
              status: 'completed',
              content: queryText,
              citations: [],
              trace: [],
              created_at: '刚刚',
            },
            {
              id: assistantMsgId,
              session_id: sessionId,
              client_request_id: body.client_request_id,
              role: 'assistant',
              status: 'completed',
              content: answerMarkdown,
              citations,
              trace: [
                { step: 1, name: '任务识别', status: 'done', detail: `识别通道：${tier}`, model_tier: 'light', latency_ms: 38 },
                { step: 2, name: '课题检索', status: 'done', detail: `${project.overview.code} 独立库 · 命中章节缓存`, cache_hit: true, latency_ms: 54 },
                { step: 3, name: '模型分析', status: isFallback ? 'fallback' : 'done', detail: isFallback ? `备用模型 ${modelName} 生成完成` : `${modelName} 生成完成`, model_tier: tier, model_name: modelName, latency_ms: 820 },
                { step: 4, name: '来源核对', status: 'done', detail: isUnverified ? '发现 1 条待核实页码' : '页码与实验版本已核验', latency_ms: 65 },
              ],
              model_tier: tier,
              model_name: modelName,
              latency_ms: 1080,
              tokens_in: 1120,
              tokens_out: 260,
              cost_cny: 0.0084,
              cost_complete: true,
              is_mock: true,
              created_at: '刚刚',
            },
          );

          push('done', donePayload);
          controller.close();
        } finally {
          db.in_flight_qa_keys.delete(requestKey);
        }
      },
    });

    return new Response(stream, {
      status: 200,
      headers: {
        'Content-Type': 'text/event-stream; charset=utf-8',
        'Cache-Control': 'no-cache',
      },
    });
  }),
];
