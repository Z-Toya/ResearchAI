import { expect, test, type Page } from '@playwright/test';
async function paintedPDF(page: Page, pageNo = 1): Promise<string> {
  let image = '';
  await expect.poll(async () => {
    const result = await page.evaluate((currentPage) => {
      const canvas = document.querySelector<HTMLCanvasElement>(`canvas[aria-label="PDF 第${currentPage}页"]`);
      const context = canvas?.getContext('2d');
      if (!canvas || !context || !canvas.width || !canvas.height) return { ink: 0, image: '' };
      const pixels = context.getImageData(0, 0, canvas.width, canvas.height).data;
      let ink = 0;
      for (let index = 0; index < pixels.length; index += 4) {
        if (pixels[index + 3] > 0 && (pixels[index] < 240 || pixels[index + 1] < 240 || pixels[index + 2] < 240)) ink++;
      }
      return { ink, image: ink > 40 ? canvas.toDataURL() : '' };
    }, pageNo);
    image = result.image;
    return result.ink;
  }, { timeout: 15_000, message: 'PDF must paint visible text, not only create a canvas' }).toBeGreaterThan(40);
  await expect(page.getByRole('alert')).toHaveCount(0);
  return image;
}

function makePDF(marker: string): Buffer {
  const objects = ['<< /Type /Catalog /Pages 2 0 R >>', '<< /Type /Pages /Kids [3 0 R 5 0 R 7 0 R] /Count 3 >>'];
  for (let page = 0; page < 3; page++) {
    const stream = `BT /F1 16 Tf 50 740 Td (ResearchAI retrieval ${marker}) Tj 0 -30 Td (Page ${page + 1}: hybrid retrieval and source references.) Tj ET`;
    objects.push(`<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 9 0 R >> >> /Contents ${4 + page * 2} 0 R >>`);
    objects.push(`<< /Length ${Buffer.byteLength(stream)} >>\nstream\n${stream}\nendstream`);
  }
  objects.push('<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>');
  let body = '%PDF-1.4\n';
  const offsets: number[] = [];
  objects.forEach((object, index) => { offsets.push(Buffer.byteLength(body)); body += `${index + 1} 0 obj\n${object}\nendobj\n`; });
  const xref = Buffer.byteLength(body);
  body += `xref\n0 ${objects.length + 1}\n0000000000 65535 f \n`;
  offsets.forEach((offset) => { body += `${String(offset).padStart(10, '0')} 00000 n \n`; });
  body += `trailer\n<< /Size ${objects.length + 1} /Root 1 0 R >>\nstartxref\n${xref}\n%%EOF\n`;
  return Buffer.from(body);
}

