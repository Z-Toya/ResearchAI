import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { TooltipProvider } from '@/components/ui/Tooltip';
import { StageReportPage } from '@/features/experiments/StageReportPage';
import type { ExperimentItem, PlanStageItem, StageFileItem, StageReport } from '@/types/domain';

// jsdom has no layout engine; recharts only needs ResizeObserver to exist.
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
vi.stubGlobal('ResizeObserver', ResizeObserverStub);

vi.mock('@/services/api/reports', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/services/api/reports')>();
  return {
    ...actual,
    listReports: vi.fn(),
    createReport: vi.fn(),
    generateReport: vi.fn(),
    updateReport: vi.fn(),
    submitReport: vi.fn(),
    freezeReport: vi.fn(),
    unfreezeReport: vi.fn(),
    syncReportToMentor: vi.fn(),
  };
});
vi.mock('@/services/api/schedule', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/services/api/schedule')>();
  return { ...actual, getSchedule: vi.fn(), listStageFiles: vi.fn() };
});
vi.mock('@/services/api/experiments', () => ({ listExperiments: vi.fn() }));
vi.mock('@/services/api/papers', () => ({ listPapers: vi.fn() }));

import { listExperiments } from '@/services/api/experiments';
import { listPapers } from '@/services/api/papers';
import {
  createReport,
  freezeReport,
  listReports,
  unfreezeReport,
  updateReport,
} from '@/services/api/reports';
import { getSchedule, listStageFiles } from '@/services/api/schedule';
import { useUiStore } from '@/stores/useUiStore';

const mocked = vi.mocked;

function stage(id: string, code: string, title: string, status: PlanStageItem['status']): PlanStageItem {
  return {
    id,
    project_id: 'proj-a',
    task_code: code,
    title,
    week_range: '第3—4周',
    start_slot: 1,
    span_slots: 1,
    deliverable: '预研组合方案 86.1% · 62ms',
    status,
    progress_note: '进行中',
    plan_version: 'v2.0',
  };
}

const stages = [stage('st-e01', 'E01', 'E01 统一评测集与基线', 'done'), stage('st-e02', 'E02', 'E02 轻量重排复现测试', 'in_progress')];

const experiment: ExperimentItem = {
  id: 'exp-e02-v21',
  project_id: 'proj-a',
  exp_code: 'E02',
  version_tag: 'v2.1',
  title: 'E02 轻量重排复现',
  env_params: '单卡 GPU',
  dataset_version: '评测集 v1.2',
  dataset_verified: true,
  summary: '',
  design_alert: undefined,
  created_at: '2026-11-28 10:00',
  synced_to_mentor: false,
  metrics: [
    {
      id: 'm1',
      group_name: '轻量重排模型（候选20条、论文B）',
      recall_at_10: 82.1,
      rank_acc: 72.6,
      latency_ms: 48,
      remark_tag: '修复瓶颈点',
      is_ours: true,
    },
  ],
};

const file: StageFileItem = {
  id: 'sf-1',
  project_id: 'proj-a',
  stage_id: 'st-e02',
  file_name: '训练周报.csv',
  size_bytes: 176,
  mime_type: 'text/csv',
  note: '近六周召回率',
  uploaded_by: 'u-student',
  created_at: '2026-12-04T12:00:00Z',
};

function report(patch: Partial<StageReport> = {}): StageReport {
  return {
    id: 'rep-e02',
    project_id: 'proj-a',
    stage_id: 'st-e02',
    title: 'E02 阶段报告：轻量重排复现测试',
    background_md: '围绕轻量重排开展复现。',
    results_md: '完成轻量重排复现实验。',
    next_plan_md: '',
    bound_paper_ids: [],
    bound_paper_labels: [],
    bound_exp_versions: ['E02 v2.1'],
    review_status: 'draft',
    citations: [],
    ...patch,
  };
}

function renderPage() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <TooltipProvider>
        <MemoryRouter initialEntries={['/student/proj-a/experiments/report/rep-e02']}>
          <Routes>
            <Route path="/student/:projectId/experiments/report/:reportId?" element={<StageReportPage />} />
          </Routes>
        </MemoryRouter>
      </TooltipProvider>
    </QueryClientProvider>,
  );
}

