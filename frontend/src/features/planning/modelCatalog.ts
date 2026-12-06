import type { AIGenerationMeta, PlanWeightMode } from '@/types/domain';

export function inferDefaultFocusMode(careerGoal?: string): PlanWeightMode {
  const lower = (careerGoal || '').trim().toLowerCase();
  if (!lower) return 'job';
  const academicKeywords = [
    '读博',
    '博士',
    '升学',
    '深造',
    '保研',
    '考研',
    '直博',
    '硕博',
    '学术',
    '高校',
    '教职',
    '科研院所',
    '研究员',
    '理论研究',
    'phd',
    'doctoral',
    'academic',
  ];
  if (academicKeywords.some((kw) => lower.includes(kw))) {
    return 'academic';
  }
  return 'job';
}

export function aiSourceLabel(source: AIGenerationMeta['source'] | undefined): string {
  switch (source) {
    case 'live':
      return '外部实时模型接口';
    case 'simulated':
      return '本地模拟 AI 模型接口';
    case 'fallback':
      return '本地规则兜底';
    default:
      return '当前计划';
  }
}
