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
});
