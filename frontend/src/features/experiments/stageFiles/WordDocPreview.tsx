import { FileWarning } from 'lucide-react';
import { useEffect, useState } from 'react';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { fileExt } from './fileKind';

interface DocBlockParagraph {
  kind: 'paragraph';
  level: 0 | 1 | 2 | 3;
  bullet: boolean;
  runs: Array<{ text: string; bold?: boolean }>;
}

interface DocBlockTable {
  kind: 'table';
  rows: string[][];
}

type DocBlock = DocBlockParagraph | DocBlockTable;

interface ParsedDocState {
  mode: 'docx' | 'markdown' | 'legacy_doc';
  blocks: DocBlock[];
  markdown: string;
  notice?: string;
}

async function inflateRawBytes(compressed: Uint8Array): Promise<Uint8Array> {
  if (typeof DecompressionStream === 'undefined') {
    throw new Error('当前浏览器不支持内置解压流');
  }
  const copy = new Uint8Array(compressed.byteLength);
  copy.set(compressed);
  const stream = new Blob([copy]).stream().pipeThrough(new DecompressionStream('deflate-raw'));
  const ab = await new Response(stream).arrayBuffer();
  return new Uint8Array(ab);
}

async function extractZipEntryText(buffer: ArrayBuffer, targetPath: string): Promise<string | null> {
  const bytes = new Uint8Array(buffer);
  const view = new DataView(buffer);

  // Locate End of Central Directory (0x06054b50) from the tail so data-descriptor entries work reliably.
  let eocdOffset = -1;
  const minSearch = Math.max(0, bytes.length - 65557);
  for (let i = bytes.length - 22; i >= minSearch; i -= 1) {
    if (view.getUint32(i, true) === 0x06054b50) {
      eocdOffset = i;
      break;
    }
  }

  if (eocdOffset >= 0) {
    const cdSize = view.getUint32(eocdOffset + 12, true);
    const cdOffset = view.getUint32(eocdOffset + 16, true);
    let ptr = cdOffset;
    const cdEnd = Math.min(bytes.length, cdOffset + cdSize);
    while (ptr + 46 <= cdEnd) {
      if (view.getUint32(ptr, true) !== 0x02014b50) break;
      const method = view.getUint16(ptr + 10, true);
      const compSize = view.getUint32(ptr + 20, true);
      const nameLen = view.getUint16(ptr + 28, true);
      const extraLen = view.getUint16(ptr + 30, true);
      const commentLen = view.getUint16(ptr + 32, true);
      const localHeaderOffset = view.getUint32(ptr + 42, true);
      const entryName = new TextDecoder('utf-8').decode(bytes.subarray(ptr + 46, ptr + 46 + nameLen));
      if (entryName === targetPath && localHeaderOffset + 30 <= bytes.length) {
        if (view.getUint32(localHeaderOffset, true) === 0x04034b50) {
          const lNameLen = view.getUint16(localHeaderOffset + 26, true);
          const lExtraLen = view.getUint16(localHeaderOffset + 28, true);
          const dataStart = localHeaderOffset + 30 + lNameLen + lExtraLen;
          const slice = bytes.subarray(dataStart, dataStart + compSize);
          const raw = method === 0 ? slice : method === 8 ? await inflateRawBytes(slice) : null;
          if (raw) return new TextDecoder('utf-8').decode(raw);
        }
      }
      ptr += 46 + nameLen + extraLen + commentLen;
    }
  }

  // Fallback: scan local file headers sequentially.
  let offset = 0;
  while (offset + 30 <= bytes.length) {
    if (view.getUint32(offset, true) !== 0x04034b50) break;
    const method = view.getUint16(offset + 8, true);
    const compSize = view.getUint32(offset + 18, true);
    const nameLen = view.getUint16(offset + 26, true);
    const extraLen = view.getUint16(offset + 28, true);
    const name = new TextDecoder('utf-8').decode(bytes.subarray(offset + 30, offset + 30 + nameLen));
    const dataStart = offset + 30 + nameLen + extraLen;
    if (name === targetPath && compSize > 0 && dataStart + compSize <= bytes.length) {
      const slice = bytes.subarray(dataStart, dataStart + compSize);
      const raw = method === 0 ? slice : method === 8 ? await inflateRawBytes(slice) : null;
      if (raw) return new TextDecoder('utf-8').decode(raw);
    }
    if (compSize === 0) break;
    offset = dataStart + compSize;
  }
  return null;
}

function localTag(node: Element): string {
  return node.localName || node.tagName.replace(/^.*:/, '');
}

