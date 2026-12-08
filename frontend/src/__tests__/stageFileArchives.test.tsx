import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { StageFileArchivesPage } from '@/features/experiments/StageFileArchivesPage';

// jsdom has no layout engine; recharts only needs ResizeObserver to exist.
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
vi.stubGlobal('ResizeObserver', ResizeObserverStub);
// jsdom has no object URL support; the image thumbnail only needs a stable string.
if (!('createObjectURL' in URL)) {
  Object.defineProperty(URL, 'createObjectURL', { value: () => 'blob:mock', writable: true });
  Object.defineProperty(URL, 'revokeObjectURL', { value: () => undefined, writable: true });
}
// jsdom's Blob predates Blob.arrayBuffer(); the spreadsheet parser reads bytes with it.
if (!('arrayBuffer' in Blob.prototype)) {
  Object.defineProperty(Blob.prototype, 'arrayBuffer', {
    configurable: true,
    value(this: Blob) {
      return new Promise<ArrayBuffer>((resolve, reject) => {
        const reader = new FileReader();
        reader.onload = () => resolve(reader.result as ArrayBuffer);
        reader.onerror = () => reject(reader.error);
        reader.readAsArrayBuffer(this);
      });
    },
  });
}
import {
  downloadStageFile,
  getSchedule,
  listStageFiles,
  uploadStageFile,
  uploadStageFilesBatch,
} from '@/services/api/schedule';
import { listExperiments } from '@/services/api/experiments';
import type { ExperimentItem, PlanStageItem, StageFileItem } from '@/types/domain';
import { useUiStore } from '@/stores/useUiStore';

vi.mock('@/services/api/schedule', () => ({
  getSchedule: vi.fn(),
  listStageFiles: vi.fn(),
  uploadStageFile: vi.fn(),
  uploadStageFilesBatch: vi.fn(),
  deleteStageFile: vi.fn(),
  downloadStageFile: vi.fn(),
  updateSchedule: vi.fn(),
  listScheduleVersions: vi.fn(),
}));

vi.mock('@/services/api/experiments', () => ({
  listExperiments: vi.fn(),
  createExperiment: vi.fn(),
  syncExperimentToMentor: vi.fn(),
  getExperiment: vi.fn(),
}));

const mocked = vi.mocked;

function stage(patch: Partial<PlanStageItem>): PlanStageItem {
  return {
    id: 'st-e01',
    project_id: 'proj-a',
    task_code: 'E01',
    title: 'E01 统一评测集与基线',
    week_range: '第1—2周',
    start_slot: 0,
    span_slots: 1,
    deliverable: '前10召回率 78.4% · 31ms',
    status: 'done',
    progress_note: '验证通过',
    plan_version: 'v2.0',
    ...patch,
  };
}

const stages = [
  stage({}),
  stage({ id: 'st-e02', task_code: 'E02', title: 'E02 轻量重排复现测试', week_range: '第3—4周', status: 'in_progress', deliverable: '预研组合方案 86.1% · 62ms', progress_note: '进行中' }),
];

