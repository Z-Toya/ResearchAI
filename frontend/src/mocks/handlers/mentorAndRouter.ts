import { http } from 'msw';
import { ROUTER_SIMULATION_PRESETS } from '@/mocks/fixtures/router';
import {
  getMockDb,
  recomputeProjectStats,
  resolveMockStageDeliverables,
  saveMockScheduleVersion,
} from '@/mocks/state';
import { API_ERROR_CODES } from '@/types/api';
import type {
  MentorFeedback,
  MentorStudentProgress,
  MentorStudentProjectOption,
  MentorSubmissionNotification,
  RouterSimulateRequest,
  RouterRouteAnalysis,
  ModelTier,
  TopicChangeItem,
} from '@/types/domain';
import { fail, ok, resolveProjectOrError } from './common';

export const mentorAndRouterHandlers = [
  http.get('/api/v1/mentor/overview', () => {
    const db = getMockDb();
    const allNotifications: MentorSubmissionNotification[] = [];
    const seenStudentIds = new Set<string>();
    const uniqueSeedStudents = db.mentor_overview.students.filter((s) => {
      if (seenStudentIds.has(s.student_id)) return false;
      seenStudentIds.add(s.student_id);
      return true;
    });

    const students: MentorStudentProgress[] = uniqueSeedStudents
      .map((stu) => {
        const siblingIds =
          stu.student_id === 'stu-lin' ? Object.keys(db.projects) : [stu.project_id];
        const validProjIds = Array.from(
          new Set(
            [stu.project_id, ...siblingIds].filter((pid) => Boolean(db.projects[pid])),
          ),
        );

        if (stu.student_id === 'stu-lin' && validProjIds.length === 0) {
          return null;
        }

        let primaryProjId = validProjIds[0] ?? stu.project_id;
        for (const pid of validProjIds) {
          if (
            (db.topic_history[pid]?.length ?? 0) > 0 &&
            (db.topic_history[primaryProjId]?.length ?? 0) === 0
          ) {
            primaryProjId = pid;
          }
        }

        const proj = db.projects[primaryProjId];
        if (!proj) return stu;

        const stuNotices: MentorSubmissionNotification[] = [];
        const combinedHistory: TopicChangeItem[] = [];
        const relatedProjects: MentorStudentProjectOption[] = [];
        let deliverableCount = 0;

        for (const pid of validProjIds) {
          const sp = db.projects[pid];
          if (!sp) continue;
          const spSel = sp.candidates.find((c) => c.is_selected);
          relatedProjects.push({
            project_id: pid,
            project_name: sp.overview.name,
            selected_topic_title: spSel?.title || sp.overview.research_question || sp.overview.name,
            completion_pct: sp.overview.completion_pct,
            is_primary: pid === primaryProjId,
          });
          const pHist = db.topic_history[pid] ?? [];
          combinedHistory.push(...pHist);
          for (const tc of pHist.slice(0, 3)) {
            const titleText =
              tc.action === 'switched' || tc.action === 'manual_updated'
                ? `修改/切换研究课题为《${tc.current_title}》`
                : tc.action === 'unselected'
                  ? `取消了原课题《${tc.previous_title || sp.overview.name}》`
                  : tc.action === 'project_created'
                    ? `新增了课题《${tc.current_title || sp.overview.name}》`
                    : tc.action === 'project_deleted'
                      ? `移除了课题《${tc.previous_title || tc.current_title}》`
                      : `选定了研究课题《${tc.current_title}》`;
          stuNotices.push({
            id: `topic:${pid}:${tc.id}`,
            project_id: pid,
            project_name: sp.overview.name,
            student_id: stu.student_id,
            student_name: stu.student_name,
            kind: 'topic',
            title: titleText,
            detail: tc.previous_title ? `原课题：${tc.previous_title}` : tc.detail,
            target_path: `/mentor/projects/${pid}/experiments?tab=progress`,
            created_at: tc.changed_at,
            unreviewed: true,
          });
        }
        for (const st of sp.stages) {
          const visibleDelivs = resolveMockStageDeliverables(
            pid,
            st,
            sp.experiments,
            true,
          );
          deliverableCount += visibleDelivs.length;
          for (const d of visibleDelivs) {
            stuNotices.push({
              id: `deliv:${pid}:${st.id}:${d.id}`,
              project_id: pid,
              project_name: sp.overview.name,
              student_id: stu.student_id,
              student_name: stu.student_name,
              kind: 'deliverable',
              title: `上传了阶段 ${st.task_code} 成果文件《${d.filename}》`,
              detail: d.note,
              target_path: `/mentor/projects/${pid}/experiments?tab=progress&stage=${st.id}`,
              created_at: d.uploaded_at || '刚刚',
              unreviewed: true,
            });
          }
        }
        for (const exp of sp.experiments.filter((e) => e.synced_to_mentor)) {
          stuNotices.push({
            id: `exp:${pid}:${exp.id}:${exp.version_tag}`,
            project_id: pid,
            project_name: sp.overview.name,
            student_id: stu.student_id,
            student_name: stu.student_name,
            kind: 'experiment',
            title: `同步了实验档案 ${exp.exp_code} (${exp.version_tag})「${exp.title}」`,
            detail: exp.summary,
            target_path: `/mentor/projects/${pid}/experiments/${exp.id}`,
            created_at: exp.synced_at || exp.created_at,
            unreviewed: true,
          });
        }
        for (const rep of sp.reports.filter(
          (r) =>
            r.synced_to_mentor === true ||
            r.review_status === 'submitted' ||
            r.review_status === 'reviewed',
        )) {
          stuNotices.push({
            id: `rep:${pid}:${rep.id}`,
            project_id: pid,
            project_name: sp.overview.name,
            student_id: stu.student_id,
            student_name: stu.student_name,
            kind: 'report',
            title: `提交了阶段报告《${rep.title}》`,
            detail: rep.results_md,
            target_path: `/mentor/projects/${pid}/experiments?tab=reports&report=${rep.id}`,
            created_at: rep.submitted_at || '近期',
            unreviewed: rep.review_status === 'submitted',
          });
        }
      }

      if (combinedHistory.length === 0 && relatedProjects.length > 1) {
        for (const rp of relatedProjects) {
          combinedHistory.push({
            id: `seed-proj-${rp.project_id}`,
            project_id: rp.project_id,
            project_name: rp.project_name,
            action: rp.is_primary ? 'selected' : 'switched',
            current_title: rp.selected_topic_title,
            detail: rp.is_primary ? '当前主跟进课题' : '该学生关联历史/备选课题记录',
            changed_at: `进度 ${rp.completion_pct}%`,
          });
        }
      }

      const selectedCand = proj.candidates.find((c) => c.is_selected);
      const unreadSubCount = stuNotices.filter((n) => n.unreviewed).length;
      allNotifications.push(...stuNotices);

      return {
        ...stu,
        project_id: primaryProjId,
        project_name: proj.overview.name,
        mentor_mode: proj.planning_config.mentor_mode,
        research_question: proj.overview.research_question,
        selected_topic_title: selectedCand?.title || proj.overview.research_question,
        mentor_topic_detail: proj.planning_config.mentor_topic_detail,
        completion_pct: proj.overview.completion_pct,
        unread_feedback_count: proj.feedbacks.filter((f) => f.status === 'unread').length,
        deliverable_count: deliverableCount,
        has_unread_submission: unreadSubCount > 0,
        unread_submission_count: unreadSubCount,
        latest_submission: stuNotices[0],
        topic_history: combinedHistory,
        related_projects: relatedProjects,
          stages_summary: proj.stages.map((st) => ({
            id: st.id,
            task_code: st.task_code,
            title: st.title,
            week_range: st.week_range,
            deliverable: st.deliverable,
            status: st.status,
            progress_note: st.progress_note,
            deliverables: resolveMockStageDeliverables(
              primaryProjId,
              st,
              proj.experiments,
              true,
            ),
          })),
        };
      })
      .filter((s): s is MentorStudentProgress => s !== null);
    const unreadNotificationCount = allNotifications.filter((n) => n.unreviewed).length;
    return ok({
      ...db.mentor_overview,
      total_students: students.length,
      unread_notification_count: unreadNotificationCount,
      notifications: allNotifications,
      students,
    });
  }),

  http.post('/api/v1/mentor/students', async ({ request }) => {
    const body = (await request.json().catch(() => ({}))) as {
      login_name?: string;
      name?: string;
      grade?: string;
      major?: string;
      project_name?: string;
      mentor_mode?: 'fixed' | 'scoped' | 'multiple' | 'open';
      mentor_topic_detail?: string;
    };
    const loginName = body.login_name?.trim() || '';
    if (!loginName) {
      return fail(400, API_ERROR_CODES.BAD_REQUEST, '请输入学生登录账号');
    }
    const db = getMockDb();
    const stuId = `stu-${Date.now().toString(36)}`;
    const stuName = body.name?.trim() || loginName;
    const projId = `proj-${Date.now().toString(36)}`;
    const projName = body.project_name?.trim() || `${stuName}的科研课题空间`;
    db.mentor_overview.students.push({
      student_id: stuId,
      student_name: stuName,
      grade: body.grade?.trim() || '2025级硕士',
      project_id: projId,
      project_name: projName,
      mentor_mode: body.mentor_mode || 'open',
      research_question: body.mentor_topic_detail?.trim() || '',
      selected_topic_title: body.mentor_topic_detail?.trim() || '',
      mentor_topic_detail: body.mentor_topic_detail?.trim() || '',
      stage_name: '文献调研',
      completion_pct: 0,
      latest_update: '新添加学生',
      risk_level: 'normal',
      status_note: '待学生进入工作台完善选题条件',
      pending_review: '选题与排期跟进',
      unread_feedback_count: 0,
      deliverable_count: 0,
      stages_summary: [],
    });
    return ok(
      {
        student_id: stuId,
        login_name: loginName,
        student_name: stuName,
        grade: body.grade?.trim() || '',
        major: body.major?.trim() || '',
        project_id: projId,
        project_name: projName,
        created_new_account: true,
      },
      201,
    );
  }),

  http.delete('/api/v1/mentor/students/:sid', ({ params }) => {
    const db = getMockDb();
    db.mentor_overview.students = db.mentor_overview.students.filter(
      (s) => s.student_id !== params.sid,
    );
    return ok({ removed: true });
  }),

  http.get('/api/v1/projects/:id/mentor/experiments', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const db = getMockDb();
    const project = resolved.project;
    const url = new URL(request.url);
    const syncedExps = project.experiments.filter((e) => e.synced_to_mentor);

    if (url.searchParams.get('raw') === '1') {
      return ok(syncedExps);
    }

    const siblingIds = Object.keys(db.projects);
    const relatedProjects: MentorStudentProjectOption[] = siblingIds.map((pid) => {
      const sp = db.projects[pid]!;
      const spSel = sp.candidates.find((c) => c.is_selected);
      return {
        project_id: pid,
        project_name: sp.overview.name,
        selected_topic_title: spSel?.title || sp.overview.research_question || sp.overview.name,
        completion_pct: sp.overview.completion_pct,
        is_primary: pid === project.overview.id,
      };
    });
    const combinedHistory: TopicChangeItem[] = siblingIds.flatMap(
      (pid) => db.topic_history[pid] ?? [],
    );
    if (combinedHistory.length === 0 && relatedProjects.length > 1) {
      for (const rp of relatedProjects) {
        combinedHistory.push({
          id: `seed-proj-${rp.project_id}`,
          project_id: rp.project_id,
          project_name: rp.project_name,
          action: rp.is_primary ? 'selected' : 'switched',
          current_title: rp.selected_topic_title,
          detail: rp.is_primary ? '当前查看课题' : '该学生关联历史/备选课题记录',
          changed_at: `进度 ${rp.completion_pct}%`,
        });
      }
    }

    const syncedReports = project.reports.filter((r) => r.review_status !== 'draft');
    const selectedCand = project.candidates.find((c) => c.is_selected);
    return ok({
      project_id: project.overview.id,
      project_name: project.overview.name,
      student_id: 'stu-lin',
      student_name: '林同学',
      student_grade: '2025级硕士',
      last_synced_at: syncedExps[syncedExps.length - 1]?.synced_at || '暂无同步记录',
      mentor_mode: project.planning_config.mentor_mode,
      mentor_topic_detail: project.planning_config.mentor_topic_detail,
      keywords: project.planning_config.keywords,
      career_goal: project.planning_config.career_goal,
      gpu_spec: project.planning_config.gpu_spec,
      selected_question: project.overview.research_question,
      selected_candidate_title: selectedCand?.title,
      selected_candidate: selectedCand,
      fixed_analysis: project.planning_config.fixed_analysis,
      topic_history: combinedHistory,
      related_projects: relatedProjects,
      completion_pct: project.overview.completion_pct,
      current_version: project.schedule_version,
      stages: project.stages.map((st) => ({
        ...st,
        deliverables: resolveMockStageDeliverables(
          project.overview.id,
          st,
          project.experiments,
          true,
        ),
      })),
      schedule_versions: project.plan_versions,
      paper_count: project.papers.filter((p) => p.parse_status !== 'deleted').length,
      proposal_deadline: project.planning_config.proposal_deadline,
      days_remaining: 92,
      experiments: syncedExps,
      reports: syncedReports,
    });
  }),

  http.get('/api/v1/projects/:id/mentor/reports', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    return ok(resolved.project.reports.filter((r) => r.review_status !== 'draft'));
  }),

  http.get('/api/v1/projects/:id/feedbacks', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    return ok(resolved.project.feedbacks);
  }),

  http.post('/api/v1/projects/:id/feedbacks', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const body = (await request.json()) as {
      target_ref: string;
      category: string;
      content: string;
    };
    if (!body.target_ref || !body.content?.trim()) {
      return fail(400, API_ERROR_CODES.BAD_REQUEST, '请填写关联对象与指导意见内容');
    }

    const fb: MentorFeedback = {
      id: `fb-${Date.now().toString(36)}`,
      project_id: resolved.project.overview.id,
      mentor_name: '朱芳',
      target_ref: body.target_ref,
      category: body.category || '实验设计',
      content: body.content.trim(),
      status: 'unread',
      created_at: '刚刚',
    };
    resolved.project.feedbacks.unshift(fb);
    recomputeProjectStats(resolved.project);
    return ok(fb, 201);
  }),

  http.post('/api/v1/projects/:id/feedbacks/:fid/confirm', async ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const project = resolved.project;
    const body = (await request.json().catch(() => ({}))) as {
      create_followup_task?: boolean;
      placement_mode?: 'refine_stage' | 'insert_at' | 'append' | 'acknowledge_only';
      target_stage_id?: string;
      insert_position?: number;
      custom_title?: string;
      custom_week_range?: string;
      custom_deliverable?: string;
    };
    const fb = project.feedbacks.find((f) => f.id === params.fid);
    if (!fb) return fail(404, API_ERROR_CODES.NOT_FOUND, '指导意见不存在');

    if (fb.status !== 'confirmed') {
      fb.status = 'confirmed';
      fb.confirmed_at = '刚刚';
      const placement = body.placement_mode;

      if (placement === 'acknowledge_only') {
        recomputeProjectStats(project);
        return ok(fb);
      }

      if (placement === 'refine_stage') {
        const target = project.stages.find(
          (st) =>
            st.id === body.target_stage_id ||
            st.task_code.toUpperCase() === (body.target_stage_id || '').toUpperCase(),
        );
        if (target && target.status !== 'done') {
          const stages = project.stages.map((st) =>
            st.id === target.id
              ? {
                  ...st,
                  status: 'refining' as const,
                  deliverable: body.custom_deliverable?.trim() || st.deliverable,
                  progress_note: `已确认导师意见：${fb.content.slice(0, 32)}`,
                }
              : st,
          );
          saveMockScheduleVersion(project, stages, `确认导师意见并细化任务 ${target.task_code}`);
        }
        recomputeProjectStats(project);
        return ok(fb);
      }

      if (placement === 'insert_at' || placement === 'append') {
        let number = 1;
        const taskCode = () => `F${String(number).padStart(2, '0')}`;
        while (project.stages.some((stage) => stage.task_code === taskCode())) number++;
        const codeStr = taskCode();
        const rawTitle = body.custom_title?.trim() || `落实导师建议：${fb.target_ref.slice(0, 18)}`;
        const fullTitle = rawTitle.toUpperCase().startsWith(codeStr) ? rawTitle : `${codeStr} ${rawTitle}`;
        const newStage = {
          id: `st-src-${fb.id}`,
          project_id: project.overview.id,
          task_code: codeStr,
          title: fullTitle,
          week_range: body.custom_week_range?.trim() || '第5—6周',
          start_slot: 2,
          span_slots: 1,
          deliverable: body.custom_deliverable?.trim() || fb.content.slice(0, 42),
          status: 'pending' as const,
          progress_note: '根据导师指导意见选位加入排期',
          plan_version: project.schedule_version,
        };
        const nextStages = [...project.stages];
        if (
          placement === 'insert_at' &&
          body.insert_position &&
          body.insert_position >= 1 &&
          body.insert_position <= nextStages.length
        ) {
          nextStages.splice(body.insert_position - 1, 0, newStage);
        } else {
          nextStages.push(newStage);
        }
        saveMockScheduleVersion(project, nextStages, `按导师意见插入排期任务 ${codeStr}`);
        recomputeProjectStats(project);
        return ok(fb);
      }

      const code = `${fb.target_ref} ${fb.content}`.toUpperCase().match(/\b([EFMQST]\d{2})\b/)?.[1];
      const task = code && project.stages.find((stage) => stage.task_code.toUpperCase() === code);
      if (task && task.status !== 'done') {
        const stages = project.stages.map((stage) => stage.id === task.id ? {
          ...stage,
          status: 'refining' as const,
          progress_note: `已确认导师意见：${fb.content.slice(0, 24)}`,
        } : stage);
        saveMockScheduleVersion(project, stages, `确认导师意见并细化任务 ${task.task_code}`);
      } else if (!task && body.create_followup_task !== false) {
        let number = 1;
        const taskCode = () => `F${String(number).padStart(2, '0')}`;
        while (project.stages.some((stage) => stage.task_code === taskCode())) number++;
        saveMockScheduleVersion(project, [...project.stages, {
          id: `st-src-${fb.id}`,
          project_id: project.overview.id,
          task_code: taskCode(),
          title: `落实导师建议：${fb.target_ref.slice(0, 18)}`,
          week_range: '第7—8周',
          start_slot: 3,
          span_slots: 1,
          deliverable: fb.content.slice(0, 42),
          status: 'pending',
          progress_note: '来自导师指导意见确认',
          plan_version: project.schedule_version,
        }], `新增来源关联任务 ${taskCode()}`);
      }
      recomputeProjectStats(project);
    }

    return ok(fb);
  }),

  http.post('/api/v1/router/simulate', async ({ request }) => {
    const body = (await request.json().catch(() => ({}))) as Partial<RouterSimulateRequest>;
    const scenario = body.scenario || 'case-reasoning';
    const preset = ROUTER_SIMULATION_PRESETS[scenario] || ROUTER_SIMULATION_PRESETS['case-reasoning'];
    const dryRun = body.dry_run !== false;

    if (body.planning) {
      if (!dryRun) return fail(400, API_ERROR_CODES.BAD_REQUEST, '离线规划必须使用 dry_run');
      const input = body.planning;
      const output = input.output_tokens || 512;
      const window = input.context_window || 8192;
      if (input.context_tokens < 0 || output < 1 || output + 256 >= window) return fail(400, API_ERROR_CODES.BAD_REQUEST, '规划预算无效');
      const text = body.prompt?.trim() ?? '';
      // Deliberately small mock fixture. The Go rules engine is the source of decisions in real mode.
      const tier: ModelTier = /代码|脚本|python|code|script/i.test(text) ? 'code' : /对比|综述|compare|extract/i.test(text) ? 'long_context' : /原因|归因|消融|为什么|why/i.test(text) ? 'reasoning' : /分类|检索词|classify|rewrite/i.test(text) ? 'light' : preset.active_tier;
      const cjk = (text.match(/[\u3400-\u9fff]/g) ?? []).length;
      const tokens = cjk + Math.ceil((text.length-cjk)/4) + input.context_tokens + 256;
      const rates: { tier: ModelTier; input: number; output: number }[] = [{ tier: 'light', input: .3, output: .6 }, { tier: 'long_context', input: .5, output: 2 }, { tier: 'reasoning', input: 4, output: 16 }, { tier: 'code', input: 1.5, output: 4.5 }];
      const over = tokens > window-output-256;
      const analysis: RouterRouteAnalysis = {
        policy_version: 'mock-rules-v2', matched_by: 'mock_fixture', matched_hits: [], scores: { [tier]: 1 }, ambiguous: !text,
        estimated_input_tokens: tokens, planned_output_tokens: output, input_budget_tokens: window-output-256, over_budget: over,
        context_action: over ? '预计超出输入预算：建议检索、去重并减少无关资料；本次不实际截断。' : '预计输入在规划预算内，最终以真实 tokenizer 为准。',
        warnings: ['Mock 离线示例；真实规则和预算校验由 Go 服务执行。', '费用仅为参考折算，不是实际账单。'], price_version: 'mock-reference',
        cost_estimates: rates.map((rate) => ({ tier: rate.tier, input_price_per_1m: rate.input, output_price_per_1m: rate.output, cost_cny: (tokens*rate.input+output*rate.output)/1e6 })),
      };
      return ok({ ...preset, active_tier: tier, analysis, dry_run: true, is_mock: true,
        steps: preset.steps.map((step) => ({ ...step, cache_hit: undefined, ...(step.step_no === 2 ? { detail: `Mock 规则示例选择 ${tier} 通道。` } : step.step_no === 3 ? { title: '上下文预算规划', detail: analysis.context_action } : step.step_no === 4 ? { title: tier, selected_tier: tier, detail: '仅规划任务通道，本次不调用模型。' } : step.step_no === 5 ? { title: '引用核验待集成', detail: '未生成答案或核验原文。' } : {}) })),
      });
    }

    if (!dryRun) {
      const db = getMockDb();
      db.router_metrics.mock_calls += 1;
    }

    return ok({
      ...preset,
      dry_run: dryRun,
      is_mock: true,
    });
  }),

  http.get('/api/v1/router/metrics', () => {
    return ok(getMockDb().router_metrics);
  }),
];