function parseParagraphElement(pEl: Element): DocBlockParagraph | null {
  let level: 0 | 1 | 2 | 3 = 0;
  let bullet = false;
  const runs: Array<{ text: string; bold?: boolean }> = [];

  for (const child of Array.from(pEl.children)) {
    const tag = localTag(child);
    if (tag === 'pPr') {
      for (const prop of Array.from(child.children)) {
        const pTag = localTag(prop);
        if (pTag === 'pStyle') {
          const val = (prop.getAttribute('w:val') || prop.getAttribute('val') || '').toLowerCase();
          if (val.includes('title') || val === 'heading1' || val === '1' || val.includes('标题1')) {
            level = 1;
          } else if (val === 'heading2' || val === '2' || val.includes('标题2')) {
            level = 2;
          } else if (val.startsWith('heading') || val.includes('标题')) {
            level = 3;
          }
        } else if (pTag === 'numPr') {
          bullet = true;
        }
      }
    } else if (tag === 'r' || tag === 'hyperlink') {
      const rNodes = tag === 'hyperlink' ? Array.from(child.children) : [child];
      for (const rNode of rNodes) {
        if (localTag(rNode) !== 'r') continue;
        let bold = false;
        let buf = '';
        for (const rChild of Array.from(rNode.children)) {
          const rTag = localTag(rChild);
          if (rTag === 'rPr') {
            for (const rp of Array.from(rChild.children)) {
              if (localTag(rp) === 'b') {
                const v = rp.getAttribute('w:val') || rp.getAttribute('val');
                if (v !== '0' && v !== 'false') bold = true;
              }
            }
          } else if (rTag === 't') {
            buf += rChild.textContent ?? '';
          } else if (rTag === 'tab') {
            buf += '\t';
          } else if (rTag === 'br' || rTag === 'cr') {
            buf += '\n';
          }
        }
        if (buf) runs.push({ text: buf, bold });
      }
    }
  }

  const combined = runs.map((r) => r.text).join('').trim();
  if (!combined) return null;
  return { kind: 'paragraph', level, bullet, runs };
}

function parseDocxXml(xml: string): DocBlock[] {
  const doc = new DOMParser().parseFromString(xml, 'application/xml');
  const body =
    Array.from(doc.getElementsByTagName('*')).find((el) => localTag(el) === 'body') ??
    doc.documentElement;
  if (!body) return [];

  const blocks: DocBlock[] = [];
  for (const child of Array.from(body.children)) {
    const tag = localTag(child);
    if (tag === 'p') {
      const para = parseParagraphElement(child);
      if (para) blocks.push(para);
    } else if (tag === 'tbl') {
      const rows: string[][] = [];
      for (const tr of Array.from(child.children)) {
        if (localTag(tr) !== 'tr') continue;
        const cells: string[] = [];
        for (const tc of Array.from(tr.children)) {
          if (localTag(tc) !== 'tc') continue;
          const cellText = Array.from(tc.getElementsByTagName('*'))
            .filter((el) => localTag(el) === 't')
            .map((el) => el.textContent ?? '')
            .join('');
          cells.push(cellText.trim());
        }
        if (cells.length > 0) rows.push(cells);
      }
      if (rows.length > 0) blocks.push({ kind: 'table', rows });
    }
  }
  return blocks;
}

function extractReadableFromBinaryDoc(bytes: Uint8Array): string {
  // Attempt UTF-16LE printable run extraction for legacy OLE2 .doc files.
  const chunks: string[] = [];
  let cur = '';
  for (let i = 0; i + 1 < bytes.length; i += 2) {
    const code = bytes[i]! | (bytes[i + 1]! << 8);
    const isPrintable =
      code === 0x0a ||
      code === 0x0d ||
      code === 0x09 ||
      (code >= 0x20 && code <= 0x7e) ||
      (code >= 0x4e00 && code <= 0x9fff) ||
      (code >= 0x3000 && code <= 0x303f) ||
      (code >= 0xff00 && code <= 0xffef);
    if (isPrintable) {
      cur += String.fromCharCode(code);
    } else {
      if (cur.trim().length >= 6) chunks.push(cur.trim());
      cur = '';
    }
  }
  if (cur.trim().length >= 6) chunks.push(cur.trim());
  return chunks.slice(0, 60).join('\n\n');
}

async function readBlobBuffer(blob: Blob): Promise<ArrayBuffer> {
  if (typeof blob.arrayBuffer === 'function') {
    return blob.arrayBuffer();
  }
  return new Promise<ArrayBuffer>((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => {
      if (reader.result instanceof ArrayBuffer) {
        resolve(reader.result);
      } else {
        reject(new Error('无法读取文档二进制数据'));
      }
    };
    reader.onerror = () => reject(reader.error ?? new Error('文件读取失败'));
    reader.readAsArrayBuffer(blob);
  });
}

