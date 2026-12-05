import type {
  AnnotationItem,
  CandidateTopic,
  ExperimentItem,
  MentorFeedback,
  NoteItem,
  PaperCompareResponse,
  PaperItem,
  PaperKeypointItem,
  PaperPage,
  PlanningConfig,
  PlanningStageDraft,
  PlanStageItem,
  PlanVersionItem,
  ProjectOverview,
  QaMessage,
  QaSession,
  RecommendationItem,
  StageReport,
} from '@/types/domain';

export interface ProjectSeed {
  overview: ProjectOverview;
  papers: PaperItem[];
  paper_pages: Record<string, PaperPage[]>;
  paper_keypoints: Record<string, PaperKeypointItem[]>;
  paper_hashes: Record<string, string>;
  annotations: AnnotationItem[];
  notes: NoteItem[];
  planning_config: PlanningConfig;
  candidates: Array<
    CandidateTopic & {
      study_fit: number;
      job_fit: number;
    }
  >;
  stage_drafts: PlanningStageDraft[];
  schedule_version: string;
  stages: PlanStageItem[];
  plan_versions: PlanVersionItem[];
  experiments: ExperimentItem[];
  reports: StageReport[];
  recommendations: RecommendationItem[];
  feedbacks: MentorFeedback[];
  qa_sessions: QaSession[];
  qa_messages: Record<string, QaMessage[]>;
  compare_default: PaperCompareResponse;
}

