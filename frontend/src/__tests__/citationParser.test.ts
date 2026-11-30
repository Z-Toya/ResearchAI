import { describe, expect, it } from 'vitest';
import { parseCitationSegments } from '@/components/common/CitationText';

describe('parseCitationSegments', () => {
  it('parses paper, experiment, and note anchors cleanly', () => {
    const input =
      '参考 [[paper:pA:4|论文A p.4]] 与 [[exp:exp-e02-v21:v2.1|实验 E02 v2.1]]，详见 [[note:n-exp-1|笔记]]。';
    const segments = parseCitationSegments(input);
    const citations = segments.filter((s) => s.type === 'citation');

    expect(citations).toHaveLength(3);
    expect(citations[0]?.type === 'citation' && citations[0].anchor).toEqual({
      kind: 'paper',
      target_id: 'pA',
      locator: '4',
      label: '论文A p.4',
    });
    expect(citations[1]?.type === 'citation' && citations[1].anchor).toEqual({
      kind: 'experiment',
      target_id: 'exp-e02-v21',
      locator: 'v2.1',
      label: '实验 E02 v2.1',
    });
    expect(citations[2]?.type === 'citation' && citations[2].anchor).toEqual({
      kind: 'note',
      target_id: 'n-exp-1',
      locator: undefined,
      label: '笔记',
    });
  });

  it('handles escaped anchors as plain text', () => {
    const input = '示例语法 \\[[paper:pA:4|论文A p.4]] 不会被解析为徽标';
    const segments = parseCitationSegments(input);
    expect(segments.every((s) => s.type === 'text')).toBe(true);
    expect(segments.map((s) => (s.type === 'text' ? s.text : '')).join('')).toBe(
      '示例语法 [[paper:pA:4|论文A p.4]] 不会被解析为徽标',
    );
  });

  it('ignores malformed, unclosed, or nested anchors safely', () => {
    const malformed = [
      '[[paper:pA:abc|页码非数字]]',
      '[[unknown:pA:1|未知类型]]',
      '[[paper:pA:4|缺少闭合',
      '[[paper:[[nested]]:4|嵌套]]',
      '[[paper:pA:4|]]',
    ].join(' ');

    const segments = parseCitationSegments(malformed);
    expect(segments.some((s) => s.type === 'citation')).toBe(false);
  });
});