function renderPage() {
  const client = new QueryClient();
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={['/student/proj-a/experiments/archives']}>
        <Routes>
          <Route path="/student/:projectId/experiments/archives" element={<StageFileArchivesPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe('StageFileArchivesPage', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocked(getSchedule).mockResolvedValue({ project_id: 'proj-a', current_version: 'v2.0', stages });
    mocked(listStageFiles).mockResolvedValue([]);
    mocked(listExperiments).mockResolvedValue([]);
  });

  it('reads the schedule and renders one archive card per stage', async () => {
    renderPage();
    expect(await screen.findByText('按进度排期自动生成的阶段文件归档板块')).toBeInTheDocument();
    expect(screen.getByText('读取排期 v2.0 · 自动生成 2 个阶段文件归档板块')).toBeInTheDocument();
    expect(screen.getByText('E01 · 第1—2周')).toBeInTheDocument();
    expect(screen.getByText('E01 · 统一评测集与基线')).toBeInTheDocument();
    expect(screen.getByText('E02 · 轻量重排复现测试')).toBeInTheDocument();
    expect(screen.getByText(/前10召回率 78.4% · 31ms/)).toBeInTheDocument();
    expect(screen.getAllByText(/阶段实验成果与结果文件（0 份）/)).toHaveLength(2);
    expect(screen.getByRole('button', { name: /前往进度排期调整阶段/ })).toBeInTheDocument();
  });

  it('archives a selected file with its note and lists it afterwards', async () => {
    const stored: StageFileItem = {
      id: 'sf-1',
      project_id: 'proj-a',
      stage_id: 'st-e02',
      file_name: '对照结果.xlsx',
      size_bytes: 2048,
      mime_type:
        'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
      note: '消融实验结果',
      uploaded_by: 'u-student',
      created_at: '2026-12-04T12:00:00Z',
    };
    let uploads = 0;
    mocked(listStageFiles).mockImplementation((_projectId, stageId) => {
      const done = stageId === 'st-e02' && uploads > 0;
      return Promise.resolve(done ? [stored] : []);
    });
    mocked(uploadStageFile).mockImplementation(() => {
      uploads += 1;
      return Promise.resolve(stored);
    });

    renderPage();
    const input = await screen.findByLabelText('为 E02 选择成果文件');
    const submitButtons = screen.getAllByRole('button', { name: '提交成果' });
    const secondSubmit = submitButtons[1];
    if (!secondSubmit) throw new Error('expected a submit button for the second stage');
    expect(secondSubmit).toBeDisabled();

    fireEvent.change(input, { target: { files: [new File(['x'], '对照结果.xlsx')] } });
    expect(screen.getByText('对照结果.xlsx')).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('E02 成果说明'), { target: { value: '消融实验结果' } });

    fireEvent.click(secondSubmit);
    await waitFor(() => expect(mocked(uploadStageFile)).toHaveBeenCalledTimes(1));
    const call = mocked(uploadStageFile).mock.calls[0];
    if (!call) throw new Error('uploadStageFile was not called');
    expect([call[0], call[1], call[2].name, call[3]]).toEqual(['proj-a', 'st-e02', '对照结果.xlsx', '消融实验结果']);
    await waitFor(() => expect(screen.getByText('2.0 KB')).toBeInTheDocument());
  });

  it('shows the metrics table of the matching experiment versions and switches between them', async () => {
    const experiment = (id: string, version: string, group: string): ExperimentItem => ({
      id,
      project_id: 'proj-a',
      exp_code: 'E01',
      version_tag: version,
      title: `E01 ${version}`,
      env_params: '单卡 GPU',
      dataset_version: '评测集 v1.2',
      dataset_verified: true,
      summary: '',
      design_alert: undefined,
      created_at: '2026-11-21 18:10',
      synced_to_mentor: false,
      metrics: [
        {
          id: `${id}-m1`,
          group_name: group,
          recall_at_10: 78.4,
          rank_acc: 67.9,
          latency_ms: 31,
          remark_tag: '基线',
          is_ours: false,
        },
      ],
    });
    mocked(listExperiments).mockResolvedValue([
      experiment('exp-e01-v10', 'v1.0', 'E01 v1.0 基线组'),
      experiment('exp-e01-v20', 'v2.0', 'E01 v2.0 改进组'),
    ]);

    renderPage();
    expect(await screen.findByText('实验指标对照')).toBeInTheDocument();
    // The newest version is shown first.
    expect(screen.getByText('E01 v2.0 改进组')).toBeInTheDocument();
    expect(screen.queryByText('E01 v1.0 基线组')).not.toBeInTheDocument();
    // Only the stage whose task code matches an experiment gets a metrics block.
    expect(screen.getAllByText('实验指标对照')).toHaveLength(1);
    expect(screen.getByRole('columnheader', { name: '前10召回率' })).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'v1.0' }));
    expect(await screen.findByText('E01 v1.0 基线组')).toBeInTheDocument();
    expect(screen.queryByText('E01 v2.0 改进组')).not.toBeInTheDocument();
  });

  it('refuses files outside the supported formats before calling the API', async () => {
    renderPage();
    const input = await screen.findByLabelText('为 E01 选择成果文件');
    fireEvent.change(input, { target: { files: [new File(['x'], 'run.exe')] } });
    expect(useUiStore.getState().toasts.some((t) => t.message === '仅支持 Word、PDF、图片、Excel、CSV 格式的文件')).toBe(true);
    expect(screen.getAllByText('未选择任何文件')).toHaveLength(2);
    expect(mocked(uploadStageFile)).not.toHaveBeenCalled();
  });

  it('explains how to proceed when the schedule has no stages', async () => {
    mocked(getSchedule).mockResolvedValue({ project_id: 'proj-a', current_version: 'v1.0', stages: [] });
    renderPage();
    expect(await screen.findByText('进度排期中还没有阶段任务')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '前往进度排期' })).toBeInTheDocument();
  });

  it('gives each file type its own preview: image thumbnail, PDF reader, Word download only', async () => {
    const base = {
      project_id: 'proj-a',
      stage_id: 'st-e01',
      size_bytes: 2048,
      mime_type: 'application/octet-stream',
      note: '',
      uploaded_by: 'u-student',
      created_at: '2026-12-04T12:00:00Z',
    };
    const files: StageFileItem[] = [
      { ...base, id: 'sf-img', file_name: '结果截图.png' },
      { ...base, id: 'sf-pdf', file_name: '阶段报告.pdf' },
      { ...base, id: 'sf-doc', file_name: '开题报告.docx' },
    ];
    mocked(listStageFiles).mockImplementation((_projectId, stageId) => Promise.resolve(stageId === 'st-e01' ? files : []));
    mocked(downloadStageFile).mockResolvedValue(new Blob(['x'], { type: 'application/octet-stream' }));

    renderPage();
    expect(await screen.findByRole('img', { name: '结果截图.png' })).toBeInTheDocument();
    console.log('BTNS', screen.getAllByRole('button').map((b) => b.getAttribute('aria-label') + '|' + b.textContent).join(' ;; '));
    expect(screen.queryByRole('button', { name: /预览图表/ })).not.toBeInTheDocument();
    // Word files are never previewed inline; only the three download buttons exist.
    expect(screen.getAllByRole('button', { name: /^下载 / })).toHaveLength(3);
    expect(screen.getByText('Word')).toBeInTheDocument();
  });

  it('charts a CSV file inline with bar, line and table views', async () => {
    const csv = [
      '对照组,前10召回率,耗时ms',
      'E01 混合基线,78.4,31',
      '重排精排模型,86.9,385',
      '轻量重排模型,82.1,48',
    ].join('\n');
    mocked(listStageFiles).mockImplementation((_projectId, stageId) =>
      Promise.resolve(
        stageId === 'st-e01'
          ? [
              {
                id: 'sf-csv',
                project_id: 'proj-a',
                stage_id: 'st-e01',
                file_name: '对照结果.csv',
                size_bytes: 2048,
                mime_type: 'text/csv',
                note: '消融实验',
                uploaded_by: 'u-student',
                created_at: '2026-12-04T12:00:00Z',
              },
            ]
          : [],
      ),
    );
    mocked(downloadStageFile).mockResolvedValue(new Blob([csv], { type: 'text/csv' }));

    renderPage();
    fireEvent.click(await screen.findByRole('button', { name: '预览图表' }));
    // The chart module loads on demand, so give it a little longer than the default.
    expect(await screen.findByRole('button', { name: '柱状图' }, { timeout: 6000 })).toHaveAttribute('aria-pressed', 'true');
    // Text categories default to bars; the series chips let the reader drop a column.
    expect(screen.getByRole('button', { name: '前10召回率' })).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByText(/以「对照组」为横轴/)).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: '数据表' }));
    expect(await screen.findByText('86.9')).toBeInTheDocument();
    expect(screen.getByRole('columnheader', { name: '耗时ms' })).toBeInTheDocument();
    expect(screen.getByText(/工作表「CSV」共 3 行/)).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: '耗时ms' }));
    expect(screen.getByRole('button', { name: '耗时ms' })).toHaveAttribute('aria-pressed', 'false');
    // Hiding a series only affects the chart; the data table keeps every column.
    expect(screen.getByText('385')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: '折线图' }));
    expect(screen.getByRole('button', { name: '折线图' })).toHaveAttribute('aria-pressed', 'true');
    expect(screen.queryByRole('table')).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: '收起图表' }));
    expect(screen.queryByText(/以「对照组」为横轴/)).not.toBeInTheDocument();
  });

  it('tells the reader that legacy .xls files cannot be charted', async () => {
    mocked(listStageFiles).mockResolvedValue([
      {
        id: 'sf-xls',
        project_id: 'proj-a',
        stage_id: 'st-e01',
        file_name: '旧版结果.xls',
        size_bytes: 2048,
        mime_type: 'application/vnd.ms-excel',
        note: '',
        uploaded_by: 'u-student',
        created_at: '2026-12-04T12:00:00Z',
      },
    ]);
    renderPage();
    fireEvent.click(await screen.findByRole('button', { name: '预览图表' }));
    expect(await screen.findByText(/旧版 \.xls 文件无法在线生成图表/)).toBeInTheDocument();
    expect(mocked(downloadStageFile)).not.toHaveBeenCalled();
  });

  it('accumulates multiple batch files up to 10 files / 100MB with no filename character limit', async () => {
    mocked(uploadStageFilesBatch).mockImplementation((_pid, sid, picked, note) =>
      Promise.resolve({
        uploaded_count: picked.length,
        files: picked.map((f, idx) => ({
          id: `sf-batch-${idx}`,
          project_id: 'proj-a',
          stage_id: sid,
          file_name: f.name,
          size_bytes: f.size,
          mime_type: 'application/pdf',
          note,
          uploaded_by: 'u-student',
          created_at: '2026-12-07T02:50:00Z',
        })),
      }),
    );

    renderPage();
    const input = await screen.findByLabelText('为 E01 选择成果文件');

    const longName1 = `${'Deep_Reinforcement_Learning_Dynamic_Scheduling_'.repeat(5)}Paper1.pdf`;
    const file1 = new File(['%PDF-1.4 one'], longName1, { type: 'application/pdf' });
    const file2 = new File(['a,b\n1,2'], 'ablation_metrics.csv', { type: 'text/csv' });

    // Pick file1 first, then accumulate file2 on second pick
    fireEvent.change(input, { target: { files: [file1] } });
    fireEvent.change(input, { target: { files: [file2] } });

    expect(screen.getByText(longName1)).toBeInTheDocument();
    expect(screen.getByText('ablation_metrics.csv')).toBeInTheDocument();

    // Reject > 10 files total without wiping the already chosen 2 files
    const nineMore = Array.from({ length: 9 }, (_, i) => new File(['x'], `extra_${i}.pdf`));
    fireEvent.change(input, { target: { files: nineMore } });
    expect(
      useUiStore.getState().toasts.some((t) => t.message.includes('单次最多批量导入 10 个文件')),
    ).toBe(true);

    // Submit the 2 accumulated files in one batch call
    fireEvent.click(screen.getByRole('button', { name: '批量提交（2）' }));
    await waitFor(() => expect(mocked(uploadStageFilesBatch)).toHaveBeenCalledTimes(1));
    expect(mocked(uploadStageFilesBatch).mock.calls[0]?.[2]).toHaveLength(2);
  });
});
