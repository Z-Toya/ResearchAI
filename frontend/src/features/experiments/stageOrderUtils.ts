import type { PlanningStageDraft, PlanStageItem } from '@/types/domain';

const CN_STAGE_NUMS = ['一', '二', '三', '四', '五', '六', '七', '八', '九', '十'];

export function cnStageNum(zeroBasedIdx: number): string {
  return CN_STAGE_NUMS[zeroBasedIdx] || String(zeroBasedIdx + 1);
}

export const MAX_SELECTABLE_WEEK = 36;

export function parseWeekBounds(
  weekRange: string,
  fallbackStart = 1,
): { start: number; end: number } {
  const cleaned = weekRange.replace(/·?开题节点/g, '').trim();
  const match =
    cleaned.match(/(\d+)(?:\s*周?\s*[-—–−－~～至到]\s*第?\s*(\d+))?\s*周/) ??
    cleaned.match(/^(\d+)(?:\s*[-—–−－~～至到]\s*(\d+))?$/);
  if (!match) {
    const s = Math.max(1, fallbackStart);
    return { start: s, end: s + 1 };
  }
  const start = Math.max(1, Number(match[1]) || fallbackStart);
  const end = Math.max(start, Number(match[2] ?? start) || start);
  return { start, end };
}

export function formatWeekBounds(start: number, end: number): string {
  const s = Math.max(1, Math.round(start));
  const e = Math.max(s, Math.round(end));
  return s === e ? `第${s}周` : `第${s}—${e}周`;
}

export function extractWeekDuration(weekRange: string): {
  duration: number;
  isMilestoneOnly: boolean;
  hasProposal: boolean;
} {
  const cleaned = weekRange.replace(/·?开题节点/g, '').trim();
  const match =
    cleaned.match(/(\d+)(?:\s*周?\s*[-—–−－~～至到]\s*第?\s*(\d+))?\s*周/) ??
    cleaned.match(/^(\d+)(?:\s*[-—–−－~～至到]\s*(\d+))?$/);

  if (!match) {
    return { duration: 2, isMilestoneOnly: false, hasProposal: false };
  }

  const start = Number(match[1]);
  const end = Math.max(start, Number(match[2] ?? start));
  const duration = Number.isFinite(start) && start > 0 ? Math.max(1, end - start + 1) : 2;
  return { duration, isMilestoneOnly: false, hasProposal: false };
}

function parseMaxEndWeek(weekRange: string): number {
  const trimmed = weekRange.trim();
  const match =
    trimmed.match(/(\d+)(?:\s*周?\s*[-—–−－~～至到]\s*第?\s*(\d+))?\s*周/) ??
    trimmed.match(/^(\d+)(?:\s*[-—–−－~～至到]\s*(\d+))?$/);
  if (!match) return 0;
  const start = Number(match[1]);
  const end = Math.max(start, Number(match[2] ?? start));
  return Number.isFinite(end) && end > 0 ? end : 0;
}

function buildSequentialCode(oldCode: string, oneBasedPos: number): string {
  const trimmed = oldCode.trim();
  const numStr = String(oneBasedPos).padStart(2, '0');
  const alphaNum = trimmed.match(/^([A-Za-z]+)\d+$/);
  if (alphaNum) {
    const prefix = alphaNum[1]!.toUpperCase();
    // Keep external Q/S/F source codes untouched unless they are standard E/T/M stage codes
    if (prefix === 'Q' || prefix === 'S' || prefix === 'F') {
      return trimmed;
    }
    return `${prefix}${numStr}`;
  }
  if (/^\d+$/.test(trimmed) || trimmed === '') {
    return `E${numStr}`;
  }
  return trimmed;
}

function stripLeadingTaskCode(title: string, oldCode: string): string {
  let rest = title.trim();
  if (oldCode.trim()) {
    const escaped = oldCode.trim().replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
    rest = rest.replace(new RegExp(`^${escaped}\\s*[·:：-]?\\s*`, 'i'), '');
  }
  rest = rest.replace(/^[ETM]\d{1,2}\s+/i, '');
  return rest.trim();
}

