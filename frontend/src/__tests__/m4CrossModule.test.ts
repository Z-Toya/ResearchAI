import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, waitFor, within } from '@testing-library/react';
import { setupServer } from 'msw/node';
import { createElement } from 'react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { TooltipProvider } from '@/components/ui/Tooltip';
import { StageReportPage } from '@/features/experiments/StageReportPage';
import { authAndProjectHandlers } from '@/mocks/handlers/authAndProjects';
import { literatureAndNotesHandlers } from '@/mocks/handlers/literatureAndNotes';
import { planningAndExecHandlers } from '@/mocks/handlers/planningAndExec';
import { resetMockDb } from '@/mocks/state';
import {
  listReports,
  submitReport,
  toExpectedReportDraft,
  updateReport,
} from '@/services/api/reports';
import {
  buildReportMarkdown,
  computeNextExperimentVersion,
  extractErrorMessage,
  isNotFoundError,
  isNotImplementedError,
  m4Routes,
} from '@/services/m4CrossModule';
import { useUiStore } from '@/stores/useUiStore';
import { API_ERROR_CODES, ApiError } from '@/types/api';
import type { StageReport } from '@/types/domain';

describe('m4Routes deep-link builders', () => {
  it('builds stable reader, compare, note, experiment, and report URLs', () => {
    expect(m4Routes.reader('proj-a', 'pA')).toBe('/student/proj-a/literature/reader/pA');
    expect(m4Routes.reader('proj-a', 'pA', 4, 'ann-1')).toBe(
      '/student/proj-a/literature/reader/pA?page=4&hl=ann-1',
    );
    expect(m4Routes.compare('proj-a', ['pA', 'pB', ' '])).toBe(
      '/student/proj-a/literature/compare?ids=pA,pB',
    );
    expect(m4Routes.compare('proj-a', [])).toBe('/student/proj-a/literature/compare');
    expect(m4Routes.note('proj-a')).toBe('/student/proj-a/notes');
    expect(m4Routes.note('proj-a', 'n-exp-1')).toBe('/student/proj-a/notes/n-exp-1');
    expect(m4Routes.experiment('proj-a', 'exp-e02-v21')).toBe(
      '/student/proj-a/experiments/archives/exp-e02-v21',
    );
    expect(m4Routes.report('proj-a', 'rep-1')).toBe('/student/proj-a/experiments/report/rep-1');
  });
});

describe('M4 error classification & 501 graceful degradation helpers', () => {
  it('identifies 501/50101 and 404/40401 accurately', () => {
    const err501 = new ApiError(501, API_ERROR_CODES.NOT_IMPLEMENTED, '此业务接口将在后续联调阶段实现', 't-501');
    const err404 = new ApiError(404, API_ERROR_CODES.NOT_FOUND, '找不到已授权的文献', 't-404');
    const err400 = new ApiError(400, API_ERROR_CODES.BAD_REQUEST, '页码 99 超出文献总页数 8', 't-400');

    expect(isNotImplementedError(err501)).toBe(true);
    expect(isNotImplementedError(err400)).toBe(false);
    expect(isNotFoundError(err404)).toBe(true);
    expect(isNotFoundError(err501)).toBe(false);
  });

  it('extracts precise messages across 50101, 40302, 40901, 40001, and 50301', () => {
    expect(
      extractErrorMessage(
        new ApiError(501, API_ERROR_CODES.NOT_IMPLEMENTED, '待实现', 't1'),
      ),
    ).toBe('该功能后端开发中');

    expect(
      extractErrorMessage(
        new ApiError(403, API_ERROR_CODES.PRIVATE_CONTENT_FORBIDDEN, '禁止查看', 't2'),
      ),
    ).toBe('该内容为学生私有，不可查看');

    expect(
      extractErrorMessage(
        new ApiError(409, API_ERROR_CODES.CONFLICT, '已提交的报告处于冻结只读状态，禁止修改', 't3'),
      ),
    ).toBe('已提交的报告处于冻结只读状态，禁止修改');

    expect(
      extractErrorMessage(
        new ApiError(400, API_ERROR_CODES.BAD_REQUEST, '引用的文献 论文M1 不属于当前课题或已删除', 't4'),
      ),
    ).toBe('引用的文献 论文M1 不属于当前课题或已删除');

    expect(
      extractErrorMessage(
        new ApiError(503, API_ERROR_CODES.MODEL_UNAVAILABLE, '请求失败', 't5'),
      ),
    ).toBe('模型分析服务暂不可用，请稍后重试');
  });
});