async function parseDocumentBlob(blob: Blob, fileName: string): Promise<ParsedDocState> {
  const buffer = await readBlobBuffer(blob);
  const bytes = new Uint8Array(buffer);
  const ext = fileExt(fileName);

  const isZip =
    bytes.length >= 4 &&
    bytes[0] === 0x50 &&
    bytes[1] === 0x4b &&
    bytes[2] === 0x03 &&
    bytes[3] === 0x04;

  if (isZip) {
    const xml = await extractZipEntryText(buffer, 'word/document.xml');
    if (xml) {
      const blocks = parseDocxXml(xml);
      return {
        mode: 'docx',
        blocks,
        markdown: '',
        notice: blocks.length === 0 ? '该 Word 文档正文为空或仅包含嵌入对象。' : undefined,
      };
    }
  }

  const isOle2 =
    bytes.length >= 4 &&
    bytes[0] === 0xd0 &&
    bytes[1] === 0xcf &&
    bytes[2] === 0x11 &&
    bytes[3] === 0xe0;

  if (isOle2 || ext === '.doc') {
    const extracted = isOle2
      ? extractReadableFromBinaryDoc(bytes)
      : new TextDecoder('utf-8', { fatal: false }).decode(bytes).trim();
    return {
      mode: 'legacy_doc',
      blocks: [],
      markdown: extracted,
      notice:
        '当前文件为旧版二进制 .doc 格式，已提取可读正文供快速浏览；如需完整样式与表格排版，建议另存为 .docx 或下载原件查看。',
    };
  }

  const utf8 = new TextDecoder('utf-8', { fatal: false }).decode(bytes).replace(/\0/g, '').trim();
  return {
    mode: 'markdown',
    blocks: [],
    markdown: utf8 || '（文档内容为空）',
  };
}

export default function WordDocPreview({ blob, fileName }: { blob: Blob; fileName: string }) {
  const [parsed, setParsed] = useState<ParsedDocState | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    setParsed(null);
    setError(null);
    void parseDocumentBlob(blob, fileName).then(
      (res) => {
        if (!cancelled) setParsed(res);
      },
      (err: unknown) => {
        console.error('word document preview parse failed', err);
        if (!cancelled) setError('文档在线解析失败，请点击下方按钮下载原件查看。');
      },
    );
    return () => {
      cancelled = true;
    };
  }, [blob, fileName]);

  if (error) {
    return (
      <div className="rounded-[8px] border border-[#f1c8c6] bg-[var(--crimson-soft)] px-4 py-3 text-[12.5px] text-[var(--crimson)]">
        {error}
      </div>
    );
  }

  if (!parsed) {
    return (
      <div className="py-10 text-center text-[12.5px] text-[var(--muted)]">
        正在解析文档内容…
      </div>
    );
  }

  return (
    <div className="max-h-[68vh] overflow-y-auto rounded-[8px] border border-[var(--line)] bg-white px-6 py-5 text-[13px] leading-relaxed text-[var(--ink)]">
      {parsed.notice && (
        <div className="mb-3 flex items-start gap-2 rounded-[7px] border border-[#f3d19e] bg-[var(--amber-soft)] px-3 py-2 text-[12px] text-[var(--amber)]">
          <FileWarning className="mt-0.5 h-4 w-4 shrink-0" />
          <span>{parsed.notice}</span>
        </div>
      )}

      {parsed.mode === 'docx' ? (
        <article className="space-y-2.5">
          {parsed.blocks.map((block, idx) => {
            if (block.kind === 'table') {
              return (
                <div key={`tbl-${idx}`} className="my-3 overflow-x-auto rounded-[6px] border border-[var(--line)]">
                  <table className="w-full border-collapse text-[12px]">
                    <tbody>
                      {block.rows.map((row, rIdx) => (
                        <tr
                          key={`r-${rIdx}`}
                          className={rIdx === 0 ? 'bg-[var(--surface-subtle)] font-semibold text-[var(--navy-dark)]' : 'border-t border-[var(--line)]'}
                        >
                          {row.map((cell, cIdx) => (
                            <td key={`c-${cIdx}`} className="border-r border-[var(--line)] px-2.5 py-1.5 last:border-r-0">
                              {cell || '—'}
                            </td>
                          ))}
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              );
            }

            const content = block.runs.map((r, rIdx) =>
              r.bold ? (
                <strong key={rIdx} className="font-semibold text-[var(--navy-dark)]">
                  {r.text}
                </strong>
              ) : (
                <span key={rIdx}>{r.text}</span>
              ),
            );

            if (block.level === 1) {
              return (
                <h2 key={`p-${idx}`} className="mt-3 text-[16px] font-bold text-[var(--navy-dark)]">
                  {content}
                </h2>
              );
            }
            if (block.level === 2) {
              return (
                <h3 key={`p-${idx}`} className="mt-2.5 text-[14.5px] font-bold text-[var(--navy-dark)]">
                  {content}
                </h3>
              );
            }
            if (block.level === 3) {
              return (
                <h4 key={`p-${idx}`} className="mt-2 text-[13.5px] font-semibold text-[var(--navy-dark)]">
                  {content}
                </h4>
              );
            }
            return (
              <p key={`p-${idx}`} className={`whitespace-pre-wrap ${block.bullet ? 'pl-4 before:mr-1.5 before:content-["•"]' : ''}`}>
                {content}
              </p>
            );
          })}
        </article>
      ) : (
        <div className="prose prose-sm max-w-none whitespace-pre-wrap text-[13px] text-[var(--ink)]">
          <ReactMarkdown remarkPlugins={[remarkGfm]}>
            {parsed.markdown || '（暂无可提取文本，请下载原件查看）'}
          </ReactMarkdown>
        </div>
      )}
    </div>
  );
}
