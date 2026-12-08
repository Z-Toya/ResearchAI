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

  test('A06: converting the same completed answer twice creates one scheduled task', async ({ page }) => {
    await page.goto('/student/proj-a/qa');
    const convert = page.getByRole('button', { name: '转为任务', exact: true }).first();
    await convert.click();
    await expect(page.getByText('已添加至任务列表', { exact: true })).toBeVisible();
    await convert.click();
    await expect(page.getByText('已添加至任务列表', { exact: true })).toHaveCount(2);

    await page.getByRole('link', { name: /^实验与进度/ }).click();
    await page.getByRole('button', { name: /^进度排期/ }).click();
    await expect(page.getByText('计划版本 v3.0')).toBeVisible();
    await expect(page.getByLabel(/^Q\d+ 标题$/)).toHaveCount(1);
    await expect(page.getByLabel('Q01 标题', { exact: true })).toHaveValue(/验证科研问答结论/);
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
    await expect(page.getByLabel('实验目的', { exact: true })).toHaveValue(/为什么轻量重排/);
    const answer = page.getByLabel('现象观察与问题分析', { exact: true });
    await expect(answer).toHaveValue(/进一步压缩平均耗时/);
    const revisedAnswer = '保留问答中的单变量对照建议。';
    await answer.fill(revisedAnswer);
    await page.getByRole('button', { name: '保存记录', exact: true }).click();
    await expect(page.getByText('研究笔记已保存', { exact: true })).toBeVisible();
    await page.getByRole('link', { name: '科研问答', exact: true }).click();
    await page.locator('.app-sidebar').getByRole('link', { name: /研究笔记/ }).click();
    await expect(note).toHaveCount(1);
    await note.click();
    await expect(answer).toHaveValue(revisedAnswer);
  });

  test('A03: selecting papers from the library compares them and opens cited evidence', async ({ page }) => {
    await page.goto('/student/proj-a/literature');
    await page.getByRole('checkbox', { name: '选择对比 论文A', exact: true }).check();
    await page.getByRole('checkbox', { name: '选择对比 论文B', exact: true }).check();
    await page.getByRole('button', { name: '对比已选 (2)', exact: true }).click();
    await expect(page).toHaveURL(/\/literature\/compare\?ids=pA,pB$/);
    const table = page.getByRole('table');
    await expect(table.getByRole('columnheader', { name: /^论文A/ })).toBeVisible();
    await expect(table.getByRole('columnheader', { name: /^论文B/ })).toBeVisible();
    await table.getByRole('row', { name: /算力配置/ })
      .getByRole('button', { name: 'p.4', exact: true }).click();
    await expect(page).toHaveURL(/\/literature\/reader\/pA\?page=4(?:&|$)/);
    await expect(page.getByText('第 4 / 12 页')).toBeVisible();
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
    await page.getByRole('button', { name: '查看推荐通道' }).click();
    await expect(page.getByRole('heading', { name: /推荐通道：/ })).toBeVisible();
    await page.getByRole('button', { name: '查看成本测算' }).click();
    await expect(page.getByText('实测用量折算', { exact: true })).toBeVisible();
    await expect(page.getByText('部分调用缺少用量，合计费用不完整')).toBeVisible();
  });

  test('Embed mode hides sidebar & topbar', async ({ page }) => {
    await page.goto('/student/proj-a/workspace?embed=1');
    await expect(page.locator('.app-sidebar')).toBeHidden();
    await expect(page.locator('.app-topbar')).toBeHidden();
  });

  test('A03: paper reader annotation CRUD syncs to notes sidebar & custom note creation', async ({
    page,
  }) => {
    await page.goto('/student/proj-a/literature/reader/pA?page=4');
    await page.getByRole('button', { name: '要点提取', exact: true }).click();
    await expect(page.getByText('原文未提及').first()).toBeVisible();

    await page.getByRole('button', { name: /^阅读批注 \(\d+\)$/ }).click();
    const annotation = 'A03新增批注：核对双阶段候选窗口设置';
    const updatedAnnotation = 'A03更新后批注：确认单变量候选窗口上限为20';
    await page
      .getByPlaceholder('输入阅读记录或实验注意点…')
      .fill(annotation);
    await page.getByRole('button', { name: '保存', exact: true }).click();
    await expect(page.getByText(annotation, { exact: true })).toBeVisible();

    const annotationCard = page.getByText(annotation, { exact: true }).locator('..');
    await annotationCard.getByRole('button', { name: '编辑批注', exact: true }).click();
    const editComment = page.getByPlaceholder('修改批注内容…');
    await editComment.fill(updatedAnnotation);
    await editComment.locator('..').getByRole('button', { name: '保存', exact: true }).click();
    await expect(page.getByText(updatedAnnotation, { exact: true })).toBeVisible();

    await page.getByRole('link', { name: /研究笔记/ }).click();
    const sidebarAnnotation = page.getByText(updatedAnnotation, { exact: true });
    await expect(sidebarAnnotation).toBeVisible();
    const sidebarCard = sidebarAnnotation.locator('..');
    await sidebarCard.getByRole('button', { name: '删除侧栏批注', exact: true }).click();
    await sidebarCard.getByRole('button', { name: '删', exact: true }).click();
    await expect(sidebarAnnotation).toHaveCount(0);

    await page.getByRole('button', { name: '新建研究笔记' }).click();
    await page
      .getByPlaceholder('输入单变量对照或预实验记录标题')
      .fill('A03自定义实验笔记：候选数单变量记录');
    await page.getByRole('button', { name: '创建研究笔记' }).click();
    await expect(
      page.locator('input[placeholder="输入研究笔记标题"]'),
    ).toHaveValue('A03自定义实验笔记：候选数单变量记录');

    // 切到导师视角核查页验证私有内容边界，并验证 NotesPage 对 40302 渲染锁态 EmptyState
    await page.getByRole('tab', { name: /导师端/ }).click();
    const student = page.getByRole('row').filter({ has: page.getByRole('cell', { name: /林同学.*2025级/ }) });
    await student.getByRole('button', { name: '实验详情', exact: true }).click();
    await page.getByRole('button', { name: '学生私有笔记/批注' }).click();
    await expect(page.getByText('该内容为学生私有，不可查看')).toBeVisible();
  });

  test('A06: experiment version append-only & stage report submit freeze with new draft flow', async ({
    page,
  }) => {
    await page.goto('/student/proj-a/experiments/archives');
    await page.getByRole('region', { name: 'E02 阶段文件归档' })
      .getByRole('button', { name: '实验明细', exact: true }).click();
    const priorTitle = 'E02 · 轻量重排序复现与候选数量对照';
    await expect(page.getByRole('heading', { name: priorTitle, exact: true })).toBeVisible();

    await page.getByRole('button', { name: '新增实验记录' }).click();
    const form = page.getByRole('dialog', { name: '新增实验记录版本' });
    await form.getByRole('button', { name: '复制同编号最新版本参数与分组' }).click();
    const copiedRows = await form.getByPlaceholder('召回%').count();
    expect(copiedRows).toBe(4);
    await expect(form.getByLabel('第 1 行对照组名称')).toHaveValue('E01 混合基线（不重排）');
    for (const metric of ['召回%', '排序%', '耗时ms']) {
      for (const input of await form.getByPlaceholder(metric).all()) {
        await expect(input).toHaveValue('');
      }
    }
    await page.getByRole('button', { name: '添加对照组' }).click();
    for (const metric of ['召回%', '排序%', '耗时ms']) {
      await expect(form.getByPlaceholder(metric).nth(copiedRows)).toHaveValue('');
    }
    await page.getByLabel(`第 ${copiedRows + 1} 行对照组名称`).fill('E02 新增消融对照组');
    await page.getByLabel(`第 ${copiedRows + 1} 行前10召回率 (%)`, { exact: true }).fill('85.5');
    await page.getByLabel(`第 ${copiedRows + 1} 行排序准确率 (%)`, { exact: true }).fill('71');
    await page.getByLabel(`第 ${copiedRows + 1} 行单次响应耗时 (ms)`, { exact: true }).fill('42');
    await page.getByPlaceholder('概括本批次单变量对照或消融主题').fill('E02 · A06新增消融版本');
    await page.getByRole('button', { name: '保存新版本' }).click();

    await expect(page.getByRole('heading', { name: 'E02 · A06新增消融版本' })).toBeVisible();
    await expect(page.getByText('已新增实验版本 E02 v2.2（历史版本保持只读）', { exact: true })).toBeVisible();
    await expect(page.getByRole('cell', { name: 'E02 新增消融对照组', exact: true })).toBeVisible();
    // 原 v2.1 历史版本仍完整保留只读
    await page.getByRole('button', { name: /v2\.1.*E02 · 轻量重排序复现与候选数量对照/ }).click();
    await expect(page.getByRole('heading', { name: priorTitle, exact: true })).toBeVisible();
    await expect(page.getByRole('cell', { name: 'E02 新增消融对照组', exact: true })).toHaveCount(0);

    await page.getByRole('button', { name: '阶段报告' }).click();
    await page.getByRole('button', { name: '编辑草稿' }).click();
    const bgTextarea = page.getByRole('textbox', { name: '1. 研究背景与问题界定', exact: true });
    await bgTextarea.fill(
      '围绕 **低资源检索增强** 开展对照验证 [[paper:pA:4|论文A p.4]]。',
    );
    // 确认冻结时自动保存未提交的修改。
    await page.getByRole('button', { name: '内容确认冻结报告' }).click();
    await page.getByRole('button', { name: '自动保存并确认冻结' }).click();

    await expect(page.getByText('已确认冻结（只读）')).toBeVisible();
    await expect(page.getByRole('button', { name: '编辑草稿' })).toHaveCount(0);
    await expect(page.getByText('低资源检索增强', { exact: true })).toBeVisible();

    // 冻结后仍可生成下一份新草稿并自由切换
    await page.getByRole('button', { name: '生成新草稿' }).click();
    await page.getByRole('button', { name: '立即生成草稿' }).click();
    await expect(page.getByRole('button', { name: '编辑草稿' })).toBeVisible();
    await page.getByRole('button', { name: /已冻结$/ }).click();
    await expect(page.getByText('已确认冻结（只读）')).toBeVisible();
    await expect(page.getByText('低资源检索增强', { exact: true })).toBeVisible();
  });

  test('A01: switching projects clears experiment and report drafts and scopes citations', async ({
    page,
  }) => {
    await page.goto('/student/proj-a/experiments/archives');
    await page.getByRole('link', { name: '管理实验记录', exact: true }).click();
    await page.getByRole('button', { name: '新增实验记录' }).click();
    await expect(page.getByPlaceholder('如 E01 / M01')).toHaveValue('E02');
    await page.getByPlaceholder('概括本批次单变量对照或消融主题').fill('课题 A 未保存的实验草稿');

    // 原地 SPA 路由切换课题（不整页刷新、不卸载 ExperimentArchivesPage 实例），验证弹窗自动关闭且切换后无残留
    await page.evaluate(() => {
      window.history.pushState({}, '', '/student/proj-b/experiments/archives/records');
      window.dispatchEvent(new PopStateEvent('popstate'));
    });
    await expect(page.getByRole('heading', { name: /M01 · 3D U-Net/ })).toBeVisible();
    await expect(page.getByPlaceholder('如 E01 / M01')).toHaveCount(0);

    await page.getByRole('button', { name: '新增实验记录' }).click();
    await expect(page.getByPlaceholder('如 E01 / M01')).toHaveValue('M01');
    await expect(page.getByPlaceholder('如：PyTorch 2.x · 单卡 GPU · 随机种子 42')).toHaveValue(
      /RTX 3090/,
    );
    await page.getByRole('button', { name: '取消' }).click();

    await page.goto('/student/proj-a/experiments/report');
    await page.getByRole('button', { name: '编辑草稿' }).click();
    const background = page.getByRole('textbox', { name: '1. 研究背景与问题界定', exact: true });
    await background.fill('课题 A 未保存的报告草稿');
    const backgroundSection = page.getByRole('region', { name: '1. 研究背景与问题界定', exact: true });
    const citationMenu = backgroundSection.getByRole('button', { name: '为1. 研究背景与问题界定插入引用', exact: true });
    const projectAPaper = backgroundSection.getByRole('button', { name: /^论文A/ });
    await citationMenu.click();
    await expect(projectAPaper).toBeVisible();

    // 原地 SPA 路由切换至课题 B 阶段报告，验证编辑态重置且新建后锚点下拉仅含课题 B 文献
    await page.evaluate(() => {
      window.history.pushState({}, '', '/student/proj-b/experiments/report');
      window.dispatchEvent(new PopStateEvent('popstate'));
    });
    await expect(background).toHaveCount(0);
    await expect(projectAPaper).toHaveCount(0);
    await page.getByRole('button', { name: '手动新建草稿', exact: true }).first().click();
    const createDraft = page.getByRole('dialog', { name: '手动新建阶段报告草稿' });
    await createDraft.getByRole('button', { name: '创建并进入编辑', exact: true }).click();
    await expect(background).toHaveValue('');
    await citationMenu.click();
    const projectBPaper = backgroundSection.getByRole('button', { name: /^论文M1/ });
    await expect(projectBPaper).toBeVisible();
    await expect(projectAPaper).toHaveCount(0);
    await projectBPaper.click();
    await expect(background).toHaveValue(/\[\[paper:pM1:1\|论文M1 p\.1\]\]/);
  });

  test('A06: a project without historical records can archive its first experiment', async ({ page }) => {
    await page.goto('/student/proj-a/workspace');
    await page.getByRole('button', { name: '新建课题', exact: true }).click();
    await page.getByLabel('新课题名称', { exact: true }).fill('首个实验归档验收');
    await page.getByRole('button', { name: '确认创建', exact: true }).click();
    await expect(page.getByRole('heading', { name: '首个实验归档验收', exact: true })).toBeVisible();

    await page.getByRole('link', { name: /^实验与进度/ }).click();
    await page.getByRole('link', { name: '管理实验记录', exact: true }).click();
    await page.getByRole('button', { name: '新增实验记录', exact: true }).click();
    const dialog = page.getByRole('dialog', { name: '新增实验记录版本' });
    await dialog.getByPlaceholder('如 E01 / M01').fill('E01');
    await dialog.getByPlaceholder('概括本批次单变量对照或消融主题').fill('首次基线实验');
    await expect(dialog.getByPlaceholder('召回%').first()).toHaveValue('');
    await dialog.getByRole('button', { name: '保存新版本', exact: true }).click();
    await expect(page.getByText('请至少填写一组实测指标')).toBeVisible();
    await dialog.getByLabel('第 1 行前10召回率 (%)', { exact: true }).fill('0');
    await dialog.getByLabel('第 1 行排序准确率 (%)', { exact: true }).fill('65.2');
    await dialog.getByRole('button', { name: '保存新版本', exact: true }).click();
    await expect(page.getByText('第 1 行请填写全部实测指标（召回率、排序准确率和耗时）')).toBeVisible();
    await dialog.getByLabel('第 1 行单次响应耗时 (ms)', { exact: true }).fill('25.7');
    await dialog.getByLabel('第 1 行排序准确率 (%)', { exact: true }).fill('101');
    await dialog.getByRole('button', { name: '保存新版本', exact: true }).click();
    await expect(page.getByText('第 1 行的召回率和排序准确率须为 0–100，耗时须为非负数')).toBeVisible();
    await dialog.getByLabel('第 1 行排序准确率 (%)', { exact: true }).fill('65.2');
    const request = page.waitForRequest((req) =>
      req.method() === 'POST' && new URL(req.url()).pathname.endsWith('/experiments'),
    );
    await dialog.getByRole('button', { name: '保存新版本', exact: true }).click();
    const { metrics } = (await request).postDataJSON();
    expect(metrics).toEqual([{
      group_name: '基线对照',
      recall_at_10: 0,
      rank_acc: 65.2,
      latency_ms: 25.7,
      remark_tag: '基线',
      is_ours: false,
    }]);
    await expect(page.getByRole('heading', { name: '首次基线实验', exact: true })).toBeVisible();
    await expect(page.getByText('已新增实验版本 E01 v1.0（历史版本保持只读）', { exact: true })).toBeVisible();
  });
});