describe('computeNextExperimentVersion', () => {
  it('matches backend minor increment semantics', () => {
    expect(computeNextExperimentVersion([])).toBe('v1.0');
    expect(computeNextExperimentVersion(['v1.0'])).toBe('v1.1');
    expect(computeNextExperimentVersion(['v1.0', 'v2.1', 'v2.0'])).toBe('v2.2');
    expect(computeNextExperimentVersion(['custom-tag'])).toBe('v1.1');
  });
});

describe('buildReportMarkdown', () => {
  it('converts inline anchors, preserves escaped brackets, and renders verification appendix', () => {
    const sampleReport: StageReport = {
      id: 'rep-demo-1',
      project_id: 'proj-a',
      title: '检索增强问答阶段研究报告',
      background_md:
        '围绕低资源检索展开 [[paper:pA:4|论文A p.4]]，已移除文献示例 [[paper:pDel:2|论文D p.2]]，转义语法 \\[[paper:pA:1|字面量]]。',
      results_md:
        '实验记录见 [[exp:exp-e02-v21:v2.1|实验 E02 v2.1]]，待核实引用 [[paper:pB:99|论文B p.99]]。',
      next_plan_md: '结合 [[note:n-exp-1|实验笔记1]] 推进单变量消融。',
      bound_paper_ids: ['pA', 'pDel'],
      bound_paper_labels: ['论文A', '论文D（来源已移除）'],
      bound_exp_versions: ['E02 v2.1'],
      pending_exp_note: '关联实验 E02 v2.1 尚未同步至导师端',
      review_status: 'submitted',
      submitted_at: '2026-12-03 00:05',
      citations: [
        {
          kind: 'paper',
          target_id: 'pA',
          label: '论文A p.4',
          page_no: 4,
          excerpt: '候选窗口控制在 20 条以内',
          verified: true,
        },
        {
          kind: 'paper',
          target_id: 'pDel',
          label: '论文D p.2',
          page_no: 2,
          excerpt: '来源已移除',
          verified: false,
          source_removed: true,
        },
        {
          kind: 'experiment',
          target_id: 'exp-e02-v21',
          label: '实验 E02 v2.1',
          version_tag: 'v2.1',
          excerpt: '复杂题召回提升至 83.4%',
          verified: true,
        },
        {
          kind: 'paper',
          target_id: 'pB',
          label: '论文B p.99',
          page_no: 99,
          excerpt: '',
          verified: false,
        },
      ],
    };

    const md = buildReportMarkdown(sampleReport);

    expect(md).toContain('# 检索增强问答阶段研究报告');
    expect(md).toContain('- **提交时间**：2026-12-03 00:05');
    expect(md).toContain('[论文A p.4]');
    expect(md).toContain('[论文D p.2（来源已移除）]');
    expect(md).toContain('[[paper:pA:1|字面量]]');
    expect(md).toContain('[实验 E02 v2.1]');
    expect(md).toContain('[论文B p.99（待核实）]');
    expect(md).toContain('### 2. 冻结实验版本');
    expect(md).toContain('> 风险与同步提示：关联实验 E02 v2.1 尚未同步至导师端');
    expect(md).toContain('- [已核验]（文献）论文A p.4 — 候选窗口控制在 20 条以内');
    expect(md).toContain('- [来源已移除]（文献）论文D p.2 — 来源已移除');
    expect(md).toContain('- [待核实]（文献）论文B p.99');
  });
});

