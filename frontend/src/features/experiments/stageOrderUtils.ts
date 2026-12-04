import type { PlanningStageDraft, PlanStageItem } from '@/types/domain';

const CN_STAGE_NUMS = ['一', '二', '三', '四', '五', '六', '七', '八', '九', '十'];

export function cnStageNum(zeroBasedIdx: number): string {
  return CN_STAGE_NUMS[zeroBasedIdx] || String(zeroBasedIdx + 1);
}

export function extractWeekDuration(weekRange: string): {
  duration: number;
  isMilestoneOnly: boolean;
  hasProposal: boolean;
} {
  const trimmed = weekRange.trim();
  const hasProposal = trimmed.includes('开题') || trimmed.includes('节点');
  const match =
    trimmed.match(/(\d+)(?:\s*周?\s*[-—–−－~～至到]\s*第?\s*(\d+))?\s*周/) ??
    trimmed.match(/^(\d+)(?:\s*[-—–−－~～至到]\s*(\d+))?$/);

  if (!match) {
    if (hasProposal) {
      return { duration: 0, isMilestoneOnly: true, hasProposal: true };
    }
    return { duration: 2, isMilestoneOnly: false, hasProposal: false };
  }

  const start = Number(match[1]);
  const end = Math.max(start, Number(match[2] ?? start));
  const duration = Number.isFinite(start) && start > 0 ? Math.max(1, end - start + 1) : 2;
  return { duration, isMilestoneOnly: false, hasProposal };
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

    const { duration, isMilestoneOnly, hasProposal } = extractWeekDuration(stage.week_range);
    let newWeekRange = stage.week_range;
    if (!isMilestoneOnly) {
      const startW = cursorWeek;
      const endW = startW + Math.max(1, duration) - 1;
      cursorWeek = endW + 1;
      const baseRange = startW === endW ? `第${startW}周` : `第${startW}—${endW}周`;
      newWeekRange = hasProposal && idx === stages.length - 1 ? `${baseRange}·开题节点` : baseRange;
    }

    return {
      ...stage,
      task_code: newCode,
      title: newTitle,
      week_range: newWeekRange,
    };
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

    const { duration, isMilestoneOnly, hasProposal } = extractWeekDuration(draft.week_range);
    let newWeekRange = draft.week_range;
    if (!isMilestoneOnly) {
      const startW = cursorWeek;
      const endW = startW + Math.max(1, duration) - 1;
      cursorWeek = endW + 1;
      const baseRange = startW === endW ? `第${startW}周` : `第${startW}—${endW}周`;
      newWeekRange = hasProposal && idx === drafts.length - 1 ? `${baseRange}·开题节点` : baseRange;
    }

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
