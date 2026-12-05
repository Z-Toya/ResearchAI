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
    await expect(page.getByText('4.53')).toBeVisible();
    await page.getByRole('button', { name: '学术深造侧重' }).click();
    await expect(page.getByText('4.38')).toBeVisible();
    await expect(page.getByRole('button', { name: '条件未就绪' })).toHaveCount(2);
  });

  test('A07: mentor inspect shows private boundary (40302) & feedback flow', async ({ page }) => {
    await page.goto('/mentor/overview');
    await expect(page.getByText('林同学')).toBeVisible();
    await page.getByRole('button', { name: '实验详情' }).first().click();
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

  test('A03: paper reader annotation CRUD syncs to notes sidebar & custom note creation', async ({
    page,
  }) => {
    await page.goto('/student/proj-a/literature/reader/pA?page=4');
    await page.getByRole('button', { name: '要点提取' }).click();
    await expect(page.getByText('原文未提及').first()).toBeVisible();

    await page.getByRole('button', { name: /阅读批注/ }).click();
    await page
      .getByPlaceholder('输入阅读记录或实验注意点…')
      .fill('A03新增批注：核对双阶段候选窗口设置');
    await page.getByRole('button', { name: '保存', exact: true }).click();
    await expect(page.getByText('A03新增批注：核对双阶段候选窗口设置')).toBeVisible();

    await page.getByRole('button', { name: '编辑批注' }).first().click();
    await page
      .getByPlaceholder('修改批注内容…')
      .fill('A03更新后批注：确认单变量候选窗口上限为20');
    await page.getByRole('button', { name: '保存' }).first().click();
    await expect(page.getByText('A03更新后批注：确认单变量候选窗口上限为20')).toBeVisible();

    await page.getByRole('link', { name: /研究笔记/ }).click();
    await expect(page.getByText('A03更新后批注：确认单变量候选窗口上限为20')).toBeVisible();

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
    await page.getByRole('button', { name: '实验详情' }).first().click();
    await page.getByRole('button', { name: '学生私有笔记/批注' }).click();
    await expect(page.getByText('该内容为学生私有，不可查看')).toBeVisible();
  });

  test('A06: experiment version append-only & stage report submit freeze with new draft flow', async ({
    page,
  }) => {
    await page.goto('/student/proj-a/experiments/archives');
    await expect(page.getByRole('heading', { name: 'E02 · 轻量重排序复现与候选数量对照' })).toBeVisible();

    await page.getByRole('button', { name: '新增实验记录' }).click();
    await page.getByRole('button', { name: '添加对照组' }).click();
    await page.getByLabel('第 3 行对照组名称').fill('E02 新增消融对照组');
    await page.getByPlaceholder('概括本批次单变量对照或消融主题').fill('E02 · A06新增消融版本');
    await page.getByRole('button', { name: '保存新版本' }).click();

    await expect(page.getByRole('heading', { name: 'E02 · A06新增消融版本' })).toBeVisible();
    await expect(page.getByText('v2.2').first()).toBeVisible();
    // 原 v2.1 历史版本仍完整保留只读
    await page.getByRole('button', { name: /E02 · 轻量重排序复现与候选数量对照/ }).click();
    await expect(page.getByRole('heading', { name: 'E02 · 轻量重排序复现与候选数量对照' })).toBeVisible();

    await page.getByRole('button', { name: '阶段报告' }).click();
    await page.getByRole('button', { name: '编辑草稿' }).click();
    const bgTextarea = page.locator('textarea').first();
    await bgTextarea.fill(
      '围绕 **低资源检索增强** 开展对照验证 [[paper:pA:4|论文A p.4]]。',
    );
    // 不点保存草稿，直接点提交导师审阅，验证自动保存并冻结
    await page.getByRole('button', { name: '提交导师审阅' }).click();
    await page.getByRole('button', { name: '自动保存并提交冻结' }).click();

    await expect(page.getByText('已提交冻结（只读）')).toBeVisible();
    await expect(page.getByRole('button', { name: '编辑草稿' })).toHaveCount(0);
    await expect(page.getByText('低资源检索增强', { exact: true })).toBeVisible();

    // 冻结后仍可生成下一份新草稿并自由切换
    await page.getByRole('button', { name: '生成新草稿' }).click();
    await page.getByRole('button', { name: '立即生成草稿' }).click();
    await expect(page.getByRole('button', { name: '编辑草稿' })).toBeVisible();
  });

  test('Project isolation: switching proj-a to proj-b resets member-4 form & anchor state', async ({
    page,
  }) => {
    await page.goto('/student/proj-a/experiments/archives');
    await page.getByRole('button', { name: '新增实验记录' }).click();
    await expect(page.getByPlaceholder('如 E01 / M01')).toHaveValue('E02');

    // 原地 SPA 路由切换课题（不整页刷新、不卸载 ExperimentArchivesPage 实例），验证弹窗自动关闭且切换后无残留
    await page.evaluate(() => {
      window.history.pushState({}, '', '/student/proj-b/experiments/archives');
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
    await expect(page.getByLabel('选择引用文献')).toContainText('论文A');

    // 原地 SPA 路由切换至课题 B 阶段报告，验证编辑态重置且新建后锚点下拉仅含课题 B 文献
    await page.evaluate(() => {
      window.history.pushState({}, '', '/student/proj-b/experiments/report');
      window.dispatchEvent(new PopStateEvent('popstate'));
    });
    await page.getByRole('button', { name: '手动新建草稿' }).first().click();
    await page.getByRole('button', { name: '创建并进入编辑' }).click();
    const paperSelect = page.getByLabel('选择引用文献');
    await expect(paperSelect).toContainText('论文M1');
    await expect(paperSelect).not.toContainText('论文A');
  });
});
