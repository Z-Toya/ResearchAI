import { http } from 'msw';
import { ROUTER_SIMULATION_PRESETS } from '@/mocks/fixtures/router';
import { getMockDb, recomputeProjectStats, saveMockScheduleVersion } from '@/mocks/state';
import { API_ERROR_CODES } from '@/types/api';
import type {
  MentorFeedback,
  MentorSubmissionNotification,
  RouterSimulateRequest,
} from '@/types/domain';
import { fail, ok, resolveProjectOrError } from './common';

export const mentorAndRouterHandlers = [
  http.get('/api/v1/mentor/overview', () => {
    const db = getMockDb();
    const allNotifications: MentorSubmissionNotification[] = [];
    const students = db.mentor_overview.students.map((stu) => {
      const proj = db.projects[stu.project_id];
      if (!proj) return stu;
      const selectedCand = proj.candidates.find((c) => c.is_selected);
      const deliverableCount = proj.stages.reduce(
        (acc, st) => acc + (st.deliverables?.length ?? 0),
        0,
      );
      const stuNotices: MentorSubmissionNotification[] = [];
      for (const st of proj.stages) {
        for (const d of st.deliverables ?? []) {
          stuNotices.push({
            id: `deliv:${stu.project_id}:${st.id}:${d.id}`,
            project_id: stu.project_id,
            project_name: stu.project_name,
            student_id: stu.student_id,
            student_name: stu.student_name,
            kind: 'deliverable',
            title: `上传了阶段 ${st.task_code} 成果文件《${d.filename}》`,
            detail: d.note,
            target_path: `/mentor/projects/${stu.project_id}/experiments?tab=progress&stage=${st.id}`,
            created_at: d.uploaded_at || '刚刚',
            unreviewed: true,
          });
        }
      }
      for (const exp of proj.experiments.filter((e) => e.synced_to_mentor)) {
        stuNotices.push({
          id: `exp:${stu.project_id}:${exp.id}:${exp.version_tag}`,
          project_id: stu.project_id,
          project_name: stu.project_name,
          student_id: stu.student_id,
          student_name: stu.student_name,
          kind: 'experiment',
          title: `同步了实验档案 ${exp.exp_code} (${exp.version_tag})「${exp.title}」`,
          detail: exp.summary,
          target_path: `/mentor/projects/${stu.project_id}/experiments/${exp.id}`,
          created_at: exp.synced_at || exp.created_at,
          unreviewed: true,
        });
      }
      for (const rep of proj.reports.filter((r) => r.review_status !== 'draft')) {
        stuNotices.push({
          id: `rep:${stu.project_id}:${rep.id}`,
          project_id: stu.project_id,
          project_name: stu.project_name,
          student_id: stu.student_id,
          student_name: stu.student_name,
          kind: 'report',
          title: `提交了阶段报告《${rep.title}》`,
          detail: rep.results_md,
          target_path: `/mentor/projects/${stu.project_id}/experiments?tab=reports&report=${rep.id}`,
          created_at: rep.submitted_at || '近期',
          unreviewed: rep.review_status === 'submitted',
        });
      }
      const unreadSubCount = stuNotices.filter((n) => n.unreviewed).length;
      allNotifications.push(...stuNotices);

      return {
        ...stu,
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
        stages_summary: proj.stages.map((st) => ({
          id: st.id,
          task_code: st.task_code,
          title: st.title,
          week_range: st.week_range,
          deliverable: st.deliverable,
          status: st.status,
          progress_note: st.progress_note,
          deliverables: st.deliverables ?? [],
        })),
      };
    });
    const unreadNotificationCount = allNotifications.filter((n) => n.unreviewed).length;
    return ok({
      ...db.mentor_overview,
      unread_notification_count: unreadNotificationCount,
      notifications: allNotifications,
      students,
    });
  }),

  http.get('/api/v1/projects/:id/mentor/experiments', ({ request, params }) => {
    const resolved = resolveProjectOrError(request, params.id as string);
    if ('error' in resolved) return resolved.error;
    const project = resolved.project;
    const url = new URL(request.url);
    const syncedExps = project.experiments.filter((e) => e.synced_to_mentor);

    if (url.searchParams.get('raw') === '1') {
      return ok(syncedExps);
    }

    const syncedReports = project.reports.filter((r) => r.review_status !== 'draft');
    const selectedCand = project.candidates.find((c) => c.is_selected);
    return ok({
      project_id: project.overview.id,
      project_name: project.overview.name,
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
      completion_pct: project.overview.completion_pct,
      current_version: project.schedule_version,
      stages: project.stages,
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
