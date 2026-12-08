import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { delay, http, HttpResponse } from 'msw';
import { setupServer } from 'msw/node';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { LoginPage } from '@/features/auth/LoginPage';
import { ExperimentsLayout } from '@/features/experiments/ExperimentsLayout';
import WordDocPreview from '@/features/experiments/stageFiles/WordDocPreview';
import { MentorOverviewPage } from '@/features/mentor/MentorOverviewPage';
import { MentorInspectPage } from '@/features/mentor/MentorInspectPage';
import { PlanningStagesPage } from '@/features/planning/PlanningStagesPage';
import { RecommendationsPage } from '@/features/recommendations/RecommendationsPage';
import { usePlanningGenerationStore } from '@/stores/usePlanningGenerationStore';
import { authAndProjectHandlers } from '@/mocks/handlers/authAndProjects';
import { literatureAndNotesHandlers } from '@/mocks/handlers/literatureAndNotes';
import { mentorAndRouterHandlers } from '@/mocks/handlers/mentorAndRouter';
import { planningAndExecHandlers } from '@/mocks/handlers/planningAndExec';
import { qaHandlers } from '@/mocks/handlers/qa';
import { getMockDb, resetMockDb } from '@/mocks/state';

const server = setupServer(
  ...authAndProjectHandlers,
  ...planningAndExecHandlers,
  ...mentorAndRouterHandlers,
  ...literatureAndNotesHandlers,
  ...qaHandlers,
);

