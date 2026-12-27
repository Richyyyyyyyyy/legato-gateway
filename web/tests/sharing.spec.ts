import { expect, test, type Page } from '@playwright/test'
import { site } from './fixture'

const click = (page: Page, name: string) => page.getByRole('button', { name, exact: true }).click()

test('operators load shared resources on demand and refresh the selected view', async ({ page }) => {
  const { api, login } = await site(page, 'admin')
  const { models, wallets, capacity_pools } = api.sharing
  delete api.keys[0].balance
  delete api.keys[1].balance
  models.push(
    { id: 'lumen-text', public_name: 'shared-text', protocol: 'text-v1' },
    { id: 'lumen-fast', public_name: 'shared-text', protocol: 'text-v2' },
  )
  wallets.push({
    id: 'wallet-a',
    keys: ['workspace-a', 'workspace-b'],
    concurrency: 5,
    balance: { opening: '9007199254741093', available: '9007199254740993', held: '40', spent: '60' },
  })
  capacity_pools.push({
    id: 'pool-a',
    targets: ['edge-a', 'edge-b'],
    concurrency: 2,
    held: '3',
    unknown: '1',
  })
  await login()
  await click(page, '连接与模型')
  await expect(page.getByRole('table', { name: '连接明细' })).toBeVisible()
  expect(api.calls).not.toContain('sharing')
  await click(page, '展开核对')
  const scope = page.getByRole('region', { name: '共享资源核对' })
  const aliases = scope.getByRole('table', { name: '模型别名' })
  await expect(aliases.getByText('shared-text')).toHaveCount(2)
  await expect(aliases.getByRole('row').filter({ hasText: 'text-v2' })).toContainText('lumen-fast')
  await click(page, '共享钱包 1')
  const balances = scope.getByRole('table', { name: '共享钱包' })
  await expect(balances.getByText('9,007,199,254,740,993')).toHaveCount(1)
  await expect(balances).toContainText('workspace-a、workspace-b')
  await page.setViewportSize({ width: 360, height: 780 })
  await click(page, '共享池 1')
  const cells = scope.getByRole('table', { name: '共享池' }).getByRole('cell')
  await expect(cells).toHaveText(['pool-a', '2', '3', '1', 'edge-a、edge-b'])
  expect(api.calls.filter((x) => x === 'sharing')).toHaveLength(1)
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360)
  capacity_pools.length = 0
  await click(page, '刷新')
  await expect(scope).toContainText('当前没有共享池')
  await expect(scope).not.toContainText('pool-a')
  await click(page, '收起核对')
  await click(page, '刷新')
  await expect(page.getByRole('button', { name: '刷新', exact: true })).toBeEnabled()
  expect(api.calls.filter((x) => x === 'sharing')).toHaveLength(2)
  await click(page, 'Key 授权')
  await expect(scope).toHaveCount(0)
  await expect(page.getByText('9,007,199,254,740,993')).toHaveCount(0)
  expect(api.writes).toEqual([])
})

test('a stale generation or an unavailable sharing endpoint never replaces the resource page', async ({
  page,
}) => {
  const { api, login } = await site(page, 'admin')
  api.session.generation = '9007199254740993'
  api.sharing.generation = '9007199254740992'
  api.sharing.models.push({ id: 'old', public_name: 'outdated-name', protocol: 'text-v1' })
  await login()
  await click(page, '连接与模型')
  await click(page, '展开核对')
  await expect(page.getByRole('alert')).toContainText('授权代次已变化')
  await expect(page.getByText('outdated-name')).toHaveCount(0)
  await page.route('**/control/v1/sharing', (r) => r.fulfill({ status: 404, json: {} }), { times: 1 })
  await click(page, '重新读取')
  await expect(page.getByRole('alert')).toContainText('当前服务未提供')
  await expect(page.getByRole('table', { name: '连接明细' })).toBeVisible()
  api.sharing.generation = api.session.generation
  api.sharing.models = []
  await click(page, '重新读取')
  await expect(page.getByText('当前没有模型别名')).toBeVisible()
  await page.route('**/control/v1/sharing', (r) => r.fulfill({ status: 403, json: {} }), { times: 1 })
  await click(page, '刷新')
  await expect(page.getByRole('alert')).toContainText('没有这项权限')
  await expect(page.getByRole('group', { name: '核对项目' })).toHaveCount(0)
  api.expired = true
  await click(page, '收起核对')
  await click(page, '展开核对')
  await expect(page.getByRole('alert')).toContainText('凭证无效')
  await expect(page.getByRole('region', { name: '共享资源核对' })).toHaveCount(0)
})

test('owners see only their private balance and a note for a shared standalone Key', async ({ page }) => {
  const { api, login } = await site(page, 'user')
  delete api.keys[0].balance
  await login()
  await click(page, '我的 Key')
  const note = page.getByText('共享测试点数不在 Key 页显示。')
  await expect(note).toHaveCount(1)
  await expect(page.locator('section').filter({ has: note })).toContainText('workspace-a')
  await expect(page.getByText('9,007,199,254,740,993')).toHaveCount(1)
  expect(api.calls).not.toContain('sharing')
  expect(api.writes).toEqual([])
})
