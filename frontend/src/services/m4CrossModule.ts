import { type QueryClient, useQuery } from '@tanstack/react-query';
import { findCitationMeta, parseCitationSegments } from '@/components/common/CitationText';
import { getSchedule } from '@/services/api/schedule';
import { classifyApiError, isApiError } from '@/services/errorHandler';
import { qk } from '@/services/queryKeys';
import { API_ERROR_CODES } from '@/types/api';
import type { CitationRef, PlanStageItem, StageReport } from '@/types/domain';

/**
 * 成员 4 标准深度路由构造器（供成员 1/2/3/5 跨模块回跳与内部导航统一复用）
 */
export const m4Routes = {
  reader(projectId: string, paperId: string, page?: number, hl?: string): string {
    const base = `/student/${encodeURIComponent(projectId)}/literature/reader/${encodeURIComponent(paperId)}`;
    const params = new URLSearchParams();
    if (typeof page === 'number' && Number.isFinite(page) && page > 0) {
      params.set('page', String(Math.floor(page)));
    }
    if (hl && hl.trim()) {
      params.set('hl', hl.trim());
    }
    const qs = params.toString();
    return qs ? `${base}?${qs}` : base;
  },

  compare(projectId: string, paperIds?: string[]): string {
    const base = `/student/${encodeURIComponent(projectId)}/literature/compare`;
    const cleaned = (paperIds ?? []).map((id) => id.trim()).filter(Boolean);
    if (cleaned.length === 0) return base;
    return `${base}?ids=${cleaned.map((id) => encodeURIComponent(id)).join(',')}`;
  },

  note(projectId: string, noteId?: string): string {
    const base = `/student/${encodeURIComponent(projectId)}/notes`;
    if (noteId && noteId.trim()) {
      return `${base}/${encodeURIComponent(noteId.trim())}`;
    }
    return base;
  },

  experiment(projectId: string, experimentId?: string): string {
    const base = `/student/${encodeURIComponent(projectId)}/experiments/archives`;
    if (experimentId && experimentId.trim()) {
      return `${base}/${encodeURIComponent(experimentId.trim())}`;
    }
    return base;
  },

  report(projectId: string, reportId?: string): string {
    const base = `/student/${encodeURIComponent(projectId)}/experiments/report`;
    if (reportId && reportId.trim()) {
      return `${base}/${encodeURIComponent(reportId.trim())}`;
    }
    return base;
  },
} as const;

export type M4DownstreamScope =
  | 'overview'
  | 'mentor'
  | 'annotations'
  | 'notes'
  | 'experiments'
  | 'reports';

/**
 * 统一刷新成员 4 写操作关联的上下游缓存（含成员 1 工作台统计与成员 2 导师核查视图）
 */
export async function invalidateM4Downstream(
  queryClient: QueryClient,
  projectId: string,
  scopes: M4DownstreamScope[],
): Promise<void> {
  const uniqueScopes = Array.from(new Set(scopes));
  const tasks: Array<Promise<unknown>> = [];

  for (const scope of uniqueScopes) {
    switch (scope) {
      case 'overview':
        tasks.push(queryClient.invalidateQueries({ queryKey: qk.projectOverview(projectId) }));
        tasks.push(queryClient.invalidateQueries({ queryKey: qk.projects() }));
        break;
      case 'mentor':
        tasks.push(queryClient.invalidateQueries({ queryKey: qk.mentorInspect(projectId) }));
        tasks.push(queryClient.invalidateQueries({ queryKey: qk.mentorOverview() }));
        break;
      case 'annotations':
        tasks.push(queryClient.invalidateQueries({ queryKey: qk.annotationsPrefix(projectId) }));
        break;
      case 'notes':
        tasks.push(queryClient.invalidateQueries({ queryKey: qk.notes(projectId) }));
        tasks.push(queryClient.invalidateQueries({ queryKey: qk.noteDetailPrefix(projectId) }));
        break;
      case 'experiments':
        tasks.push(queryClient.invalidateQueries({ queryKey: qk.experiments(projectId) }));
        tasks.push(
          queryClient.invalidateQueries({ queryKey: qk.experimentDetailPrefix(projectId) }),
        );
        break;
      case 'reports':
        tasks.push(queryClient.invalidateQueries({ queryKey: qk.reports(projectId) }));
        break;
    }
  }

  await Promise.all(tasks);
}

