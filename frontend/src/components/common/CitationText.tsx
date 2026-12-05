import type { CitationRef } from '@/types/domain';
import { CitationBadge, type ParsedCitationAnchor } from './CitationBadge';

export type CitationSegment =
  | { type: 'text'; text: string }
  | { type: 'citation'; raw: string; anchor: ParsedCitationAnchor };

/**
 * Parses inline citation anchors:
 * - [[paper:{paper_id}:{page_no}|label]]
 * - [[exp:{experiment_id}:{version_tag}|label]]
 * - [[note:{note_id}|label]]
 * - [[file:{stage_file_id}|label]]
 * Escaped anchors like \[[paper:...]] are rendered as literal text without the leading backslash.
 */
export function parseCitationSegments(input: string): CitationSegment[] {
  if (!input) return [];

  const segments: CitationSegment[] = [];
  let cursor = 0;
  let textBuffer = '';

  const flushText = () => {
    if (textBuffer.length > 0) {
      segments.push({ type: 'text', text: textBuffer });
      textBuffer = '';
    }
  };

  while (cursor < input.length) {
    // Handle escaped anchor \[[...]]
    if (input[cursor] === '\\' && input.slice(cursor + 1, cursor + 3) === '[[') {
      textBuffer += '[[';
      cursor += 3;
      continue;
    }

    if (input.slice(cursor, cursor + 2) === '[[') {
      const closeIdx = input.indexOf(']]', cursor + 2);
      if (closeIdx === -1) {
        textBuffer += input.slice(cursor);
        break;
      }

      const inner = input.slice(cursor + 2, closeIdx);
      // Reject nested opening brackets inside an anchor
      if (inner.includes('[[')) {
        textBuffer += input.slice(cursor, cursor + 2);
        cursor += 2;
        continue;
      }

      const pipeIdx = inner.indexOf('|');
      if (pipeIdx === -1) {
        textBuffer += input.slice(cursor, closeIdx + 2);
        cursor = closeIdx + 2;
        continue;
      }

      const metaPart = inner.slice(0, pipeIdx).trim();
      const label = inner.slice(pipeIdx + 1).trim();
      const parts = metaPart.split(':').map((p) => p.trim());
      const kind = parts[0];
      const targetId = parts[1];
      const locator = parts[2];

      if (
        !label ||
        !targetId ||
        (kind !== 'paper' && kind !== 'exp' && kind !== 'note' && kind !== 'file') ||
        (kind === 'paper' && (!locator || !/^\d+$/.test(locator)))
      ) {
        textBuffer += input.slice(cursor, closeIdx + 2);
        cursor = closeIdx + 2;
        continue;
      }

      flushText();
      segments.push({
        type: 'citation',
        raw: input.slice(cursor, closeIdx + 2),
        anchor: {
          kind: kind === 'exp' ? 'experiment' : kind === 'file' ? 'stage_file' : kind,
          target_id: targetId,
          locator,
          label,
        },
      });
      cursor = closeIdx + 2;
      continue;
    }

    textBuffer += input[cursor];
    cursor += 1;
  }

  flushText();
  return segments;
}

export function findCitationMeta(
  anchor: ParsedCitationAnchor,
  citations: CitationRef[] | undefined,
): CitationRef | undefined {
  if (!citations || citations.length === 0) return undefined;
  return citations.find((c) => {
    if (c.kind !== anchor.kind || c.target_id !== anchor.target_id) return false;
    if (anchor.kind === 'paper' && anchor.locator && c.page_no !== undefined) {
      return String(c.page_no) === anchor.locator;
    }
    if (anchor.kind === 'experiment' && anchor.locator && c.version_tag) {
      return c.version_tag === anchor.locator;
    }
    return true;
  });
}

export function CitationText({
  text,
  projectId,
  citations,
}: {
  text: string;
  projectId: string;
  citations?: CitationRef[];
}) {
  const segments = parseCitationSegments(text);
  return (
    <>
      {segments.map((seg, idx) =>
        seg.type === 'text' ? (
          <span key={idx}>{seg.text}</span>
        ) : (
          <CitationBadge
            key={`${seg.raw}-${idx}`}
            anchor={seg.anchor}
            projectId={projectId}
            citationMeta={findCitationMeta(seg.anchor, citations)}
          />
        ),
      )}
    </>
  );
}
