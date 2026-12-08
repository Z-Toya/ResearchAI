import { http } from 'msw';
import { parseCitationSegments } from '@/components/common/CitationText';
import { recomputeProjectStats } from '@/mocks/state';
import { API_ERROR_CODES } from '@/types/api';
import type { AnnotationItem, NoteItem, PaperItem, SearchHitItem } from '@/types/domain';
import { fail, isMentorRequest, ok, resolveProjectOrError } from './common';

export const literatureAndNotesHandlers = [
  http.get('/api/v1/projects/:id/papers', ({ request, params }) => {
    if (isMentorRequest(request)) {
      return fail(403, API_ERROR_CODES.PRIVATE_CONTENT_FORBIDDEN, '导师端不可查看学生文献原件与台账');
    }
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    return ok(resolved.project.papers.filter((p) => p.parse_status !== 'deleted'));
  }),

  http.post('/api/v1/projects/:id/papers/:pid/file', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const pid = params.pid as string;
    const paper = resolved.project.papers.find(
      (p) => p.id === pid && p.parse_status !== 'deleted',
    );
    if (!paper) {
      return fail(404, API_ERROR_CODES.NOT_FOUND, '文献不存在');
    }
    paper.has_file = true;
    paper.parse_status = 'ready';
    paper.page_count = paper.page_count || 8;
    paper.index_version = Math.max(1, paper.index_version ?? 1);
    return ok(paper, 202);
  }),

  http.post('/api/v1/projects/:id/papers', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const project = resolved.project;

    const formData = await request.formData();
    const file = formData.get('file');
    const titleInput = (formData.get('title') as string | null)?.trim();
    const fileName = file instanceof File ? file.name : (formData.get('filename') as string | null) || 'paper.pdf';
    const normKey = fileName.toLowerCase();

    const existingId = project.paper_hashes[normKey];
    if (existingId) {
      const existing = project.papers.find((p) => p.id === existingId && p.parse_status !== 'deleted');
      if (existing) {
        return fail(409, API_ERROR_CODES.DUPLICATE_PAPER, '该文献已在本课题中', {
          paper_id: existing.id,
          parse_status: existing.parse_status,
        });
      }
    }

    const newId = `p-${Date.now().toString(36)}`;
    const letter = String.fromCharCode(65 + project.papers.length);
    const title = titleInput || fileName.replace(/\.pdf$/i, '') || `新导入论文 ${letter}`;
    const shouldFail = normKey.includes('scan') || normKey.includes('fail');

    const newPaper: PaperItem = {
      id: newId,
      code: `论文${letter}`,
      title,
      authors: '上传解析文献',
      year: '2026',
      venue: 'PDF 原件',
      category: '待分类',
      parse_status: 'pending',
      page_count: null,
      has_file: true,
      dataset_info: '解析完成后提取',
      compute_info: '解析完成后提取',
      focus: '解析完成后提取',
      limitation: '解析完成后提取',
      index_version: 1,
    };

    project.papers.unshift(newPaper);
    project.paper_hashes[normKey] = newId;
    recomputeProjectStats(project);

    // Simulate async parse lifecycle: pending -> processing -> ready/failed
    setTimeout(() => {
      const target = project.papers.find((p) => p.id === newId);
      if (target && target.parse_status === 'pending') {
        target.parse_status = 'processing';
      }
    }, 350);

    setTimeout(() => {
      const target = project.papers.find((p) => p.id === newId);
      if (!target || target.parse_status === 'deleted' || target.parse_status === 'deleting') return;
      if (shouldFail) {
        target.parse_status = 'failed';
        target.last_error = '扫描件无可提取文本，请启用 OCR 或更换可复制文本 PDF';
      } else {
        target.parse_status = 'ready';
        target.has_file = false;
        target.page_count = 8;
        target.dataset_info = '自建评测子集（已提取）';
        target.compute_info = '单卡 RTX 4090';
        target.focus = `${title} 核心方法与实验评测`;
        target.limitation = '需结合本课题参数进一步消融验证';
        project.paper_pages[newId] = [
          {
            page_no: 1,
            heading: '1. 引言与问题定义',
            content: `${title} 提出面向低资源条件下的高效检索与推理优化策略，重点考察准确率与单次延迟的权衡。`,
          },
          {
            page_no: 2,
            heading: '2. 实验设置',
            content: '实验在单卡 RTX 4090 环境下运行，所有延迟数据均按单条请求独立测量。',
          },
        ];
        project.paper_keypoints[newId] = [
          { key: 'focus', label: '研究问题', value: target.focus, page_no: 1, verified: true },
          { key: 'condition', label: '实验条件', value: target.compute_info, page_no: 2, verified: true },
          { key: 'temperature', label: '超参温度', value: '原文未提及，需自行调参验证。', page_no: null, verified: true, is_not_mentioned: true },
        ];
      }
    }, 1100);

    return ok({ paper_id: newId, parse_status: 'pending', paper: newPaper }, 202);
  }),

  http.post('/api/v1/projects/:id/papers/batch', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const project = resolved.project;
    const formData = await request.formData();
    const rawFiles = formData.getAll('files').filter((item): item is File => item instanceof File);
    if (rawFiles.length === 0) {
      return fail(400, API_ERROR_CODES.BAD_REQUEST, '请至少选择 1 份 PDF 文件');
    }
    if (rawFiles.length > 10) {
      return fail(400, API_ERROR_CODES.BAD_REQUEST, '单次最多上传 10 份 PDF 文件');
    }
    let totalBytes = 0;
    for (const f of rawFiles) {
      if (f.size > 32 * 1024 * 1024) {
        return fail(413, 41301, `文件「${f.name}」超过单文件 32MB 上限`);
      }
      totalBytes += f.size;
    }
    if (totalBytes > 100 * 1024 * 1024) {
      return fail(413, 41301, '单次批量上传总大小不能超过 100MB');
    }

    const results: Array<{
      filename: string;
      status: 'accepted' | 'duplicate' | 'invalid';
      paper_id?: string;
      parse_status?: PaperItem['parse_status'];
      message?: string;
      paper?: PaperItem;
    }> = [];
    let accepted = 0;
    let duplicated = 0;
    let rejected = 0;

    rawFiles.forEach((f, idx) => {
      const normKey = f.name.toLowerCase();
      if (!normKey.endsWith('.pdf')) {
        rejected += 1;
        results.push({ filename: f.name, status: 'invalid', message: '仅支持 PDF 格式文件' });
        return;
      }
      const existingId = project.paper_hashes[normKey];
      if (existingId) {
        const existing = project.papers.find((p) => p.id === existingId && p.parse_status !== 'deleted');
        if (existing) {
          duplicated += 1;
          results.push({
            filename: f.name,
            status: 'duplicate',
            paper_id: existing.id,
            parse_status: existing.parse_status,
            message: '该文献已在本课题中',
            paper: existing,
          });
          return;
        }
      }
      const newId = `p-${Date.now().toString(36)}-${idx}`;
      const letter = String.fromCharCode(65 + project.papers.length);
      const title = f.name.replace(/\.pdf$/i, '') || `新导入论文 ${letter}`;
      const newPaper: PaperItem = {
        id: newId,
        code: `论文${letter}`,
        title,
        authors: '上传解析文献',
        year: '2026',
        venue: 'PDF 原件',
        category: '待分类',
        parse_status: 'ready',
        page_count: 8,
        has_file: true,
        dataset_info: '自建评测子集（已提取）',
        compute_info: '单卡 RTX 4090',
        focus: `${title} 核心方法与实验评测`,
        limitation: '需结合本课题参数进一步消融验证',
        index_version: 1,
      };
      project.papers.unshift(newPaper);
      project.paper_hashes[normKey] = newId;
      accepted += 1;
      results.push({
        filename: f.name,
        status: 'accepted',
        paper_id: newId,
        parse_status: 'ready',
        paper: newPaper,
      });
    });

    recomputeProjectStats(project);
    return ok(
      {
        total: rawFiles.length,
        accepted,
        duplicated,
        rejected,
        items: results,
      },
      202,
    );
  }),

  http.get('/api/v1/projects/:id/papers/planning-materials', ({ request, params }) => {
    if (isMentorRequest(request)) return fail(403, API_ERROR_CODES.PRIVATE_CONTENT_FORBIDDEN, '文献资料为学生私有');
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const search = new URL(request.url).searchParams;
    const offset = Number(search.get('offset') ?? 0);
    const limit = Number(search.get('limit') ?? 20);
    const pagesPerPaper = Number(search.get('pages_per_paper') ?? 3);
    if (![offset, limit, pagesPerPaper].every(Number.isSafeInteger) || offset < 0 || limit < 1 || limit > 100 || pagesPerPaper < 1 || pagesPerPaper > 10) return fail(400, API_ERROR_CODES.BAD_REQUEST, '资料参数无效');
    const selected = search.has('paper_ids') ? (search.get('paper_ids') || '').split(',').filter(Boolean) : null;
    const active = resolved.project.papers.filter((paper) => !['deleted', 'deleting'].includes(paper.parse_status));
    if (selected?.some((id) => !active.some((paper) => paper.id === id))) return fail(403, API_ERROR_CODES.PROJECT_FORBIDDEN, '所选文献不属于当前课题');
    const papers = active.filter((paper) => !paper.is_sample && (paper.index_version ?? 0) > 0 && (selected === null || selected.includes(paper.id)));
    return ok({ project_id: params.id, total: papers.length, offset, limit, materials: papers.slice(offset, offset + limit).map((paper) => ({ paper, pages: (resolved.project.paper_pages[paper.id] || []).slice(0, pagesPerPaper).map((page) => ({ page_no: page.page_no, excerpt: Array.from(page.content).slice(0, 1200).join(''), index_version: paper.index_version, truncated: Array.from(page.content).length > 1200 })) })) });
  }),

  http.get('/api/v1/projects/:id/papers/:pid', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const paper = resolved.project.papers.find((p) => p.id === params.pid);
    if (!paper) return fail(404, API_ERROR_CODES.NOT_FOUND, '文献不存在');
    return ok(paper);
  }),

  http.get('/api/v1/projects/:id/papers/:pid/pages', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const pid = params.pid as string;
    const paper = resolved.project.papers.find((p) => p.id === pid);
    if (!paper || paper.parse_status === 'deleted') {
      return fail(404, API_ERROR_CODES.NOT_FOUND, '来源已移除');
    }
    const pages = resolved.project.paper_pages[pid] ?? [
      {
        page_no: 1,
        heading: '1. 论文摘要',
        content: `${paper.title} · ${paper.focus}。`,
      },
    ];
    return ok({
      paper_id: paper.id,
      paper_code: paper.code,
      title: paper.title,
      authors: paper.authors,
      venue: paper.venue,
      year: paper.year,
      page_count: paper.page_count ?? pages.length,
      pages,
    });
  }),

  http.post('/api/v1/projects/:id/papers/:pid/reparse', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const pid = params.pid as string;
    const paper = resolved.project.papers.find((p) => p.id === pid);
    if (!paper) return fail(404, API_ERROR_CODES.NOT_FOUND, '文献不存在');
    paper.parse_status = 'processing';
    paper.last_error = undefined;
    paper.index_version = (paper.index_version ?? 1) + 1;
    setTimeout(() => {
      paper.parse_status = 'ready';
      paper.page_count = paper.page_count ?? 8;
    }, 900);
    return ok(paper);
  }),

  http.delete('/api/v1/projects/:id/papers/:pid', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const pid = params.pid as string;
    const paper = resolved.project.papers.find((p) => p.id === pid);
    if (!paper) return fail(404, API_ERROR_CODES.NOT_FOUND, '文献不存在');
    paper.parse_status = 'deleting';

    // Real deletion preserves user-authored notes and annotations.
    for (const a of resolved.project.annotations) {
      if (a.paper_id === pid) a.source_removed = true;
    }
    for (const note of resolved.project.notes) {
      const removed = new Set(note.removed_paper_refs ?? []);
      for (const raw of note.paper_refs) {
        const ref = raw.trim();
        const codePage = /^(.+?)\s+[pP]\.?(\d+)$/.exec(ref);
        const bare = /^paper:([^:\s]+):(\d+)$/.exec(ref);
        const anchors = parseCitationSegments(ref);
        if (ref === pid || ref === paper.code || codePage?.[1] === paper.code || bare?.[1] === pid ||
            anchors.some((s) => s.type === 'citation' && s.anchor.kind === 'paper' && s.anchor.target_id === pid)) {
          removed.add(raw);
        }
      }
      for (const body of [note.title, note.goal, note.setup, note.observation, note.next_step]) {
        for (const s of parseCitationSegments(body)) {
          if (s.type === 'citation' && s.anchor.kind === 'paper' && s.anchor.target_id === pid) removed.add(s.anchor.label);
        }
      }
      if (removed.size > 0) note.removed_paper_refs = [...removed];
    }

    // Mark historical citations as source_removed
    for (const msgs of Object.values(resolved.project.qa_messages)) {
      for (const msg of msgs) {
        for (const cit of msg.citations) {
          if (cit.kind === 'paper' && cit.target_id === pid) {
            cit.source_removed = true;
          }
        }
      }
    }

    setTimeout(() => {
      paper.parse_status = 'deleted';
      recomputeProjectStats(resolved.project);
    }, 450);

    return ok({ status: 'deleting' }, 202);
  }),

  http.get('/api/v1/projects/:id/papers/:pid/keypoints', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const pid = params.pid as string;
    const paper = resolved.project.papers.find((p) => p.id === pid);
    if (!paper || paper.parse_status === 'deleted') {
      return fail(404, API_ERROR_CODES.NOT_FOUND, '文献不存在或已移除');
    }
    const items = resolved.project.paper_keypoints[pid] ?? [
      { key: 'focus', label: '研究问题', value: paper.focus, page_no: 1, verified: true },
      { key: 'condition', label: '实验条件', value: `${paper.dataset_info} · ${paper.compute_info}`, page_no: 2, verified: true },
      { key: 'limitation', label: '局限性', value: paper.limitation, page_no: 4, verified: true },
      { key: 'temperature', label: '负采样温度参数', value: '原文未提及，需在复现实验中自行验证。', page_no: null, verified: true, is_not_mentioned: true },
    ];
    return ok({ paper_id: pid, items });
  }),

  http.post('/api/v1/projects/:id/papers/compare', async ({ request, params }) => {
    if (isMentorRequest(request)) {
      return fail(403, API_ERROR_CODES.PRIVATE_CONTENT_FORBIDDEN, '该内容为学生私有，不可查看');
    }
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const body = (await request.json().catch(() => ({}))) as { paper_ids?: string[] };
    const project = resolved.project;
    const activePapers = project.papers.filter((p) => p.parse_status !== 'deleted' && p.parse_status !== 'deleting');
    const selected: PaperItem[] = [];
    if (body.paper_ids?.length) {
      for (const id of new Set(body.paper_ids)) {
        const paper = activePapers.find((p) => p.id === id);
        if (!paper) return fail(404, API_ERROR_CODES.NOT_FOUND, '对比文献不存在或已移除');
        selected.push(paper);
      }
    } else {
      selected.push(...activePapers.filter((p) => p.parse_status === 'ready').sort((a, b) => a.code.localeCompare(b.code)).slice(0, 2));
    }
    const normalize = (value: string) => value.replace(/\s+/g, '');
    const [firstReady, secondReady] = selected.filter((p) => p.parse_status === 'ready');
    const dimensions = [
      { dimension: '研究重点', field: 'focus', insight: '对齐研究对象、目标与评价指标。' },
      { dimension: '数据集与条件', field: 'dataset_info', insight: '核对数据版本、划分及评测口径。' },
      { dimension: '算力配置', field: 'compute_info', insight: '比较硬件与训练或推理开销。' },
      { dimension: '方法局限', field: 'limitation', insight: '结合原文缺口确定后续对照实验。' },
    ] as const;

    return ok({
      papers: selected.map((p) => ({
        paper_id: p.id,
        paper_code: p.code,
        title: p.title,
        venue: p.venue,
        year: p.year,
        parse_status: p.parse_status,
        has_file: p.has_file,
      })),
      rows: selected.length ? dimensions.map(({ dimension, field, insight }) => ({
        dimension,
        insight,
        cells: selected.map((p) => {
          const value = p[field].trim();
          const page = p.parse_status === 'ready' && value
            ? project.paper_pages[p.id]?.find(({ content }) => normalize(content).includes(normalize(value)))
            : undefined;
          const awaitingFile = p.parse_status === 'pending' && !p.has_file;
          return {
            paper_id: p.id,
            text: awaitingFile ? '原件待上传' : value || '文献台账暂无记录',
            page_no: page?.page_no,
            verified: !!page,
          };
        }),
      })) : [],
      suggested_topic: firstReady && secondReady
        ? `在统一数据与算力条件下验证「${firstReady.title.slice(0, 40)}」与「${secondReady.title.slice(0, 40)}」的适用差异`
        : '',
    });
  }),

  http.get('/api/v1/projects/:id/search', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const project = resolved.project;
    const url = new URL(request.url);
    const query = (url.searchParams.get('q') || '').trim().toLowerCase();
    const layers = (url.searchParams.get('layers') || 'paper,annotation,note').split(',');

    const hits: SearchHitItem[] = [];
    if (layers.includes('paper')) {
      for (const p of project.papers.filter((x) => x.parse_status === 'ready')) {
        const pages = project.paper_pages[p.id] ?? [];
        for (const pg of pages) {
          if (!query || pg.content.toLowerCase().includes(query) || p.title.toLowerCase().includes(query) || query.includes('检索')) {
            hits.push({
              id: `hit-${p.id}-${pg.page_no}`,
              layer: 'paper',
              target_id: p.id,
              label: `${p.code} p.${pg.page_no}`,
              page_no: pg.page_no,
              highlight_id: pg.highlights?.[0]?.id,
              excerpt: pg.content.slice(0, 72) + (pg.content.length > 72 ? '…' : ''),
            });
            break;
          }
        }
      }
    }

    if (layers.includes('tag')) {
      for (const paper of project.papers) {
        if (paper.parse_status === 'deleted' || paper.parse_status === 'deleting') continue;
        const matched = (paper.tags ?? []).filter((tag) => tag.toLowerCase().includes(query));
        if (matched.length > 0) hits.push({id: `tag-${paper.id}`, layer: 'tag', target_id: paper.id, label: `${paper.code} · ${paper.title}`, excerpt: matched.join('、'), tags: matched});
      }
    }

    if (layers.includes('annotation')) {
      for (const a of project.annotations) {
        if (!query || a.comment.toLowerCase().includes(query) || a.quote.toLowerCase().includes(query) || query.includes('检索')) {
          hits.push({
            id: `hit-ann-${a.id}`,
            layer: 'annotation',
            target_id: a.paper_id,
            label: `${a.paper_code} p.${a.page_no}`,
            page_no: a.page_no,
            excerpt: a.comment,
            source_removed: a.source_removed,
          });
        }
      }
    }

    if (layers.includes('note')) {
      for (const n of project.notes) {
        if (!query || n.title.toLowerCase().includes(query) || n.observation.toLowerCase().includes(query) || query.includes('检索')) {
          hits.push({
            id: `hit-note-${n.id}`,
            layer: 'note',
            target_id: n.id,
            label: n.title,
            excerpt: n.observation.slice(0, 72),
          });
        }
      }
    }

    return ok({ query: url.searchParams.get('q') || '', hits: hits.slice(0, 8) });
  }),

  http.get('/api/v1/projects/:id/annotations', ({ request, params }) => {
    if (isMentorRequest(request)) {
      return fail(403, API_ERROR_CODES.PRIVATE_CONTENT_FORBIDDEN, '该内容为学生私有，不可查看');
    }
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const url = new URL(request.url);
    const paperId = url.searchParams.get('paper_id');
    const items = paperId
      ? resolved.project.annotations.filter((a) => a.paper_id === paperId)
      : resolved.project.annotations;
    return ok(items);
  }),

  http.post('/api/v1/projects/:id/annotations', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const body = (await request.json()) as {
      paper_id: string;
      page_no: number;
      quote: string;
      comment: string;
      task_ref: string;
    };
    const paper = resolved.project.papers.find((p) => p.id === body.paper_id);
    if (!paper) return fail(404, API_ERROR_CODES.NOT_FOUND, '文献不存在');

    const ann: AnnotationItem = {
      id: `a-${Date.now().toString(36)}`,
      project_id: resolved.project.overview.id,
      paper_id: paper.id,
      paper_code: paper.code,
      page_no: body.page_no || 1,
      quote: body.quote || '原文摘录',
      comment: body.comment,
      task_ref: body.task_ref?.trim() ?? '',
      created_at: '刚刚',
    };
    resolved.project.annotations.unshift(ann);
    recomputeProjectStats(resolved.project);
    return ok(ann, 201);
  }),

  http.patch('/api/v1/projects/:id/annotations/:aid', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const body = (await request.json()) as { comment?: string; task_ref?: string };
    const ann = resolved.project.annotations.find((a) => a.id === params.aid);
    if (!ann) return fail(404, API_ERROR_CODES.NOT_FOUND, '批注不存在');
    if (body.comment !== undefined) ann.comment = body.comment;
    if (body.task_ref !== undefined) ann.task_ref = body.task_ref;
    return ok(ann);
  }),

  http.delete('/api/v1/projects/:id/annotations/:aid', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    resolved.project.annotations = resolved.project.annotations.filter((a) => a.id !== params.aid);
    recomputeProjectStats(resolved.project);
    return ok(null, 204);
  }),

  http.get('/api/v1/projects/:id/notes', ({ request, params }) => {
    if (isMentorRequest(request)) {
      return fail(403, API_ERROR_CODES.PRIVATE_CONTENT_FORBIDDEN, '该内容为学生私有，不可查看');
    }
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    return ok(resolved.project.notes);
  }),

  http.post('/api/v1/projects/:id/notes', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const body = (await request.json()) as Omit<NoteItem, 'id' | 'project_id' | 'is_private' | 'updated_at'>;
    const note: NoteItem = {
      id: `n-${Date.now().toString(36)}`,
      project_id: resolved.project.overview.id,
      note_type: body.note_type || 'experiment',
      title: body.title || '新建实验记录',
      task_ref: body.task_ref?.trim() ?? '',
      paper_refs: body.paper_refs || [],
      goal: body.goal || '',
      setup: body.setup || '',
      observation: body.observation || '',
      next_step: body.next_step || '',
      is_private: true,
      updated_at: '刚刚',
    };
    resolved.project.notes.unshift(note);
    recomputeProjectStats(resolved.project);
    return ok(note, 201);
  }),

  http.get('/api/v1/projects/:id/notes/:nid', ({ request, params }) => {
    if (isMentorRequest(request)) {
      return fail(403, API_ERROR_CODES.PRIVATE_CONTENT_FORBIDDEN, '该内容为学生私有，不可查看');
    }
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const note = resolved.project.notes.find((n) => n.id === params.nid);
    if (!note) return fail(404, API_ERROR_CODES.NOT_FOUND, '笔记不存在');
    return ok(note);
  }),

  http.put('/api/v1/projects/:id/notes/:nid', async ({ request, params }) => {
    if (isMentorRequest(request)) {
      return fail(403, API_ERROR_CODES.PRIVATE_CONTENT_FORBIDDEN, '该内容为学生私有，不可查看');
    }
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const note = resolved.project.notes.find((n) => n.id === params.nid);
    if (!note) return fail(404, API_ERROR_CODES.NOT_FOUND, '笔记不存在');
    const body = (await request.json()) as Partial<NoteItem>;
    if (body.title !== undefined && !body.title.trim()) {
      return fail(400, API_ERROR_CODES.BAD_REQUEST, '笔记标题不能为空');
    }
    for (const field of ['title', 'task_ref', 'goal', 'setup', 'observation', 'next_step'] as const) {
      const value = body[field];
      if (value !== undefined) note[field] = field === 'title' ? value.trim() : value;
    }
    note.updated_at = '刚刚';
    return ok(note);
  }),

  http.delete('/api/v1/projects/:id/notes/:nid', ({ request, params }) => {
    if (isMentorRequest(request)) {
      return fail(403, API_ERROR_CODES.PRIVATE_CONTENT_FORBIDDEN, '该内容为学生私有，不可查看');
    }
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const before = resolved.project.notes.length;
    resolved.project.notes = resolved.project.notes.filter((n) => n.id !== params.nid);
    if (resolved.project.notes.length === before) {
      return fail(404, API_ERROR_CODES.NOT_FOUND, '笔记不存在');
    }
    recomputeProjectStats(resolved.project);
    return ok(null, 204);
  }),
];