function rebuildStageLabel(
  oldLabel: string,
  cleanBodyTitle: string,
  zeroBasedIdx: number,
  newWeekRange: string,
): string {
  const cn = cnStageNum(zeroBasedIdx);
  let body = oldLabel.trim();
  body = body.replace(/^第[一二三四五六七八九十\d]+阶段\s*[：:]\s*/, '');
  body = body.replace(/（[^（）]*）\s*$/, '').trim();
  body = stripLeadingTaskCode(body, '');
  if (!body) {
    body = cleanBodyTitle || '阶段研究任务';
  }
  return `第${cn}阶段：${body}（${newWeekRange}）`;
}

export function resequenceScheduleStages(
  stages: PlanStageItem[],
  lockedIds: Set<string> = new Set(),
): PlanStageItem[] {
  let cursorWeek = 1;
  return stages.map((stage, idx) => {
    if (lockedIds.has(stage.id)) {
      const endW = parseMaxEndWeek(stage.week_range);
      if (endW >= cursorWeek) {
        cursorWeek = endW + 1;
      }
      return stage;
    }

    const pos = idx + 1;
    const newCode = buildSequentialCode(stage.task_code, pos);
    const bodyTitle = stripLeadingTaskCode(stage.title, stage.task_code);
    const newTitle = bodyTitle ? `${newCode} ${bodyTitle}` : newCode;

    const { duration } = extractWeekDuration(stage.week_range);
    const startW = cursorWeek;
    const endW = startW + Math.max(1, duration) - 1;
    cursorWeek = endW + 1;
    const newWeekRange = formatWeekBounds(startW, endW);

    return {
      ...stage,
      task_code: newCode,
      title: newTitle,
      week_range: newWeekRange,
    };
  });
}

export function normalizeSequentialScheduleStages(
  stages: PlanStageItem[],
  lockedIds: Set<string> = new Set(),
): PlanStageItem[] {
  let prevEnd = 0;
  return stages.map((stage) => {
    const cleanedRange = stage.week_range.replace(/·?开题节点/g, '').trim();
    const bounds = parseWeekBounds(cleanedRange, prevEnd + 1);
    if (lockedIds.has(stage.id)) {
      if (bounds.end > prevEnd) {
        prevEnd = bounds.end;
      }
      const cleanFormatted = formatWeekBounds(bounds.start, bounds.end);
      return cleanFormatted !== stage.week_range ? { ...stage, week_range: cleanFormatted } : stage;
    }
    const span = Math.max(1, bounds.end - bounds.start + 1);
    const startW = bounds.start <= prevEnd ? prevEnd + 1 : bounds.start;
    const endW = startW + span - 1;
    prevEnd = endW;
    const formatted = formatWeekBounds(startW, endW);
    return formatted !== stage.week_range ? { ...stage, week_range: formatted } : stage;
  });
}

export function updateScheduleStageWeekBounds(
  stages: PlanStageItem[],
  targetId: string,
  requestedStart: number,
  requestedEnd: number,
  lockedIds: Set<string> = new Set(),
  enforceSequential = true,
): PlanStageItem[] {
  const targetIdx = stages.findIndex((s) => s.id === targetId);
  if (targetIdx < 0 || lockedIds.has(targetId)) return stages;

  let prevEnd = 0;
  return stages.map((stage, idx) => {
    const currentBounds = parseWeekBounds(stage.week_range, prevEnd + 1);
    if (idx < targetIdx) {
      if (currentBounds.end > prevEnd) {
        prevEnd = currentBounds.end;
      }
      return stage;
    }
    if (idx === targetIdx) {
      const minStart = enforceSequential ? prevEnd + 1 : 1;
      const startW = Math.max(minStart, requestedStart);
      const endW = Math.max(startW, requestedEnd);
      prevEnd = endW;
      return { ...stage, week_range: formatWeekBounds(startW, endW) };
    }
    if (lockedIds.has(stage.id)) {
      if (currentBounds.end > prevEnd) {
        prevEnd = currentBounds.end;
      }
      return stage;
    }
    if (!enforceSequential) {
      return stage;
    }
    const span = Math.max(1, currentBounds.end - currentBounds.start + 1);
    const startW = prevEnd + 1;
    const endW = startW + span - 1;
    prevEnd = endW;
    return { ...stage, week_range: formatWeekBounds(startW, endW) };
  });
}