if (!('ResizeObserver' in globalThis)) {
  class ResizeObserverStub {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
  vi.stubGlobal('ResizeObserver', ResizeObserverStub);
}

beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
beforeEach(() => resetMockDb());
afterEach(() => {
  cleanup();
  server.resetHandlers();
});
afterAll(() => server.close());

/** Builds a minimal stored-entry PKZIP (.docx) buffer containing word/document.xml. */
function createStoredDocxBlob(xml: string): Blob {
  const nameBytes = new TextEncoder().encode('word/document.xml');
  const dataBytes = new TextEncoder().encode(xml);
  const localHeaderLen = 30 + nameBytes.length;
  const cdHeaderLen = 46 + nameBytes.length;
  const eocdLen = 22;
  const total = localHeaderLen + dataBytes.length + cdHeaderLen + eocdLen;
  const buf = new ArrayBuffer(total);
  const view = new DataView(buf);
  const bytes = new Uint8Array(buf);

  // Local file header (method 0 = stored)
  view.setUint32(0, 0x04034b50, true);
  view.setUint16(4, 20, true);
  view.setUint16(8, 0, true);
  view.setUint32(18, dataBytes.length, true);
  view.setUint32(22, dataBytes.length, true);
  view.setUint16(26, nameBytes.length, true);
  bytes.set(nameBytes, 30);
  bytes.set(dataBytes, localHeaderLen);

  // Central directory header
  const cdStart = localHeaderLen + dataBytes.length;
  view.setUint32(cdStart, 0x02014b50, true);
  view.setUint16(cdStart + 10, 0, true);
  view.setUint32(cdStart + 20, dataBytes.length, true);
  view.setUint32(cdStart + 24, dataBytes.length, true);
  view.setUint16(cdStart + 28, nameBytes.length, true);
  view.setUint32(cdStart + 42, 0, true);
  bytes.set(nameBytes, cdStart + 46);

  // End of central directory
  const eocdStart = cdStart + cdHeaderLen;
  view.setUint32(eocdStart, 0x06054b50, true);
  view.setUint16(eocdStart + 8, 1, true);
  view.setUint16(eocdStart + 10, 1, true);
  view.setUint32(eocdStart + 12, cdHeaderLen, true);
  view.setUint32(eocdStart + 16, cdStart, true);

  return new Blob([buf], {
    type: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
  });
}

describe('Integration Fixes: Word Preview, Dual Portal Auth, Mentor Add Student & Explicit Sync', () => {
  it('parses and previews a real .docx OOXML document with headings, paragraphs, and tables in-app', async () => {
    const xml = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
      <w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
        <w:body>
          <w:p>
            <w:pPr><w:pStyle w:val="Heading1"/></w:pPr>
            <w:r><w:t>开题阶段实验总结报告</w:t></w:r>
          </w:p>
          <w:p>
            <w:r><w:rPr><w:b/></w:rPr><w:t>核心结论：</w:t></w:r>
            <w:r><w:t>轻量门控策略在保持召回率不变的同时显著降低了推理耗时。</w:t></w:r>
          </w:p>
          <w:tbl>
            <w:tr>
              <w:tc><w:p><w:r><w:t>方案名称</w:t></w:r></w:p></w:tc>
              <w:tc><w:p><w:r><w:t>Recall@10</w:t></w:r></w:p></w:tc>
            </w:tr>
            <w:tr>
              <w:tc><w:p><w:r><w:t>分差门控模型</w:t></w:r></w:p></w:tc>
              <w:tc><w:p><w:r><w:t>86.1%</w:t></w:r></w:p></w:tc>
            </w:tr>
          </w:tbl>
        </w:body>
      </w:document>`;

    render(<WordDocPreview blob={createStoredDocxBlob(xml)} fileName="开题阶段总结.docx" />);
    expect(await screen.findByText('开题阶段实验总结报告')).toBeInTheDocument();
    expect(screen.getByText(/轻量门控策略在保持召回率不变的同时显著降低了推理耗时/)).toBeInTheDocument();
    expect(screen.getByText('分差门控模型')).toBeInTheDocument();
    expect(screen.getByText('86.1%')).toBeInTheDocument();
  });

  it('separates Student and Mentor portals, shows explicit red errors on missing account/wrong password, and binds mentor by account ID input', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter initialEntries={['/login']}>
          <Routes>
            <Route path="/login" element={<LoginPage />} />
            <Route path="/student" element={<div>进入学生空间</div>} />
            <Route path="/mentor/overview" element={<div>进入导师空间</div>} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    );

    expect(screen.getByRole('tab', { name: '学生端入口' })).toHaveAttribute('aria-selected', 'true');

    // 1. Non-existent student account -> explicit red error text
    fireEvent.change(screen.getByPlaceholderText(/输入学生登录账号/), {
      target: { value: 'nonexistent_stu_99' },
    });
    fireEvent.change(screen.getByPlaceholderText('输入登录密码'), {
      target: { value: 'secret123' },
    });
    fireEvent.click(screen.getByRole('button', { name: '登录学生科研端' }));
    expect((await screen.findByRole('alert')).textContent).toMatch(/该学生账号不存在/);

    // 2. Non-existent mentor account -> explicit red error text
    fireEvent.click(screen.getByRole('tab', { name: '导师端入口' }));
    expect(screen.getByText('智研导航 · 导师督导端')).toBeInTheDocument();
    fireEvent.change(screen.getByPlaceholderText(/输入导师登录账号/), {
      target: { value: 'nonexistent_mentor_99' },
    });
    fireEvent.change(screen.getByPlaceholderText('输入登录密码'), {
      target: { value: 'secret123' },
    });
    fireEvent.click(screen.getByRole('button', { name: '登录导师督导端' }));
    expect((await screen.findByRole('alert')).textContent).toMatch(/该导师账号不存在/);

    // 3. Wrong password on existing mentor -> explicit red password error
    fireEvent.change(screen.getByPlaceholderText(/输入导师登录账号/), {
      target: { value: 'mentor_zhu' },
    });
    fireEvent.change(screen.getByPlaceholderText('输入登录密码'), {
      target: { value: 'wrong_password' },
    });
    fireEvent.click(screen.getByRole('button', { name: '登录导师督导端' }));
    expect((await screen.findByRole('alert')).textContent).toMatch(/密码不正确/);

    // 4. Student registration uses text input for mentor account ID (no dropdown) and validates mentor ID
    fireEvent.click(screen.getByRole('tab', { name: '学生端入口' }));
    fireEvent.click(screen.getByRole('button', { name: '注册学生账号' }));
    const mentorInput = await screen.findByLabelText('指导老师账户ID');
    expect(mentorInput.tagName).toBe('INPUT');

    fireEvent.change(screen.getByPlaceholderText(/输入学生登录账号/), {
      target: { value: 'new_stu_001' },
    });
    fireEvent.change(screen.getByPlaceholderText(/张同学/), {
      target: { value: '张新同学' },
    });
    fireEvent.change(screen.getByPlaceholderText(/设置登录密码/), {
      target: { value: 'secret123' },
    });
    fireEvent.change(mentorInput, { target: { value: 'no_such_mentor_id' } });
    fireEvent.click(screen.getByRole('button', { name: '注册并进入学生科研端' }));
    expect((await screen.findByRole('alert')).textContent).toMatch(/未找到该指导老师账户 ID/);

    // Valid mentor account ID -> registers and navigates to /student
    fireEvent.change(mentorInput, { target: { value: 'mentor_zhu' } });
    fireEvent.click(screen.getByRole('button', { name: '注册并进入学生科研端' }));
    expect(await screen.findByText('进入学生空间')).toBeInTheDocument();
  });

  it('allows mentors to add a new student directly from MentorOverviewPage', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter initialEntries={['/mentor/overview']}>
          <Routes>
            <Route path="/mentor/overview" element={<MentorOverviewPage />} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    );

    expect(await screen.findByText('学生选题与进度总览')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: '添加指导学生' }));
    const dialog = await screen.findByRole('dialog');
    fireEvent.change(within(dialog).getByPlaceholderText(/student_zhang/), {
      target: { value: 'student_zhou' },
    });
    fireEvent.change(within(dialog).getByPlaceholderText(/张同学/), {
      target: { value: '周同学' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: '确认添加学生' }));

    await waitFor(() => {
      expect(screen.getAllByText('周同学').length).toBeGreaterThanOrEqual(1);
    });
  });

  it('opens the multi-select upload dialog when clicking 同步进展至导师端 in ExperimentsLayout', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter initialEntries={['/student/proj-a/experiments/archives']}>
          <Routes>
            <Route path="/student/:projectId/experiments/*" element={<ExperimentsLayout />} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    );

    fireEvent.click(await screen.findByRole('button', { name: '同步进展至导师端' }));
    const dialog = await screen.findByRole('dialog');
    const scheduleCheckbox = await within(dialog).findByRole('checkbox', { name: /进度排期快照/ });
    expect(scheduleCheckbox).not.toBeChecked();
    fireEvent.click(scheduleCheckbox);
    expect(scheduleCheckbox).toBeChecked();
    expect(within(dialog).getByText(/2\. 阶段实验成果与归档附件/)).toBeInTheDocument();
    expect(within(dialog).getByText(/3\. 实验数据批次/)).toBeInTheDocument();
    expect(within(dialog).getByText(/4\. 阶段报告/)).toBeInTheDocument();
  });

  it('shows independently shared files without inventing a mentor schedule or version', async () => {
    server.use(http.get('*/api/v1/projects/proj-a/mentor/experiments', () =>
      HttpResponse.json({ code: 0, data: {
        project_id: 'proj-a', project_name: '共享项目', student_name: '学生', selected_question: '',
        paper_count: 0, proposal_deadline: '', days_remaining: 0, current_version: '', stages: [],
        experiments: [], reports: [], schedule_versions: [], shared_stage_files: [{
          id: 'file-shared', stage_id: 'stage-without-shared-schedule', filename: 'shared-note.txt',
          mime_type: 'text/plain', size_bytes: 10, uploaded_at: '2026-12-07',
          file_url: '/api/v1/projects/proj-a/stages/stage-without-shared-schedule/deliverables/file-shared/file',
        }],
      } }),
    ));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter initialEntries={['/mentor/projects/proj-a/experiments?tab=progress']}>
          <Routes>
            <Route path="/mentor/projects/:projectId/experiments" element={<MentorInspectPage />} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    );

    expect(await screen.findByText('暂无已共享的阶段排期')).toBeInTheDocument();
    const files = screen.getByRole('region', { name: '单独共享的阶段文件' });
    expect(within(files).getByText('shared-note.txt')).toBeInTheDocument();
    expect(screen.queryByText(/排期版本变更追踪|版本 v1\.0/)).not.toBeInTheDocument();
  });

  it('supports Y/M/D date selectors, date validation, compact stage cards, and 详细 modal on PlanningStagesPage', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter initialEntries={['/student/proj-a/planning/stages']}>
          <Routes>
            <Route path="/student/:projectId/planning/stages" element={<PlanningStagesPage />} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    );

    expect(await screen.findByText('阶段研究计划草案')).toBeInTheDocument();

    // Select start date 2026-06-10 and earlier deadline 2026-05-01 -> triggers red validation warning
    fireEvent.change(screen.getByLabelText('计划开始日期-年'), { target: { value: '2026' } });
    fireEvent.change(screen.getByLabelText('计划开始日期-月'), { target: { value: '6' } });
    fireEvent.change(screen.getByLabelText('计划开始日期-日'), { target: { value: '10' } });

    fireEvent.change(screen.getByLabelText('目标节点日期-年'), { target: { value: '2026' } });
    fireEvent.change(screen.getByLabelText('目标节点日期-月'), { target: { value: '5' } });
    fireEvent.change(screen.getByLabelText('目标节点日期-日'), { target: { value: '1' } });

    expect(await screen.findByText(/目标截止日期不能早于计划开始日期/)).toBeInTheDocument();

    // Fix deadline to 2026-09-15 -> warning disappears, click AI 生成阶段计划
    fireEvent.change(screen.getByLabelText('目标节点日期-月'), { target: { value: '9' } });
    fireEvent.change(screen.getByLabelText('目标节点日期-日'), { target: { value: '15' } });
    expect(screen.queryByText(/目标截止日期不能早于计划开始日期/)).not.toBeInTheDocument();

    await waitFor(() =>
      expect(screen.getByRole('button', { name: /AI 生成阶段计划/ })).not.toBeDisabled(),
    );
    fireEvent.click(screen.getByRole('button', { name: /AI 生成阶段计划/ }));
    await waitFor(() =>
      expect(usePlanningGenerationStore.getState().stageRunning['proj-a']).toBeFalsy(),
    );

    // Compact stage cards appear with bottom-left 详细 button; clicking 详细 opens the large modal
    const detailBtn = await screen.findByRole('button', { name: 'E01 详细' });
    fireEvent.click(detailBtn);

    const modal = await screen.findByRole('dialog');
    expect(
      within(modal).getByText(/可在此大窗口中舒适阅读并直接修改本阶段的完整任务安排/),
    ).toBeInTheDocument();
  });

  it('allows adding favorited papers from 我的收藏 into the project literature library and keeps background generation state across unmount', async () => {
    const seededRec = getMockDb().projects['proj-a']!.recommendations[0]!;
    getMockDb().favorites['proj-a'] = [{ ...seededRec, favorited: true }];

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { unmount } = render(
      <QueryClientProvider client={client}>
        <MemoryRouter initialEntries={['/student/proj-a/favorites']}>
          <Routes>
            <Route path="/student/:projectId/favorites" element={<RecommendationsPage favoritesOnly={true} />} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    );

    expect(await screen.findByText('我的收藏')).toBeInTheDocument();
    const importBtns = await screen.findAllByRole('button', { name: /加入文献库/ });
    expect(importBtns.length).toBeGreaterThanOrEqual(1);
    fireEvent.click(importBtns[0]!);
    await waitFor(() => {
      expect(screen.getAllByRole('button', { name: /已入文献库/ }).length).toBeGreaterThanOrEqual(1);
    });

    // Verify background planning generation store remains active across unmount until explicitly stopped
    server.use(
      http.post('*/api/v1/projects/proj-a/planning/candidates/generate', async () => {
        await delay(5000);
        return HttpResponse.json({ code: 0, message: 'ok', data: { candidates: [] } });
      }),
    );
    const runPromise = usePlanningGenerationStore.getState().startCandidateGeneration({
      projectId: 'proj-a',
      queryClient: client,
      mode: 'job',
      payload: { keywords: '强化学习' },
    });
    expect(usePlanningGenerationStore.getState().candidateRunning['proj-a']).toBe(true);
    unmount();
    expect(usePlanningGenerationStore.getState().candidateRunning['proj-a']).toBe(true);

    usePlanningGenerationStore.getState().stopCandidateGeneration('proj-a');
    await runPromise;
    expect(usePlanningGenerationStore.getState().candidateRunning['proj-a']).toBe(false);
  });
});
