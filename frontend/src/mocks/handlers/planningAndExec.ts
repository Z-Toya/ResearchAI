import { HttpResponse, http } from 'msw';
import { parseCitationSegments } from '@/components/common/CitationText';
import type { ProjectSeed } from '@/mocks/fixtures/projectA';
import {
  getMockDb,
  recomputeProjectStats,
  recordMockTopicChange,
  resolveMockStageDeliverables,
  saveMockScheduleVersion,
  saveMockSourceTask,
} from '@/mocks/state';
import { computeNextExperimentVersion } from '@/services/m4CrossModule';
import { API_ERROR_CODES } from '@/types/api';
import type {
  ArchiveMaterialItem,
  CandidateTopic,
  CitationRef,
  EvidenceLinkItem,
  ExperimentItem,
  FixedTopicAnalysis,
  MentorMode,
  MissingInfoItem,
  PaperItem,
  PlanningConfig,
  PlanningStageDraft,
  PlanStageItem,
  PlanWeightMode,
  QaMessage,
  QaPlanningIdeaPayload,
  QaPlanningIdeaResult,
  StageDeliverable,
  StageFileItem,
  StageReport,
} from '@/types/domain';
import { fail, isMentorRequest, ok, resolveProjectOrError } from './common';

function latestMockArchives(experiments: ExperimentItem[]) {
  const latest = new Map<string, ExperimentItem>();
  for (const exp of experiments) {
    const code = exp.exp_code.toUpperCase();
    const previous = latest.get(code);
    if (!previous || exp.version_tag.localeCompare(previous.version_tag, undefined, { numeric: true }) > 0) {
      latest.set(code, exp);
    }
  }
  return [...latest.values()];
}

function findMockImportedArchiveStage(stages: PlanStageItem[], exp: ExperimentItem, filename: string) {
  return stages.find((stage) => stage.deliverables?.some(
    (file) => file.source_type === 'archive' &&
      (file.source_exp_id === exp.id || (!file.source_exp_id && file.filename === filename)),
  ));
}

function mockArchiveStatus(exp: ExperimentItem): ArchiveMaterialItem['determined_status'] {
  if (!exp.metrics.length && !exp.summary.trim()) return 'in_progress';
  return exp.design_alert ? 'refining' : 'done';
}

function archiveMetricKey(metric: Omit<ExperimentItem['metrics'][number], 'id'>) {
  return JSON.stringify([
    metric.group_name.trim(), metric.recall_at_10, metric.rank_acc, metric.latency_ms,
    metric.remark_tag?.trim() || '', metric.is_ours,
  ]);
}

function inspectMockArchives(project: ProjectSeed) {
  const items: ArchiveMaterialItem[] = latestMockArchives(project.experiments).map((exp) => {
    const filename = `${exp.exp_code}_${exp.version_tag}_实验档案结果.md`;
    const imported = findMockImportedArchiveStage(project.stages, exp, filename);
    const matched = imported ?? project.stages.find(
      (stage) => stage.task_code.toUpperCase() === exp.exp_code.toUpperCase(),
    );
    const determinedStatus = mockArchiveStatus(exp);
    return {
      experiment_id: exp.id,
      exp_code: exp.exp_code,
      version_tag: exp.version_tag,
      title: exp.title,
      env_params: exp.env_params,
      dataset_version: exp.dataset_version,
      dataset_verified: exp.dataset_verified,
      summary: exp.summary,
      design_alert: exp.design_alert,
      synced_to_mentor: exp.synced_to_mentor,
      synced_at: exp.synced_at,
      metrics: exp.metrics,
      matched_stage_id: matched?.id,
      matched_task_code: matched?.task_code,
      matched_stage_title: matched?.title,
      determined_status: determinedStatus,
      status_reason:
        determinedStatus === 'done'
          ? `已在实验档案上交 ${exp.exp_code} ${exp.version_tag} 完整指标与结论，自动判定完成`
          : exp.design_alert
            ? `实验档案存在设计提醒（${exp.design_alert}），建议细化或手动确认`
            : '实验档案尚未填写指标或结果小结',
      result_filename: filename,
      already_in_schedule: !!imported,
    };
  });
  const acceptedFormats = [
    'word(.doc/.docx)',
    'pdf(.pdf)',
    'image(.png/.jpg/.jpeg/.webp/.gif/.bmp/.svg)',
    'excel(.xls/.xlsx/.csv)',
    'ppt(.ppt/.pptx)',
    'markdown/text/code(.md/.txt/.json/.py/.zip)',
  ];
  return {
    project_id: project.overview.id,
    schedule_version: project.schedule_version,
    total_archives: project.experiments.length,
    completed_codes: items.filter((i) => i.determined_status === 'done').map((i) => i.exp_code),
    pending_sync_count: items.filter((i) => !i.already_in_schedule).length,
    accepted_formats: acceptedFormats,
    stages: project.stages.map((st) => {
      const cleanTitle = st.title.startsWith(st.task_code)
        ? st.title.slice(st.task_code.length).trim() || st.title
        : st.title;
      return {
        section_id: `archive-sec-${st.id}`,
        section_title: `${st.task_code} · ${cleanTitle}（${st.week_range}）`,
        auto_generated: true,
        stage_id: st.id,
        task_code: st.task_code,
        title: st.title,
        week_range: st.week_range,
        expected_deliverable: st.deliverable,
        status: st.status,
        upload_endpoint: `/api/v1/projects/${project.overview.id}/stages/${st.id}/deliverables`,
        accepted_formats: acceptedFormats,
        deliverables: st.deliverables ?? [],
      };
    }),
    items,
  };
}

function computeMockMissingFields(cfg: PlanningConfig): MissingInfoItem[] {
  const missing: MissingInfoItem[] = [];
  const detail = (cfg.mentor_topic_detail || '').trim();
  const kw = (cfg.keywords || '').trim();
  if (cfg.mentor_mode === 'fixed' && !detail) {
    missing.push({
      field: 'mentor_topic_detail',
      label: '老师指定的课题名称与具体要求',
      hint: '请补充老师指定的明确题目与验收要求，AI 将据此分析实现方法与意义',
      required: true,
    });
  } else if (cfg.mentor_mode === 'scoped' && !detail) {
    missing.push({
      field: 'mentor_topic_detail',
      label: '老师划定的研究方向范围与边界',
      hint: '请补充老师划定的范围边界，AI 将在该范围内推荐方向并评分',
      required: true,
    });
  }
  if (cfg.mentor_mode !== 'fixed' && !kw) {
    missing.push({
      field: 'keywords',
      label: '研究关键词',
      hint: '补充 2—5 个研究关键词以提升文献与笔记匹配准确度',
      required: false,
    });
  }
  return missing;
}

function hydrateMockReport(project: ProjectSeed, report: StageReport): StageReport {
  const texts = [report.background_md, report.results_md, report.next_plan_md];
  const citations: CitationRef[] = [];
  const seen = new Set<string>();
  const paperIds = new Set<string>(report.bound_paper_ids ?? []);
  const expVersions = new Set<string>(report.bound_exp_versions ?? []);

  for (const text of texts) {
    for (const seg of parseCitationSegments(text)) {
      if (seg.type !== 'citation') continue;
      const { anchor } = seg;
      const key = `${anchor.kind}:${anchor.target_id}:${anchor.locator ?? ''}`;
      if (seen.has(key)) continue;
      seen.add(key);

      if (anchor.kind === 'paper') {
        const pageNo = Number(anchor.locator ?? '0');
        const paper = project.papers.find((p) => p.id === anchor.target_id);
        const removed = !paper || paper.parse_status === 'deleted' || paper.parse_status === 'deleting';
        const validPage =
          Boolean(paper) &&
          !removed &&
          paper!.parse_status === 'ready' &&
          pageNo > 0 &&
          pageNo <= (paper!.page_count ?? 99);
        if (validPage && paper) {
          paperIds.add(paper.id);
        }
        citations.push({
          kind: 'paper',
          target_id: anchor.target_id,
          label: anchor.label,
          page_no: pageNo > 0 ? pageNo : undefined,
          excerpt: removed
            ? '来源已移除'
            : (project.paper_pages[anchor.target_id]?.find((pg) => pg.page_no === pageNo)?.content.slice(0, 72) ??
              paper?.focus ??
              ''),
          verified: validPage,
          source_removed: removed || undefined,
        });
      } else if (anchor.kind === 'experiment') {
        const exp = project.experiments.find(
          (e) =>
            (e.id === anchor.target_id || e.exp_code === anchor.target_id) &&
            (!anchor.locator || e.version_tag === anchor.locator),
        );
        if (exp) {
          expVersions.add(`${exp.exp_code} ${exp.version_tag}`);
        }
        citations.push({
          kind: 'experiment',
          target_id: exp?.id ?? anchor.target_id,
          label: anchor.label,
          version_tag: exp?.version_tag ?? anchor.locator,
          excerpt: exp?.summary ?? '',
          verified: Boolean(exp),
        });
      } else {
        const note = project.notes.find((n) => n.id === anchor.target_id);
        citations.push({
          kind: 'note',
          target_id: anchor.target_id,
          label: anchor.label,
          excerpt: note?.observation.slice(0, 72) ?? '',
          verified: Boolean(note),
        });
      }
    }
  }

  const boundPaperIds = Array.from(paperIds);
  const boundPaperLabels = boundPaperIds.map((pid) => {
    const p = project.papers.find((item) => item.id === pid);
    if (!p || p.parse_status === 'deleted' || p.parse_status === 'deleting') {
      return `${p?.code ?? pid}（来源已移除）`;
    }
    return p.code;
  });

  const boundExpVersions = Array.from(expVersions);
  const unsynced = project.experiments
    .filter((e) => {
      const tag = `${e.exp_code} ${e.version_tag}`;
      return (boundExpVersions.length === 0 || boundExpVersions.includes(tag)) && !e.synced_to_mentor;
    })
    .map((e) => `${e.exp_code} ${e.version_tag}`);

  return {
    ...report,
    bound_paper_ids: boundPaperIds,
    bound_paper_labels: boundPaperLabels,
    bound_exp_versions: boundExpVersions,
    pending_exp_note:
      unsynced.length > 0
        ? `关联实验 ${unsynced.join('、')} 尚未同步至导师端（提交报告不会自动同步实验记录）`
        : report.pending_exp_note,
    citations,
  };
}

function normalizeUniqueStrings(list: string[] | undefined): string[] {
  if (!list) return [];
  const out: string[] = [];
  const seen = new Set<string>();
  for (const raw of list) {
    const trimmed = raw.trim();
    if (!trimmed || seen.has(trimmed)) continue;
    seen.add(trimmed);
    out.push(trimmed);
  }
  return out;
}

function matchesMockExpectedDraft(
  current: StageReport,
  expected: {
    expected_stage_id?: string;
    expected_title?: string;
    expected_background_md?: string;
    expected_results_md?: string;
    expected_next_plan_md?: string;
    expected_bound_paper_ids?: string[];
    expected_bound_exp_versions?: string[];
  },
): boolean {
  if (expected.expected_stage_id !== undefined && expected.expected_stage_id !== (current.stage_id ?? '')) {
    return false;
  }
  if (expected.expected_title !== undefined && expected.expected_title !== current.title) {
    return false;
  }
  if (
    expected.expected_background_md !== undefined &&
    expected.expected_background_md !== current.background_md
  ) {
    return false;
  }
  if (
    expected.expected_results_md !== undefined &&
    expected.expected_results_md !== current.results_md
  ) {
    return false;
  }
  if (
    expected.expected_next_plan_md !== undefined &&
    expected.expected_next_plan_md !== current.next_plan_md
  ) {
    return false;
  }
  if (expected.expected_bound_paper_ids !== undefined) {
    const actualPapers = normalizeUniqueStrings(current.bound_paper_ids);
    const wantPapers = normalizeUniqueStrings(expected.expected_bound_paper_ids);
    if (
      actualPapers.length !== wantPapers.length ||
      actualPapers.some((v, idx) => v !== wantPapers[idx])
    ) {
      return false;
    }
  }
  if (expected.expected_bound_exp_versions !== undefined) {
    const actualExps = normalizeUniqueStrings(current.bound_exp_versions);
    const wantExps = normalizeUniqueStrings(expected.expected_bound_exp_versions);
    if (
      actualExps.length !== wantExps.length ||
      actualExps.some((v, idx) => v !== wantExps[idx])
    ) {
      return false;
    }
  }
  return true;
}

function computeCompositeScore(
  meaning: number | null,
  innovation: number | null,
  feasibility: number | null,
  mode: PlanWeightMode,
): number | null {
  if (meaning === null || innovation === null || feasibility === null) return null;
  const raw =
    mode === 'job'
      ? 0.25 * meaning + 0.25 * innovation + 0.5 * feasibility
      : 0.35 * meaning + 0.4 * innovation + 0.25 * feasibility;
  return Number(raw.toFixed(2));
}

function deriveMockSlots(weekRange: string): { start_slot: number; span_slots: number } {
  const trimmed = weekRange.trim();
  const hasMilestone = trimmed.includes('开题') || trimmed.includes('节点');
  const nums = (trimmed.match(/\d+/g) || []).map(Number);
  if (nums.length === 0) {
    return hasMilestone ? { start_slot: 5, span_slots: 1 } : { start_slot: 0, span_slots: 1 };
  }
  const w1 = nums[0] ?? 1;
  if (hasMilestone) {
    const start = Math.min(5, Math.max(0, Math.floor((w1 - 1) / 2)));
    return { start_slot: start, span_slots: 5 - start + 1 };
  }
  if (nums.length >= 2) {
    const w2 = Math.max(w1, nums[1] ?? w1);
    if (w1 === 8 && w2 === 10) return { start_slot: 4, span_slots: 2 };
    const start = Math.min(5, Math.max(0, Math.floor((w1 - 1) / 2)));
    const end = Math.min(5, Math.max(start, Math.floor((w2 - 1) / 2)));
    return { start_slot: start, span_slots: end - start + 1 };
  }
  const start = Math.min(5, Math.max(0, Math.floor((w1 - 1) / 2)));
  return { start_slot: start, span_slots: 1 };
}

