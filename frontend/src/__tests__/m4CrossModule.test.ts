import { describe, expect, it } from 'vitest';
import {
  buildReportMarkdown,
  computeNextExperimentVersion,
  extractErrorMessage,
  isNotFoundError,
  isNotImplementedError,
  m4Routes,
} from '@/services/m4CrossModule';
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
