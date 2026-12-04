import * as ExcelJS from 'exceljs';
import { BarChart3, LineChart as LineChartIcon, Table2 } from 'lucide-react';
import * as Papa from 'papaparse';
import { useEffect, useMemo, useState, type ReactNode } from 'react';
import {
  Bar,
  BarChart,
  CartesianGrid,
  Legend,
  Line,
  LineChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts';
import { buildChartModel, type CellValue, type ChartModel, type SheetData } from './spreadsheetModel';

// Parsing libraries are large, so this module is loaded on demand when a sheet is opened.
const MAX_ROWS = 200;
const MAX_COLS = 40;
const TABLE_ROWS = 50;
const SERIES_COLORS = ['#0f766e', '#1e4b85', '#b45309', '#7c3aed', '#be123c', '#4d7c0f', '#0e7490', '#9d174d'];

type View = 'bar' | 'line' | 'table';

function normalizeCell(value: unknown): CellValue {
  if (value === null || value === undefined) return null;
  if (typeof value === 'number') return Number.isFinite(value) ? value : null;
  if (typeof value === 'string' || typeof value === 'boolean') return value;
  if (value instanceof Date) return Number.isNaN(value.getTime()) ? null : value.toISOString().slice(0, 10);
  const obj = value as { richText?: { text: string }[]; result?: unknown; text?: unknown; hyperlink?: unknown };
  if (Array.isArray(obj.richText)) return obj.richText.map((part) => part.text).join('');
  if ('result' in obj) {
    const result = obj.result;
    return typeof result === 'number' || typeof result === 'string' ? result : null;
  }
  if (obj.text !== undefined) return String(obj.text);
  if (obj.hyperlink !== undefined) return String(obj.hyperlink);
  return String(value);
}

// Excel on Chinese Windows saves CSV as GBK; retry with that encoding when UTF-8 decoding fails.
async function decodeText(blob: Blob): Promise<string> {
  const buffer = await blob.arrayBuffer();
  const utf8 = new TextDecoder('utf-8').decode(buffer);
  return utf8.includes('\uFFFD') ? new TextDecoder('gbk').decode(buffer) : utf8;
}

async function parseCsv(blob: Blob): Promise<SheetData[]> {
  const parsed = Papa.parse<CellValue>(await decodeText(blob), {
    skipEmptyLines: 'greedy',
    dynamicTyping: true,
  });
  if (parsed.errors.length && !parsed.data.length) {
    throw new Error(parsed.errors[0]?.message ?? 'CSV 解析失败');
  }
  // dynamicTyping widens the row type to a union; every parsed row is an array of cells.
  const data = parsed.data as unknown as CellValue[][];
  const rows = data.map((r) => r.slice(0, MAX_COLS));
  const headers = rows[0]?.map((h) => (h === null ? '' : String(h))) ?? [];
  return [{ name: 'CSV', headers, rows: rows.slice(1, MAX_ROWS), total_rows: Math.max(0, rows.length - 1) }];
}

async function parseXlsx(blob: Blob): Promise<SheetData[]> {
  const workbook = new ExcelJS.Workbook();
  await workbook.xlsx.load(await blob.arrayBuffer());
  return workbook.worksheets.map((sheet) => {
    const width = Math.min(MAX_COLS, Math.max(0, (sheet.getRow(1).values as unknown[]).length - 1));
    const cells: CellValue[][] = [];
    for (let r = 1; r <= Math.min(MAX_ROWS + 1, sheet.rowCount); r += 1) {
      const values = sheet.getRow(r).values as unknown[];
      cells.push(Array.from({ length: width }, (_, c) => normalizeCell(values[c + 1])));
    }
    while (width > 0 && cells[0] && cells[0][width - 1] === null) {
      cells[0].pop();
    }
    const headers = (cells[0] ?? []).map((h) => (h === null ? '' : String(h)));
    return { name: sheet.name, headers, rows: cells.slice(1), total_rows: Math.max(0, sheet.rowCount - 1) };
  });
}

export async function parseSpreadsheet(blob: Blob, fileName: string): Promise<SheetData[]> {
  return fileName.toLowerCase().endsWith('.csv') ? parseCsv(blob) : parseXlsx(blob);
}

function formatValue(value: CellValue): string {
  if (value === null) return '';
  if (typeof value === 'number') return Number.isInteger(value) ? String(value) : String(Math.round(value * 1000) / 1000);
  return String(value);
}

export default function SpreadsheetPreview({ blob, fileName }: { blob: Blob; fileName: string }) {
  const [sheets, setSheets] = useState<SheetData[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [sheetIndex, setSheetIndex] = useState(0);
  const [hidden, setHidden] = useState<Set<string>>(() => new Set());
  const [view, setView] = useState<View | null>(null);

  useEffect(() => {
    let cancelled = false;
    setError(null);
    setSheets(null);
    setSheetIndex(0);
    setHidden(new Set());
    setView(null);
    void parseSpreadsheet(blob, fileName).then(
      (result) => {
        if (!cancelled) setSheets(result);
      },
      (err: unknown) => {
        // Library errors are English stack traces; keep the page wording readable and log the cause.
        console.error('stage file spreadsheet parse failed', err);
        if (!cancelled) setError('读取表格失败，请下载后用 Excel 打开查看。');
      },
    );
    return () => {
      cancelled = true;
    };
  }, [blob, fileName]);

  const sheet = sheets?.[sheetIndex] ?? sheets?.[0] ?? null;
  const model: ChartModel | null = useMemo(() => (sheet ? buildChartModel(sheet) : null), [sheet]);
  const activeView: View = view ?? model?.kind ?? 'table';
  const visibleSeries = useMemo(
    () => model?.series.filter((s) => !hidden.has(s.key)) ?? [],
    [model, hidden],
  );

  const chartRows = useMemo(
    () =>
      (model?.categories ?? []).map((name, index) => {
        const row: Record<string, string | number | null> = { name };
        for (const s of visibleSeries) row[s.label] = s.values[index] ?? null;
        return row;
      }),
    [model, visibleSeries],
  );

  const toggleSeries = (key: string) => {
    setHidden((prev) => {
      const next = new Set(prev);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });
  };

  if (error) {
    return <div className="rounded-[8px] border border-[#f1c8c6] bg-[var(--crimson-soft)] px-4 py-3 text-[12.5px] text-[var(--crimson)]">{error}</div>;
  }
  if (!sheet || !model) {
    return <div className="py-6 text-center text-[12.5px] text-[var(--muted)]">正在读取表格并生成图表…</div>;
  }

  const viewButton = (target: View, label: string, icon: ReactNode) => (
    <button
      key={target}
      type="button"
      onClick={() => setView(target)}
      aria-pressed={activeView === target}
      className={`inline-flex items-center gap-1 rounded-[5px] border px-2 py-0.5 text-[11.5px] font-medium ${
        activeView === target
          ? 'border-[#93b4dc] bg-[#f8fbff] text-[var(--primary-navy)]'
          : 'border-[var(--line)] text-[var(--ink-secondary)] hover:bg-[var(--surface-hover)]'
      }`}
    >
      {icon}
      {label}
    </button>
  );

  const hasChart = model.series.length > 0 && visibleSeries.length > 0;
  const showChart = activeView !== 'table' && hasChart;

  return (
    <div className="rounded-[8px] border border-[var(--line)] bg-white p-3" aria-label={`${fileName} 图表预览`}>
      <div className="flex flex-wrap items-center gap-2">
        {sheets && sheets.length > 1 && (
          <div className="mr-1 flex items-center gap-1">
            {sheets.map((s, index) => (
              <button
                key={s.name}
                type="button"
                onClick={() => setSheetIndex(index)}
                aria-pressed={index === sheetIndex}
                className={`rounded-[5px] border px-2 py-0.5 text-[11.5px] ${
                  index === sheetIndex
                    ? 'border-[var(--line-strong)] bg-[var(--surface-subtle)] font-medium text-[var(--navy-dark)]'
                    : 'border-transparent text-[var(--muted)] hover:bg-[var(--surface-hover)]'
                }`}
              >
                {s.name}
              </button>
            ))}
          </div>
        )}
        {viewButton('bar', '柱状图', <BarChart3 className="h-3 w-3" />)}
        {viewButton('line', '折线图', <LineChartIcon className="h-3 w-3" />)}
        {viewButton('table', '数据表', <Table2 className="h-3 w-3" />)}
        {model.series.length > 0 && (
          <div className="ml-auto flex flex-wrap items-center gap-1">
            {model.series.map((s, index) => (
              <button
                key={s.key}
                type="button"
                onClick={() => toggleSeries(s.key)}
                aria-pressed={!hidden.has(s.key)}
                className={`inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] ${
                  hidden.has(s.key)
                    ? 'border-[var(--line)] text-[var(--muted)] line-through opacity-60'
                    : 'border-[var(--line-strong)] text-[var(--ink)]'
                }`}
              >
                <span className="h-2 w-2 rounded-full" style={{ background: SERIES_COLORS[index % SERIES_COLORS.length] }} />
                {s.label}
              </button>
            ))}
          </div>
        )}
      </div>

      {showChart ? (
        <div className="mt-2 h-[280px] rounded-[8px] border border-[var(--line)] bg-[var(--surface-subtle)] p-2">
          <ResponsiveContainer width="100%" height="100%">
            {activeView === 'line' ? (
              <LineChart data={chartRows} margin={{ top: 8, right: 16, left: -8, bottom: 0 }}>
                <CartesianGrid strokeDasharray="3 3" stroke="#e2e8f0" />
                <XAxis dataKey="name" tick={{ fontSize: 11, fill: '#4b5c70' }} interval="preserveStartEnd" />
                <YAxis tick={{ fontSize: 11, fill: '#7a8b9e' }} />
                <Tooltip />
                <Legend wrapperStyle={{ fontSize: 11 }} />
                {visibleSeries.map((s, index) => (
                  <Line
                    key={s.key}
                    type="monotone"
                    dataKey={s.label}
                    stroke={SERIES_COLORS[index % SERIES_COLORS.length]}
                    strokeWidth={2}
                    dot={{ r: 3 }}
                    isAnimationActive={false}
                  />
                ))}
              </LineChart>
            ) : (
              <BarChart data={chartRows} margin={{ top: 8, right: 16, left: -8, bottom: 0 }}>
                <CartesianGrid strokeDasharray="3 3" stroke="#e2e8f0" />
                <XAxis dataKey="name" tick={{ fontSize: 11, fill: '#4b5c70' }} interval="preserveStartEnd" />
                <YAxis tick={{ fontSize: 11, fill: '#7a8b9e' }} />
                <Tooltip />
                <Legend wrapperStyle={{ fontSize: 11 }} />
                {visibleSeries.map((s, index) => (
                  <Bar key={s.key} dataKey={s.label} fill={SERIES_COLORS[index % SERIES_COLORS.length]} radius={[4, 4, 0, 0]} isAnimationActive={false} />
                ))}
              </BarChart>
            )}
          </ResponsiveContainer>
        </div>
      ) : (
        <div className="mt-2 max-h-[320px] overflow-auto rounded-[8px] border border-[var(--line)]">
          <table className="w-full border-collapse text-[11.5px]">
            <thead className="sticky top-0 bg-[var(--surface-subtle)]">
              <tr>
                {sheet.headers.map((h, index) => (
                  <th key={`${h}-${index}`} scope="col" className="whitespace-nowrap border-b border-[var(--line)] px-2.5 py-1.5 text-left font-semibold text-[var(--navy-dark)]">
                    {h}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {sheet.rows.slice(0, TABLE_ROWS).map((row, rowIndex) => (
                <tr key={rowIndex} className="odd:bg-white even:bg-[var(--surface-subtle)]">
                  {sheet.headers.map((_h, colIndex) => (
                    <td key={colIndex} className="whitespace-nowrap border-b border-[var(--line)] px-2.5 py-1 text-[var(--ink)]">
                      {formatValue(row[colIndex] ?? null)}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <p className="mt-1.5 text-[11px] text-[var(--muted)]">
        工作表「{sheet.name}」共 {sheet.total_rows} 行
        {sheet.total_rows > TABLE_ROWS && '，数据表显示前 50 行'}
        {model.series.length > 0
          ? ` · 以「${sheet.headers[0] || '第一列'}」为横轴，其余数值列为系列`
          : ' · 未找到可绘图的数值列，仅显示数据表'}
      </p>
    </div>
  );
}
