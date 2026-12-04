export type CellValue = string | number | boolean | null;

export interface SheetData {
  name: string;
  headers: string[];
  rows: CellValue[][];
  total_rows: number;
}

export interface ChartSeries {
  key: string;
  label: string;
  values: Array<number | null>;
}

export interface ChartModel {
  categories: string[];
  series: ChartSeries[];
  kind: 'bar' | 'line';
}

const CHART_MAX_ROWS = 60;
const CATEGORY_MAX_CHARS = 14;

// A column counts as numeric when at least two values are finite numbers and at least
// 80% of the filled cells are numbers; stray text in one row does not disqualify it.
function isNumericColumn(values: CellValue[]): boolean {
  const filled = values.filter((v) => v !== null && v !== '');
  if (filled.length < 2) return false;
  const numbers = filled.filter((v) => typeof v === 'number' && Number.isFinite(v));
  return numbers.length >= 2 && numbers.length / filled.length >= 0.8;
}

function toNumber(v: CellValue): number | null {
  return typeof v === 'number' && Number.isFinite(v) ? v : null;
}

function categoryLabel(v: CellValue, index: number): string {
  if (v === null || v === '') return `第${index + 1}行`;
  const text = typeof v === 'number' ? String(v) : String(v).trim();
  return text.length > CATEGORY_MAX_CHARS ? `${text.slice(0, CATEGORY_MAX_CHARS)}…` : text;
}

const ORDERED_PATTERNS = [
  /^\d{4}[-/.年]\d{1,2}([-/.月]\d{1,2}日?)?/, // 2026-11-21 / 2026年11月21日
  /^\d{1,2}[-/]\d{1,2}$/, // 11-21
  /^第\s*\d+\s*(周|天|日|轮|次|组|阶段|期)$/, // 第3周
  /^(w|d|t|exp|epoch|step|iter)\s*\d+$/i, // W3 / epoch10
];

// Dates, week numbers and other running indices read better as a line than as bars.
export function isOrderedCategory(labels: string[]): boolean {
  if (labels.length < 3) return false;
  if (labels.every((label) => ORDERED_PATTERNS.some((re) => re.test(label)))) return true;
  const numbers = labels.map((label) => Number(label));
  if (numbers.every((n) => Number.isFinite(n))) {
    return numbers.every((n, i) => i === 0 || n > (numbers[i - 1] ?? Number.NaN));
  }
  const tails = labels.map((label) => {
    const match = /(\d+(?:\.\d+)?)\s*$/.exec(label);
    return match ? Number(match[1]) : Number.NaN;
  });
  if (tails.some((n) => Number.isNaN(n))) return false;
  return tails.every((n, i) => i === 0 || n > (tails[i - 1] ?? Number.NaN));
}

function uniqueLabels(headers: string[]): string[] {
  const seen = new Map<string, number>();
  return headers.map((raw, index) => {
    const base = raw.trim() || `第${index + 1}列`;
    const count = (seen.get(base) ?? 0) + 1;
    seen.set(base, count);
    return count === 1 ? base : `${base}（${count}）`;
  });
}

// Column 0 is the horizontal axis; every other numeric column becomes one series.
// When column 0 is itself numeric the rows are numbered instead, so nothing is lost.
export function buildChartModel(sheet: SheetData): ChartModel {
  const rows = sheet.rows.slice(0, CHART_MAX_ROWS);
  const width = Math.max(sheet.headers.length, ...rows.map((r) => r.length), 0);
  const column = (index: number): CellValue[] => rows.map((r) => r[index] ?? null);
  const numeric = Array.from({ length: width }, (_, i) => isNumericColumn(column(i)));
  const labels = uniqueLabels(sheet.headers.slice(0, width));

  if (!numeric.some(Boolean)) {
    return { categories: [], series: [], kind: 'bar' };
  }

  const categories = numeric[0]
    ? rows.map((_row, i) => `第${i + 1}行`)
    : column(0).map((v, i) => categoryLabel(v, i));

  const series: ChartSeries[] = [];
  numeric.forEach((isNumeric, index) => {
    if (!isNumeric) return;
    const label = labels[index] ?? `第${index + 1}列`;
    series.push({ key: String(index), label, values: column(index).map(toNumber) });
  });

  const kind = isOrderedCategory(categories) ? 'line' : 'bar';
  return { categories, series, kind };
}