describe('StageReportPage cross-window optimistic locking (PR #9)', () => {
  const mswServer = setupServer(
    ...authAndProjectHandlers,
    ...literatureAndNotesHandlers,
    ...planningAndExecHandlers,
  );

  beforeAll(() => {
    mswServer.listen({ onUnhandledRequest: 'error' });
  });

  afterEach(() => {
    cleanup();
    mswServer.resetHandlers();
    resetMockDb();
    useUiStore.setState({ toasts: [] });
  });

  afterAll(() => {
    mswServer.close();
  });

  function mountReportWindow(reportId: string) {
    const qc = new QueryClient({
      defaultOptions: {
        queries: { retry: false },
        mutations: { retry: false },
      },
    });
    return render(
      createElement(
        QueryClientProvider,
        { client: qc },
        createElement(
          TooltipProvider,
          null,
          createElement(
            MemoryRouter,
            { initialEntries: [`/student/proj-a/experiments/report/${reportId}`] },
            createElement(
              Routes,
              null,
              createElement(Route, {
                path: '/student/:projectId/experiments/report/:reportId?',
                element: createElement(StageReportPage),
              }),
            ),
          ),
        ),
      ),
    );
  }

  it('rejects sequential stale window save and save-then-submit with 409 without overwriting B', async () => {
    const initialList = await listReports('proj-a');
    const draftA = initialList.find((r) => r.review_status === 'draft')!;
    expect(draftA).toBeDefined();

    // 两个独立浏览器窗口同时打开草稿 A
    const win1 = mountReportWindow(draftA.id);
    const win2 = mountReportWindow(draftA.id);

    await waitFor(() => {
      expect(within(win1.container).getByRole('button', { name: '编辑草稿' })).toBeInTheDocument();
      expect(within(win2.container).getByRole('button', { name: '编辑草稿' })).toBeInTheDocument();
    });

    // 窗口 2 先进入编辑态并基于 A 修改为 C（尚未点击保存/提交）
    fireEvent.click(within(win2.container).getByRole('button', { name: '编辑草稿' }));
    const win2BgInput = win2.container.querySelectorAll('textarea')[0]!;
    fireEvent.change(win2BgInput, { target: { value: '窗口2基于旧版A编辑的草稿C' } });

    // 窗口 1 基于 A 修改为 B 并先完成保存落库
    const textB = '窗口1已保存的新版研究背景B [[paper:pA:4|论文A p.4]]';
    fireEvent.click(within(win1.container).getByRole('button', { name: '编辑草稿' }));
    const win1BgInput = win1.container.querySelectorAll('textarea')[0]!;
    fireEvent.change(win1BgInput, { target: { value: textB } });
    fireEvent.click(within(win1.container).getByRole('button', { name: '保存草稿' }));

    await waitFor(async () => {
      const latest = (await listReports('proj-a')).find((r) => r.id === draftA.id)!;
      expect(latest.background_md).toBe(textB);
    });

    // 窗口 2 随后点击“内容确认冻结报告 -> 自动保存并确认冻结”：第 1 步保存必须携带基准 A 并因 409 中止，绝不覆盖 B
    useUiStore.setState({ toasts: [] });
    fireEvent.click(within(win2.container).getByRole('button', { name: '内容确认冻结报告' }));
    const confirmSubmitBtn = await waitFor(() =>
      within(document.body).getByRole('button', { name: '自动保存并确认冻结' }),
    );
    fireEvent.click(confirmSubmitBtn);

    await waitFor(() => {
      const errorToasts = useUiStore.getState().toasts.filter((t) => t.tone === 'error');
      expect(errorToasts.length).toBeGreaterThan(0);
    });

    const afterSubmitAttempt = (await listReports('proj-a')).find((r) => r.id === draftA.id)!;
    expect(afterSubmitAttempt.review_status).toBe('draft');
    expect(afterSubmitAttempt.background_md).toBe(textB);

    // 窗口 2 再点普通“保存草稿”：同样必须返回 409，不覆盖 B
    useUiStore.setState({ toasts: [] });
    fireEvent.click(within(win2.container).getByRole('button', { name: '保存草稿' }));
    await waitFor(() => {
      const errorToasts = useUiStore.getState().toasts.filter((t) => t.tone === 'error');
      expect(errorToasts.length).toBeGreaterThan(0);
    });

    const afterSaveAttempt = (await listReports('proj-a')).find((r) => r.id === draftA.id)!;
    expect(afterSaveAttempt.review_status).toBe('draft');
    expect(afterSaveAttempt.background_md).toBe(textB);
  });

  it('rejects stale explicit bound_paper_ids and bound_exp_versions with 409', async () => {
    const draftA = (await listReports('proj-a')).find((r) => r.review_status === 'draft')!;
    const staleExpected = toExpectedReportDraft(draftA);

    // 窗口 1 显式新增绑定 pC（正文不变）
    const updatedB = await updateReport('proj-a', draftA.id, {
      bound_paper_ids: [...draftA.bound_paper_ids, 'pC'],
      ...staleExpected,
    });
    expect(updatedB.bound_paper_ids).toContain('pC');

    // 窗口 2 持旧显式绑定预期值保存或提交均返回 409/40901
    await expect(
      updateReport('proj-a', draftA.id, {
        background_md: '尝试覆盖新绑定的旧窗口修改',
        ...staleExpected,
      }),
    ).rejects.toMatchObject({
      http_status: 409,
      code: API_ERROR_CODES.CONFLICT,
    });

    await expect(submitReport('proj-a', draftA.id, staleExpected)).rejects.toMatchObject({
      http_status: 409,
      code: API_ERROR_CODES.CONFLICT,
    });

    const latest = (await listReports('proj-a')).find((r) => r.id === draftA.id)!;
    expect(latest.review_status).toBe('draft');
    expect(latest.bound_paper_ids).toContain('pC');
  });
});