function evaluateMockGate(
  title: string,
  reason: string,
  cfg: PlanningConfig,
): { gate_status: 'ready' | 'data_pending' | 'over_budget'; selectable: boolean; feasibility: number | null; gate_reason?: string } {
  const combined = `${title} ${reason}`;
  const lowerGpu = cfg.gpu_spec.toLowerCase();
  const hasCluster = ['a100', 'h100', 'h800', 'a800', '8张', '8×', '8x', '4×a', '4xa', '集群'].some((k) => lowerGpu.includes(k));
  const needsCluster = ['多张高端算力卡', '8张', 'a100', 'h100', '大规模多智能体', '超出当前设备'].some((k) =>
    combined.toLowerCase().includes(k),
  );
  if (needsCluster && !hasCluster) {
    return {
      gate_status: 'over_budget',
      selectable: false,
      feasibility: 1.5,
      gate_reason: `算力需求超出当前 ${cfg.gpu_spec} 硬件或时间预算。`,
    };
  }
  const hasPendingMatch = cfg.datasets.some(
    (ds) =>
      ds.status === 'pending' &&
      (combined.includes(ds.name) || (ds.name.includes('私有') && combined.includes('私有'))),
  );
  if (hasPendingMatch) {
    return {
      gate_status: 'data_pending',
      selectable: false,
      feasibility: null,
      gate_reason: reason || '相关数据集授权尚未获批，暂不能作为主线开题。',
    };
  }
  const gpuBonus = hasCluster ? 0.55 : /4090|3090|4080|24gb/.test(lowerGpu) ? 0.35 : lowerGpu ? 0.15 : 0.1;
  const timeBonus = cfg.weekly_hours >= 25 ? 0.3 : cfg.weekly_hours >= 18 ? 0.22 : cfg.weekly_hours >= 12 ? 0.1 : -0.2;
  const readyCount = cfg.datasets.filter((dataset) => dataset.status === 'ready').length;
  const dataBonus = readyCount >= 2 ? 0.22 : readyCount === 1 ? 0.14 : -0.25;
  const days = (Date.parse(cfg.proposal_deadline) - Date.now()) / 86_400_000;
  const deadlineBonus = days >= 60 ? 0.12 : days < 20 ? -0.35 : 0;
  const lowerCombined = combined.toLowerCase();
  const lightHits = ['轻量', '门控', '裁剪', '剪枝', '缓存', '半精度', 'fp16', '8-bit', '评测流水线', '少样本'].filter(
    (kw) => lowerCombined.includes(kw),
  ).length;
  const heavyHits = ['跨场景', '跨域', '分布偏移', '不确定性', '信息瓶颈', '对抗', '全链路'].filter((kw) =>
    lowerCombined.includes(kw),
  ).length;
  const feasibility = Math.min(
    4.9,
    Math.max(2.6, 3.65 + gpuBonus + timeBonus + dataBonus + deadlineBonus + lightHits * 0.11 - heavyHits * 0.14),
  );
  return { gate_status: 'ready', selectable: true, feasibility: Math.round(feasibility * 10) / 10 };
}

function inferMockCareerMode(careerGoal?: string): PlanWeightMode {
  const lower = (careerGoal || '').trim().toLowerCase();
  if (
    ['读博', '博士', '升学', '深造', '保研', '考研', '直博', '硕博', '学术', '高校', '教职', '科研院所', 'phd', 'academic'].some(
      (kw) => lower.includes(kw),
    )
  ) {
    return 'academic';
  }
  return 'job';
}

function analyzeMockDynamicScores(
  title: string,
  reason: string,
  mode: PlanWeightMode,
  cfg: PlanningConfig,
  paperCount: number,
  seedMeaning: number,
  seedInnovation: number,
): { meaning: number; innovation: number } {
  const combined = `${title} ${reason}`;
  const lower = combined.toLowerCase();
  let meaning = 3.75;
  const detailTokens = (cfg.mentor_topic_detail || '')
    .split(/[\s,，、；。·]+/)
    .filter((t) => t.length >= 2);
  const detailHits = detailTokens.filter((t) => combined.includes(t)).length;
  meaning += detailHits >= 2 ? 0.32 : detailHits === 1 ? 0.18 : 0;
  const kwTokens = (cfg.keywords || '')
    .split(/[,，、;；\s]+/)
    .filter(Boolean);
  const kwHits = kwTokens.filter((k) => lower.includes(k.toLowerCase())).length;
  meaning += kwHits >= 2 ? 0.25 : kwHits === 1 ? 0.14 : 0;
  const trackKeywords =
    mode === 'academic'
      ? ['机理', '理论', '因果', '泛化', '显著性', '消融', '边界', '表征', '不确定性', '信息瓶颈']
      : ['低延迟', '延迟', '吞吐', '显存', '部署', '轻量化', '流水线', '工程', '压测', '兜底', '服务'];
  meaning += trackKeywords.filter((k) => lower.includes(k)).length * 0.08;

  let innovation = 3.65;
  innovation +=
    ['自适应', '动态', '门控', '蒸馏', '因果', '解耦', '不确定性', '信息瓶颈', '先验', '跨粒度', '两阶段', '分级路由'].filter(
      (k) => lower.includes(k),
    ).length * 0.11;
  innovation += paperCount >= 3 ? 0.14 : paperCount >= 1 ? 0.07 : 0;
  if (combined.includes('评测流水线') || combined.includes('接口封装') || combined.includes('高稳健路线')) {
    innovation -= 0.18;
  }

  meaning = Math.min(4.9, Math.max(3.2, 0.55 * meaning + 0.45 * seedMeaning));
  innovation = Math.min(4.9, Math.max(3.1, 0.55 * innovation + 0.45 * seedInnovation));
  return {
    meaning: Math.round(meaning * 10) / 10,
    innovation: Math.round(innovation * 10) / 10,
  };
}

function mockCandidateDTO(stored: ProjectSeed['candidates'][number], mode: PlanWeightMode): CandidateTopic {
  const { pending_scope: pendingScope, ...candidate } = stored;
  const defaultFeasRationale =
    candidate.gate_status === 'ready'
      ? candidate.feasibility_rationale ||
        '数据与对照基线公开可复现，计算开销匹配现有单卡环境；即便核心模块初期增益有限，也可通过阈值回退与单变量消融稳步产出结论，不会中途卡死。'
      : candidate.feasibility_rationale;
  return {
    ...candidate,
    feasibility_rationale: defaultFeasRationale,
    pending_review: Boolean(pendingScope),
    selectable: candidate.gate_status === 'ready' && !pendingScope,
    suggested_score_meaning: candidate.suggested_score_meaning ?? candidate.score_meaning,
    suggested_score_innovation: candidate.suggested_score_innovation ?? candidate.score_innovation,
    composite_score: candidate.gate_status === 'ready'
      ? computeCompositeScore(candidate.score_meaning, candidate.score_innovation, candidate.score_feasibility, mode)
      : null,
  };
}