export const PROJECT_A_SEED: ProjectSeed = {
  overview: {
    id: 'proj-a',
    code: '课题 A',
    name: '低资源场景下的检索增强问答研究',
    field: '自然语言处理 · 信息检索',
    mentor_name: '朱芳',
    mentor_mode: 'multiple',
    gpu_spec: 'RTX 4090 (24GB) × 1',
    career_goal: '算法工程就业',
    current_stage_idx: 2,
    completion_pct: 62,
    research_question: '单卡算力条件下，查询重写与轻量重排序组合能否兼顾召回率与响应速度？',
    stats: {
      paper_count: 4,
      annotation_count: 2,
      note_count: 2,
      experiment_count: 2,
      unread_feedback_count: 1,
    },
    recent_tasks: [
      {
        id: 'task-e01',
        task_code: 'E01',
        title: '构建中文评测集 v1.2 并跑通混合检索基线',
        week_range: '第1—2周',
        status: 'done',
        verdict: '验证通过',
        deliverable: '前10召回率 78.4% · 31ms',
      },
      {
        id: 'task-e02',
        task_code: 'E02',
        title: '复现轻量重排序并测试复杂问题响应耗时',
        week_range: '第3—4周',
        status: 'in_progress',
        verdict: '复杂问题掉点待调优',
        deliverable: '预研组合方案 86.1% · 62ms',
      },
      {
        id: 'task-e03',
        task_code: 'E03',
        title: '查询重写与缩减候选数单变量对照实验',
        week_range: '第5—7周',
        status: 'pending',
        verdict: '待开展',
        deliverable: '单变量对照表与统计检验',
      },
      {
        id: 'task-t04',
        task_code: 'T04',
        title: '整理开题报告与阶段小论文初稿',
        week_range: '第8—10周',
        status: 'pending',
        verdict: '待开展',
        deliverable: '开题报告与实验图表',
      },
    ],
    feedbacks: [],
  },

  papers: [
    {
      id: 'pA',
      code: '论文A',
      title: '大规模语料下的多阶段检索增强问答评估',
      authors: 'Chen et al.',
      year: '2025',
      venue: 'ACL',
      category: '检索评测',
      tags: ['信息检索', '检索增强生成', '实验评估'],
      tags_ready: true,
      parse_status: 'ready',
      page_count: 12,
      has_file: false,
      dataset_info: '大规模语料（880万段）',
      compute_info: '8张高端算力卡',
      focus: '提升复杂问题检索准确率',
      limitation: '重型重排模型单次耗时达 385ms，普通显卡难运行',
      index_version: 1,
    },
    {
      id: 'pB',
      code: '论文B',
      title: '受限算力下的轻量查询重写与蒸馏重排序',
      authors: 'Wang & Liu',
      year: '2026',
      venue: 'EMNLP',
      category: '轻量重排',
      tags: ['低资源', '查询重写', '知识蒸馏'],
      tags_ready: true,
      parse_status: 'ready',
      page_count: 10,
      has_file: false,
      dataset_info: '较小评测子集（50万段）',
      compute_info: '单卡 RTX 4090',
      focus: '降低重排序计算开销与显存占用',
      limitation: '复杂多步问答场景下准确率下降明显',
      index_version: 1,
    },
    {
      id: 'pC',
      code: '论文C',
      title: '中文领域知识库文档切片粒度与检索偏差分析',
      authors: '周等',
      year: '2025',
      venue: '计算机学报',
      category: '领域适配',
      tags: ['知识库', '文档分块', '迁移学习'],
      tags_ready: true,
      parse_status: 'ready',
      page_count: 11,
      has_file: false,
      dataset_info: '中文技术文档集',
      compute_info: '2张 RTX 3090',
      focus: '文档分段长度对检索完整性的影响',
      limitation: '未结合查询重写做联合对照实验',
      index_version: 1,
    },
    {
      id: 'pD',
      code: '论文D',
      title: '复杂问答中的多步查询拆解方法研究',
      authors: 'Park et al.',
      year: '2026',
      venue: 'ICLR',
      category: '多步推理',
      tags: ['多步推理', '问答系统'],
      tags_ready: true,
      parse_status: 'ready',
      page_count: 14,
      has_file: false,
      dataset_info: '多步问答评测集',
      compute_info: '4张高端算力卡',
      focus: '将复杂问题拆解为多步子查询',
      limitation: '多轮调用使整体计算开销增至 4.2 倍',
      index_version: 1,
    },
  ],

  paper_hashes: {
    'dense-rerank-2025.pdf': 'pA',
    'literewrite-2026.pdf': 'pB',
    'chinese-chunking-2025.pdf': 'pC',
    'multistep-query-2026.pdf': 'pD',
  },

  paper_pages: {
    pA: [
      {
        page_no: 2,
        heading: '2. 研究问题与多阶段架构',
        content:
          '多阶段检索增强问答系统通常先以稀疏/稠密混合检索召回候选段落，再通过深层交叉编码器进行精排，从而显著提升复杂推理问题的检索准确率。',
      },
      {
        page_no: 4,
        heading: '4. 实验设置与耗时分析',
        content:
          '实验在包含 880 万文档块的公开语料库上进行评测。基于大规模数据集，同步比较检索准确率与单次响应耗时。评测环境为 8 张高端算力卡。当初筛候选设为 50 条时，深层重排模型在简单问答上提升 2.1%，在复杂多步查询上带来 6.8% 的准确率增益，但单次重排耗时达 385ms—420ms，占总耗时 78%。',
        highlights: [
          {
            id: 'hl-pa-4-1',
            text: '基于大规模数据集，同步比较检索准确率与单次响应耗时。',
          },
          {
            id: 'hl-pa-4-2',
            text: '在复杂多步查询上带来 6.8% 的准确率增益，但单次重排耗时达 385ms—420ms，占总耗时 78%。',
          },
        ],
      },
      {
        page_no: 7,
        heading: '5.3 复杂多步查询瓶颈讨论',
        content:
          '深层重排模型在复杂多步问题上提升 6.8%，但耗时占总过程 78%。讨论：在单卡 24GB 显存及更小候选数量下，如何通过前置查询改写弥补轻量重排模型的精度损失仍有待验证。',
        highlights: [
          {
            id: 'hl-pa-7-1',
            text: '深层重排模型在复杂多步问题上提升 6.8%，但耗时占总过程 78%。',
          },
        ],
      },
      {
        page_no: 9,
        heading: '6. 局限性与未来工作',
        content:
          '重型重排模型单次耗时达 385ms，在普通消费级单卡上难以满足交互式实时响应需求，且未报告负采样温度参数。',
      },
    ],
    pB: [
      {
        page_no: 1,
        heading: '1. 引言',
        content:
          '面向消费级单卡 GPU 环境，本文提出前置轻量查询重写与 6 层知识蒸馏重排序框架，重点降低重排序计算开销与显存占用。',
      },
      {
        page_no: 5,
        heading: '3.2 评测子集与硬件约束',
        content:
          '评测基于 NQ-Small（50万段）公开子集，在单卡 RTX 4090 上测量端到端检索响应耗时。',
      },
      {
        page_no: 6,
        heading: '4.1 轻量模型消融与多跳掉点',
        content:
          '6 层轻量蒸馏重排模型在简单事实题上仅需 48ms 即可完成 20 条候选精排，但在复杂多步问答场景下跨段落关联理解能力有限，召回率下降明显。',
        highlights: [
          {
            id: 'hl-pb-6-1',
            text: '6 层轻量蒸馏重排模型在简单事实题上仅需 48ms 即可完成 20 条候选精排',
          },
        ],
      },
    ],
    pC: [
      {
        page_no: 1,
        heading: '1. 摘要',
        content: '针对中文技术领域知识库，系统分析 256/512/1024 字切片粒度对召回完整性的影响。',
      },
    ],
    pD: [
      {
        page_no: 1,
        heading: '1. 摘要',
        content: '提出将复杂多跳问题拆解为多步子查询的方法，但多轮串行调用使整体开销增至 4.2 倍。',
      },
    ],
  },

  paper_keypoints: {
    pA: [
      { key: 'focus', label: '研究问题', value: '提升复杂问题检索准确率', page_no: 2, verified: true },
      {
        key: 'condition',
        label: '实验条件',
        value: '大规模语料（880万段） · 8张高端算力卡',
        page_no: 4,
        verified: true,
      },
      {
        key: 'limitation',
        label: '局限性',
        value: '重型重排模型单次耗时达 385ms，普通显卡难运行',
        page_no: 9,
        verified: true,
      },
      {
        key: 'temperature',
        label: '负采样温度参数',
        value: '原文未提及，需在复现实验中自行验证。',
        page_no: null,
        verified: true,
        is_not_mentioned: true,
      },
    ],
    pB: [
      { key: 'focus', label: '研究问题', value: '降低重排序计算开销与显存占用', page_no: 1, verified: true },
      {
        key: 'condition',
        label: '实验条件',
        value: '较小评测子集（50万段） · 单卡 RTX 4090',
        page_no: 5,
        verified: true,
      },
      {
        key: 'limitation',
        label: '局限性',
        value: '复杂多步问答场景下准确率下降明显',
        page_no: 6,
        verified: true,
      },
      {
        key: 'temperature',
        label: '负采样温度参数',
        value: '原文未提及，需在复现实验中自行验证。',
        page_no: null,
        verified: true,
        is_not_mentioned: true,
      },
    ],
  },

  annotations: [
    {
      id: 'a1',
      project_id: 'proj-a',
      paper_id: 'pA',
      paper_code: '论文A',
      page_no: 4,
      quote: '基于大规模数据集，同步比较检索准确率与单次响应耗时。',
      comment: '论文A与论文B的测试集规模相差 17 倍，需先固定统一评测集版本再比较方法优劣。',
      task_ref: 'E02',
      created_at: '11-24',
    },
    {
      id: 'a2',
      project_id: 'proj-a',
      paper_id: 'pA',
      paper_code: '论文A',
      page_no: 7,
      quote: '深层重排模型在复杂多步问题上提升 6.8%，但耗时占总过程 78%。',
      comment: '改进切入点：先用轻量查询重写过滤无关段落，再将重排候选数从 50 条缩至 15 条。',
      task_ref: 'E02',
      created_at: '11-25',
    },
  ],

  notes: [
    {
      id: 'n-exp-1',
      project_id: 'proj-a',
      note_type: 'experiment',
      title: 'E02 基线复现与复杂问题掉点分析',
      task_ref: 'E02',
      paper_refs: ['论文A p.4', '论文B p.6'],
      goal: '在 50 万段中文评测集 v1.2 上复现轻量重排序，记录召回率与单次响应耗时。',
      setup: '单卡 RTX 4090 · 固定随机种子 42 · 单条独立测试 · 候选 20 条',
      observation:
        '简单事实题召回率达 84.6%（48ms），但复杂多步题降至 74.8%，原因是原始问题未拆解导致初筛遗漏关键段落。',
      next_step: '在 E03 中分别单独测试“查询重写”和“缩减候选数”两项改进的效果。',
      is_private: true,
      updated_at: '2026-11-27',
    },
    {
      id: 'n-read-1',
      project_id: 'proj-a',
      note_type: 'reading',
      title: '检索实验评价口径核对记录',
      task_ref: 'E01',
      paper_refs: ['论文A p.4'],
      goal: '统一对比实验的控制变量与耗时测试标准。',
      setup: '核对语料规模、分段长度、初筛候选数量与单条测试方式。',
      observation: '部分文献按大批量并行平均折算耗时，本课题统一按单条请求独立测量响应时间。',
      next_step: '固定评测脚本并保存至实验档案 E01。',
      is_private: true,
      updated_at: '2026-11-23',
    },
  ],

  planning_config: {
    project_id: 'proj-a',
    mentor_mode: 'multiple',
    proposal_deadline: '2027-03-01',
    midterm_deadline: '2027-09-01',
    thesis_deadline: '2028-03-01',
    degree_req: '学位论文与可复现实验',
    gpu_spec: 'RTX 4090 (24GB) × 1',
    weekly_hours: 20,
    datasets: [
      { name: '公开评测集（中文检索 v1.2）', status: 'ready' },
      { name: '合作医院私有病历语料', status: 'pending' },
    ],
    career_goal: '算法工程就业',
    skill_focus: '检索评测、延迟优化、消融分析',
  },

  candidates: [
    {
      id: 'c1',
      code: '候选 01',
      title: '查询重写与轻量重排序的低算力组合优化',
      source_tag: '导师候选一 · 论文A/B对照',
      reason: '适配单卡 4090 与公开语料，兼顾检索准确率改进与低延迟部署。',
      gate_status: 'ready',
      selectable: true,
      score_meaning: 4.5,
      score_innovation: 4.0,
      score_feasibility: 4.8,
      composite_score: 4.53,
      study_fit: 4.2,
      job_fit: 4.9,
      is_selected: true,
    },
    {
      id: 'c2',
      code: '候选 02',
      title: '根据初筛得分差异动态缩减重排候选数量',
      source_tag: 'E02 实验观察衍生',
      reason: '方法切口明确，适合撰写小论文，需补充多步问题统计检验。',
      gate_status: 'ready',
      selectable: true,
      score_meaning: 4.3,
      score_innovation: 4.4,
      score_feasibility: 4.3,
      composite_score: 4.33,
      study_fit: 4.7,
      job_fit: 4.3,
      is_selected: false,
    },
    {
      id: 'c3',
      code: '候选 03',
      title: '合作医院私有病历语料下的领域检索适配',
      source_tag: '导师候选二',
      reason: '脱敏语料使用许可尚未获批，数据前置条件待核实。',
      gate_status: 'data_pending',
      gate_reason: '私有病历语料授权尚未获批，暂不能作为主线开题。',
      selectable: false,
      score_meaning: 4.6,
      score_innovation: 4.1,
      score_feasibility: null,
      composite_score: null,
      study_fit: 4.5,
      job_fit: 4.2,
      is_selected: false,
    },
    {
      id: 'c4',
      code: '候选 04',
      title: '大规模多智能体联合强化学习重排序训练',
      source_tag: '文献拓展方向',
      reason: '需多张高端算力卡长期训练，超出当前设备与开题时间预算。',
      gate_status: 'over_budget',
      gate_reason: '算力需求超出单卡 RTX 4090 (24GB) 硬件预算。',
      selectable: false,
      score_meaning: 4.4,
      score_innovation: 4.8,
      score_feasibility: 1.5,
      composite_score: null,
      study_fit: 4.6,
      job_fit: 3.5,
      is_selected: false,
    },
  ],

  stage_drafts: [
    {
      id: 'sd-1',
      stage_label: '第一阶段：基准构建与基线测试（第1—2周）',
      task_code: 'E01',
      title: '构建中文评测集 v1.2 并跑通混合检索基线',
      week_range: '第1—2周',
      description: '任务 E01：对齐评价口径，整理 50 万段中文评测集 v1.2 并测试混合检索基线。',
      status: 'done',
    },
    {
      id: 'sd-2',
      stage_label: '第二阶段：轻量重排序复现与耗时分析（第3—4周）',
      task_code: 'E02',
      title: '复现轻量重排序并测试复杂问题响应耗时',
      week_range: '第3—4周',
      description: '任务 E02：在单卡 4090 上复现轻量重排，测试单次响应耗时与复杂多步题召回率。',
      status: 'in_progress',
    },
    {
      id: 'sd-3',
      stage_label: '第三阶段：单变量对照实验（第5—7周）',
      task_code: 'E03',
      title: '查询重写与缩减候选数单变量对照实验',
      week_range: '第5—7周',
      description: '任务 E03：分别测试“仅查询重写”、“仅缩减窗口”与“联合方案”三组对照结果。',
      status: 'pending',
    },
    {
      id: 'sd-4',
      stage_label: '第四阶段：开题报告与小论文整理（第8—10周）',
      task_code: 'T04',
      title: '整理开题报告与阶段小论文初稿',
      week_range: '第8—10周',
      description: '任务 T04：汇总文献对比表与 E01—E03 实验图表，形成开题材料与论文初稿。',
      status: 'pending',
    },
  ],

  schedule_version: 'v2.0',
  stages: [
    {
      id: 'st-e01',
      project_id: 'proj-a',
      task_code: 'E01',
      title: 'E01 统一评测集与基线',
      week_range: '第1—2周',
      start_slot: 0,
      span_slots: 1,
      deliverable: '前10召回率 78.4% · 31ms',
      status: 'done',
      progress_note: '验证通过',
      plan_version: 'v2.0',
    },
    {
      id: 'st-e02',
      project_id: 'proj-a',
      task_code: 'E02',
      title: 'E02 轻量重排复现测试',
      week_range: '第3—4周',
      start_slot: 1,
      span_slots: 1,
      deliverable: '预研组合方案 86.1% · 62ms',
      status: 'in_progress',
      progress_note: '进行中（复杂题掉点待调优）',
      plan_version: 'v2.0',
    },
    {
      id: 'st-e03',
      project_id: 'proj-a',
      task_code: 'E03',
      title: 'E03 单变量对照实验',
      week_range: '第5—7周',
      start_slot: 2,
      span_slots: 2,
      deliverable: '单变量对照表与统计检验',
      status: 'refining',
      progress_note: '按导师意见细化',
      plan_version: 'v2.0',
    },
    {
      id: 'st-t04',
      project_id: 'proj-a',
      task_code: 'T04',
      title: 'T04 开题报告与论文初稿',
      week_range: '第8—10周',
      start_slot: 4,
      span_slots: 2,
      deliverable: '开题报告与实验图表',
      status: 'pending',
      progress_note: '待开展',
      plan_version: 'v2.0',
    },
  ],

  plan_versions: [
    {
      id: 'pv-1',
      version_tag: 'v1.0',
      change_summary: '初始开题四阶段计划确认',
      created_at: '2026-11-10',
      snapshot_tasks: [
        { task_code: 'E01', title: 'E01 统一评测集与基线', status: 'in_progress' },
        { task_code: 'E02', title: 'E02 轻量重排复现测试', status: 'pending' },
      ],
    },
    {
      id: 'pv-2',
      version_tag: 'v2.0',
      change_summary: 'E01 验证通过后锁定记录；根据 E02 观察将 E03 拆分为单变量对照',
      created_at: '2026-11-26',
      snapshot_tasks: [
        { task_code: 'E01', title: 'E01 统一评测集与基线', status: 'done' },
        { task_code: 'E02', title: 'E02 轻量重排复现测试', status: 'in_progress' },
        { task_code: 'E03', title: 'E03 单变量对照实验', status: 'refining' },
        { task_code: 'T04', title: 'T04 开题报告与论文初稿', status: 'pending' },
      ],
    },
  ],

  experiments: [
    {
      id: 'exp-e01-v10',
      project_id: 'proj-a',
      exp_code: 'E01',
      version_tag: 'v1.0',
      title: 'E01 · 混合检索基线建立',
      env_params: '单卡 RTX 4090 (24GB) · 固定随机种子 42 · 单条独立测试',
      dataset_version: '中文检索评测集 v1.2（50万文档块，1,200条测试题，版本已核对）',
      dataset_verified: true,
      summary: '混合基线较单一语义检索提升 1.9% 召回率，单次耗时 31ms，作为后续重排序统一输入。',
      synced_to_mentor: true,
      synced_at: '2026-11-21 18:10',
      created_at: '2026-11-21',
      metrics: [
        {
          id: 'm-e01-1',
          group_name: '传统关键词检索基线',
          recall_at_10: 64.2,
          rank_acc: 51.8,
          latency_ms: 14,
          remark_tag: '基线',
          is_ours: false,
        },
        {
          id: 'm-e01-2',
          group_name: '单一语义检索基线',
          recall_at_10: 76.5,
          rank_acc: 65.1,
          latency_ms: 26,
          remark_tag: '基线',
          is_ours: false,
        },
        {
          id: 'm-e01-3',
          group_name: '关键词＋语义混合基线',
          recall_at_10: 78.4,
          rank_acc: 67.9,
          latency_ms: 31,
          remark_tag: '统一输入',
          is_ours: true,
        },
      ],
    },
    {
      id: 'exp-e02-v21',
      project_id: 'proj-a',
      exp_code: 'E02',
      version_tag: 'v2.1',
      title: 'E02 · 轻量重排序复现与候选数量对照',
      env_params: '单卡 RTX 4090 · 半精度推理 · 单条独立测试 · 种子 42',
      dataset_version: '中文检索评测集 v1.2（简单事实题 800 条 ＋ 复杂多步题 400 条）',
      dataset_verified: true,
      summary:
        '直接复现论文B在复杂多步题上召回率仅 74.8%；加入轻量查询重写并将候选数缩至 15 条后，整体召回率达 86.1%，响应耗时较重型模型大幅降低（62ms vs 385ms）。',
      design_alert:
        '当前预研组合同时改动了“查询重写”与“缩减至 15 条候选”两个变量，需在 E03 中补做单变量对照。',
      synced_to_mentor: true,
      synced_at: '2026-11-27 16:05',
      created_at: '2026-11-27',
      metrics: [
        {
          id: 'm-e02-1',
          group_name: 'E01 混合基线（不重排）',
          recall_at_10: 78.4,
          rank_acc: 67.9,
          latency_ms: 31,
          remark_tag: '基线',
          is_ours: false,
        },
        {
          id: 'm-e02-2',
          group_name: '重型重排模型（候选50条，论文A）',
          recall_at_10: 86.9,
          rank_acc: 77.4,
          latency_ms: 385,
          remark_tag: '耗时过高',
          is_ours: false,
        },
        {
          id: 'm-e02-3',
          group_name: '轻量重排模型（候选20条，论文B）',
          recall_at_10: 82.1,
          rank_acc: 72.6,
          latency_ms: 48,
          remark_tag: '复杂题掉点',
          is_ours: false,
        },
        {
          id: 'm-e02-4',
          group_name: '轻量查询重写＋缩至15条（本课题）',
          recall_at_10: 86.1,
          rank_acc: 76.8,
          latency_ms: 62,
          remark_tag: '当前较优',
          is_ours: true,
        },
      ],
    },
  ],

  reports: [
    {
      id: 'rep-a1',
      project_id: 'proj-a',
      title: '低资源检索增强问答阶段研究报告草稿',
      background_md:
        '针对多阶段检索中交叉编码重排序延迟较高 [[paper:pA:4|论文A p.4]]，以及轻量蒸馏模型在复合查询上召回下降的问题 [[paper:pB:6|论文B p.6]]，本课题在单卡 RTX 4090 条件下研究查询重写与窄窗口重排协同方法。',
      results_md:
        '在 50 万段中文评测集 v1.2 上采用单条独立测试 [[exp:exp-e01-v10:v1.0|实验 E01 v1.0]]。预研方案将单次响应耗时从 385ms 降至 62ms，前 10 召回率达到 86.1% [[exp:exp-e02-v21:v2.1|实验 E02 v2.1]]。',
      next_plan_md: '在 E03 中分别测试查询重写与缩减候选数各自的效果，并补充统计显著性检验。',
      bound_paper_ids: ['pA', 'pB'],
      bound_paper_labels: ['论文A p.4', '论文B p.6'],
      bound_exp_versions: ['E01 v1.0', 'E02 v2.1'],
      pending_exp_note: 'E03 消融对照',
      review_status: 'draft',
      citations: [
        {
          kind: 'paper',
          target_id: 'pA',
          label: '论文A p.4',
          page_no: 4,
          excerpt: '基于大规模数据集，同步比较检索准确率与单次响应耗时。',
          verified: true,
        },
        {
          kind: 'paper',
          target_id: 'pB',
          label: '论文B p.6',
          page_no: 6,
          excerpt: '6 层轻量蒸馏重排模型在简单事实题上仅需 48ms 即可完成 20 条候选精排',
          verified: true,
        },
        {
          kind: 'experiment',
          target_id: 'exp-e01-v10',
          label: '实验 E01 v1.0',
          version_tag: 'v1.0',
          excerpt: '混合基线前10召回率 78.4%，单次耗时 31ms',
          verified: true,
        },
        {
          kind: 'experiment',
          target_id: 'exp-e02-v21',
          label: '实验 E02 v2.1',
          version_tag: 'v2.1',
          excerpt: '轻量查询重写＋缩至15条：召回率 86.1%，单次耗时 62ms',
          verified: true,
        },
      ],
    },
  ],

  recommendations: [
    {
      id: 'r1',
      project_id: 'proj-a',
      rec_type: 'frontier',
      title: '基于列表蒸馏的低耗时重排序新方法',
      source_venue: 'arXiv',
      pub_date: '2026-10',
      reason: '关联任务 E02：提供 15 条候选单次重排思路，可进一步缩短响应时间。',
      target_task: 'E02',
      adopt_target: 'literature',
      action_label: '加入文献库',
      adopted: false,
    },
    {
      id: 'r2',
      project_id: 'proj-a',
      rec_type: 'similar',
      title: '按问题复杂度动态调整检索候选数量研究',
      source_venue: 'SIGIR',
      pub_date: '2026-08',
      reason: '关联多篇对比：与本课题缩减候选数思路相近，建议纳入对比表明确差异。',
      target_task: 'E02',
      adopt_target: 'compare',
      action_label: '加入对比表',
      adopted: false,
    },
    {
      id: 'r3',
      project_id: 'proj-a',
      rec_type: 'skill',
      title: '检索实验统计显著性检验与耗时对比绘图脚本',
      source_venue: '方法工具库',
      pub_date: '2026-09',
      reason: '关联任务 E03：用于检验对照实验提升是否具有统计显著性。',
      target_task: 'E03',
      adopt_target: 'schedule',
      action_label: '加入学习任务',
      adopted: false,
    },
  ],

  feedbacks: [
    {
      id: 'fb1',
      project_id: 'proj-a',
      mentor_name: '朱芳',
      target_ref: '实验 E02 v2.1',
      category: '实验设计',
      content:
        '已看 E02 v2.1 数据，召回率 86.1% 且耗时压到 62ms 趋势不错。下一步在 E03 中请把“仅查询重写”和“仅缩减候选数”拆成两组单变量对照，下周组会重点看两项各自的贡献。',
      status: 'unread',
      created_at: '11-27 16:20',
    },
    {
      id: 'fb2',
      project_id: 'proj-a',
      mentor_name: '朱芳',
      target_ref: '选题确认 · 候选 01',
      category: '方向确认',
      content: '同意围绕候选问题一开展开题准备。医院私有病历语料审批周期长，暂不纳入论文主线。',
      status: 'confirmed',
      created_at: '11-20 11:05',
      confirmed_at: '11-20 14:30',
    },
  ],

  qa_sessions: [
    {
      id: 'qs-a1',
      project_id: 'proj-a',
      title: 'E02 复杂多步题掉点归因与单卡改进',
      updated_at: '2026-11-27 10:42',
    },
  ],

  qa_messages: {
    'qs-a1': [
      {
        id: 'm1',
        session_id: 'qs-a1',
        role: 'user',
        status: 'completed',
        content: '结合论文A、论文B和 E02 实验结果，为什么轻量重排在复杂多步问题上掉点明显？单卡条件下怎么改进？',
        citations: [],
        trace: [],
        created_at: '10:42',
      },
      {
        id: 'm2',
        session_id: 'qs-a1',
        role: 'assistant',
        status: 'completed',
        model_tier: 'reasoning',
        latency_ms: 1620,
        tokens_in: 1480,
        tokens_out: 412,
        cost_cny: 0.0125,
        cost_complete: true,
        is_mock: true,
        created_at: '10:42',
        trace: [
          { step: 1, name: '任务识别', status: 'done', detail: '深度推理（reasoning）', model_tier: 'light', latency_ms: 42 },
          { step: 2, name: '课题检索', status: 'done', detail: '当前课题文献库 · 命中章节缓存', cache_hit: true, latency_ms: 68 },
          { step: 3, name: '模型分析', status: 'done', detail: '深度推理主通道 · 按需调用', model_tier: 'reasoning', latency_ms: 1410 },
          { step: 4, name: '来源核对', status: 'done', detail: '页码与实验版本已核验', latency_ms: 100 },
        ],
        content: `从本课题文献与实验记录来看，复杂多步问题召回率下降（74.8%）主要有两方面原因：

1. **模型理解深度与初筛遗漏：** [[paper:pA:7|论文A p.7]] 显示深层重排模型更擅长捕捉跨段落关联信息，而 [[paper:pB:6|论文B p.6]] 的 6 层轻量模型表征能力有限；同时 [[exp:exp-e02-v21:v2.1|实验 E02 v2.1]] 中复杂问题未经拆解，导致前 20 条初筛结果漏掉了中间关键段落。

2. **单卡可执行改进方案：**
- **子问题拆解检索：** 用轻量小模型将复杂问题拆为两条子问题并行检索，显存增量可控；
- **按初筛分差动态重排：** 初筛得分差距明显时直接输出结果，仅对难以区分的问题执行 15 条候选重排，进一步压缩平均耗时。`,
        citations: [
          {
            kind: 'paper',
            target_id: 'pA',
            label: '论文A p.7',
            page_no: 7,
            excerpt: '深层重排模型在复杂多步问题上提升 6.8%，但耗时占总过程 78%。',
            verified: true,
          },
          {
            kind: 'paper',
            target_id: 'pB',
            label: '论文B p.6',
            page_no: 6,
            excerpt: '6 层轻量蒸馏重排模型在简单事实题上仅需 48ms 即可完成 20 条候选精排',
            verified: true,
          },
          {
            kind: 'experiment',
            target_id: 'exp-e02-v21',
            label: '实验 E02 v2.1',
            version_tag: 'v2.1',
            excerpt: '复杂多步题直接复现召回率为 74.8%；结合轻量查询重写后回升至 86.1%。',
            verified: true,
          },
        ],
      },
    ],
  },

  compare_default: {
    papers: [
      { paper_id: 'pA', paper_code: '论文A', title: 'Dense-Rerank', venue: 'ACL', year: '2025' },
      { paper_id: 'pB', paper_code: '论文B', title: 'LiteRewrite', venue: 'EMNLP', year: '2026' },
    ],
    rows: [
      {
        dimension: '研究重点',
        cells: [
          { paper_id: 'pA', text: '提升复杂查询召回率', page_no: 2, verified: true },
          { paper_id: 'pB', text: '压缩重排序计算开销', page_no: 1, verified: true },
        ],
        insight: '分别侧重高精度与低延迟，存在平衡空间。',
      },
      {
        dimension: '数据集',
        cells: [
          { paper_id: 'pA', text: 'MS-MARCO（880万段）', page_no: 4, verified: true },
          { paper_id: 'pB', text: 'NQ-Small（50万段）', page_no: 5, verified: true },
        ],
        insight: '样本规模差异大，需先建立统一评测子集（E01）。',
      },
      {
        dimension: '硬件与耗时',
        cells: [
          { paper_id: 'pA', text: '8×A100 · 单次 385ms', page_no: 4, verified: true },
          { paper_id: 'pB', text: '1×RTX 4090 · 单次 48ms', page_no: 6, verified: true },
        ],
        insight: '论文B符合本课题单卡条件，但多跳问题掉点明显。',
      },
    ],
    suggested_topic: '在单卡算力约束下，采用前置轻量查询重写配合窄窗口（Top-15）重排，能否兼顾召回率与响应速度？',
  },
};