/**
 * 识别跨成员尚未实现的 501 / 50101 占位响应
 */
export function isNotImplementedError(err: unknown): boolean {
  if (isApiError(err)) {
    return err.http_status === 501 || err.code === API_ERROR_CODES.NOT_IMPLEMENTED;
  }
  if (err && typeof err === 'object') {
    const maybe = err as { http_status?: unknown; code?: unknown };
    return maybe.http_status === 501 || maybe.code === API_ERROR_CODES.NOT_IMPLEMENTED;
  }
  return false;
}

/**
 * 识别 404 / 40401 来源已移除或不存在错误
 */
export function isNotFoundError(err: unknown): boolean {
  if (isApiError(err)) {
    return err.http_status === 404 || err.code === API_ERROR_CODES.NOT_FOUND;
  }
  if (err && typeof err === 'object') {
    const maybe = err as { http_status?: unknown; code?: unknown };
    return maybe.http_status === 404 || maybe.code === API_ERROR_CODES.NOT_FOUND;
  }
  return false;
}

/**
 * 统一提取面向用户的可读错误文案，完整保留 40001/40301/40302/40901/50101/50301 业务语义
 */
export function extractErrorMessage(err: unknown, fallback = '操作失败，请稍后重试'): string {
  if (isApiError(err)) {
    if (err.code === API_ERROR_CODES.BAD_REQUEST && err.message && err.message !== '请求失败') {
      return err.message;
    }
    if (
      (err.http_status === 503 || err.code === API_ERROR_CODES.MODEL_UNAVAILABLE) &&
      (!err.message || err.message === '请求失败')
    ) {
      return '模型分析服务暂不可用，请稍后重试';
    }
    const classified = classifyApiError(err);
    if (classified.message && classified.message !== '操作失败' && classified.message !== '请求失败') {
      return classified.message;
    }
    return err.message && err.message !== '请求失败' ? err.message : fallback;
  }
  if (err instanceof Error && err.message.trim()) {
    return err.message;
  }
  return fallback;
}

/**
 * 成员 2 排期任务建议留口 Hook：
 * 后端已实现时返回阶段任务供批注/笔记关联选择；返回 501 时静默降级为空列表，不阻塞输入。
 */
export function useProjectTaskSuggestions(projectId: string): {
  tasks: PlanStageItem[];
  available: boolean;
  isNotImplemented: boolean;
  isLoading: boolean;
} {
  const query = useQuery({
    queryKey: qk.schedule(projectId),
    queryFn: () => getSchedule(projectId),
    enabled: Boolean(projectId),
    retry: false,
    staleTime: 60_000,
  });

  if (query.isSuccess && query.data) {
    return {
      tasks: query.data.stages ?? [],
      available: true,
      isNotImplemented: false,
      isLoading: false,
    };
  }

  return {
    tasks: [],
    available: false,
    isNotImplemented: query.isError ? isNotImplementedError(query.error) : false,
    isLoading: query.isLoading,
  };
}

/**
 * 与后端 ExperimentSvc.computeNextVersionTag 严格一致的版本号递增规则
 */
export function computeNextExperimentVersion(existingTags: string[]): string {
  if (existingTags.length === 0) {
    return 'v1.0';
  }
  const semVerRe = /^[vV](\d+)\.(\d+)$/;
  let hasValid = false;
  let maxMaj = 1;
  let maxMin = 0;

  for (const raw of existingTags) {
    const match = semVerRe.exec(raw.trim());
    if (!match) continue;
    const maj = Number(match[1]);
    const min = Number(match[2]);
    if (!Number.isFinite(maj) || !Number.isFinite(min)) continue;
    if (!hasValid || maj > maxMaj || (maj === maxMaj && min > maxMin)) {
      hasValid = true;
      maxMaj = maj;
      maxMin = min;
    }
  }

  if (!hasValid) {
    return `v1.${existingTags.length}`;
  }
  return `v${maxMaj}.${maxMin + 1}`;
}

/**
 * 将包含内联引用锚点 [[kind:id:loc|label]] 的段落转换为可读 Markdown 文本，保留 \[[...]] 转义
 */
