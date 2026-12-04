import type { AIGenerationMeta, PlanWeightMode, SelectableAIModel } from '@/types/domain';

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

export const DEFAULT_AI_MODEL: SelectableAIModel = {
  id: 'deepseek-chat',
  label: 'DeepSeek-V3 · 通用综合',
  provider: 'deepseek',
  tier: 'light',
  specialty: '均衡高效，适合课题构思、方向对比与常规阶段规划',
  mode: 'simulated',
  endpoint: '/api/v1/ai/mock-chat/completions',
  is_default: true,
};

export const FALLBACK_AI_MODELS: SelectableAIModel[] = [
  DEFAULT_AI_MODEL,
  {
    id: 'deepseek-reasoner',
    label: 'DeepSeek-R1 · 逻辑推理',
    provider: 'deepseek',
    tier: 'reasoning',
    specialty: '侧重因果假设推导、单变量控制与消融论证严谨性',
    mode: 'simulated',
    endpoint: '/api/v1/ai/mock-chat/completions',
    is_default: false,
  },
  {
    id: 'qwen-long',
    label: '通义千问 Long · 文献综述',
    provider: 'qwen',
    tier: 'long_context',
    specialty: '擅长串联多篇文献局限、数据集口径与长上下文条件',
    mode: 'simulated',
    endpoint: '/api/v1/ai/mock-chat/completions',
    is_default: false,
  },
  {
    id: 'qwen-max',
    label: '通义千问 Max · 综合分析',
    provider: 'qwen',
    tier: 'reasoning',
    specialty: '兼顾学术创新深度、风险评估与多维度权衡',
    mode: 'simulated',
    endpoint: '/api/v1/ai/mock-chat/completions',
    is_default: false,
  },
  {
    id: 'qwen-coder-plus',
    label: '通义千问 Coder · 实验脚本',
    provider: 'qwen',
    tier: 'code',
    specialty: '侧重基线代码复现、延迟压测、评测脚本与工程部署',
    mode: 'simulated',
    endpoint: '/api/v1/ai/mock-chat/completions',
    is_default: false,
  },
  {
    id: 'qwen-turbo',
    label: '通义千问 Turbo · 轻量敏捷',
    provider: 'qwen',
    tier: 'light',
    specialty: '快速收敛精简里程碑与最小可行验证方案（MVP）',
    mode: 'simulated',
    endpoint: '/api/v1/ai/mock-chat/completions',
    is_default: false,
  },
];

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