export function importMockQaIdeaToPlanning(
  project: ProjectSeed,
  input: QaPlanningIdeaPayload,
): { error: Response } | { data: QaPlanningIdeaResult } {
  const focusMode = input.focus_mode;
  if (focusMode && focusMode !== 'job' && focusMode !== 'academic') {
    return { error: fail(400, API_ERROR_CODES.BAD_REQUEST, 'focus_mode 仅支持 job 或 academic') };
  }

  const msgId = input.message_id?.trim() || '';
  let question = '';
  let cleanedAnswer = '';
  const verifiedRefs: string[] = [];
  const evidenceLinks: EvidenceLinkItem[] = [];
  const expLabels: string[] = [];

  const cleanMarkdown = (raw: string) =>
    raw
      .replace(/\[\[(?:paper|exp):[^|\]]+\|([^\]]+)\]\]/g, '[$1]')
      .replace(/^#{1,6}\s*/gm, '')
      .replace(/\*\*/g, '')
      .replace(/`/g, '')
      .replace(/\s+/g, ' ')
      .trim();

  if (msgId) {
    let targetMsg: QaMessage | undefined;
    for (const msgs of Object.values(project.qa_messages)) {
      targetMsg = msgs.find((m) => m.id === msgId);
      if (targetMsg) break;
    }
    if (!targetMsg) {
      return { error: fail(404, API_ERROR_CODES.NOT_FOUND, '问答消息不存在') };
    }
    if (targetMsg.role !== 'assistant' || targetMsg.status !== 'completed') {
      return { error: fail(400, API_ERROR_CODES.BAD_REQUEST, '仅已完成的回答可转存') };
    }
    const messages = project.qa_messages[targetMsg.session_id] ?? [];
    question =
      messages
        .slice(0, messages.findIndex((msg) => msg.id === msgId))
        .reverse()
        .find(
          (msg) =>
            msg.role === 'user' &&
            (!targetMsg?.client_request_id || msg.client_request_id === targetMsg.client_request_id),
        )?.content ?? '';
    cleanedAnswer = cleanMarkdown(targetMsg.content);

    const seenRef = new Set<string>();
    for (const cit of targetMsg.citations) {
      if (cit.kind === 'paper' && cit.verified && cit.page_no) {
        const paper = project.papers.find(
          (p) => p.id === cit.target_id && p.parse_status !== 'deleted' && p.parse_status !== 'deleting',
        );
        if (!paper) continue;
        const ref = `${paper.code} p.${cit.page_no}`;
        if (seenRef.has(ref)) continue;
        seenRef.add(ref);
        verifiedRefs.push(ref);
        evidenceLinks.push({
          ref_id: paper.code,
          paper_id: paper.id,
          title: paper.title || paper.code,
          page_no: cit.page_no,
          excerpt: cit.excerpt || paper.focus,
          why_relevant: '源自科研问答核验原文证据',
          source_type: 'library',
          verified: true,
        });
      } else if (cit.kind === 'experiment' && cit.verified && cit.label) {
        if (!expLabels.includes(cit.label)) expLabels.push(cit.label);
      }
    }
  }

  if (input.keywords?.trim()) {
    const existingKws = (project.planning_config.keywords || '')
      .split(/[,，、;；]+/)
      .map((k) => k.trim())
      .filter(Boolean);
    const seen = new Set(existingKws.map((k) => k.toLowerCase()));
    for (const part of input.keywords.split(/[,，、;；]+/)) {
      const kw = part.trim();
      if (kw && !seen.has(kw.toLowerCase())) {
        seen.add(kw.toLowerCase());
        existingKws.push(kw);
      }
    }
    project.planning_config.keywords = existingKws.join('，');
    project.planning_config.missing_fields = computeMockMissingFields(project.planning_config);
  }

  const cfg = project.planning_config;
  const isFixed = cfg.mentor_mode === 'fixed';
  const rawIdea = cleanMarkdown(input.idea_summary || '') || cleanedAnswer;

  const deriveTitle = () => {
    const cleanQ = question
      .trim()
      .replace(/[？?。！!；;\s]+$/g, '')
      .replace(/^(请问|请帮我分析|帮我分析|请分析|如何|怎么|怎样|能否|能不能|结合[^，,：:]*[，,：:])\s*/, '')
      .slice(0, 56);
    const base = cleanQ || rawIdea.split(/[。；：:\n]/)[0]?.trim().slice(0, 56) || '';
    if (!base) return '';
    if (isFixed && !/方法|方案|策略|机制/.test(base)) {
      return `${base} · 实现方案`;
    }
    return base;
  };

  const title = (input.title?.trim() || deriveTitle()).slice(0, 300);
  if (!title && !rawIdea) {
    return { error: fail(400, API_ERROR_CODES.BAD_REQUEST, '请提供问答消息 ID 或要转入科研规划的想法标题与思路') };
  }

  const evalMode: PlanWeightMode = focusMode || inferMockCareerMode(cfg.career_goal || project.overview.career_goal);
  const candidateKind: 'topic' | 'method' = isFixed ? 'method' : 'topic';
  const lockedTopic = isFixed
    ? cfg.mentor_topic_detail?.trim() || project.overview.research_question || project.overview.name
    : undefined;
  const sourceTag = isFixed ? '科研问答好想法 · 实现方法' : '科研问答灵感转入';
  const gpuLabel = cfg.gpu_spec || '当前单卡实验设备';

  const whatTo =
    input.what_to_research?.trim() ||
    (isFixed
      ? `围绕既定课题「${lockedTopic}」，针对问答探讨的核心问题（${(question || title).slice(0, 80)}）设计可验证实现方法。`
      : `基于科研问答灵感（${(question || title).slice(0, 80)}），聚焦验证「${title}」在当前课题场景下的有效性与边界。`);

  const howTo =
    input.how_to_research?.trim() ||
    (rawIdea || `结合科研问答结论与课题现有基线，在 ${gpuLabel} 条件下实施单变量对照与消融验证。`).slice(0, 280);

  const innovation =
    input.innovation_point?.trim() ||
    `源自科研问答针对 ${verifiedRefs.join('、') || '课题现有文献与实验结论'} 的交叉推理，形成低试错成本且可直接衔接阶段排期的改进方案。`;

  const feasibilityRationale =
    input.feasibility_rationale?.trim() ||
    `该思路直接建立在本课题科研问答已核验资料之上，算力开销适配 ${gpuLabel}（每周约 ${cfg.weekly_hours || 20} 小时），可先在子集完成快速验证再扩展完整实验，风险可控、不会因前置条件缺失而失败。`;

  const reason = (rawIdea || whatTo).slice(0, 240);
  const gate = evaluateMockGate(title, `${reason} ${howTo}`, cfg);
  const dynamic = analyzeMockDynamicScores(
    title,
    `${reason} ${whatTo} ${howTo}`,
    evalMode,
    cfg,
    project.papers.length,
    4.3,
    4.2,
  );
  const composite = gate.selectable
    ? computeCompositeScore(dynamic.meaning, dynamic.innovation, gate.feasibility, evalMode)
    : null;

  const readyDatasets =
    input.required_datasets && input.required_datasets.length > 0
      ? input.required_datasets
      : cfg.datasets.filter((d) => d.status === 'ready').map((d) => d.name);

  const baselines =
    input.baseline_methods && input.baseline_methods.length > 0
      ? input.baseline_methods
      : expLabels.length > 0
        ? expLabels
        : verifiedRefs.length > 0
          ? [`文献基线（${verifiedRefs[0]}）`, '单变量消融对照基线']
          : ['课题现有标准基线', '未引入问答改进项的对照基线'];

  const metrics =
    input.primary_metrics && input.primary_metrics.length > 0
      ? input.primary_metrics
      : ['核心任务主评价指标', '端到端耗时与显存占用'];

  const quickPass =
    input.quick_check_pass_criteria?.trim() ||
    `在 ${gpuLabel} 小样本评测集跑通流程，主指标优于或持平对照基线且无显存溢出`;

  const autoSelect = Boolean(input.auto_select) && gate.selectable;
  if (autoSelect) {
    for (const item of project.candidates) {
      item.is_selected = false;
    }
    project.overview.research_question = isFixed
      ? `围绕既定课题「${lockedTopic}」，采用实现方法：${title}`
      : title;
  }

  const candId = msgId ? `c-qa-${msgId}` : `c-qa-${Date.now().toString(36)}`;
  const existingIdx = msgId ? project.candidates.findIndex((c) => c.id === candId) : -1;
  const existingCand = existingIdx >= 0 ? project.candidates[existingIdx] : undefined;
  const nextIdx = project.candidates.length + 1;
  const storedCandidate: ProjectSeed['candidates'][number] = {
    id: candId,
    code: existingCand?.code ?? `候选 ${String(nextIdx).padStart(2, '0')}`,
    title,
    source_tag: sourceTag,
    reason,
    gate_status: gate.gate_status,
    gate_reason: gate.gate_reason,
    selectable: gate.selectable,
    score_meaning: dynamic.meaning,
    score_innovation: dynamic.innovation,
    score_feasibility: gate.feasibility,
    composite_score: composite,
    focus_mode: focusMode,
    candidate_kind: candidateKind,
    locked_topic_title: lockedTopic,
    study_fit: dynamic.innovation,
    job_fit: gate.feasibility ?? 3.8,
    is_selected: Boolean(existingCand?.is_selected) || autoSelect,
    scope_basis:
      cfg.mentor_mode === 'scoped' && cfg.mentor_topic_detail?.trim()
        ? `学生通过科研问答提炼输入，契合导师划定范围：${cfg.mentor_topic_detail.trim().slice(0, 80)}`
        : undefined,
    what_to_research: whatTo,
    how_to_research: howTo,
    innovation_point: innovation,
    feasibility_rationale: feasibilityRationale,
    derived_from_gap: verifiedRefs.join(' · ') || '科研问答推理沉淀',
    quick_check_hint: quickPass,
    baseline_methods: baselines,
    primary_metrics: metrics,
    required_datasets: readyDatasets,
    required_compute: gpuLabel,
    quick_check_pass_criteria: quickPass,
    verified_refs: verifiedRefs,
    evidence_links: evidenceLinks,
  };

  if (existingIdx >= 0) {
    project.candidates[existingIdx] = storedCandidate;
  } else {
    project.candidates.push(storedCandidate);
  }

  const dto = mockCandidateDTO(storedCandidate, evalMode);
  return {
    data: {
      target: 'planning',
      created_id: dto.id,
      title: dto.title,
      candidate_kind: candidateKind,
      is_selected: dto.is_selected,
      focus_mode: evalMode,
      destination_path: `/student/${project.overview.id}/planning/candidates`,
      candidate: dto,
    },
  };
}
export const planningAndExecHandlers = [
  http.get('/api/v1/projects/:id/planning/config', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const cfg = resolved.project.planning_config;
    cfg.missing_fields = computeMockMissingFields(cfg);
    return ok(cfg);
  }),

  http.put('/api/v1/projects/:id/planning/config', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const body = (await request.json()) as Partial<{
      mentor_mode: MentorMode;
      mentor_topic_detail: string;
      keywords: string;
      clear_old_candidates: boolean;
      proposal_deadline: string;
      midterm_deadline: string;
      thesis_deadline: string;
      degree_req: string;
      gpu_spec: string;
      weekly_hours: number;
      datasets: Array<{ name: string; status: 'ready' | 'pending' }>;
      career_goal: string;
      skill_focus: string;
      fixed_analysis: FixedTopicAnalysis;
      manual_selected_topic: {
        candidate_id?: string;
        title: string;
        research_question?: string;
        what_to_research?: string;
        how_to_research?: string;
        innovation_point?: string;
        feasibility_rationale?: string;
        baseline_methods?: string[];
        primary_metrics?: string[];
        required_datasets?: string[];
        required_compute?: string;
        quick_check_pass_criteria?: string;
        focus_mode?: PlanWeightMode;
      };
    }>;
    const { clear_old_candidates, manual_selected_topic, fixed_analysis, ...rest } = body;
    const cfg = resolved.project.planning_config;
    Object.assign(cfg, rest);
    if (fixed_analysis) {
      cfg.fixed_analysis = {
        ...fixed_analysis,
        model_used: fixed_analysis.model_used || '人工录入',
        updated_at: '刚刚',
      };
      if (!cfg.mentor_topic_detail?.trim() && fixed_analysis.specified_topic) {
        cfg.mentor_topic_detail = fixed_analysis.specified_topic;
      }
      resolved.project.overview.research_question =
        fixed_analysis.refined_question?.trim() || fixed_analysis.specified_topic;
    }
    if (manual_selected_topic && manual_selected_topic.title?.trim()) {
      const title = manual_selected_topic.title.trim();
      const rq = manual_selected_topic.research_question?.trim() || title;
      resolved.project.overview.research_question = rq;
      for (const c of resolved.project.candidates) {
        c.is_selected = false;
      }
      const existing = resolved.project.candidates.find(
        (c) =>
          (manual_selected_topic.candidate_id && c.id === manual_selected_topic.candidate_id) ||
          c.source_tag === '手动录入已定课题',
      );
      if (existing) {
        existing.title = title;
        existing.reason = manual_selected_topic.what_to_research?.trim() || existing.reason;
        existing.what_to_research =
          manual_selected_topic.what_to_research?.trim() || existing.what_to_research;
        existing.how_to_research =
          manual_selected_topic.how_to_research?.trim() || existing.how_to_research;
        existing.innovation_point =
          manual_selected_topic.innovation_point?.trim() || existing.innovation_point;
        existing.feasibility_rationale =
          manual_selected_topic.feasibility_rationale?.trim() || existing.feasibility_rationale;
        existing.baseline_methods =
          manual_selected_topic.baseline_methods ?? existing.baseline_methods;
        existing.primary_metrics =
          manual_selected_topic.primary_metrics ?? existing.primary_metrics;
        existing.required_datasets =
          manual_selected_topic.required_datasets ?? existing.required_datasets;
        existing.required_compute =
          manual_selected_topic.required_compute?.trim() || existing.required_compute || cfg.gpu_spec;
        existing.quick_check_pass_criteria =
          manual_selected_topic.quick_check_pass_criteria?.trim() ||
          existing.quick_check_pass_criteria;
        existing.quick_check_hint = existing.quick_check_pass_criteria || existing.quick_check_hint;
        existing.gate_status = 'ready';
        existing.selectable = true;
        existing.is_selected = true;
        if (manual_selected_topic.focus_mode) {
          existing.focus_mode = manual_selected_topic.focus_mode;
        }
      } else {
        const nextIdx = resolved.project.candidates.length + 1;
        resolved.project.candidates.unshift({
          id: `c-manual-${Date.now().toString(36)}`,
          code: `候选 ${String(nextIdx).padStart(2, '0')}`,
          title,
          source_tag: '手动录入已定课题',
          reason: manual_selected_topic.what_to_research?.trim() || '由用户手动录入并锁定的既定课题方案。',
          gate_status: 'ready',
          selectable: true,
          score_meaning: 4.5,
          score_innovation: 4.4,
          score_feasibility: 4.5,
          study_fit: 4.5,
          job_fit: 4.5,
          composite_score: 4.48,
          is_selected: true,
          focus_mode: manual_selected_topic.focus_mode,
          what_to_research: manual_selected_topic.what_to_research?.trim(),
          how_to_research: manual_selected_topic.how_to_research?.trim(),
          innovation_point: manual_selected_topic.innovation_point?.trim(),
          feasibility_rationale: manual_selected_topic.feasibility_rationale?.trim(),
          baseline_methods: manual_selected_topic.baseline_methods,
          primary_metrics: manual_selected_topic.primary_metrics,
          required_datasets: manual_selected_topic.required_datasets,
          required_compute: manual_selected_topic.required_compute?.trim() || cfg.gpu_spec,
          quick_check_pass_criteria: manual_selected_topic.quick_check_pass_criteria?.trim(),
          quick_check_hint: manual_selected_topic.quick_check_pass_criteria?.trim(),
        });
      }
    }
    cfg.missing_fields = computeMockMissingFields(cfg);
    if (clear_old_candidates) {
      resolved.project.candidates = [];
    }
    if (body.mentor_mode) {
      resolved.project.overview.mentor_mode = body.mentor_mode;
    }
    if (body.gpu_spec !== undefined) {
      resolved.project.overview.gpu_spec = body.gpu_spec;
    }
    if (body.career_goal !== undefined) {
      resolved.project.overview.career_goal = body.career_goal;
    }
    if (body.gpu_spec !== undefined || body.datasets !== undefined ||
      body.weekly_hours !== undefined || body.proposal_deadline !== undefined) {
      for (const cand of resolved.project.candidates) {
        const gate = evaluateMockGate(cand.title, cand.reason, cfg);
        if (cand.is_selected && gate.gate_status !== 'ready') continue;
        cand.gate_status = gate.gate_status;
        cand.selectable = gate.selectable && !cand.pending_scope;
        cand.gate_reason = gate.gate_reason;
        cand.score_feasibility = gate.feasibility;
      }
    }
    return ok(cfg);
  }),

  http.get('/api/v1/projects/:id/planning/candidates', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const url = new URL(request.url);
    const rawMode = url.searchParams.get('mode') || 'job';
    if (rawMode !== 'job' && rawMode !== 'academic') {
      return fail(400, API_ERROR_CODES.BAD_REQUEST, 'mode 参数仅支持 job 或 academic');
    }
    const mode = rawMode as PlanWeightMode;

    const project = resolved.project;
    const scope = project.planning_config.mentor_topic_detail?.trim();
    const pending = url.searchParams.get('pending') === 'true';
    if (pending && (project.planning_config.mentor_mode !== 'scoped' || !scope)) return ok([]);
    const list = project.candidates
      .filter(
        (candidate) =>
          (pending ? candidate.pending_scope === scope : !candidate.pending_scope) &&
          (!candidate.focus_mode || candidate.focus_mode === mode),
      )
      .map((candidate) => mockCandidateDTO(candidate, mode));

    list.sort((a, b) => (b.composite_score ?? -1) - (a.composite_score ?? -1));
    return ok(list);
  }),

  http.post('/api/v1/projects/:id/planning/candidates', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const body = (await request.json()) as {
      title: string;
      source_tag?: string;
      reason?: string;
      focus_mode?: PlanWeightMode;
    };
    const title = body.title?.trim() || '';
    if (!title) {
      return fail(400, API_ERROR_CODES.BAD_REQUEST, '候选研究问题标题不能为空');
    }
    const cfg = resolved.project.planning_config;
    const reason = body.reason?.trim() || '基于当前文献条件差异生成，待评估后纳入主线。';
    const gate = evaluateMockGate(title, reason, cfg);
    const nextIdx = resolved.project.candidates.length + 1;
    const code = `候选 ${String(nextIdx).padStart(2, '0')}`;
    const evalMode: PlanWeightMode = body.focus_mode === 'academic' ? 'academic' : 'job';
    const composite = gate.selectable ? computeCompositeScore(4.4, 4.3, gate.feasibility, evalMode) : null;
    const candidate = {
      id: `c-${Date.now().toString(36)}`,
      code,
      title,
      source_tag: body.source_tag?.trim() || '学生自拟候选',
      reason,
      gate_status: gate.gate_status,
      gate_reason: gate.gate_reason,
      selectable: gate.selectable,
      score_meaning: 4.4,
      score_innovation: 4.3,
      score_feasibility: gate.feasibility,
      composite_score: composite,
      focus_mode: body.focus_mode,
      study_fit: 4.4,
      job_fit: 4.5,
      is_selected: false,
    };
    resolved.project.candidates.push(candidate);
    return ok(mockCandidateDTO(candidate, evalMode), 201);
  }),

  http.delete('/api/v1/projects/:id/planning/candidates/:cid', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    if (isMentorRequest(request)) return fail(403, 40302, '当前身份无权执行此操作');
    const idx = resolved.project.candidates.findIndex((item) => item.id === params.cid);
    if (idx < 0) return fail(404, API_ERROR_CODES.NOT_FOUND, '候选研究问题不存在');
    resolved.project.candidates.splice(idx, 1);
    return ok({ deleted: true });
  }),

  http.post('/api/v1/projects/:id/planning/candidates/generate', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const body = (await request.json().catch(() => ({}))) as {
      prompt?: string;
      mentor_topic_detail?: string;
      keywords?: string;
      target_type?: 'topic' | 'method';
      count?: number;
      replace_existing?: boolean;
      mode?: PlanWeightMode;
      model?: string;
      model_preference?: 'chat' | 'reasoner';
    };
    const cfg = resolved.project.planning_config;
    if (body.mentor_topic_detail !== undefined) {
      cfg.mentor_topic_detail = body.mentor_topic_detail.trim();
    }
    if (body.keywords !== undefined) {
      cfg.keywords = body.keywords;
    }
    // Strictly determined by mentor_mode: only 'fixed' generates methods; multiple/scoped/open generate topics
    const isMethodMode = cfg.mentor_mode === 'fixed';
    if (
      isMethodMode &&
      !cfg.mentor_topic_detail?.trim() &&
      !resolved.project.overview.research_question?.trim()
    ) {
      return fail(
        400,
        API_ERROR_CODES.BAD_REQUEST,
        '请先填写已指定的具体课题题目与要求，再检索文献推荐实现方法',
      );
    }
    const pendingScope =
      cfg.mentor_mode === 'scoped' && !isMethodMode ? cfg.mentor_topic_detail?.trim() : undefined;
    if (cfg.mentor_mode === 'scoped' && !isMethodMode && !pendingScope) {
      return fail(400, API_ERROR_CODES.BAD_REQUEST, '请先填写导师划定的研究范围');
    }
    if (body.replace_existing) {
      resolved.project.candidates = [];
    } else if (pendingScope) {
      resolved.project.candidates = resolved.project.candidates.filter(
        (c) => !c.pending_scope || c.pending_scope === pendingScope,
      );
    }
    const chosenModel = body.model || 'deepseek-chat';
    const count = Math.min(5, Math.max(1, body.count ?? 3));
    const mode: PlanWeightMode =
      body.mode === 'academic' || body.mode === 'job'
        ? body.mode
        : inferMockCareerMode(cfg.career_goal);
    const lockedTopic = (
      cfg.mentor_topic_detail?.trim() ||
      resolved.project.candidates.find((c) => c.is_selected && c.candidate_kind !== 'method')?.title ||
      resolved.project.overview.research_question ||
      resolved.project.overview.name
    ).trim();
    const focus = (
      isMethodMode
        ? lockedTopic
        : pendingScope ||
          body.keywords?.trim() ||
          body.mentor_topic_detail?.trim() ||
          body.prompt?.trim() ||
          resolved.project.overview.name
    ).slice(0, 24);
    const created: CandidateTopic[] = [];
    const templates = isMethodMode
      ? mode === 'academic'
        ? [
            {
              title: `方法方案一：基于置信度分差门控与单变量因果解耦的实现架构（实现「${focus.slice(0, 16)}」）`,
              source_tag: 'AI 方法推荐 · 学术机理向 · 文献方法支撑',
              reason: `紧扣既定课题「${focus}」与关键词，吸收课题文献基线并引入可证伪门控判据，题目目标契合度与文献方法匹配度最高。`,
              sm: 4.8,
              si: 4.7,
            },
            {
              title: `方法方案二：结合跨粒度知识蒸馏与难例自适应重加权的实现方法（实现「${focus.slice(0, 16)}」）`,
              source_tag: 'AI 方法推荐 · 学术机理向 · 文献融合路线',
              reason: '融合上传文献与外部检索文献的蒸馏范式，专门解决本项目在复杂难例上的精度退化。',
              sm: 4.6,
              si: 4.6,
            },
            {
              title: `方法方案三：引入结构先验正则约束的少样本表征对齐方法（实现「${focus.slice(0, 16)}」）`,
              source_tag: 'AI 方法推荐 · 学术机理向 · 先验正则路线',
              reason: `在 ${cfg.gpu_spec} 单卡条件下引入结构先验损失，兼具理论可解释性与收敛稳定性。`,
              sm: 4.5,
              si: 4.6,
            },
          ]
        : [
            {
              title: `方法方案一：轻量门控预筛 + 动态候选窗口裁剪两阶段实现方法（实现「${focus.slice(0, 16)}」）`,
              source_tag: 'AI 方法推荐 · 工程落地方案 · 文献方法支撑',
              reason: `高度契合既定课题「${focus}」，结合文献基线与动态候选裁剪，在 ${cfg.gpu_spec} 单卡上实现精度与低延迟最优平衡。`,
              sm: 4.8,
              si: 4.5,
            },
            {
              title: `方法方案二：6层交叉蒸馏压缩 + FP16/8-bit 批处理推理加速方法（实现「${focus.slice(0, 16)}」）`,
              source_tag: 'AI 方法推荐 · 工程落地方案 · 低显存加速',
              reason: `吸收检索文献蒸馏压缩方案并配合半精度批处理管线，显存与吞吐高适配 ${cfg.gpu_spec}。`,
              sm: 4.6,
              si: 4.4,
            },
            {
              title: `方法方案三：高频特征缓存 + 难例分层回退协同实现方法（实现「${focus.slice(0, 16)}」）`,
              source_tag: 'AI 方法推荐 · 工程落地方案 · 高稳健路线',
              reason: '简单样本低延迟快速直出、难例精细重算，工程容错率高且易于复现验证。',
              sm: 4.5,
              si: 4.3,
            },
          ]
      : mode === 'academic'
        ? [
            {
              title: `基于因果误差分解的「${focus}」单变量消融与机制研究`,
              source_tag: 'AI 推荐 · 学术深造向 · 因果归因',
              reason: '严格剥离各模块独立因果贡献并补充配对统计显著性检验，契合学术论文论证。',
              sm: 4.7,
              si: 4.6,
            },
            {
              title: `分布偏移下「${focus}」的不确定性感知自适应门控建模`,
              source_tag: 'AI 推荐 · 学术深造向 · 理论建模',
              reason: '形式化推导置信度判据与泛化边界，理论立论清晰。',
              sm: 4.6,
              si: 4.7,
            },
            {
              title: `面向「${focus}」跨场景泛化退化机理与失效边界实证研究`,
              source_tag: 'AI 推荐 · 学术深造向 · 泛化分析',
              reason: '构建跨域困难验证子集，定量揭示失效边界。',
              sm: 4.5,
              si: 4.6,
            },
            {
              title: `融合结构先验约束的「${focus}」少样本可解释表征对齐`,
              source_tag: 'AI 推荐 · 学术深造向 · 表征创新',
              reason: '在受限算力下同步提升表征判别力与决策可解释性。',
              sm: 4.6,
              si: 4.5,
            },
            {
              title: `基于信息瓶颈视角的「${focus}」多粒度证据选择机制`,
              source_tag: 'AI 推荐 · 学术深造向 · 信息瓶颈',
              reason: '从信息压缩角度自适应抑制冗余上下文噪声。',
              sm: 4.5,
              si: 4.7,
            },
            {
              title: `针对「${focus}」扰动鲁棒性的对比正则化与置信区间验证`,
              source_tag: 'AI 推荐 · 学术深造向 · 鲁棒理论',
              reason: '建立多随机种子误差棒与对抗稳定性验证链条。',
              sm: 4.4,
              si: 4.5,
            },
          ]
        : [
            {
              title: `面向「${focus}」的低延迟轻量化推理与动态裁剪管线`,
              source_tag: 'AI 推荐 · 工程就业向 · 延迟优化',
              reason: `围绕 ${cfg.gpu_spec} 约束重点压降 P95 响应耗时与显存占用。`,
              sm: 4.6,
              si: 4.4,
            },
            {
              title: `「${focus}」高可复现自动化评测流水线与吞吐压测基准`,
              source_tag: 'AI 推荐 · 工程就业向 · 评测工程',
              reason: '固化数据哈希、并发吞吐与耗时剖析脚本，沉淀工程求职作品。',
              sm: 4.5,
              si: 4.3,
            },
            {
              title: `基于热点缓存索引与半精度加速的「${focus}」吞吐优化方案`,
              source_tag: 'AI 推荐 · 工程就业向 · 系统加速',
              reason: '减少高频相似请求重复计算开销，提升线上服务吞吐率。',
              sm: 4.5,
              si: 4.4,
            },
            {
              title: `针对「${focus}」业务长尾难例的分级路由与兜底重排系统`,
              source_tag: 'AI 推荐 · 工程就业向 · 落地稳健性',
              reason: '设计快慢双通道动态路由，兼顾服务稳定性与复杂查询准确率。',
              sm: 4.6,
              si: 4.5,
            },
            {
              title: `面向消费级单卡的「${focus}」知识蒸馏压缩与部署实践`,
              source_tag: 'AI 推荐 · 工程就业向 · 轻量化部署',
              reason: '完成轻量学生模型蒸馏与量化部署对比，工程闭环清晰。',
              sm: 4.4,
              si: 4.3,
            },
            {
              title: `「${focus}」端到端服务化接口封装与全链路可观测监控`,
              source_tag: 'AI 推荐 · 工程就业向 · 原型系统',
              reason: '构建含耗时分解、坏例回放与指标看板的完整原型系统。',
              sm: 4.4,
              si: 4.2,
            },
          ];
    for (const tpl of templates) {
      if (created.length >= count) break;
      if (
        resolved.project.candidates.some(
          (c) =>
            c.title === tpl.title &&
            (!c.pending_scope || c.pending_scope === pendingScope) &&
            (!c.focus_mode || c.focus_mode === mode),
        )
      ) {
        continue;
      }
      const gate = evaluateMockGate(tpl.title, tpl.reason, cfg);
      const dynScores = analyzeMockDynamicScores(
        tpl.title,
        tpl.reason,
        mode,
        cfg,
        resolved.project.papers.length,
        tpl.sm,
        tpl.si,
      );
      const nextIdx = resolved.project.candidates.length + 1;
      const code = `候选 ${String(nextIdx).padStart(2, '0')}`;
      const composite = gate.selectable
        ? computeCompositeScore(dynScores.meaning, dynScores.innovation, gate.feasibility, mode)
        : null;
      const item = {
        id: `c-gen-${Date.now().toString(36)}-${nextIdx}`,
        code,
        title: tpl.title,
        candidate_kind: isMethodMode ? ('method' as const) : ('topic' as const),
        locked_topic_title: isMethodMode ? lockedTopic : undefined,
        source_tag: tpl.source_tag,
        reason: tpl.reason,
        derived_from_gap: isMethodMode
          ? `方法文献依据（[论文A, p.4] + [论文B, p.6] + 外部检索文献）：适配课题「${focus}」的关键技术方案`
          : `GAP-0${(created.length % 2) + 1}（依据 [论文A, p.4] 与 [论文B, p.6]）：针对单卡受限算力与精度损失的权衡空白`,
        what_to_research: isMethodMode
          ? `围绕既定课题「${focus}」，用该方法解决 ${cfg.gpu_spec} 受限资源下的精度与延迟权衡瓶颈。`
          : `紧扣「${focus}」与 ${cfg.gpu_spec} 资源边界，明确研究低开销与高稳定性权衡问题。`,
        how_to_research: isMethodMode
          ? `固定课题评价口径，按「${tpl.title.slice(0, 22)}」搭建核心模块，对比 [论文A, p.4] / [论文B, p.6] 基线并执行单变量消融。`
          : '优先对齐课题文献库 [论文A, p.4] 基线评价口径，结合关键词复搜核实文献开展单变量消融与统计显著性检验。',
        innovation_point: tpl.reason,
        quick_check_hint: `抽取 50~100 条难例样本在 ${cfg.gpu_spec} 上执行 1~2 天快检，确认指标正向后再全量推进。`,
        verified_refs: [
          `[文献库 P01] 《${resolved.project.papers[0]?.title || '课题核心基线文献'}》(2024)`,
          '[复搜核实 EXT-01] 《Self-RAG: Learning to Retrieve, Generate, and Critique》(2024)',
        ],
        gate_status: gate.gate_status,
        gate_reason: gate.gate_reason,
        selectable: gate.selectable && !pendingScope,
        score_meaning: dynScores.meaning,
        score_innovation: dynScores.innovation,
        score_feasibility: gate.feasibility,
        composite_score: composite,
        focus_mode: mode,
        pending_scope: pendingScope,
        scope_basis: pendingScope
          ? `【${mode === 'academic' ? '学术深造向' : '工程就业向'}】拟在导师范围「${pendingScope}」内验证。${tpl.reason}请核对场景与方法是否符合约束。`
          : undefined,
        study_fit: tpl.sm,
        job_fit: tpl.si,
        is_selected: false,
      };
      resolved.project.candidates.push(item);
      created.push(mockCandidateDTO(item, mode));
    }
    const pagesReadCount = resolved.project.papers.reduce(
      (acc, p) => acc + (resolved.project.paper_pages[p.id]?.length ?? 0),
      0,
    );
    const litGuard = {
      topic_summary: focus,
      search_queries: [focus, cfg.keywords || '检索增强 低延迟重排'],
      library_paper_count: resolved.project.papers.length,
      library_pages_read_count: pagesReadCount,
      keyword_retrieved_count: 2,
      re_verified_count: resolved.project.papers.length + 2,
      evidence_anchors_verified: 4,
      hallucination_blocked_count: 0,
      invalid_page_anchors_blocked: 0,
      paper_syntheses: resolved.project.papers.slice(0, 3).map((p) => {
        const pgs = resolved.project.paper_pages[p.id] ?? [];
        const firstPgNo = pgs[0]?.page_no ?? 1;
        return {
          ref_id: p.code,
          title: p.title,
          venue_year: `${p.venue} ${p.year}`,
          core_method: p.focus || '检索重排核心方法设计',
          resource_condition: `${p.dataset_info} / ${p.compute_info}`,
          key_limitation: `${p.limitation} [${p.code}, p.${firstPgNo}]`,
          evidence_pages: pgs.map((pg) => pg.page_no),
          anchor_citations: pgs.slice(0, 2).map((pg) => `[${p.code}, p.${pg.page_no}]`),
        };
      }),
      research_gaps: [
        {
          gap_id: 'GAP-01',
          gap_type: '算力与资源约束缺口',
          title: `现有重型基线算力需求过高与 ${cfg.gpu_spec} 低延迟约束的矛盾`,
          analysis: `对比课题文献库正文数据可见，高开销深层重排与单卡低延迟实时服务存在明显算力缺口 [论文A, p.4]。`,
          support_refs: ['[论文A, p.4]'],
          support_refs_validated: true,
          suggested_direction: created[0]?.title || `面向「${focus}」的轻量化低延迟优化`,
        },
        {
          gap_id: 'GAP-02',
          gap_type: '方法机制与消融归因缺口',
          title: '多因子耦合评测口径不统一与长尾瓶颈归因缺失',
          analysis: '待核对统一数据集划分及严格单变量消融验证的原文证据。',
          support_refs: [],
          support_refs_validated: false,
          suggested_direction: created[created.length - 1]?.title || '单变量消融与难例归因验证',
        },
      ],
      synthesis_what: created[0]?.what_to_research || `紧扣「${focus}」界定可验证研究问题。`,
      synthesis_how:
        created[0]?.how_to_research || '优先读取文献库基线并结合复搜核实文献开展对照实验。',
      synthesis_innovations: created.slice(0, 2).map((c) => c.innovation_point || c.reason),
      verified_papers: [
        ...resolved.project.papers.slice(0, 2).map((p) => ({
          ref_id: p.code,
          source_type: 'library' as const,
          title: p.title,
          authors: p.authors,
          year: p.year,
          venue: p.venue,
          match_reason: '课题文献库已入库核心文献（第一优先级读取）',
          verify_status: 'verified_library' as const,
          re_search_method: `课题文献库实体验证通过（${p.code}）`,
          limitation: p.limitation,
        })),
        {
          ref_id: 'EXT-01',
          source_type: 'keyword_search' as const,
          title: 'Self-RAG: Learning to Retrieve, Generate, and Critique through Self-Reflection',
          authors: 'Akari Asai et al.',
          year: '2024',
          venue: 'ICLR 2024',
          doi: '10.48550/arXiv.2310.11511',
          match_reason: `关键词检索命中「${focus}」`,
          verify_status: 'verified_re_search' as const,
          re_search_method: '二次复搜精确匹配标题与 DOI 通过 (10.48550/arXiv.2310.11511)',
        },
      ],
      checked_at: '2026-12-03 18:20:00',
    };
    cfg.literature_guard = litGuard;
    return ok(
      {
        items: created,
        meta: {
          source: 'simulated',
          model_name: chosenModel,
          endpoint: '/api/v1/ai/mock-chat/completions',
          latency_ms: 90,
          tokens_in: 140,
          tokens_out: 220,
          context_summary: `已结合课题条件、优先文献库 ${resolved.project.papers.length} 篇 + 关键词检索复搜核实 2 篇`,
          literature_guard: litGuard,
        },
      },
      201,
    );
  }),

  http.post('/api/v1/projects/:id/planning/candidates/:cid/approve', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    if (isMentorRequest(request)) return fail(403, 40302, '当前身份无权执行此操作');
    const candidate = resolved.project.candidates.find((item) => item.id === params.cid);
    if (!candidate) return fail(404, API_ERROR_CODES.NOT_FOUND, '候选研究问题不存在');
    const cfg = resolved.project.planning_config;
    if (candidate.pending_scope) {
      if (cfg.mentor_mode !== 'scoped' || cfg.mentor_topic_detail !== candidate.pending_scope) {
        return fail(409, API_ERROR_CODES.CONFLICT, '导师划定范围已更新，请重新生成候选方向');
      }
      const gate = evaluateMockGate(candidate.title, candidate.reason, cfg);
      candidate.pending_scope = undefined;
      candidate.gate_status = gate.gate_status;
      candidate.score_feasibility = gate.feasibility;
      candidate.selectable = gate.selectable;
      candidate.gate_reason = gate.gate_reason;
    }
    return ok(mockCandidateDTO(candidate, 'job'));
  }),

  http.post('/api/v1/projects/:id/planning/candidates/:cid/score-adjustments', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    if (isMentorRequest(request)) return fail(403, 40302, '当前身份无权执行此操作');
    const candidate = resolved.project.candidates.find((item) => item.id === params.cid);
    if (!candidate) return fail(404, API_ERROR_CODES.NOT_FOUND, '候选研究问题不存在');
    if (candidate.pending_scope) return fail(400, API_ERROR_CODES.PLANNING_NOT_READY, '请先确认候选方向入池');
    const body = (await request.json().catch(() => ({}))) as {
      score_meaning?: number | null;
      score_innovation?: number | null;
      reason?: string;
    };
    const reason = body.reason?.trim() ?? '';
    if (!reason || reason.length > 1000 || (body.score_meaning == null && body.score_innovation == null)) {
      return fail(400, API_ERROR_CODES.BAD_REQUEST, '请填写待调整的分数和调整理由');
    }
    const dto = mockCandidateDTO(candidate, 'job');
    const inBounds = (score: number | null | undefined, suggested: number | null | undefined) =>
      score == null || (typeof score === 'number' && suggested != null && score >= 1 && score <= 5 &&
        Math.abs(score - suggested) <= 1 + 1e-9 && Math.abs(Math.round(score * 10) / 10 - suggested) <= 1 + 1e-9);
    if (!inBounds(body.score_meaning, dto.suggested_score_meaning) ||
      !inBounds(body.score_innovation, dto.suggested_score_innovation)) {
      return fail(400, API_ERROR_CODES.BAD_REQUEST, '分数须为 1 至 5 分，且与原始建议分的差值不超过 1 分');
    }

    candidate.suggested_score_meaning = dto.suggested_score_meaning;
    candidate.suggested_score_innovation = dto.suggested_score_innovation;
    if (body.score_meaning != null) candidate.score_meaning = Math.round(body.score_meaning * 10) / 10;
    if (body.score_innovation != null) candidate.score_innovation = Math.round(body.score_innovation * 10) / 10;
    (candidate.score_adjustments ??= []).push({
      score_meaning: candidate.score_meaning,
      score_innovation: candidate.score_innovation,
      reason,
      adjusted_at: new Date().toISOString(),
      user_id: getMockDb().current_user.id,
    });
    return ok(mockCandidateDTO(candidate, 'job'));
  }),

  http.post('/api/v1/projects/:id/planning/fixed-analysis', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const project = resolved.project;
    const cfg = project.planning_config;
    const body = (await request.json().catch(() => ({}))) as {
      mentor_topic_detail?: string;
      keywords?: string;
      prompt?: string;
      model?: string;
    };
    if (body.mentor_topic_detail !== undefined) {
      cfg.mentor_topic_detail = body.mentor_topic_detail.trim();
    }
    if (body.keywords !== undefined) {
      cfg.keywords = body.keywords.trim();
    }
    const topic = (cfg.mentor_topic_detail || project.overview.research_question || '').trim();
    if (!topic) {
      return fail(400, API_ERROR_CODES.BAD_REQUEST, '请先补充老师指定的课题名称与具体要求');
    }
    const chosenModel = body.model || 'deepseek-chat';
    const analysis: FixedTopicAnalysis = {
      specified_topic: topic,
      refined_question: `在 ${cfg.gpu_spec} 与公开基准约束下，如何围绕「${topic.slice(0, 30)}」构建可复现的方法路线并验证关键指标增益？`,
      feasibility_rationale: `该课题依托已就绪公开基准集与可复现基线，资源需求完全受控于 ${cfg.gpu_spec}；支持先小样本验证再逐步消融推进，不会因算力溢出或数据缺失导致研究失败。`,
      academic_significance: `针对「${topic.slice(0, 24)}」中的效率与精度折中机制建立可解释单变量消融证据，弥补现有文献在高开销假设下的空白。`,
      practical_significance: `完全适配 ${cfg.gpu_spec} 资源条件，产出的轻量化流水线与评测脚本可直接支撑实际场景低延迟部署。`,
      literature_connection: `衔接课题内 ${project.papers.length} 篇核心文献与 ${project.notes.length} 条研究笔记，将基线局限转化为可量化改进切口。`,
      implementation_steps: [
        {
          step_title: '第一步：评测基准对齐与基线复现',
          method: '固定随机种子与数据划分协议，复现标准基线并定位核心瓶颈样本。',
          dataset_plan: cfg.datasets[0]?.name || '公开标准评测集',
          metrics: 'Recall@10 / 排序准确率 / 单次推理延迟 (ms)',
        },
        {
          step_title: '第二步：核心模块改进与单变量消融',
          method: `围绕「${topic.slice(0, 18)}」设计改进模块，严格控制其余超参不变完成消融对照。`,
          dataset_plan: '全量验证集与复杂难例子集双口径评测',
          metrics: '主指标相对增益、显存峰值与配对显著性 p-value',
        },
      ],
      key_challenges_and_fixes:
        '潜在难点在于复杂难例波动；建议先建立难例分层子集并固定温度与候选截断阈值。',
      updated_at: '刚刚',
      model_used: chosenModel,
    };
    cfg.fixed_analysis = analysis;
    cfg.missing_fields = computeMockMissingFields(cfg);
    project.overview.research_question = analysis.refined_question;
    return ok({
      analysis,
      meta: {
        source: 'simulated',
        model_name: chosenModel,
        endpoint: '/api/v1/ai/mock-chat/completions',
        latency_ms: 95,
        tokens_in: 160,
        tokens_out: 260,
        context_summary: `已围绕指定课题结合 ${project.papers.length} 篇文献与 ${project.notes.length} 条笔记生成实现方案`,
      },
    });
  }),

  http.post('/api/v1/projects/:id/planning/candidates/:cid/select', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const project = resolved.project;
    const candidate = project.candidates.find((c) => c.id === params.cid);
    if (!candidate) return fail(404, API_ERROR_CODES.NOT_FOUND, '候选不存在');

    if (candidate.pending_scope || !candidate.selectable || candidate.gate_status !== 'ready') {
      return fail(400, API_ERROR_CODES.PLANNING_NOT_READY, '该候选尚未满足前置条件，不能选定');
    }

    const body = (await request.json().catch(() => ({}))) as {
      sub_question?: string;
      select_as_method?: boolean;
    };
    const isMethodSelection = candidate.candidate_kind === 'method' || Boolean(body.select_as_method);
    if (project.planning_config.mentor_mode === 'fixed' && !isMethodSelection) {
      if (!body.sub_question?.trim()) {
        if (!candidate.is_selected) {
          return fail(
            400,
            API_ERROR_CODES.BAD_REQUEST,
            '当前为固定课题模式，禁止更换主课题方向，仅支持细化子问题',
          );
        }
      } else {
        project.overview.research_question = body.sub_question.trim();
      }
      const selected = project.candidates.find((c) => c.is_selected) || candidate;
      return ok({
        selected_candidate_id: selected.id,
        research_question: project.overview.research_question,
      });
    }

    const prevSelected = project.candidates.find((c) => c.is_selected);
    for (const c of project.candidates) {
      c.is_selected = c.id === candidate.id;
    }
    if (isMethodSelection) {
      const locked =
        candidate.locked_topic_title ||
        project.planning_config.mentor_topic_detail ||
        project.overview.name;
      project.overview.research_question =
        body.sub_question?.trim() || `围绕既定课题「${locked}」，采用实现方法：${candidate.title}`;
    } else {
      project.overview.research_question = body.sub_question?.trim() || candidate.title;
    }
    recordMockTopicChange(project.overview.id, {
      id: `tc-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 6)}`,
      project_id: project.overview.id,
      project_name: project.overview.name,
      action: prevSelected && prevSelected.id !== candidate.id ? 'switched' : 'selected',
      previous_title: prevSelected?.title,
      current_title: candidate.title,
      detail: project.overview.research_question,
      changed_at: '刚刚',
    });
    return ok({
      selected_candidate_id: candidate.id,
      research_question: project.overview.research_question,
    });
  }),

  http.post('/api/v1/projects/:id/planning/candidates/:cid/unselect', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    if (isMentorRequest(request)) return fail(403, 40302, '当前身份无权执行此操作');
    const project = resolved.project;
    const cid = params.cid as string;
    const candidate = project.candidates.find((c) => c.id === cid);
    if (!candidate) {
      return fail(404, API_ERROR_CODES.NOT_FOUND, '候选研究问题不存在');
    }

    if (!candidate.is_selected) {
      return fail(409, API_ERROR_CODES.CONFLICT, '当前选题已变化，请刷新后重试');
    }
    if (project.stages.some((stage) => (stage.deliverables?.length ?? 0) > 0)) {
      return fail(409, API_ERROR_CODES.CONFLICT, '当前排期有已归档的成果文件，无法清空排期');
    }

    for (const c of project.candidates) {
      c.is_selected = false;
    }

    const isFixed = project.planning_config.mentor_mode === 'fixed';
    project.overview.research_question = isFixed
      ? project.planning_config.mentor_topic_detail?.trim() || project.overview.name
      : '';
    recordMockTopicChange(project.overview.id, {
      id: `tc-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 6)}`,
      project_id: project.overview.id,
      project_name: project.overview.name,
      action: 'unselected',
      previous_title: candidate.title,
      current_title: '已取消原选题（待重新选择课题方向）',
      detail: `取消选题《${candidate.title}》并清空原课题排期`,
      changed_at: '刚刚',
    });

    const clearedCount = project.stages.length;
    if (clearedCount > 0) {
      saveMockScheduleVersion(
        project,
        [],
        '取消当前选题并清空原课题关联阶段排期，待重选课题后重新生成',
      );
    } else {
      recomputeProjectStats(project);
    }

    return ok({
      unselected_candidate_id: candidate.id,
      research_question: project.overview.research_question,
      cleared_stage_count: clearedCount,
      schedule_version: project.schedule_version,
    });
  }),

  http.post('/api/v1/projects/:id/planning/qa-ideas', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    if (isMentorRequest(request)) return fail(403, 40302, '当前身份无权执行此操作');
    const body = (await request.json().catch(() => ({}))) as QaPlanningIdeaPayload;
    const imported = importMockQaIdeaToPlanning(resolved.project, body);
    if ('error' in imported) return imported.error;
    return ok(imported.data);
  }),

  http.post('/api/v1/projects/:id/planning/papers', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    if (isMentorRequest(request)) return fail(403, 40302, '当前身份无权执行此操作');
    const body = (await request.json().catch(() => ({}))) as {
      title?: string;
      authors?: string;
      year?: string;
      venue?: string;
      category?: string;
      doi?: string;
      external_url?: string;
      url?: string;
      summary?: string;
      limitation?: string;
      source?: string;
    };
    const title = body.title?.trim() || '';
    if (!title) {
      return fail(400, API_ERROR_CODES.BAD_REQUEST, '文献标题不能为空');
    }
    const rawUrl = body.external_url?.trim() || body.url?.trim() || '';
    const sourceUrl =
      rawUrl ||
      (body.doi?.trim()
        ? `https://doi.org/${body.doi.trim()}`
        : `https://scholar.google.com/scholar?q=${encodeURIComponent(title)}`);
    const isDirectOA = /arxiv\.org|openreview\.net|aclanthology\.org|\.pdf($|\?)/i.test(
      `${rawUrl} ${body.doi || ''}`,
    );
    const dup = resolved.project.papers.find(
      (p) =>
        p.parse_status !== 'deleted' &&
        p.title.trim().toLowerCase() === title.toLowerCase(),
    );
    if (dup) {
      return ok({
        paper: dup,
        already_existed: true,
        downloaded_pdf: dup.has_file,
        source_url: dup.source_url || sourceUrl,
      });
    }
    const letter = String.fromCharCode(65 + resolved.project.papers.length);
    const paper: PaperItem = {
      id: `p-plan-${Date.now().toString(36)}`,
      code: `论文${letter}`,
      title,
      authors: body.authors?.trim() || '检索导入文献',
      year: body.year?.trim() || '2025',
      venue: body.venue?.trim() || body.source?.trim() || '规划检索文献',
      category: body.category?.trim() || '规划检索导入',
      parse_status: 'ready',
      page_count: 1,
      has_file: isDirectOA,
      source_url: sourceUrl,
      dataset_info: isDirectOA ? '已自动下载开放获取 PDF' : '待补充 PDF 原件后提取',
      compute_info: isDirectOA ? '已自动下载开放获取 PDF' : '待补充 PDF 原件后提取',
      focus: body.summary?.trim() || '由科研规划检索一键加入课题文献台账',
      limitation: body.limitation?.trim() || (sourceUrl ? `来源链接：${sourceUrl}` : '待补充 PDF 原件后核验'),
      index_version: 1,
    };
    resolved.project.papers.unshift(paper);
    recomputeProjectStats(resolved.project);
    return ok(
      {
        paper,
        already_existed: false,
        downloaded_pdf: isDirectOA,
        source_url: sourceUrl,
      },
      201,
    );
  }),

  http.post('/api/v1/projects/:id/planning/stages/generate', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const body = (await request.json().catch(() => ({}))) as {
      prompt?: string;
      total_weeks?: number;
      stage_count?: number;
      model?: string;
      include_quick_validation_phase?: boolean;
      force_regenerate?: boolean;
      reset_locked?: boolean;
      only_existing?: boolean;
      start_date?: string;
      target_deadline?: string;
      weekly_hours?: number;
      time_plan_note?: string;
      extra_time_plan?: string;
    };
    if (body.start_date && body.target_deadline && body.target_deadline < body.start_date) {
      return fail(400, API_ERROR_CODES.BAD_REQUEST, '目标节点/截止日期不能早于计划开始日期');
    }
    const quickFirst = body.include_quick_validation_phase !== false;
    const project = resolved.project;
    if (body.only_existing) {
      if (project.stages.length === 0) return ok([]);
      return ok(project.stages.slice(0, 8).map((task) => ({
        id: task.id,
        stage_id: task.id,
        base_version: project.schedule_version,
        stage_label: `${task.title}（${task.week_range}）`,
        task_code: task.task_code,
        title: task.title,
        week_range: task.week_range,
        description: task.deliverable,
        deliverable: task.deliverable,
        status: task.status,
        deliverables: task.deliverables ?? [],
        ai_source: 'existing',
      })));
    }
    const selectedCand = project.candidates.find((c) => c.is_selected);
    const hasSelectedTopic =
      Boolean(selectedCand) ||
      project.planning_config.mentor_mode === 'fixed' ||
      Boolean(project.overview.research_question?.trim());
    if (
      !body.force_regenerate &&
      project.stages.length === 0 &&
      project.candidates.length > 0 &&
      !hasSelectedTopic
    ) {
      return ok([]);
    }
    const currentByCode = new Map(project.stages.map((task) => [task.task_code, task]));
    const freshSchedule = project.stages.length === 0 || body.reset_locked;
    const withRevision = (draft: PlanningStageDraft, index: number) => {
      const task = currentByCode.get(draft.task_code);
      const initialStatus = index === 0 ? 'in_progress' : 'pending';
      const proposedStatus = draft.status === 'done' ? 'pending' : draft.status;
      return {
        ...draft,
        stage_id: task?.id,
        base_version: project.schedule_version,
        deliverables: task?.deliverables ?? [],
        status: freshSchedule ? initialStatus : (task?.status ?? proposedStatus),
      };
    };
    if (!freshSchedule && !body.force_regenerate && !body.prompt?.trim() && !body.total_weeks && !body.stage_count) {
      return ok(project.stages.slice(0, 6).map((task) => ({
        id: task.id,
        stage_id: task.id,
        base_version: project.schedule_version,
        stage_label: `${task.title}（${task.week_range}）`,
        task_code: task.task_code,
        title: task.title,
        week_range: task.week_range,
        description: task.deliverable,
        deliverable: task.deliverable,
        status: task.status,
        deliverables: task.deliverables ?? [],
        ai_source: 'existing',
      })));
    }
    const chosenModel = body.model || 'deepseek-chat';
    const customTopic = (
      selectedCand?.title ||
      project.planning_config.mentor_topic_detail ||
      project.overview.research_question ||
      ''
    ).trim();
    const promptNote = body.prompt?.trim() ? `（已融合要求：${body.prompt.trim().slice(0, 36)}）` : '';
    const count = Math.min(6, Math.max(3, body.stage_count ?? 4));
    const totalWeeks = Math.min(24, Math.max(4, body.total_weeks || 10));
    const base = resolved.project.stage_drafts.map((d, idx) => ({
      ...d,
      title:
        freshSchedule && customTopic && idx > 0
          ? `${d.task_code} 围绕「${customTopic.slice(0, 16)}」的阶段${idx + 1}验证`
          : d.title,
      description:
        d.status === 'done' && !freshSchedule
          ? d.description
          : freshSchedule && customTopic
            ? `围绕选定方向「${customTopic.slice(0, 28)}」推进${d.title} ${promptNote}`.trim()
            : idx === 1 && promptNote
              ? `${d.description} ${promptNote}`
              : d.description,
      deliverable: d.status === 'done' && !freshSchedule ? undefined : `${d.task_code} 阶段验证产出与图表`,
      ai_source: 'simulated' as const,
      ai_model: chosenModel,
      context_summary: `已结合课题条件、${resolved.project.papers.length} 篇文献`,
    }));
    while (base.length < count) {
      const idx = base.length + 1;
      base.push({
        id: `sd-extra-${idx}`,
        stage_label: `第${idx}阶段：拓展验证与总结`,
        task_code: `T0${idx}`,
        title: `T0${idx} 补充泛化验证与材料整理`,
        week_range: '',
        description: `补充跨数据集泛化评测与显著性检验 ${promptNote}`.trim(),
        deliverable: '泛化评测报表与总结文档',
        status: 'pending',
        ai_source: 'simulated' as const,
        ai_model: chosenModel,
        context_summary: `已结合课题条件、${resolved.project.papers.length} 篇文献`,
      });
    }
    const selectedMethodCand = project.candidates.find(
      (c) => c.is_selected && c.candidate_kind === 'method',
    );
    const methodSuffix = selectedMethodCand
      ? `（围绕选定实现方法：${selectedMethodCand.title.slice(0, 28)}）`
      : '';
    const drafts = base.slice(0, count).map((draft, index) => {
      const task = currentByCode.get(draft.task_code);
      if (task?.status === 'done' && !body.reset_locked) {
        return withRevision({
          ...draft, title: task.title, week_range: task.week_range, deliverable: task.deliverable,
        }, index);
      }
      const start = Math.floor(index * totalWeeks / count) + 1;
      const end = Math.max(start, Math.floor((index + 1) * totalWeeks / count));
      const weekRange = start === end ? `第${start}周` : `第${start}—${end}周`;
      const isQuickValStep1 = quickFirst && index === 0;
      const isFollowupAfterQuickVal = quickFirst && index >= 1;
      const customTitle = isQuickValStep1
        ? `${draft.task_code} 最小闭环简单可行性快速验证`
        : !quickFirst && index === 0
          ? `${draft.task_code} 统一评测管线构建与全量基线完整复现`
          : draft.title;
      const customLabelPrefix = isQuickValStep1
        ? '第一阶段：最小闭环简单可行性快速验证'
        : !quickFirst && index === 0
          ? '第一阶段：统一评测管线与全量基线复现'
          : draft.stage_label.split('（')[0];
      return withRevision({
        ...draft,
        title: customTitle,
        week_range: weekRange,
        stage_label: `${customLabelPrefix}（${weekRange}）`,
        planning_basis: isQuickValStep1
          ? `第一阶段仅做低成本简单可行性快速验证（不代表完整研究），确认技术路线在当前环境能跑通${methodSuffix}`
          : isFollowupAfterQuickVal
            ? `在首阶段简单可行性验证通过后正式进入详细研究，对前期验证原型做完善与深度补充（第 ${index + 1} 阶段）${methodSuffix}`
            : `直接进入正式详细科研排期与完整实验推进（第 ${index + 1} 阶段）${methodSuffix}`,
        quick_validation: isQuickValStep1
          ? `【简单可行性快检 · 不代表完整研究】抽取 50~100 条小样本在 ${project.planning_config.gpu_spec} 上跑通最小闭环脚本，验证显存与指标趋势可行。`
          : !quickFirst
            ? `【正式全量阶段核验】按统一随机种子与全量数据集划分直接推进完整对比实验并核对阶段指标。`
            : `【承接首轮快检并深化完善】在前期小样本快检基础上扩展至全量划分样本，补齐对照基线与统计检验。`,
        work_milestones: isQuickValStep1
          ? [
              `${weekRange} 前半：搭建最小验证脚本并抽取小样本切片`,
              `${weekRange} 后半：跑通简单可行性验证（不代表完整研究），确认无资源阻塞后转入正式实验`,
            ]
          : [
              `${weekRange} 前半：${isFollowupAfterQuickVal ? '承接首轮验证结论，完善全量实验管线与对照参数' : '构建完整实验管线与全量数据集固定划分'}`,
              `${weekRange} 中段：执行详细对比/消融实验并记录多组指标与错例`,
              `${weekRange} 后半：完成误差归因补充与阶段成果归档`,
            ],
        detailed_work: isQuickValStep1
          ? `仅围绕核心设想做小样本低成本可行性试错验证（不代表完整科研结论），确认路线顺畅后进入第二阶段正式研究。`
          : isFollowupAfterQuickVal
            ? `正式展开完整科研实验（对第一阶段简单验证的完善与补充）：${draft.description}`
            : `直接开展完整详细的科研实验与过程记录：${draft.description}`,
      }, index);
    });
    const timeConstraintSummary = [
      body.start_date ? `起始 ${body.start_date}` : '',
      body.target_deadline ? `截止 ${body.target_deadline}` : '',
      body.weekly_hours ? `${body.weekly_hours}小时/周` : '',
      body.time_plan_note || body.extra_time_plan || '',
      body.prompt?.trim() ? `阶段要求：${body.prompt.trim()}` : '',
    ]
      .filter(Boolean)
      .join(' · ');
    const enriched = drafts.map((d, idx) =>
      d.status === 'done' || !timeConstraintSummary
        ? d
        : {
            ...d,
            planning_basis: `${d.planning_basis || ''}${idx === 0 || idx === drafts.length - 1 ? `（约束：${timeConstraintSummary}）` : ''}`,
          },
    );
    return ok(enriched);
  }),

  http.post('/api/v1/projects/:id/planning/stages/confirm', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const project = resolved.project;
    const body = (await request.json().catch(() => ({}))) as {
      base_version?: string;
      reset_locked?: boolean;
      replace_stages?: boolean;
      stages?: PlanningStageDraft[];
    };
    if (!body.base_version?.trim()) {
      return fail(400, API_ERROR_CODES.BAD_REQUEST, '缺少草案基准版本，请重新生成草案');
    }
    const drafts = body.stages ?? [];
    if (drafts.length === 0) {
      return fail(400, API_ERROR_CODES.BAD_REQUEST, '阶段草案不能为空');
    }
    if (body.base_version.trim() !== project.schedule_version) {
      return fail(409, API_ERROR_CODES.CONFLICT, '排期已更新，请重新生成阶段草案后再确认');
    }

    const existingById = new Map(project.stages.map((task) => [task.id, task]));
    const nextStages = body.replace_stages ? new Map<string, PlanStageItem>() : new Map(existingById);
    if (body.replace_stages && !body.reset_locked) {
      for (const old of project.stages) {
        if (old.status === 'done') nextStages.set(old.id, old);
      }
    }
    const usedCodes = new Set([...nextStages.values()].map((task) => task.task_code));
    const seenIds = new Set<string>();
    for (const draft of drafts) {
      const code = draft.task_code.trim();
      const draftTitle = draft.title.trim();
      if (!code || !draftTitle) {
        return fail(400, API_ERROR_CODES.BAD_REQUEST, '阶段任务编号与标题不能为空');
      }
      const prev = draft.stage_id ? existingById.get(draft.stage_id) : undefined;
      if (draft.stage_id) {
        if (!prev || seenIds.has(draft.stage_id)) {
          return fail(400, API_ERROR_CODES.BAD_REQUEST, '草案引用了不存在或重复的排期任务');
        }
        seenIds.add(draft.stage_id);
      }
      if (prev?.status === 'done' && !body.reset_locked) continue;
      if (code !== prev?.task_code && usedCodes.has(code)) {
        return fail(400, API_ERROR_CODES.BAD_REQUEST, `任务编号 ${code} 已被使用`);
      }
      if (prev && code !== prev.task_code) {
        usedCodes.delete(prev.task_code);
      }
      usedCodes.add(code);
      const weekRange = draft.week_range.trim() || '第1—2周';
      const title = draftTitle.startsWith(code) || (code === prev?.task_code && draftTitle === prev.title)
        ? draftTitle
        : `${code} ${draftTitle}`;
      const nextStatus = draft.status ?? prev?.status ?? 'pending';
      const task: PlanStageItem = {
        id: prev?.id || `st-${Date.now().toString(36)}-${code}`,
        project_id: project.overview.id,
        task_code: code,
        title,
        week_range: weekRange,
        ...deriveMockSlots(weekRange),
        deliverable: draft.deliverable?.trim() || draft.description.trim() || title,
        status: nextStatus,
        progress_note:
          prev && nextStatus === prev.status ? prev.progress_note : nextStatus === 'done' ? '已完成' : nextStatus === 'in_progress' ? '进行中' : '待开展',
        plan_version: project.schedule_version,
        planning_basis: draft.planning_basis ?? prev?.planning_basis,
        quick_validation: draft.quick_validation ?? prev?.quick_validation,
        work_milestones: draft.work_milestones ?? prev?.work_milestones,
        detailed_work: draft.detailed_work ?? draft.description ?? prev?.detailed_work,
        deliverables: prev?.deliverables ?? draft.deliverables ?? [],
      };
      nextStages.set(task.id, task);
    }

    const versionTag = saveMockScheduleVersion(
      project,
      [...nextStages.values()],
      '由科研规划阶段草案确认并同步至进度排期',
    );
    return ok({ version_tag: versionTag, count: nextStages.size });
  }),

  http.get('/api/v1/projects/:id/schedule', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const project = resolved.project;
    const mentorScope = isMentorRequest(request);
    const stages = project.stages.map((st, idx) => ({
      ...st,
      deliverables: resolveMockStageDeliverables(
        project.overview.id,
        st,
        project.experiments,
        mentorScope,
      ),
      planning_basis:
        st.planning_basis || `紧扣科研规划主线推进第 ${idx + 1} 阶段核心任务`,
      quick_validation:
        st.quick_validation ||
        `【1~2天小样本快检】抽取 50~100 条代表性样本在单卡环境验证脚本与核心指标无异常后再推进全量工作。`,
      work_milestones:
        st.work_milestones && st.work_milestones.length > 0
          ? st.work_milestones
          : [
              `${st.week_range} 前半：对齐数据切片与快检探针脚本`,
              `${st.week_range} 中段：核对快检阈值并开展主体对照实验`,
              `${st.week_range} 后半：整理定量记录与阶段产出《${st.deliverable}》`,
            ],
      detailed_work:
        st.detailed_work ||
        `围绕「${st.title}」严格控制对比变量，输出可复现指标记录与阶段成果文件。`,
    }));
    return ok({
      project_id: project.overview.id,
      current_version: project.schedule_version,
      stages,
    });
  }),

  http.put('/api/v1/projects/:id/schedule', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const project = resolved.project;
    const body = (await request.json()) as {
      base_version: string;
      change_summary: string;
      reset_locked?: boolean;
      stages: PlanStageItem[];
    };

    if (body.base_version !== project.schedule_version) {
      return fail(409, API_ERROR_CODES.CONFLICT, '计划已被更新，请刷新后再改');
    }
    if (!body.stages || body.stages.length === 0) {
      return fail(400, API_ERROR_CODES.BAD_REQUEST, '排期任务列表不能为空');
    }

    const incomingById = new Map(body.stages.map((s) => [s.id, s]));
    if (!body.reset_locked) {
      for (const old of project.stages) {
        if (old.status !== 'done') continue;
        const inc = incomingById.get(old.id);
        if (!inc) {
          return fail(400, API_ERROR_CODES.BAD_REQUEST, `已完成任务 ${old.task_code} 不可删除`);
        }
        if (
          inc.task_code !== old.task_code ||
          inc.title !== old.title ||
          inc.week_range !== old.week_range ||
          inc.deliverable !== old.deliverable ||
          inc.status !== old.status ||
          inc.progress_note !== old.progress_note
        ) {
          return fail(400, API_ERROR_CODES.BAD_REQUEST, `已完成任务 ${old.task_code} 的原始记录不可改写`);
        }
      }
    }

    const prevMap = new Map(project.stages.map((s) => [s.id, s]));
    const nextStages = body.stages.map((s) => {
      const old = prevMap.get(s.id);
      if (old && old.status === 'done' && !body.reset_locked) {
        return old;
      }
      const slots = deriveMockSlots(s.week_range || '第1—2周');
      return {
        ...s,
        project_id: project.overview.id,
        deliverables: old?.deliverables ?? s.deliverables ?? [],
        ...slots,
      };
    });

    saveMockScheduleVersion(project, nextStages, body.change_summary || '调整阶段任务排期');

    return ok({
      project_id: project.overview.id,
      current_version: project.schedule_version,
      stages: project.stages,
    });
  }),

  http.get('/api/v1/projects/:id/schedule/versions', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    return ok(resolved.project.plan_versions);
  }),

  http.get('/api/v1/projects/:id/mentor-sync', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const project = resolved.project;
    const db = getMockDb();
    const files: Array<{
      id: string;
      stage_id: string;
      task_code: string;
      filename: string;
      size_bytes: number;
      source_kind: 'stage_file' | 'deliverable';
      synced_to_mentor: boolean;
      synced_at?: string;
      uploaded_at: string;
    }> = [];
    for (const st of project.stages) {
      for (const dlv of st.deliverables ?? []) {
        files.push({
          id: dlv.id,
          stage_id: st.id,
          task_code: st.task_code,
          filename: dlv.filename,
          size_bytes: dlv.size_bytes,
          source_kind: 'deliverable',
          synced_to_mentor: Boolean(dlv.synced_to_mentor),
          synced_at: dlv.synced_at,
          uploaded_at: dlv.uploaded_at,
        });
      }
      for (const sf of db.stage_files[`${params.id}:${st.id}`] ?? []) {
        files.push({
          id: sf.id,
          stage_id: st.id,
          task_code: st.task_code,
          filename: sf.file_name,
          size_bytes: sf.size_bytes,
          source_kind: 'stage_file',
          synced_to_mentor: Boolean(sf.synced_to_mentor),
          synced_at: sf.synced_at,
          uploaded_at: sf.created_at,
        });
      }
    }
    return ok({
      project_id: project.overview.id,
      schedule: {
        current_version: project.schedule_version,
        stage_count: project.stages.length,
        synced_to_mentor: true,
        synced_version: project.schedule_version,
        needs_sync: false,
      },
      stage_files: files,
      experiments: project.experiments.map((e) => ({
        id: e.id,
        exp_code: e.exp_code,
        version_tag: e.version_tag,
        title: e.title,
        synced_to_mentor: e.synced_to_mentor,
        synced_at: e.synced_at,
      })),
      reports: project.reports.map((r) => ({
        id: r.id,
        stage_id: r.stage_id,
        title: r.title,
        review_status: r.review_status,
        synced_to_mentor: Boolean(
          r.synced_to_mentor ??
            (r.review_status === 'submitted' || r.review_status === 'reviewed'),
        ),
        synced_at: r.synced_at ?? r.submitted_at,
      })),
    });
  }),

  http.post('/api/v1/projects/:id/mentor-sync', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    if (isMentorRequest(request)) return fail(403, 40302, '当前身份无权执行此操作');
    const project = resolved.project;
    const db = getMockDb();
    const body = (await request.json().catch(() => ({}))) as {
      sync_schedule?: boolean;
      stage_file_ids?: string[];
      deliverable_ids?: string[];
      experiment_ids?: string[];
      report_ids?: string[];
    };
    const sfSet = new Set(body.stage_file_ids ?? []);
    const dlvSet = new Set(body.deliverable_ids ?? []);
    const expSet = new Set(body.experiment_ids ?? []);
    const repSet = new Set(body.report_ids ?? []);

    let syncedFiles = 0;
    for (const st of project.stages) {
      for (const dlv of st.deliverables ?? []) {
        if (dlvSet.has(dlv.id)) {
          dlv.synced_to_mentor = true;
          dlv.synced_at = '刚刚';
          syncedFiles += 1;
        }
      }
      for (const sf of db.stage_files[`${params.id}:${st.id}`] ?? []) {
        if (sfSet.has(sf.id)) {
          sf.synced_to_mentor = true;
          sf.synced_at = '刚刚';
          syncedFiles += 1;
        }
      }
    }
    let syncedExps = 0;
    for (const e of project.experiments) {
      if (expSet.has(e.id)) {
        e.synced_to_mentor = true;
        e.synced_at = '刚刚';
        syncedExps += 1;
      }
    }
    let syncedReps = 0;
    for (const r of project.reports) {
      if (repSet.has(r.id)) {
        if (r.review_status === 'draft') {
          return fail(400, API_ERROR_CODES.BAD_REQUEST, '草稿状态的阶段报告请先确认冻结后再上传');
        }
        r.review_status = 'submitted';
        r.synced_to_mentor = true;
        r.synced_at = '刚刚';
        r.submitted_at = '刚刚';
        syncedReps += 1;
      }
    }
    return ok({
      synced_schedule: Boolean(body.sync_schedule),
      synced_files_count: syncedFiles,
      synced_exps_count: syncedExps,
      synced_report_count: syncedReps,
      synced_at: '刚刚',
      status: {
        project_id: project.overview.id,
        schedule: {
          current_version: project.schedule_version,
          stage_count: project.stages.length,
          synced_to_mentor: true,
          synced_version: project.schedule_version,
          needs_sync: false,
        },
        stage_files: [],
        experiments: [],
        reports: [],
      },
    });
  }),

  http.get('/api/v1/projects/:id/schedule/archive-materials', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    return ok(inspectMockArchives(resolved.project));
  }),

  http.post('/api/v1/projects/:id/schedule/sync-archives', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    if (isMentorRequest(request)) return fail(403, 40302, '当前身份无权执行此操作');
    const project = resolved.project;
    const body = (await request.json().catch(() => ({}))) as {
      auto_sync_mentor?: boolean;
      create_missing_stages?: boolean;
      materials?: Array<{
        exp_code: string;
        version_tag?: string;
        title: string;
        env_params?: string;
        dataset_version?: string;
        dataset_verified?: boolean;
        summary?: string;
        design_alert?: string;
        metrics?: Array<Omit<ExperimentItem['metrics'][number], 'id'>>;
      }>;
    };

    const experiments = [...project.experiments];
    for (const mat of body.materials ?? []) {
      const code = mat.exp_code.trim().toUpperCase();
      const ver = mat.version_tag?.trim() || 'v1.0';
      if (!code || !mat.title.trim()) continue;
      const existing = experiments.find(
        (e) => e.exp_code.toUpperCase() === code && e.version_tag === ver,
      );
      const id = existing?.id ?? `exp-${code.toLowerCase()}-${ver}`;
      const item: ExperimentItem = {
        id,
        project_id: project.overview.id,
        exp_code: code,
        version_tag: ver,
        title: mat.title.trim(),
        env_params: mat.env_params?.trim() || '',
        dataset_version: mat.dataset_version?.trim() || '',
        dataset_verified: mat.dataset_verified ?? true,
        summary: mat.summary?.trim() || '',
        design_alert: mat.design_alert?.trim() || '',
        synced_to_mentor: existing?.synced_to_mentor ?? false,
        synced_at: existing?.synced_at,
        created_at: existing?.created_at ?? '刚刚',
        metrics: (mat.metrics ?? []).map((m, i) => ({ ...m, id: `${id}-m${i + 1}` })),
      };
      if (existing) {
        const sameMetrics = JSON.stringify(item.metrics.map(archiveMetricKey).sort()) ===
          JSON.stringify(existing.metrics.map(archiveMetricKey).sort());
        if (!sameMetrics || existing.title !== item.title || existing.env_params !== item.env_params ||
          existing.dataset_version !== item.dataset_version || existing.dataset_verified !== item.dataset_verified ||
          existing.summary !== item.summary || (existing.design_alert || '') !== item.design_alert) {
          return fail(409, API_ERROR_CODES.CONFLICT, `实验 ${code} ${ver} 已归档且内容不同，请使用新的版本号`);
        }
      } else {
        experiments.push(item);
      }
    }
    project.experiments = experiments;

    const nextStages = project.stages.map((st) => ({ ...st }));
    let syncedCount = 0;
    const syncedExpIds = new Set<string>();

    for (const exp of latestMockArchives(project.experiments)) {
      const determinedStatus = mockArchiveStatus(exp);
      const filename = `${exp.exp_code}_${exp.version_tag}_实验档案结果.md`;
      if (findMockImportedArchiveStage(nextStages, exp, filename)) {
        syncedExpIds.add(exp.id);
        continue;
      }

      let target = nextStages.find((s) => s.task_code.toUpperCase() === exp.exp_code.toUpperCase());
      if (!target) {
        if (body.create_missing_stages === false) continue;
        const start = Math.min(nextStages.length, 5) * 2 + 1;
        const weekRange = `第${start}—${start + 1}周`;
        target = {
          id: `st-arch-${exp.id}`,
          project_id: project.overview.id,
          task_code: exp.exp_code,
          title: `${exp.exp_code} ${exp.title}`,
          week_range: weekRange,
          ...deriveMockSlots(weekRange),
          deliverable: `${exp.exp_code} ${exp.version_tag} 实验结果报告与对照指标表`,
          status: determinedStatus,
          progress_note: '',
          plan_version: project.schedule_version,
        };
        nextStages.push(target);
      }
      const md = `# ${exp.exp_code} ${exp.version_tag} · ${exp.title}\n\n${exp.summary}\n`;
      const delivId = `dlv-arch-${project.overview.id}-${exp.id}`;
      const deliverable: StageDeliverable = {
        id: delivId,
        stage_id: target.id,
        filename,
        mime_type: 'text/markdown',
        size_bytes: md.length,
        note: `[${exp.exp_code} ${exp.version_tag}] ${exp.summary}`,
        text_excerpt: md.slice(0, 200),
        source_type: 'archive',
        source_exp_id: exp.id,
        version_tag: exp.version_tag,
        uploaded_at: '刚刚',
        file_url: `/api/v1/projects/${project.overview.id}/stages/${target.id}/deliverables/${delivId}/file`,
      };

      target.deliverables = [...(target.deliverables ?? []), deliverable];
      target.status = determinedStatus;
      target.progress_note = deliverable.note || target.progress_note;
      getMockDb().deliverable_blobs[delivId] = { content: md, mime_type: 'text/markdown', filename };
      syncedCount++;
      syncedExpIds.add(exp.id);
    }

    if (body.auto_sync_mentor === true) {
      for (const exp of project.experiments) {
        if (syncedExpIds.has(exp.id) && !exp.synced_to_mentor) {
          exp.synced_to_mentor = true;
          exp.synced_at = '刚刚';
        }
      }
    }

    if (syncedCount > 0) {
      saveMockScheduleVersion(
        project,
        nextStages,
        `从实验档案读取 ${syncedCount} 项实验材料，自动判定阶段完成状态并归档结果文件至排期`,
      );
    }

    const archiveStatus = inspectMockArchives(project);
    return ok({
      schedule: {
        project_id: project.overview.id,
        current_version: project.schedule_version,
        stages: project.stages,
      },
      synced_count: syncedCount,
      completed_codes: archiveStatus.completed_codes,
      archive_status: archiveStatus,
    });
  }),

  http.post('/api/v1/projects/:id/stages/:sid/deliverables', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    if (isMentorRequest(request)) return fail(403, 40302, '当前身份无权执行此操作');
    const sidParam = String(params.sid || '');
    const stage = resolved.project.stages.find(
      (st) => st.id === sidParam || st.task_code.toUpperCase() === sidParam.toUpperCase(),
    );
    if (!stage) return fail(404, API_ERROR_CODES.NOT_FOUND, '阶段任务不存在');

    const url = new URL(request.url);
    let filename = url.searchParams.get('filename') || '';
    let note = (url.searchParams.get('note') || '').trim();
    let sourceType = (url.searchParams.get('source_type') || '').trim();
    let sourceExpId = (url.searchParams.get('source_exp_id') || '').trim();
    let versionTag = (url.searchParams.get('version_tag') || '').trim();
    let updateStatus = (url.searchParams.get('update_status') || '').trim();
    let mimeType = 'text/plain';
    let sizeBytes = 0;
    let textContent = '';

    try {
      const form = await request.formData();
      const file = form.get('file');
      if (form.get('note')) note = String(form.get('note') || '').trim();
      if (form.get('source_type')) sourceType = String(form.get('source_type') || '').trim();
      if (form.get('source_exp_id')) sourceExpId = String(form.get('source_exp_id') || '').trim();
      if (form.get('version_tag')) versionTag = String(form.get('version_tag') || '').trim();
      if (form.get('update_status')) updateStatus = String(form.get('update_status') || '').trim();
      if (file instanceof File) {
        filename = file.name || filename;
        mimeType = file.type || mimeType;
        textContent = await file.text().catch(() => '');
        sizeBytes = file.size || textContent.length;
      }
    } catch {
      // Fallback for jsdom + Node undici FormData serialization in unit tests
      textContent = await request.text().catch(() => '');
      sizeBytes = textContent.length || 64;
    }

    if (!filename) {
      return fail(400, API_ERROR_CODES.BAD_REQUEST, '请选择要提交的阶段成果文件');
    }
    const id = `dlv-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 6)}`;
    const deliverable: StageDeliverable = {
      id,
      stage_id: stage.id,
      filename,
      mime_type: mimeType,
      size_bytes: sizeBytes,
      note: note || undefined,
      source_type: sourceType === 'archive' ? 'archive' : 'upload',
      source_exp_id: sourceExpId || undefined,
      version_tag: versionTag || undefined,
      text_excerpt: textContent && !textContent.includes('[object FormData]') ? textContent.slice(0, 300) : undefined,
      uploaded_at: '刚刚',
      file_url: `/api/v1/projects/${resolved.project.overview.id}/stages/${stage.id}/deliverables/${id}/file`,
    };
    stage.deliverables = [...(stage.deliverables ?? []), deliverable];
    if (
      updateStatus &&
      ['pending', 'in_progress', 'refining', 'done'].includes(updateStatus) &&
      stage.status !== 'done'
    ) {
      stage.status = updateStatus as PlanStageItem['status'];
    }
    getMockDb().deliverable_blobs[id] = {
      content: textContent,
      mime_type: deliverable.mime_type,
      filename: deliverable.filename,
    };
    return ok({ stage, deliverable }, 201);
  }),

  http.put('/api/v1/projects/:id/stages/:sid/deliverables/:did', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    if (isMentorRequest(request)) return fail(403, 40302, '当前身份无权执行此操作');
    const sidParam = String(params.sid || '');
    const stage = resolved.project.stages.find(
      (st) => st.id === sidParam || st.task_code.toUpperCase() === sidParam.toUpperCase(),
    );
    if (!stage) return fail(404, API_ERROR_CODES.NOT_FOUND, '阶段任务不存在');
    const list = stage.deliverables ?? [];
    const target = list.find((d) => d.id === params.did);
    if (!target) return fail(404, API_ERROR_CODES.NOT_FOUND, '成果文件不存在');
    const body = (await request.json().catch(() => ({}))) as {
      filename?: string;
      note?: string;
      content?: string;
    };
    if (body.filename?.trim()) target.filename = body.filename.trim();
    if (body.note !== undefined) target.note = body.note.trim() || undefined;
    if (body.content !== undefined) {
      target.text_excerpt = body.content.slice(0, 300);
      target.size_bytes = body.content.length;
      getMockDb().deliverable_blobs[target.id] = {
        content: body.content,
        mime_type: target.mime_type,
        filename: target.filename,
      };
    }
    return ok({ stage, deliverable: target });
  }),

  http.delete('/api/v1/projects/:id/stages/:sid/deliverables/:did', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    if (isMentorRequest(request)) return fail(403, 40302, '当前身份无权执行此操作');
    const sidParam = String(params.sid || '');
    const stage = resolved.project.stages.find(
      (st) => st.id === sidParam || st.task_code.toUpperCase() === sidParam.toUpperCase(),
    );
    if (!stage) return fail(404, API_ERROR_CODES.NOT_FOUND, '阶段任务不存在');
    stage.deliverables = (stage.deliverables ?? []).filter((d) => d.id !== params.did);
    delete getMockDb().deliverable_blobs[params.did as string];
    return ok({ stage });
  }),

  http.get('/api/v1/projects/:id/stages/:sid/deliverables/:did/file', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const blob = getMockDb().deliverable_blobs[params.did as string];
    if (!blob) return fail(404, API_ERROR_CODES.NOT_FOUND, '成果文件不存在');
    return new HttpResponse(blob.content, {
      status: 200,
      headers: { 'Content-Type': blob.mime_type },
    });
  }),

  // 阶段文件归档：按「课题:阶段」在内存中保存，与真实接口的行为保持一致
  http.get('/api/v1/projects/:id/schedule/stages/:sid/files', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    if (!resolved.project.stages.some((s) => s.id === params.sid)) {
      return fail(404, API_ERROR_CODES.NOT_FOUND, '找不到已授权的资源');
    }
    return ok(getMockDb().stage_files[`${params.id}:${params.sid}`] ?? []);
  }),

  http.post('/api/v1/projects/:id/schedule/stages/:sid/files', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    if (isMentorRequest(request)) return fail(403, 40302, '当前身份无权执行此操作');
    const stage = resolved.project.stages.find((s) => s.id === params.sid);
    if (!stage) {
      return fail(404, API_ERROR_CODES.NOT_FOUND, '找不到已授权的资源');
    }
    const form = await request.formData();
    const batchEntries = form.getAll('files').filter((f): f is File => f instanceof File);
    const singleFile = form.get('file');
    const isBatch = batchEntries.length > 0;
    const incomingFiles: File[] = isBatch
      ? batchEntries
      : singleFile instanceof File
        ? [singleFile]
        : [];
    if (incomingFiles.length === 0) {
      return fail(400, API_ERROR_CODES.BAD_REQUEST, '请选择要导入的成果文件（单次最多 10 个，总大小不超过 100MB）');
    }
    if (incomingFiles.length > 10) {
      return fail(400, API_ERROR_CODES.BAD_REQUEST, '单次最多批量导入 10 个成果文件');
    }
    const totalBytes = incomingFiles.reduce((sum, f) => sum + f.size, 0);
    if (totalBytes > 100 * 1024 * 1024) {
      return fail(413, API_ERROR_CODES.BAD_REQUEST, '单次批量导入总大小不能超过 100MB');
    }
    const db = getMockDb();
    const key = `${params.id}:${params.sid}`;
    const createdRecords: StageFileItem[] = [];
    for (const file of incomingFiles) {
      const content = await file.text().catch(() => '');
      const record: StageFileItem = {
        id: `sf-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 6)}`,
        project_id: resolved.project.overview.id,
        stage_id: stage.id,
        file_name: file.name,
        size_bytes: file.size || content.length,
        mime_type: file.type || 'application/octet-stream',
        note: String(form.get('note') ?? ''),
        uploaded_by: 'student_lin',
        created_at: new Date().toISOString(),
      };
      createdRecords.push(record);
      db.deliverable_blobs[record.id] = {
        content,
        mime_type: record.mime_type,
        filename: record.file_name,
      };
    }
    db.stage_files[key] = [...(db.stage_files[key] ?? []), ...createdRecords];
    return HttpResponse.json(
      {
        code: 0,
        message: 'ok',
        trace_id: 'mock',
        data: isBatch
          ? { uploaded_count: createdRecords.length, files: createdRecords }
          : createdRecords[0],
      },
      { status: 201 },
    );
  }),

  http.get('/api/v1/projects/:id/schedule/stages/:sid/files/:fid', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const blob = getMockDb().deliverable_blobs[params.fid as string];
    if (!blob) {
      return fail(404, API_ERROR_CODES.NOT_FOUND, '找不到已授权的资源');
    }
    return new HttpResponse(blob.content, {
      status: 200,
      headers: { 'Content-Type': blob.mime_type },
    });
  }),

  http.delete('/api/v1/projects/:id/schedule/stages/:sid/files/:fid', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    if (isMentorRequest(request)) return fail(403, 40302, '当前身份无权执行此操作');
    const db = getMockDb();
    const key = `${params.id}:${params.sid}`;
    const list = db.stage_files[key] ?? [];
    if (!list.some((f) => f.id === params.fid)) {
      return fail(404, API_ERROR_CODES.NOT_FOUND, '找不到已授权的资源');
    }
    db.stage_files[key] = list.filter((f) => f.id !== params.fid);
    delete db.deliverable_blobs[params.fid as string];
    return new HttpResponse(null, { status: 204 });
  }),

  http.get('/api/v1/projects/:id/experiments', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    return ok(resolved.project.experiments);
  }),

  http.post('/api/v1/projects/:id/experiments', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const project = resolved.project;
    const body = (await request.json()) as {
      exp_code: string;
      title: string;
      env_params: string;
      dataset_version: string;
      summary: string;
      design_alert?: string;
      metrics: ExperimentItem['metrics'];
    };

    const existingVersions = project.experiments.filter((e) => e.exp_code === body.exp_code);
    const versionTag = computeNextExperimentVersion(existingVersions.map((e) => e.version_tag));
    const id = `exp-${body.exp_code.toLowerCase()}-${versionTag.replace('.', '')}-${Date.now().toString(36)}`;

    const exp: ExperimentItem = {
      id,
      project_id: project.overview.id,
      exp_code: body.exp_code,
      version_tag: versionTag,
      title: body.title,
      env_params: body.env_params,
      dataset_version: body.dataset_version,
      dataset_verified: Boolean(body.dataset_version?.trim()),
      summary: body.summary,
      design_alert: body.design_alert,
      synced_to_mentor: false,
      created_at: `版本 ${versionTag}`,
      metrics: (body.metrics || []).map((m, idx) => ({
        ...m,
        id: `m-${id}-${idx}`,
      })),
    };
    project.experiments.push(exp);
    recomputeProjectStats(project);
    return ok(exp, 201);
  }),

  http.get('/api/v1/projects/:id/experiments/:eid', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const exp = resolved.project.experiments.find((e) => e.id === params.eid);
    if (!exp) return fail(404, API_ERROR_CODES.NOT_FOUND, '实验版本不存在');
    return ok(exp);
  }),

  http.post('/api/v1/projects/:id/experiments/:eid/sync', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const exp = resolved.project.experiments.find((e) => e.id === params.eid);
    if (!exp) return fail(404, API_ERROR_CODES.NOT_FOUND, '实验版本不存在');
    if (!exp.synced_to_mentor) {
      exp.synced_to_mentor = true;
      exp.synced_at = '刚刚';
    }
    return ok(exp);
  }),

  http.get('/api/v1/projects/:id/reports', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    return ok(resolved.project.reports.map((r) => hydrateMockReport(resolved.project, r)));
  }),

  http.post('/api/v1/projects/:id/reports', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const project = resolved.project;
    const body = (await request.json()) as {
      title?: string;
      background_md?: string;
      results_md?: string;
      next_plan_md?: string;
      bound_paper_ids?: string[];
      bound_exp_versions?: string[];
    };
    const title = (body.title ?? '').trim();
    if (!title) {
      return fail(400, API_ERROR_CODES.BAD_REQUEST, '报告标题不能为空');
    }
    const baseReport: StageReport = {
      id: `rep-${Date.now().toString(36)}`,
      project_id: project.overview.id,
      title,
      background_md: body.background_md ?? '',
      results_md: body.results_md ?? '',
      next_plan_md: body.next_plan_md ?? '',
      bound_paper_ids: body.bound_paper_ids ?? [],
      bound_paper_labels: [],
      bound_exp_versions: body.bound_exp_versions ?? [],
      review_status: 'draft',
      citations: [],
    };
    const hydrated = hydrateMockReport(project, baseReport);
    project.reports.unshift(hydrated);
    return ok(hydrated, 201);
  }),

  http.post('/api/v1/projects/:id/reports/generate', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const project = resolved.project;
    const body = (await request.json().catch(() => ({}))) as {
      paper_ids?: string[];
      experiment_ids?: string[];
    };

    const readyPapers = project.papers.filter((p) => p.parse_status === 'ready');
    const selectedPapers =
      body.paper_ids && body.paper_ids.length > 0
        ? readyPapers.filter((p) => body.paper_ids!.includes(p.id))
        : readyPapers.slice(0, 3);

    const selectedExps =
      body.experiment_ids && body.experiment_ids.length > 0
        ? project.experiments.filter((e) => body.experiment_ids!.includes(e.id))
        : project.experiments;

    const paperAnchorParts = selectedPapers.map((p) => {
      const firstPage = project.paper_pages[p.id]?.[0]?.page_no ?? 1;
      return `${p.code} 关注「${p.focus}」 [[paper:${p.id}:${firstPage}|${p.code} p.${firstPage}]]`;
    });

    const expRefs = selectedExps.map((e) => `${e.exp_code} ${e.version_tag}`);
    const expAnchorParts = selectedExps.map(
      (e) =>
        `完成 ${e.title}（${e.dataset_version || '标准评测集'}），${e.summary || '已记录对照指标'} [[exp:${e.id}:${e.version_tag}|实验 ${e.exp_code} ${e.version_tag}]]。`,
    );

    const baseReport: StageReport = {
      id: `rep-${Date.now().toString(36)}`,
      project_id: project.overview.id,
      title: `${project.overview.name}阶段研究报告草稿`,
      background_md: `围绕课题核心研究问题「${project.overview.research_question}」开展文献调研与基线对比。${
        paperAnchorParts.length > 0 ? ` ${paperAnchorParts.join('；')}。` : ''
      }`,
      results_md:
        expAnchorParts.length > 0
          ? expAnchorParts.join(' ')
          : '当前所选范围暂无已归档实验版本，待完成基线复现后补充定量对比指标。',
      next_plan_md: '下一阶段将补齐单变量消融实验与统计显著性检验，并更新阶段文档。',
      bound_paper_ids: selectedPapers.map((p) => p.id),
      bound_paper_labels: selectedPapers.map((p) => p.code),
      bound_exp_versions: expRefs,
      review_status: 'draft',
      citations: [],
    };
    const hydrated = hydrateMockReport(project, baseReport);
    project.reports.unshift(hydrated);
    return ok(hydrated, 201);
  }),

  http.put('/api/v1/projects/:id/reports/:rid', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const idx = resolved.project.reports.findIndex((r) => r.id === params.rid);
    if (idx === -1) return fail(404, API_ERROR_CODES.NOT_FOUND, '报告不存在');
    const current = hydrateMockReport(resolved.project, resolved.project.reports[idx]!);
    if (current.review_status !== 'draft') {
      return fail(409, API_ERROR_CODES.CONFLICT, '已提交的报告处于冻结只读状态');
    }
    const body = (await request.json()) as Partial<StageReport> & {
      expected_stage_id?: string;
      expected_title?: string;
      expected_background_md?: string;
      expected_results_md?: string;
      expected_next_plan_md?: string;
      expected_bound_paper_ids?: string[];
      expected_bound_exp_versions?: string[];
    };
    if (!matchesMockExpectedDraft(current, body)) {
      return fail(
        409,
        API_ERROR_CODES.CONFLICT,
        '报告草稿已被其他窗口更新，请刷新核对最新内容后再保存',
      );
    }
    const nextDraft: StageReport = {
      ...current,
      ...(body.stage_id !== undefined ? { stage_id: body.stage_id } : {}),
      ...(body.title !== undefined ? { title: body.title.trim() } : {}),
      ...(body.background_md !== undefined ? { background_md: body.background_md } : {}),
      ...(body.results_md !== undefined ? { results_md: body.results_md } : {}),
      ...(body.next_plan_md !== undefined ? { next_plan_md: body.next_plan_md } : {}),
      ...(body.bound_paper_ids !== undefined ? { bound_paper_ids: body.bound_paper_ids } : {}),
      ...(body.bound_exp_versions !== undefined
        ? { bound_exp_versions: body.bound_exp_versions }
        : {}),
    };
    const updated = hydrateMockReport(resolved.project, nextDraft);
    resolved.project.reports[idx] = updated;
    return ok(updated);
  }),

  http.post('/api/v1/projects/:id/reports/:rid/submit', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const idx = resolved.project.reports.findIndex((r) => r.id === params.rid);
    if (idx === -1) return fail(404, API_ERROR_CODES.NOT_FOUND, '报告不存在');
    const current = hydrateMockReport(resolved.project, resolved.project.reports[idx]!);
    const body = (await request.json().catch(() => ({}))) as {
      expected_stage_id?: string;
      expected_title?: string;
      expected_background_md?: string;
      expected_results_md?: string;
      expected_next_plan_md?: string;
      expected_bound_paper_ids?: string[];
      expected_bound_exp_versions?: string[];
    };
    if (!matchesMockExpectedDraft(current, body)) {
      return fail(
        409,
        API_ERROR_CODES.CONFLICT,
        '报告草稿已被其他窗口更新，请刷新核对最新内容后再提交',
      );
    }
    const nextReport: StageReport =
      current.review_status === 'draft'
        ? { ...current, review_status: 'submitted', submitted_at: '刚刚', synced_to_mentor: true, synced_at: '刚刚' }
        : current;
    const hydrated = hydrateMockReport(resolved.project, nextReport);
    resolved.project.reports[idx] = hydrated;
    return ok(hydrated);
  }),

  http.post('/api/v1/projects/:id/reports/:rid/freeze', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const idx = resolved.project.reports.findIndex((r) => r.id === params.rid);
    if (idx === -1) return fail(404, API_ERROR_CODES.NOT_FOUND, '报告不存在');
    const current = hydrateMockReport(resolved.project, resolved.project.reports[idx]!);
    const body = (await request.json().catch(() => ({}))) as {
      expected_stage_id?: string;
      expected_title?: string;
      expected_background_md?: string;
      expected_results_md?: string;
      expected_next_plan_md?: string;
      expected_bound_paper_ids?: string[];
      expected_bound_exp_versions?: string[];
    };
    if (current.review_status === 'draft' && !matchesMockExpectedDraft(current, body)) {
      return fail(409, API_ERROR_CODES.CONFLICT, '报告草稿已被其他窗口更新，请刷新核对最新内容后再冻结');
    }
    const nextReport: StageReport =
      current.review_status === 'draft'
        ? { ...current, review_status: 'frozen', submitted_at: '刚刚', synced_to_mentor: false }
        : current;
    const hydrated = hydrateMockReport(resolved.project, nextReport);
    resolved.project.reports[idx] = hydrated;
    return ok(hydrated);
  }),

  http.post('/api/v1/projects/:id/reports/:rid/unfreeze', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const idx = resolved.project.reports.findIndex((r) => r.id === params.rid);
    if (idx === -1) return fail(404, API_ERROR_CODES.NOT_FOUND, '报告不存在');
    const current = hydrateMockReport(resolved.project, resolved.project.reports[idx]!);
    const unfrozen: StageReport = { ...current, review_status: 'draft', synced_to_mentor: false };
    const hydrated = hydrateMockReport(resolved.project, unfrozen);
    resolved.project.reports[idx] = hydrated;
    return ok(hydrated);
  }),

  http.post('/api/v1/projects/:id/reports/:rid/sync', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const idx = resolved.project.reports.findIndex((r) => r.id === params.rid);
    if (idx === -1) return fail(404, API_ERROR_CODES.NOT_FOUND, '报告不存在');
    const current = hydrateMockReport(resolved.project, resolved.project.reports[idx]!);
    if (current.review_status === 'draft') {
      return fail(400, API_ERROR_CODES.BAD_REQUEST, '请先点击「内容确认冻结报告」锁定内容后再上传至导师端');
    }
    const synced: StageReport = {
      ...current,
      review_status: 'submitted',
      synced_to_mentor: true,
      synced_at: '刚刚',
      submitted_at: current.submitted_at || '刚刚',
    };
    const hydrated = hydrateMockReport(resolved.project, synced);
    resolved.project.reports[idx] = hydrated;
    return ok(hydrated);
  }),

  http.get('/api/v1/projects/:id/recommendations', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const recs = resolved.project.recommendations;
    const query = new URL(request.url).searchParams;
    const discover = query.get('discover') === '1';
    const favorites = getMockDb().favorites[params.id as string] ?? [];
    const items = recs.map((r) => ({ ...r, favorited: favorites.some((f) => f.id === r.id) }));
    return discover && query.get('refresh_status') === '1'
      ? ok({ items, status: 'no_results', count: 0 })
      : ok(items);
  }),

  http.get('/api/v1/projects/:id/favorites', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    return ok(getMockDb().favorites[params.id as string] ?? []);
  }),
  http.post('/api/v1/projects/:id/recommendations/:rid/favorite', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const rec = resolved.project.recommendations.find((r) => r.id === params.rid);
    if (!rec) return fail(404, API_ERROR_CODES.NOT_FOUND, '推荐不存在');
    const favorites = getMockDb().favorites[params.id as string] ??= [];
    const saved = { ...structuredClone(rec), favorited: true };
    if (!favorites.some((r) => r.id === rec.id)) favorites.unshift(saved);
    return ok(saved);
  }),
  http.delete('/api/v1/projects/:id/favorites/:fid', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const db = getMockDb();
    db.favorites[params.id as string] = (db.favorites[params.id as string] ?? []).filter((r) => r.id !== params.fid);
    return ok({ id: params.fid, removed: true });
  }),

  http.post('/api/v1/projects/:id/recommendations/:rid/adopt', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    if (isMentorRequest(request)) return fail(403, 40302, '当前身份无权执行此操作');
    const project = resolved.project;
    const body = (await request.json().catch(() => ({}))) as { target?: string };
    if (!body.target || !['literature', 'compare', 'schedule'].includes(body.target)) {
      return fail(400, API_ERROR_CODES.BAD_REQUEST, '采纳目标无效');
    }
    const rec = project.recommendations.find((r) => r.id === params.rid);
    if (!rec) return fail(404, API_ERROR_CODES.NOT_FOUND, '推荐条目不存在');

    if (!rec.adopted) {
      rec.adopted = true;
      rec.adopted_at = '刚刚';

      if (body.target !== 'schedule') {
        const letter = String.fromCharCode(65 + project.papers.length);
        const paperId = `p-rec-${rec.id}`;
        project.papers.push({
          id: paperId,
          code: `论文${letter}`,
          title: rec.title,
          authors: '',
          year: rec.pub_date.slice(0, 4),
          venue: rec.source_venue,
          category: '推荐拓展',
          parse_status: 'pending',
          page_count: null,
          has_file: false,
          dataset_info: '',
          compute_info: '',
          focus: '',
          limitation: '',
        });
        rec.adopted_paper_id = paperId;
      } else {
        saveMockSourceTask(project, 'rec', rec.id, rec.title, rec.reason, '来自相关推荐采纳');
      }
      recomputeProjectStats(project);
    }

    if (body.target !== 'schedule' && !rec.adopted_paper_id) {
      return fail(409, API_ERROR_CODES.CONFLICT, '此条推荐已采纳，文献占位不可用');
    }

    return ok(rec);
  }),

  http.delete('/api/v1/projects/:id/recommendations/:rid', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const project = resolved.project;
    const idx = project.recommendations.findIndex((r) => r.id === params.rid);
    if (idx === -1) return fail(404, API_ERROR_CODES.NOT_FOUND, '推荐条目不存在');
    project.recommendations.splice(idx, 1);
    return ok({ id: params.rid as string, deleted: true });
  }),
];