export function formatInlineCitationsForMarkdown(
  input: string,
  citations?: CitationRef[],
): string {
  if (!input) return '';
  const segments = parseCitationSegments(input);
  return segments
    .map((seg) => {
      if (seg.type === 'text') {
        return seg.text;
      }
      const meta = findCitationMeta(seg.anchor, citations);
      if (meta?.source_removed) {
        return `[${seg.anchor.label}（来源已移除）]`;
      }
      if (meta && !meta.verified) {
        return `[${seg.anchor.label}（待核实）]`;
      }
      return `[${seg.anchor.label}]`;
    })
    .join('');
}

function formatReviewStatusLabel(status: StageReport['review_status']): string {
  if (status === 'submitted') return '已提交冻结（只读快照）';
  if (status === 'reviewed') return '导师已审阅（只读快照）';
  return '草稿（可编辑）';
}

function formatCitationKindLabel(kind: CitationRef['kind']): string {
  if (kind === 'paper') return '文献';
  if (kind === 'experiment') return '实验';
  return '笔记';
}

/**
 * 生成包含三段正文与「关联文献 / 冻结实验版本 / 引文核验清单」附录的阶段报告 Markdown
 */
export function buildReportMarkdown(report: StageReport): string {
  const lines: string[] = [];
  lines.push(`# ${report.title}`);
  lines.push('');
  lines.push(`- **课题编号**：${report.project_id}`);
  lines.push(`- **报告状态**：${formatReviewStatusLabel(report.review_status)}`);
  if (report.submitted_at) {
    lines.push(`- **提交时间**：${report.submitted_at}`);
  }
  lines.push('');

  lines.push('## 一、研究背景与问题界定');
  lines.push('');
  lines.push(
    formatInlineCitationsForMarkdown(report.background_md, report.citations).trim() || '（暂无内容）',
  );
  lines.push('');

  lines.push('## 二、实验设置与阶段结果');
  lines.push('');
  lines.push(
    formatInlineCitationsForMarkdown(report.results_md, report.citations).trim() || '（暂无内容）',
  );
  lines.push('');

  lines.push('## 三、下一步实验计划');
  lines.push('');
  lines.push(
    formatInlineCitationsForMarkdown(report.next_plan_md, report.citations).trim() || '（暂无内容）',
  );
  lines.push('');

  lines.push('---');
  lines.push('');
  lines.push('## 附录：关联证据与引文核验清单');
  lines.push('');

  lines.push('### 1. 关联文献');
  if (report.bound_paper_labels.length === 0) {
    lines.push('- 暂无关联文献');
  } else {
    for (const label of report.bound_paper_labels) {
      lines.push(`- ${label}`);
    }
  }
  lines.push('');

  lines.push(
    report.review_status === 'draft' ? '### 2. 关联实验版本（待冻结）' : '### 2. 冻结实验版本',
  );
  if (report.bound_exp_versions.length === 0) {
    lines.push('- 暂无关联实验版本');
  } else {
    for (const ver of report.bound_exp_versions) {
      lines.push(`- ${ver}`);
    }
  }
  if (report.pending_exp_note) {
    lines.push('');
    lines.push(`> 风险与同步提示：${report.pending_exp_note}`);
  }
  lines.push('');

  lines.push('### 3. 引文核验清单');
  if (!report.citations || report.citations.length === 0) {
    lines.push('- 正文未包含内联引用锚点');
  } else {
    for (const cit of report.citations) {
      const statusText = cit.source_removed
        ? '来源已移除'
        : cit.verified
          ? '已核验'
          : '待核实';
      const excerptPart = cit.excerpt ? ` — ${cit.excerpt}` : '';
      lines.push(
        `- [${statusText}]（${formatCitationKindLabel(cit.kind)}）${cit.label}${excerptPart}`,
      );
    }
  }
  lines.push('');

  return lines.join('\n');
}

/**
 * 在浏览器端触发下载阶段报告 Markdown 文件
 */
export function downloadMarkdownFile(filename: string, content: string): void {
  if (typeof window === 'undefined' || typeof document === 'undefined') return;
  const safeBase = filename
    .trim()
    .replace(/[\\/:*?"<>|]+/g, '_')
    .replace(/\s+/g, '_');
  const finalName = safeBase.endsWith('.md') ? safeBase : `${safeBase || 'stage-report'}.md`;
  const blob = new Blob([content], { type: 'text/markdown;charset=utf-8' });
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement('a');
  anchor.href = url;
  anchor.download = finalName;
  document.body.appendChild(anchor);
  anchor.click();
  document.body.removeChild(anchor);
  window.setTimeout(() => {
    URL.revokeObjectURL(url);
  }, 1000);
}
