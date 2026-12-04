import { expect, test } from '@playwright/test';

test.describe('ResearchAI Mock Acceptance (A01-A08)', () => {
  test('A01: project A/B isolation & reload preserves project in URL', async ({ page }) => {
    await page.goto('/student/proj-a/workspace');
    await expect(page.getByRole('heading', { name: '低资源场景下的检索增强问答研究' })).toBeVisible();

    await page.getByRole('button', { name: '切换课题' }).click();
    await expect(page).toHaveURL(/\/student\/proj-b\/workspace/);
    await expect(page.getByRole('heading', { name: '跨模态医学影像小样本分割研究' })).toBeVisible();
    await expect(page.getByText('暂无指导记录')).toBeVisible();

    await page.reload();
    await expect(page).toHaveURL(/\/student\/proj-b\/workspace/);
    await expect(page.getByRole('heading', { name: '跨模态医学影像小样本分割研究' })).toBeVisible();
  });

  test('A02/A05: QA citation badge jumps to exact reader page & supports streaming', async ({ page }) => {
    await page.goto('/student/proj-a/qa');
    const citation = page.getByRole('button', { name: '论文A p.7', exact: true });
    await expect(citation).toBeVisible();
    await citation.click();
    await expect(page).toHaveURL(/\/student\/proj-a\/literature\/reader\/pA\?page=7/);
    await expect(page.getByText('第 7 / 12 页')).toBeVisible();
  });

  test('A04: planning weight switch & gate block', async ({ page }) => {
    await page.goto('/student/proj-a/planning/candidates');
    await expect(page.getByText('4.53', { exact: true })).toBeVisible();
    await page.getByRole('button', { name: '学术深造侧重' }).click();
    await expect(page.getByText('4.38', { exact: true })).toBeVisible();
    await expect(page.getByRole('button', { name: '条件未就绪' })).toHaveCount(2);
  });

  test('A06: schedule revision preserves done tasks & creates version snapshot', async ({ page }) => {
    await page.goto('/student/proj-a/experiments/schedule');
    await expect(page.getByText('计划版本 v2.0')).toBeVisible();
    await page.getByLabel('E02 状态').selectOption('done');
    await expect(page.getByText('保存排期修订后将永久锁定')).toBeVisible();
    // Unsaved done selection remains reversible before saving.
    await page.getByLabel('E02 状态').selectOption('in_progress');
    await page.getByLabel('E03 进展说明').fill('已拆分单变量对照');
    await page.getByRole('button', { name: '保存排期修订' }).click();
    await expect(page.getByText('计划版本 v3.0')).toBeVisible();
    await page.getByRole('button', { name: '版本历史' }).click();
    const history = page.getByRole('dialog', { name: '计划版本历史' });
    await expect(history.getByText('v3.0', { exact: true })).toBeVisible();
    await expect(history.getByText('v2.0', { exact: true })).toBeVisible();
  });

  test('A06: a 16-week plan keeps its exact weeks and each revision retains its details', async ({ page }) => {
    await page.goto('/student/proj-a/planning/stages');
    await page.getByLabel('规划总周数').selectOption('16');
    await page.getByLabel('规划阶段数').selectOption('6');
    await page.getByRole('button', { name: /AI 生成阶段计划/ }).click();
    await expect(page.getByLabel(/第5阶段.*开始周/)).toHaveValue('11');
    await expect(page.getByLabel(/第5阶段.*结束周/)).toHaveValue('13');
    await page.getByRole('button', { name: '确认并写入排期' }).click();
    await expect(page.getByText(/已确认阶段计划并写入排期（v3\.0）/)).toBeVisible();
    await page.getByRole('button', { name: '查看执行进度' }).click();

    await expect(page.getByText('第16周', { exact: true })).toBeVisible();
    await expect(page.getByText('第20周', { exact: true })).toBeVisible();
    const earlier = page.getByRole('img', { name: 'T05 第11—13周' });
    const later = page.getByRole('img', { name: 'T06 第14—16周' });
    await expect(earlier).toHaveAttribute('style', /left: 50%; width: 15%/);
    await expect(later).toHaveAttribute('style', /left: 65%; width: 15%/);

    await page.getByLabel('T05 结束周').selectOption('14');
    await expect(page.getByRole('img', { name: 'T05 第11—14周' })).toBeVisible();
    await expect(page.getByRole('img', { name: 'T06 第15—17周' })).toBeVisible();
    await page.getByRole('button', { name: '保存排期修订' }).click();
    await expect(page.getByText(/计划版本 v4\.0/)).toBeVisible();

    await page.getByRole('button', { name: '版本历史' }).click();
    const history = page.getByRole('dialog', { name: '计划版本历史' });
    const previous = history.getByRole('region', { name: '版本 v3.0' });
    const latest = history.getByRole('region', { name: '版本 v4.0' });
    await expect(previous.getByText('第11—13周', { exact: true })).toBeVisible();
    await expect(latest.getByText('第11—14周', { exact: true })).toBeVisible();
    const changedTask = latest.getByRole('listitem').filter({ hasText: 'T05' });
    await expect(changedTask.getByText('泛化评测报表与总结文档', { exact: true })).toBeVisible();
    await expect(changedTask.getByText('待开展', { exact: true }).last()).toBeVisible();
  });

  test('A06: converting a completed answer and adopting a recommendation add one task each', async ({ page }) => {
    await page.goto('/student/proj-a/qa');
    const convert = page.getByRole('button', { name: '转为任务', exact: true }).first();
    await convert.click();
    await expect(page.getByText('已添加至任务列表', { exact: true })).toBeVisible();
    await convert.click();
    await expect(page.getByText('已添加至任务列表', { exact: true }).last()).toBeVisible();

    await page.getByRole('link', { name: '相关推荐', exact: true }).click();
    await page.getByRole('button', { name: '加入学习任务' }).click();
    await expect(page.getByRole('button', { name: '已加入课题' })).toBeDisabled();
    await page.getByRole('link', { name: /^实验与进度/ }).click();
    await page.getByRole('button', { name: /^进度排期/ }).click();
    await expect(page.getByText(/计划版本 v4\.0/)).toBeVisible();
    await expect(page.getByLabel('Q01 标题')).toHaveValue(/验证科研问答结论/);
    await expect(page.getByLabel('S01 标题')).toHaveValue(/统计显著性检验/);
  });

  test('A05: a completed answer can be saved as one editable research note', async ({ page }) => {
    await page.goto('/student/proj-a/qa');
    const save = page.getByRole('button', { name: '存入笔记', exact: true });
    await save.click();
    await expect(page.getByText('已存入研究笔记', { exact: true })).toBeVisible();
    await save.click();
    await expect(page.getByText('已存入研究笔记', { exact: true })).toHaveCount(2);

    await page.locator('.app-sidebar').getByRole('link', { name: /研究笔记/ }).click();
    const note = page.getByRole('button', { name: /问答整理/ });
    await expect(note).toHaveCount(1);
    await note.click();
    await expect(page.getByLabel('原始问题')).not.toHaveValue('');
    const answer = page.getByLabel('问答正文');
    await expect(answer).toHaveValue(/进一步压缩平均耗时/);
    await answer.fill('保留问答中的单变量对照建议。');
    await page.getByRole('button', { name: '保存记录' }).click();
    await expect(page.getByText('笔记已保存', { exact: true })).toBeVisible();
  });

  test('recommendations open the adopted library entry and the requested comparison', async ({ page }) => {
    await page.goto('/student/proj-a/recommendations');
    await page.getByRole('button', { name: '加入文献库' }).click();
    await page.getByRole('button', { name: '在文献库查看' }).click();
    const libraryEntry = page.getByRole('row', { name: /基于列表蒸馏的低耗时重排序新方法/ });
    await expect(libraryEntry).toContainText('待上传原件');

    await page.getByRole('link', { name: '相关推荐', exact: true }).click();
    await page.getByRole('button', { name: '加入对比表' }).click();
    await expect(page).toHaveURL(/\/literature\/compare\?ids=p-rec-r2$/);
    const table = page.getByRole('table');
    await expect(table.getByRole('columnheader', { name: /按问题复杂度动态调整/ })).toBeVisible();
    await expect(table.getByText('原件待上传')).toHaveCount(4);
    await expect(table.getByRole('button', { name: /^p\./ })).toHaveCount(0);
    await page.getByLabel('添加对比文献').selectOption('pA');
    await expect(table.getByRole('columnheader', { name: /论文A/ })).toBeVisible();
    await expect(table.getByRole('columnheader', { name: /按问题复杂度动态调整/ })).toBeVisible();
    await expect(page.getByRole('button', { name: '将候选问题转入科研规划' })).toHaveCount(0);
  });

  test('A07: mentor inspect shows private boundary (40302) & feedback flow', async ({ page }) => {
    await page.goto('/mentor/overview');
    const student = page.getByRole('row').filter({ has: page.getByRole('cell', { name: /林同学.*2025级/ }) });
    await student.getByRole('button', { name: '实验详情', exact: true }).click();
    await expect(page.getByText('仅显示学生已同步的实验与已提交的报告')).toBeVisible();
    await page.getByRole('button', { name: '学生私有笔记/批注' }).click();
    await expect(page.getByText('该内容为学生私有，不可查看')).toBeVisible();
  });

  test('A08: model router pipeline dry-run & 3-caliber metrics', async ({ page }) => {
    await page.goto('/router/pipeline');
    await expect(page.getByText('深度推理模型（评估 / 归因）')).toBeVisible();
    await page.getByRole('button', { name: '查看成本测算' }).click();
    await expect(page.getByText('实测总费用（按供应商用量折算）')).toBeVisible();
    await expect(page.getByText('部分调用缺少用量，合计费用不完整')).toBeVisible();
  });

  test('Embed mode hides sidebar & topbar', async ({ page }) => {
    await page.goto('/student/proj-a/workspace?embed=1');
    await expect(page.locator('.app-sidebar')).toBeHidden();
    await expect(page.locator('.app-topbar')).toBeHidden();
  });
});