describe('StageReportPage bound to a schedule stage', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocked(listReports).mockResolvedValue([report()]);
    mocked(getSchedule).mockResolvedValue({ project_id: 'proj-a', current_version: 'v2.0', stages });
    mocked(listExperiments).mockResolvedValue([experiment]);
    mocked(listPapers).mockResolvedValue([]);
    mocked(listStageFiles).mockResolvedValue([file]);
    useUiStore.setState({ toasts: [] });
  });

  afterEach(cleanup);

  it('shows the stage in the header and gathers that stage\'s experiments and files as evidence', async () => {
    renderPage();
    expect(await screen.findByRole('heading', { level: 2, name: 'E02 阶段报告：轻量重排复现测试' })).toBeInTheDocument();
    expect(screen.getByText('E02 · 第3—4周')).toBeInTheDocument();
    expect(screen.getByText('状态：进行中')).toBeInTheDocument();
    // The report version chip carries the stage code so reports can be told apart at a glance.
    expect(within(screen.getByRole('button', { name: /E02 阶段报告：轻量重排复现测试/ })).getByText('E02')).toBeInTheDocument();

    const evidence = screen.getByRole('generic', { name: '本阶段证据' });
    expect(within(evidence).getByText('E02 v2.1')).toBeInTheDocument();
    expect(within(evidence).getByRole('columnheader', { name: '前10召回率' })).toBeInTheDocument();
    expect(await within(evidence).findByText('训练周报.csv')).toBeInTheDocument();
    // Read-only view links to the archived file instead of offering to cite it.
    expect(within(evidence).queryByRole('button', { name: '引用' })).not.toBeInTheDocument();
    expect(within(evidence).getByRole('button', { name: '查看' })).toBeInTheDocument();
    expect(within(evidence).getByText('实验版本 1')).toBeInTheDocument();
    expect(within(evidence).getByText('归档文件 1')).toBeInTheDocument();
  });

  it('appends a stage file citation to the chosen section from its insert menu', async () => {
    renderPage();
    fireEvent.click(await screen.findByRole('button', { name: '编辑草稿' }));

    fireEvent.click(screen.getByRole('button', { name: '为2. 实验设置与阶段结果插入引用' }));
    fireEvent.click(await screen.findByRole('button', { name: /训练周报.csv/ }));

    const resultsInput = screen.getByRole('textbox', { name: '2. 实验设置与阶段结果' });
    expect(resultsInput).toHaveValue('完成轻量重排复现实验。 [[file:sf-1|训练周报.csv]]');
    // The live preview on the right renders the anchor as a file badge.
    expect(screen.getByRole('button', { name: '训练周报.csv' })).toBeInTheDocument();
    // Other sections are untouched.
    expect(screen.getByRole('textbox', { name: '1. 研究背景与问题界定' })).toHaveValue('围绕轻量重排开展复现。');
  });

  it('lets the stage selector in the create dialog name and bind a new report', async () => {
    mocked(createReport).mockResolvedValue(report({ id: 'rep-new', stage_id: 'st-e01', title: 'E01 阶段报告' }));
    renderPage();
    await screen.findByRole('heading', { level: 2, name: 'E02 阶段报告：轻量重排复现测试' });

    fireEvent.click(screen.getByRole('button', { name: '手动新建草稿' }));
    const dialog = await screen.findByRole('dialog');
    fireEvent.change(within(dialog).getByLabelText('手动新建草稿的阶段'), { target: { value: 'st-e01' } });
    expect(within(dialog).getByLabelText('手动新建草稿的标题')).toHaveValue('E01 阶段报告');
    fireEvent.click(within(dialog).getByRole('button', { name: '创建并进入编辑' }));

    await waitFor(() => expect(mocked(createReport)).toHaveBeenCalledTimes(1));
    expect(mocked(createReport).mock.calls[0]?.[1]).toMatchObject({ stage_id: 'st-e01', title: 'E01 阶段报告' });
  });

  it('saves a stage-only change before freezing and supports unfreezing for direct web editing', async () => {
    mocked(updateReport).mockResolvedValue(report({ stage_id: 'st-e01' }));
    const frozen = report({ stage_id: 'st-e01', review_status: 'frozen', synced_to_mentor: false });
    mocked(freezeReport).mockResolvedValue(frozen);
    mocked(unfreezeReport).mockResolvedValue(report({ stage_id: 'st-e01', review_status: 'draft' }));
    renderPage();
    fireEvent.click(await screen.findByRole('button', { name: '编辑草稿' }));

    fireEvent.change(screen.getByLabelText('报告所属阶段'), { target: { value: 'st-e01' } });
    fireEvent.click(screen.getByRole('button', { name: '内容确认冻结报告' }));
    const dialog = await screen.findByRole('dialog');
    // A stage-only change counts as unsaved work, so the confirm button offers to save first.
    fireEvent.click(within(dialog).getByRole('button', { name: '自动保存并确认冻结' }));

    await waitFor(() => expect(mocked(freezeReport)).toHaveBeenCalledTimes(1));
    expect(mocked(updateReport).mock.calls[0]?.[2]).toMatchObject({
      stage_id: 'st-e01',
      expected_stage_id: 'st-e02',
    });
    expect(mocked(freezeReport).mock.calls[0]?.[2]).toMatchObject({ expected_stage_id: 'st-e01' });
  });
});
