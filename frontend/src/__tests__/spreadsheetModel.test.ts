import { describe, expect, it } from 'vitest';
import { buildChartModel, isOrderedCategory, type SheetData } from '@/features/experiments/stageFiles/spreadsheetModel';

function sheet(headers: string[], rows: SheetData['rows']): SheetData {
  return { name: 'Sheet1', headers, rows, total_rows: rows.length };
}

describe('buildChartModel', () => {
  it('uses the first column as the axis and every other numeric column as a bar series', () => {
    const model = buildChartModel(
      sheet(['对照组', '前10召回率', '耗时ms', '备注'], [
        ['基线', 78.4, 31, '基准'],
        ['改进', 86.9, 385, null],
        ['精简', 82.1, 48, '较快'],
      ]),
    );
    expect(model.kind).toBe('bar');
    expect(model.categories).toEqual(['基线', '改进', '精简']);
    expect(model.series.map((s) => [s.label, s.values])).toEqual([
      ['前10召回率', [78.4, 86.9, 82.1]],
      ['耗时ms', [31, 385, 48]],
    ]);
  });

  it('draws a line when the first column runs through dates or week numbers', () => {
    expect(buildChartModel(sheet(['周次', '召回率'], [['第1周', 60], ['第2周', 65], ['第3周', 70]])).kind).toBe('line');
    expect(buildChartModel(sheet(['日期', '召回率'], [['2026-11-01', 60], ['2026-11-08', 65], ['2026-11-15', 70]])).kind).toBe('line');
    expect(buildChartModel(sheet(['日期', '召回率'], [['11-01', 60], ['11-02', 65], ['11-03', 70]])).kind).toBe('line');
  });

  it('numbers the rows when the first column is itself numeric', () => {
    const model = buildChartModel(sheet(['编号', '召回率'], [[1, 60], [2, 65], [3, 70]]));
    expect(model.categories).toEqual(['第1行', '第2行', '第3行']);
    expect(model.series.map((s) => s.label)).toEqual(['编号', '召回率']);
  });

  it('ignores columns that are mostly text and reports when nothing can be plotted', () => {
    const model = buildChartModel(sheet(['名称', '说明'], [['甲', '一段说明'], ['乙', '另一段说明']]));
    expect(model.series).toEqual([]);
    const mixed = buildChartModel(sheet(['名称', '混合'], [['甲', 1], ['乙', '文字'], ['丙', 3]]));
    expect(mixed.series).toEqual([]);
  });

  it('disambiguates repeated headers', () => {
    const model = buildChartModel(sheet(['组', '值', '值'], [['a', 1, 2], ['b', 3, 4]]));
    expect(model.series.map((s) => s.label)).toEqual(['值', '值（2）']);
  });

  it('isOrderedCategory', () => {
    expect(isOrderedCategory(['W1', 'W2', 'W3'])).toBe(true);
    expect(isOrderedCategory(['第1周', '第3周', '第2周'])).toBe(true);
    expect(isOrderedCategory(['1', '3', '2'])).toBe(false);
    expect(isOrderedCategory(['基线', '改进', '精简'])).toBe(false);
    expect(isOrderedCategory(['a1', 'a2'])).toBe(false);
  });
});
