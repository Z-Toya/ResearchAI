import type { ProjectSeed } from './projectA';

export const PROJECT_B_SEED: ProjectSeed = {
  overview: {
    id: 'proj-b',
    code: '课题 B',
    name: '跨模态医学影像小样本分割研究',
    field: '计算机视觉 · 医学图像',
    mentor_name: '朱芳',
    mentor_mode: 'scoped',
    gpu_spec: 'RTX 3090 × 2',
    career_goal: '学术深造',
    current_stage_idx: 1,
    completion_pct: 28,
    research_question: '少量标注条件下，解剖先验提示能否改善跨模态器官边缘分割断裂？',
    stats: {
      paper_count: 2,
      annotation_count: 1,
      note_count: 1,
      experiment_count: 1,
      unread_feedback_count: 0,
    },
    recent_tasks: [
      {
        id: 'task-m01',
        task_code: 'M01',
        title: '整理近两年小样本医学分割基线对比表',
        week_range: '第1—2周',
        status: 'in_progress',
        verdict: '进行中',
        deliverable: '已整理 2 篇核心论文',
      },
    ],
    feedbacks: [],
  },

  papers: [
    {
      id: 'pM1',
      code: '论文M1',
      title: 'MedSAM-Few: 小样本器官分割中的解剖提示对齐',
      authors: 'Li et al.',
      year: '2025',
      venue: 'MICCAI',
      category: '小样本分割',
      tags: ['医学影像', '小样本学习', '图像分割'],
      tags_ready: true,
      parse_status: 'ready',
      page_count: 10,
      has_file: false,
      dataset_info: 'BTCV CT (30例)',
      compute_info: '4×V100',
      focus: '提示框偏移鲁棒性',
      limitation: '小器官边缘 Dice 偏低',
      index_version: 1,
    },
    {
      id: 'pM2',
      code: '论文M2',
      title: 'Cross-Modality Domain Adaptation for MRI/CT',
      authors: 'Zhao et al.',
      year: '2026',
      venue: 'TMI',
      category: '跨模态适配',
      tags: ['多模态', '迁移学习', '医学影像'],
      tags_ready: true,
      parse_status: 'ready',
      page_count: 13,
      has_file: false,
      dataset_info: 'Chaos MRI+CT',
      compute_info: '2×RTX 3090',
      focus: '跨模态特征对齐',
      limitation: '显存峰值较高',
      index_version: 1,
    },
  ],

  paper_hashes: {
    'medsam-few-2025.pdf': 'pM1',
    'cross-modality-2026.pdf': 'pM2',
  },

  paper_pages: {
    pM1: [
      {
        page_no: 1,
        heading: '1. 引言',
        content: '针对少样本 3D 腹部器官分割中的提示框偏移问题，提出解剖结构先验对齐损失。',
      },
      {
        page_no: 5,
        heading: '3.2 5-shot 边缘损失退火策略',
        content: '5-shot 条件下边缘损失权重需动态退火，以避免小器官边界过拟合于少数样本切片。',
        highlights: [
          { id: 'hl-pm1-5-1', text: '5-shot 条件下边缘损失权重需动态退火' },
        ],
      },
    ],
    pM2: [
      {
        page_no: 1,
        heading: '1. 摘要',
        content: '研究 MRI 与 CT 之间的无监督跨模态特征对齐与结构一致性约束。',
      },
    ],
  },

  paper_keypoints: {
    pM1: [
      { key: 'focus', label: '研究问题', value: '提示框偏移鲁棒性与边缘连续性', page_no: 1, verified: true },
      { key: 'condition', label: '实验条件', value: 'BTCV CT (30例) · 4×V100', page_no: 5, verified: true },
      { key: 'limitation', label: '局限性', value: '小器官边缘 Dice 偏低', page_no: 5, verified: true },
    ],
    pM2: [
      { key: 'focus', label: '研究问题', value: '跨模态特征对齐', page_no: 1, verified: true },
      { key: 'condition', label: '实验条件', value: 'Chaos MRI+CT · 2×RTX 3090', page_no: 1, verified: true },
      { key: 'limitation', label: '局限性', value: '显存峰值较高', page_no: 1, verified: true },
    ],
  },

  annotations: [
    {
      id: 'am1',
      project_id: 'proj-b',
      paper_id: 'pM1',
      paper_code: '论文M1',
      page_no: 5,
      quote: '5-shot 条件下边缘损失权重需动态退火。',
      comment: '复现实验需统一空白切片的 Dice 计算口径。',
      task_ref: 'M01',
      created_at: '11-22',
    },
  ],

  notes: [
    {
      id: 'nm1',
      project_id: 'proj-b',
      note_type: 'reading',
      title: '医学分割 Dice 与 HD95 评价口径整理',
      task_ref: 'M01',
      paper_refs: ['论文M1 p.5'],
      goal: '核对 3D 体数据评测规范。',
      setup: 'BTCV 5-shot 划分协议。',
      observation: '不同文献对无目标切片是否计入均值处理不同。',
      next_step: '搭建 MONAI 复现环境。',
      is_private: true,
      updated_at: '2026-11-22',
    },
  ],

  planning_config: {
    project_id: 'proj-b',
    mentor_mode: 'scoped',
    proposal_deadline: '2027-04-01',
    midterm_deadline: '2027-10-01',
    thesis_deadline: '2028-04-01',
    degree_req: '学术论文与开源基准代码',
    gpu_spec: 'RTX 3090 × 2',
    weekly_hours: 24,
    datasets: [{ name: 'BTCV 公开 CT 数据集', status: 'ready' }],
    career_goal: '学术深造',
    skill_focus: '医学图像分割、域自适应、3D 评价指标',
  },

  candidates: [
    {
      id: 'cm1',
      code: '候选 01',
      title: '边缘不确定性引导的跨模态 5-shot 医学图像分割',
      source_tag: '方向内自拟',
      reason: '契合深造研究训练要求，公开数据集可支撑完整验证。',
      gate_status: 'ready',
      selectable: true,
      score_meaning: 4.7,
      score_innovation: 4.5,
      score_feasibility: 4.0,
      composite_score: 4.45,
      study_fit: 4.8,
      job_fit: 4.0,
      is_selected: true,
    },
  ],

  stage_drafts: [
    {
      id: 'sd-b1',
      stage_label: '第一阶段：基线对比整理（第1—2周）',
      task_code: 'M01',
      title: '整理近两年小样本医学分割基线对比表',
      week_range: '第1—2周',
      description: '任务 M01：完成 3D U-Net 与 MedSAM 预测试及评价口径对齐。',
      status: 'in_progress',
    },
  ],

  schedule_version: 'v1.0',
  stages: [
    {
      id: 'st-m01',
      project_id: 'proj-b',
      task_code: 'M01',
      title: 'M01 小样本医学分割基线整理',
      week_range: '第1—2周',
      start_slot: 0,
      span_slots: 2,
      deliverable: '已整理 2 篇核心论文',
      status: 'in_progress',
      progress_note: '进行中',
      plan_version: 'v1.0',
    },
  ],

  plan_versions: [
    {
      id: 'pv-b1',
      version_tag: 'v1.0',
      change_summary: '课题 B 初始调研排期',
      created_at: '2026-11-20',
      snapshot_tasks: [{ task_code: 'M01', title: 'M01 小样本医学分割基线整理', status: 'in_progress' }],
    },
  ],

  experiments: [
    {
      id: 'exp-m01-v04',
      project_id: 'proj-b',
      exp_code: 'M01',
      version_tag: 'v0.4',
      title: 'M01 · 3D U-Net 与 MedSAM 5-shot 预测试',
      env_params: 'PyTorch 2.3 · MONAI 1.3 · RTX 3090',
      dataset_version: 'BTCV 公开多器官 CT 数据集',
      dataset_verified: true,
      summary: '已完成公开数据集读取与基础推理测试。',
      synced_to_mentor: false,
      created_at: '2026-11-24',
      metrics: [
        {
          id: 'm-b1',
          group_name: '3D U-Net (5-shot)',
          recall_at_10: 71.4,
          rank_acc: 68.0,
          latency_ms: 120,
          remark_tag: '基线',
          is_ours: false,
        },
        {
          id: 'm-b2',
          group_name: 'MedSAM 提示分割',
          recall_at_10: 78.2,
          rank_acc: 74.5,
          latency_ms: 95,
          remark_tag: '预测试',
          is_ours: true,
        },
      ],
    },
  ],

  reports: [],

  recommendations: [
    {
      id: 'rm1',
      project_id: 'proj-b',
      rec_type: 'frontier',
      title: 'BiomedParse: 生物医学图像统一分割模型',
      source_venue: 'Nature Methods',
      pub_date: '2025-11',
      reason: '可作为课题 B 跨模态对比基线。',
      target_task: 'M01',
      adopt_target: 'literature',
      action_label: '加入文献库',
      adopted: false,
    },
  ],

  feedbacks: [],

  qa_sessions: [
    {
      id: 'qs-b1',
      project_id: 'proj-b',
      title: '课题 B 医学影像分割空间初始化',
      updated_at: '2026-11-26 09:30',
    },
  ],

  qa_messages: {
    'qs-b1': [
      {
        id: 'bm1',
        session_id: 'qs-b1',
        role: 'assistant',
        status: 'completed',
        model_tier: 'long_context',
        latency_ms: 780,
        tokens_in: 820,
        tokens_out: 140,
        cost_cny: 0.0021,
        cost_complete: true,
        is_mock: true,
        created_at: '09:30',
        trace: [
          { step: 1, name: '任务识别', status: 'done', detail: '长文本（long_context）', model_tier: 'light' },
          { step: 2, name: '课题检索', status: 'done', detail: '课题B独立库 · 已挂载 2 篇医学影像文献', cache_hit: true },
          { step: 3, name: '模型分析', status: 'done', detail: '长文本主通道' },
          { step: 4, name: '来源核对', status: 'done', detail: '已核对课题B文献页码' },
        ],
        content:
          '当前已切换至 **课题 B（跨模态医学影像小样本分割研究）**，问答检索范围仅包含本课题文献与笔记。可参考 [[paper:pM1:5|论文M1 p.5]] 对齐 5-shot 边缘损失权重设置。',
        citations: [
          {
            kind: 'paper',
            target_id: 'pM1',
            label: '论文M1 p.5',
            page_no: 5,
            excerpt: '5-shot 条件下边缘损失权重需动态退火。',
            verified: true,
          },
        ],
      },
    ],
  },

  compare_default: {
    papers: [
      { paper_id: 'pM1', paper_code: '论文M1', title: 'MedSAM-Few', venue: 'MICCAI', year: '2025' },
      { paper_id: 'pM2', paper_code: '论文M2', title: 'Cross-Modality DA', venue: 'TMI', year: '2026' },
    ],
    rows: [
      {
        dimension: '研究重点',
        cells: [
          { paper_id: 'pM1', text: '提示框偏移鲁棒性', page_no: 1, verified: true },
          { paper_id: 'pM2', text: '跨模态特征对齐', page_no: 1, verified: true },
        ],
        insight: '两者结合可同时改善少样本标注与模态差异问题。',
      },
    ],
    suggested_topic: '少量标注条件下，解剖先验提示能否改善跨模态器官边缘分割断裂？',
  },
};
