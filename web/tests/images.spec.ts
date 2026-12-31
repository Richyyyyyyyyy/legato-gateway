import { expect, test } from '@playwright/test'
import { site } from './fixture'

for (const role of ['admin', 'user'] as const) {
  test(role + ' sees images separate from calls and tokens', async ({ page }) => {
    const { api, login } = await site(page, role)
    const { summary, requests } = api
    summary.images = '12'
    summary.hours[23].images = '12'
    summary.calls = '7'
    summary.hours[23].calls = '7'
    const units = { image: { count: '1' as const, width: '1536', height: '1024' } }
    requests[0].evidence = { state: 'verified', units }
    requests[1].evidence = { state: 'conflict', units }
    await login()
    const tokens = BigInt(summary.input) + BigInt(summary.cached) + BigInt(summary.output)
    await expect(page.getByText(tokens.toLocaleString('en-US'), { exact: true })).toBeVisible()
    await expect(page.getByText('12 张', { exact: true })).toBeVisible()
    await expect(page.getByText('7 次', { exact: true })).toBeVisible()
    await page.getByRole('button', { name: '用量', exact: true }).click()
    await expect(page.getByRole('button', { name: /图像（张） 12/ })).toHaveCount(1)
    await expect(page.getByRole('button', { name: /图像（张） 0/ })).toHaveCount(23)
    await page.setViewportSize({ width: 390, height: 844 })
    await expect(page.getByText('12 张', { exact: true })).toBeVisible()
    await page.getByRole('button', { name: '全部请求', exact: true }).click()
    await page.getByRole('button', { name: requests[0].request_id, exact: true }).click()
    const dialog = page.getByRole('dialog')
    await expect(dialog).toContainText('1 张')
    await expect(dialog).toContainText('1536 × 1024 像素')
    await expect(dialog).not.toContainText('普通输入')
    await expect(dialog).not.toContainText('按次用量')
    if (role === 'admin') await expect(dialog).toContainText('按张计量')
    await expect(page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).resolves.toBe(true)
    await page.keyboard.press('Escape')
    await page.getByRole('button', { name: requests[1].request_id, exact: true }).click()
    await expect(dialog).toContainText('暂无可核实的用量')
    await expect(dialog).not.toContainText('实测尺寸')
    expect(api.writes).toEqual([])
  })
}

test('image model input is measured in UTF-8 bytes and output in images', async ({ page }) => {
  const { api, login } = await site(page, 'admin')
  api.resources.models.push({
    id: 'picture',
    protocol: 'picture-v1',
    unit: 'image',
    max_input: '4096',
    max_output: '1',
  })
  await login()
  await page.getByRole('button', { name: '连接与模型', exact: true }).click()
  const row = page.getByRole('table', { name: '模型目录' }).getByRole('row').filter({ hasText: 'picture-v1' })
  await expect(row).toContainText('4,096 字节（UTF-8）')
  await expect(row).toContainText('1 张')
  await expect(row).not.toContainText('1 条')
})
