import { render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { MarkdownWithCitations } from '@/components/common/MarkdownWithCitations';
import { TooltipProvider } from '@/components/ui/Tooltip';
import type { CitationRef } from '@/types/domain';

describe('MarkdownWithCitations', () => {
  it('renders Markdown lists, bold text, KaTeX math, and inline CitationBadge states', () => {
    const citations: CitationRef[] = [
      {
        kind: 'paper',
        target_id: 'pA',
        label: '论文A p.4',
        page_no: 4,
        excerpt: '候选窗口控制在 20 条以内',
        verified: true,
      },
      {
        kind: 'experiment',
        target_id: 'exp-e02-v21',
        label: '实验 E02 v2.1',
        version_tag: 'v2.1',
        excerpt: '复杂题召回率提升至 83.4%',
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
      {
        kind: 'paper',
        target_id: 'pDel',
        label: '论文D p.2',
        page_no: 2,
        excerpt: '历史备份摘录',
        verified: false,
        source_removed: true,
      },
    ];

    const markdown = [
      '- **关键结论**：复杂查询召回提升至 $R@10 = 86.1\\%$，详见 [[paper:pA:4|论文A p.4]] 与 [[exp:exp-e02-v21:v2.1|实验 E02 v2.1]]。',
      '- 异常核验：越界页码 [[paper:pB:99|论文B p.99]] 与已删文献 [[paper:pDel:2|论文D p.2]]。',
      '- 转义字面量：\\[[paper:pA:1|字面量锚点]] 保持原样。',
    ].join('\n');

    const { container } = render(
      <MemoryRouter>
        <TooltipProvider>
          <MarkdownWithCitations text={markdown} projectId="proj-a" citations={citations} />
        </TooltipProvider>
      </MemoryRouter>,
    );

    expect(screen.getByText('关键结论').tagName).toBe('STRONG');
    expect(container.querySelector('.katex')).not.toBeNull();

    expect(screen.getByRole('button', { name: '论文A p.4' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '实验 E02 v2.1' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '论文B p.99 · 待核实' })).toBeInTheDocument();

    const removedBtn = screen.getByRole('button', { name: '论文D p.2' });
    expect(removedBtn.className).toContain('line-through');

    expect(container.textContent).toContain('[[paper:pA:1|字面量锚点]]');
  });
});