export function resequenceStageDrafts(
  drafts: PlanningStageDraft[],
  resetLocked: boolean,
): PlanningStageDraft[] {
  const baseVer = drafts.find((d) => Boolean(d.base_version))?.base_version;
  let cursorWeek = 1;

  return drafts.map((draft, idx) => {
    const isLocked = draft.status === 'done' && !resetLocked;
    if (isLocked) {
      const endW = parseMaxEndWeek(draft.week_range);
      if (endW >= cursorWeek) {
        cursorWeek = endW + 1;
      }
      return idx === 0 && baseVer && !draft.base_version
        ? { ...draft, base_version: baseVer }
        : draft;
    }

    const pos = idx + 1;
    const newCode = buildSequentialCode(draft.task_code, pos);
    const bodyTitle = stripLeadingTaskCode(draft.title, draft.task_code);
    const newTitle = bodyTitle ? `${newCode} ${bodyTitle}` : newCode;

    const { duration } = extractWeekDuration(draft.week_range);
    const startW = cursorWeek;
    const endW = startW + Math.max(1, duration) - 1;
    cursorWeek = endW + 1;
    const newWeekRange = formatWeekBounds(startW, endW);

    const newStageLabel = rebuildStageLabel(draft.stage_label, bodyTitle, idx, newWeekRange);

    return {
      ...draft,
      base_version: idx === 0 ? draft.base_version || baseVer : draft.base_version,
      stage_label: newStageLabel,
      task_code: newCode,
      title: newTitle,
      week_range: newWeekRange,
    };
  });
}

export function updateDraftStageWeekBounds(
  drafts: PlanningStageDraft[],
  targetId: string,
  requestedStart: number,
  requestedEnd: number,
  resetLocked: boolean,
): PlanningStageDraft[] {
  const targetIdx = drafts.findIndex((d) => d.id === targetId);
  if (targetIdx < 0) return drafts;
  let prevEnd = 0;
  return drafts.map((draft, idx) => {
    const isLocked = draft.status === 'done' && !resetLocked;
    const currentBounds = parseWeekBounds(draft.week_range, prevEnd + 1);
    if (idx < targetIdx) {
      if (currentBounds.end > prevEnd) prevEnd = currentBounds.end;
      return draft;
    }
    if (idx === targetIdx) {
      if (isLocked) {
        if (currentBounds.end > prevEnd) prevEnd = currentBounds.end;
        return draft;
      }
      const startW = Math.max(prevEnd + 1, requestedStart);
      const endW = Math.max(startW, requestedEnd);
      prevEnd = endW;
      const newWeekRange = formatWeekBounds(startW, endW);
      const bodyTitle = stripLeadingTaskCode(draft.title, draft.task_code);
      return {
        ...draft,
        week_range: newWeekRange,
        stage_label: rebuildStageLabel(draft.stage_label, bodyTitle, idx, newWeekRange),
      };
    }
    if (isLocked) {
      if (currentBounds.end > prevEnd) prevEnd = currentBounds.end;
      return draft;
    }
    const span = Math.max(1, currentBounds.end - currentBounds.start + 1);
    const startW = prevEnd + 1;
    const endW = startW + span - 1;
    prevEnd = endW;
    const newWeekRange = formatWeekBounds(startW, endW);
    const bodyTitle = stripLeadingTaskCode(draft.title, draft.task_code);
    return {
      ...draft,
      week_range: newWeekRange,
      stage_label: rebuildStageLabel(draft.stage_label, bodyTitle, idx, newWeekRange),
    };
  });
}