test('real PDF upload, deduplication, reading, retrieval, planning materials and deletion', async ({ page, request }) => {
  if (process.env.RESEARCHAI_LEGACY_JS === '1') {
    await page.addInitScript(() => {
      for (const prototype of [Map.prototype, WeakMap.prototype]) {
        Reflect.deleteProperty(prototype, 'getOrInsert');
        Reflect.deleteProperty(prototype, 'getOrInsertComputed');
      }
    });
  }
  const marker = 'retrievalcheck' + Date.now().toString(36);
  const buffer = makePDF(marker);
  const title = `文献联调示例 ${Date.now()}`;
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.message));
  const switchRes = await request.post('/api/v1/auth/demo-switch', {
    data: { preset: 'student_lin' },
  });
  expect(switchRes.ok()).toBeTruthy();
  const switchBody = await switchRes.json();
  const seedToken: string = switchBody.data.token;
  await page.goto('/login');
  await page.evaluate((t) => sessionStorage.setItem('research_ai_token', t), seedToken);
  await page.goto('/student/proj-a/workspace');
  await expect(page).toHaveURL(/workspace/);
  await page.goto('/student/proj-a/literature');
  const upload = async (name: string, bytes: Buffer, paperTitle: string) => {
    await page.getByRole('button', { name: '导入 PDF', exact: true }).click();
    await page.getByLabel('选择 PDF 文件').setInputFiles({ name, mimeType: 'application/pdf', buffer: bytes });
    await page.getByLabel('论文标题', { exact: true }).fill(paperTitle);
    await page.getByLabel('作者', { exact: true }).fill('ResearchAI Integration');
    const pending = page.waitForResponse((response) => response.request().method() === 'POST' && response.url().endsWith('/projects/proj-a/papers'));
    await page.getByRole('button', { name: '开始上传解析', exact: true }).click();
    return pending;
  };
  const accepted = await upload('integration.pdf', buffer, title);
  expect(accepted.status()).toBe(202);
  const envelope = await accepted.json();
  const paperId: string = envelope.data.paper_id;
  const paperCode: string = envelope.data.paper.code;
  const token = await page.evaluate(() => sessionStorage.getItem('research_ai_token'));
  const headers = { Authorization: `Bearer ${token}`, 'X-Project-ID': 'proj-a' };
  const detail = async () => (await (await request.get(`/api/v1/projects/proj-a/papers/${paperId}`, { headers })).json()).data;
  await expect.poll(async () => (await detail()).parse_status, { timeout: 90_000 }).toBe('ready');
  const row = page.getByRole('row').filter({ hasText: title });
  await expect(row.getByText('已解析', { exact: true })).toBeVisible({ timeout: 10_000 });
  expect((await detail()).tags_ready).toBe(true);
  expect((await detail()).tags).toContain('信息检索');
  await expect(page.getByRole('columnheader', { name: '标签分类', exact: true })).toBeVisible();
  await row.getByRole('button', { name: '按标签筛选：信息检索', exact: true }).click();
  await expect(page.getByRole('button', { name: '标签检索', exact: true })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByRole('button').filter({ hasText: '标签匹配' }).filter({ hasText: paperCode })).toBeVisible();
  await page.getByLabel('课题内检索').fill('不存在的标签' + marker);
  await expect(page.getByText('未找到匹配标签的文献', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: '清除标签筛选', exact: true }).click();
  await expect(row).toBeVisible();
  await row.getByRole('button', { name: '阅读', exact: true }).click();
  await expect(page.getByLabel('页码', { exact: true })).toHaveValue('1');
  const originalWidth = await page.getByLabel('PDF 第1页', {exact: true}).evaluate((canvas) => canvas.getBoundingClientRect().width);
  await page.getByRole('button', {name: '收起阅读批注与要点提取', exact: true}).click();
  await expect(page.getByRole('button', {name: '展开阅读批注与要点提取', exact: true})).toBeVisible();
  await expect.poll(() => page.getByLabel('PDF 第1页', {exact: true}).evaluate((canvas) => canvas.getBoundingClientRect().width)).toBeGreaterThan(originalWidth);
  await page.getByRole('button', {name: '展开阅读批注与要点提取', exact: true}).click();
  const firstPageImage = await paintedPDF(page);
  await page.getByRole('button', { name: '下一页', exact: true }).click();
  await expect(page.getByLabel('页码', { exact: true })).toHaveValue('2');
  await expect.poll(async () => paintedPDF(page, 2), { timeout: 15_000 }).not.toBe(firstPageImage);
  const original = await request.get(`/api/v1/projects/proj-a/papers/${paperId}/file`, { headers });
  expect(await original.body()).toEqual(buffer);
  await page.goto('/student/proj-a/literature');
  const duplicate = await upload('integration.pdf', buffer, title);
  expect(duplicate.status()).toBe(409);
  await expect(page.getByRole('alert')).toContainText('该文献已在本课题中');
  await page.getByRole('button', { name: '打开已有文献' }).click();
  await expect(page).toHaveURL(new RegExp(paperId + '\\?page=1'));
  await page.goto('/student/proj-a/literature');
  await page.getByRole('button', { name: '全文检索', exact: true }).click();
  await page.getByLabel('课题内检索').fill(marker);
  const hit = page.getByRole('button').filter({ hasText: '论文正文' }).filter({ hasText: paperCode }).first();
  await expect(hit).toBeVisible({ timeout: 20_000 });
  await hit.click();
  await expect(page).toHaveURL(new RegExp('/reader/' + paperId + '\\?page='));
  await page.goto('/student/proj-a/literature');
  await page.getByRole('row').filter({ hasText: title }).getByRole('checkbox').check();
  await page.getByRole('button', { name: '用于科研规划 (1)', exact: true }).click();
  await expect(page.getByRole('heading', { name: '科研规划文献资料', exact: true })).toBeVisible();
  await expect(page.locator('article')).toContainText(title);
  await expect(page.locator('article')).toContainText('retrieval');
  const foreign = await request.get(`/api/v1/projects/proj-b/papers/planning-materials?paper_ids=${paperId}`, { headers: { ...headers, 'X-Project-ID': 'proj-b' } });
  expect(foreign.status()).toBe(403);
  await page.goto('/student/proj-a/literature');
  await page.getByRole('row').filter({ hasText: title }).getByRole('button', { name: '重新解析', exact: true }).click();
  await expect.poll(async () => (await detail()).index_version, { timeout: 90_000 }).toBe(2);
  const discardTitle = title + ' 待删除';
  const disposable = Buffer.concat([buffer, Buffer.from('\n% disposable ' + Date.now())]);
  const disposableAccepted = await upload('disposable.pdf', disposable, discardTitle);
  expect(disposableAccepted.status()).toBe(202);
  await expect(page.getByRole('row').filter({ hasText: discardTitle })).toBeVisible();
  page.once('dialog', (dialog) => void dialog.accept());
  await page.getByRole('row').filter({ hasText: discardTitle }).getByRole('button', { name: /移除/ }).click();
  await expect(page.getByRole('row').filter({ hasText: discardTitle })).toHaveCount(0);
  await page.setViewportSize({ width: 480, height: 900 });
  await expect(page.getByRole('navigation', { name: '页面导航' })).toBeVisible();
  await expect(page.getByRole('heading', { name: '文献库', exact: true })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  expect(errors).toEqual([]);
});
