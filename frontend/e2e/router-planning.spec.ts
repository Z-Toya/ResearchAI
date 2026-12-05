import { expect, test } from '@playwright/test';

test('routing stays concise and simple cost estimates live on the cost page without model calls', async ({ page }) => {
  const calls: { dry_run?: boolean; planning?: unknown }[] = [];
  page.on('request', (request) => {
    if (request.url().endsWith('/api/v1/router/simulate') && request.method() === 'POST') calls.push(request.postDataJSON() as { dry_run?: boolean; planning?: unknown });
  });
  await page.goto('/router/pipeline');
  await page.getByRole('button', { name: '统计检验与实验绘图脚本生成', exact: true }).click();
  expect(calls).toHaveLength(0);
  await page.getByRole('button', { name: '查看推荐通道', exact: true }).click();
  await expect(page.getByRole('heading', { name: '推荐通道：代码辅助', exact: true })).toBeVisible();
  await expect(page.getByLabel('预计资料 Token', { exact: true })).toHaveCount(0);
  await expect(page.getByText('同等 Token 预算下的参考费用', { exact: true })).toHaveCount(0);
  await expect(page.getByRole('table')).toHaveCount(0);
  await page.getByLabel('待分析任务', { exact: true }).fill('请给文献分类并整理检索词');
  await expect(page.getByRole('heading', { name: /推荐通道：/ })).toHaveCount(0);
  await page.getByRole('button', { name: '查看推荐通道', exact: true }).click();
  await expect(page.getByRole('heading', { name: '推荐通道：轻量快速', exact: true })).toBeVisible();
  await page.getByRole('button', { name: '查看成本测算', exact: true }).click();
  await expect(page.getByRole('heading', { name: '成本测算', exact: true })).toBeVisible();
  const calculator = page.getByRole('form', { name: '理论费用估算' });
  await calculator.getByLabel('预计调用次数', { exact: true }).fill('100');
  await calculator.getByRole('button', { name: '估算', exact: true }).click();
  await expect(calculator.getByText(/100 次调用/)).toBeVisible();
  const first = await calculator.locator('[aria-live="polite"]').innerText();
  await calculator.getByLabel('预计调用次数', { exact: true }).fill('200');
  await expect(calculator.locator('[aria-live="polite"]')).toHaveText('—');
  await calculator.getByRole('button', { name: '估算', exact: true }).click();
  await expect(calculator.getByText(/200 次调用/)).toBeVisible();
  const second = await calculator.locator('[aria-live="polite"]').innerText();
  const amount = (text: string) => Number(text.replace(/[^\d.]/g, ''));
  expect(Math.abs(amount(second) - 2 * amount(first))).toBeLessThanOrEqual(0.0001);
  expect(calls).toHaveLength(4);
  expect(calls.every((call) => call.dry_run === true && call.planning)).toBe(true);
  await expect(page.getByRole('table')).toBeHidden();
});
