import { expect, test, type Page } from '@playwright/test'
import AxeBuilder from '@axe-core/playwright'
import { site } from './fixture'

const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true })

async function open(page: Page) {
  const { api, login } = await site(page, 'admin')
  await login()
  await button(page, '策略与范围').click()
  await page
    .getByRole('article')
    .filter({ has: page.getByRole('heading', { name: '兼顾负载与速度' }) })
    .getByRole('button', { name: '查看与试跑' })
    .click()
  await expect(page.locator('.lane.hit')).toHaveCount(1)
  return api
}

test('a pending draft cannot be undone or mistaken for another edit', async ({ page }) => {
  const api = await open(page)
  await button(page, '高级 JSON').click()
  const field = page.getByLabel('策略 JSON')
  const updated = (await field.inputValue()).replace('"capacity"', '"revised"')
  await field.fill(updated)
  let resume!: () => void
  const release = new Promise<void>((resolve) => {
    resume = resolve
  })
  await page.route('**/control/v1/drafts', async (route) => {
    if (route.request().method() === 'POST') await release
    await route.fallback()
  })
  await button(page, '保存草稿').click()
  try {
    await expect(button(page, '撤销修改')).toBeDisabled()
    await expect(button(page, '返回策略库')).toBeDisabled()
    await expect(field).toBeDisabled()
  } finally {
    resume()
  }
  await expect(page.getByText(/已校验并保存草稿/)).toBeVisible()
  await expect(field).toHaveValue(updated)
  expect(api.drafts[0].policy.id).toBe('revised')
  await field.fill(updated.replace('revised', 'another'))
  await button(page, '撤销修改').click()
  await expect(field).toHaveValue(updated)
})

for (const [path, status] of [
  ['drafts', 503],
  ['drafts', 200],
  ['approve', 503],
  ['approve', 200],
] as const) {
  test(
    'uncertain ' + path + ' HTTP ' + status + ' waits for readback before another write',
    async ({ page }) => {
      await open(page)
      let posts = 0
      await page.route('**/control/v1/' + path, async (route) => {
        if (route.request().method() !== 'POST') return route.fallback()
        posts++
        return route.fulfill({ status, json: status === 200 ? {} : { error: { code: 'unavailable' } } })
      })
      await button(page, '表单').click()
      await page.getByLabel('参与抽选的候选数').fill('3')
      await page.keyboard.press('Tab')
      await button(page, '试跑并比较').click()
      if (path === 'drafts') await button(page, '保存草稿').click()
      else {
        await button(page, '批准新策略').click()
        await button(page, '确认批准').click()
      }
      await expect(page.getByRole('alert')).toContainText('操作结果尚未确认')
      await expect(button(page, '重新读取')).toBeEnabled()
      await expect(button(page, '保存草稿')).toBeDisabled()
      await expect(button(page, '批准新策略')).toBeDisabled()
      expect(posts).toBe(1)
    },
  )
}

test('draft acknowledgement must echo the actual rule, including its strategy', async ({ page }) => {
  await open(page)
  await page.route('**/control/v1/drafts', async (route) => {
    const sent = route.request().postDataJSON()
    sent.policy.rules[0].strategy.top_k = 1
    return route.fulfill({
      json: {
        id: sent.id,
        version: '1',
        base_revision: sent.expected_revision,
        policy: sent.policy,
        updated_at: new Date().toISOString(),
      },
    })
  })
  await button(page, '表单').click()
  await page.getByLabel('参与抽选的候选数').fill('7')
  await page.keyboard.press('Tab')
  await button(page, '保存草稿').click()
  await expect(page.getByRole('alert')).toContainText('操作结果尚未确认')
  await expect(page.getByText('修改未保存')).toBeVisible()
  await expect(page.getByText(/已校验并保存草稿/)).toHaveCount(0)
})

for (const id of ['single-pass', 'absent-from-catalog']) {
  test('approval must be a new matching catalog entry: ' + id, async ({ page }) => {
    await open(page)
    await page.route('**/control/v1/approve', async (route) => {
      const sent = route.request().postDataJSON()
      return route.fulfill({ json: { name: sent.name, revision: '18', policy: id } })
    })
    await button(page, '表单').click()
    await page.getByLabel('参与抽选的候选数').fill('3')
    await page.keyboard.press('Tab')
    await button(page, '试跑并比较').click()
    await button(page, '批准新策略').click()
    await button(page, '确认批准').click()
    await expect(page.getByRole('alert')).toBeVisible()
    await expect(page.getByText(/已批准并加入策略库/)).toHaveCount(0)
  })
}

test('invalid selection count cannot preview or save the previous numeric value', async ({ page }) => {
  const api = await open(page)
  await button(page, '表单').click()
  const input = page.getByLabel('参与抽选的候选数')
  for (const bad of ['257', '', '0', '1.5']) {
    await input.fill(bad)
    await input.blur()
    await expect(page.getByRole('alert')).toContainText('数字')
    await expect(button(page, '试跑并比较')).toBeDisabled()
    await expect(button(page, '保存草稿')).toBeDisabled()
    await expect(button(page, '高级 JSON')).toBeDisabled()
  }
  expect(api.writes).toEqual(['preview'])
  await input.fill('7')
  await input.blur()
  await button(page, '试跑并比较').click()
  await expect(page.getByText('当前做法')).toBeVisible()
  await button(page, '高级 JSON').click()
  expect(JSON.parse(await page.getByLabel('策略 JSON').inputValue()).rules[0].strategy.top_k).toBe(7)
  expect(api.previews[1].policy.rules[0].strategy?.top_k).toBe(7)
  await button(page, '节点编排').click()
  const opener = page.getByRole('button', { name: /编辑第 1 条排序/ })
  await opener.focus()
  await page.keyboard.press('Enter')
  await expect(input).toHaveValue('7')
  await input.fill('8.5')
  await expect(button(page, '完成编辑')).toBeDisabled()
  await page.keyboard.press('Escape')
  await expect(opener).toBeFocused()
  await expect(button(page, '保存草稿')).toBeEnabled()
})

test('a timeout cannot issue another publication before readback', async ({ page }) => {
  await open(page)
  await button(page, '应用策略').click()
  await button(page, '查看影响').click()
  await page.getByLabel('变更原因').fill('测试超时')
  await page.route('**/control/v1/publish', (route) => route.fulfill({ status: 408, json: {} }))
  await button(page, '确认发布').click()
  await expect(page.getByRole('alert')).toContainText('发布结果尚未确认')
  await expect(button(page, '确认发布')).toBeDisabled()
})

test('narrow release review supports keyboard navigation and cancel', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 680 })
  const { api, login } = await site(page, 'admin')
  await login()
  await button(page, '策略与范围').click()
  await page
    .getByRole('article')
    .filter({ has: page.getByRole('heading', { name: '仅尝试一次' }) })
    .getByRole('button', { name: '应用策略' })
    .click()
  await page.getByText('高级范围（实验）').click()
  await button(page, '按分组').click()
  await button(page, '查看影响').click()
  const region = page.getByRole('region', { name: '受影响的 Key' })
  await region.focus()
  await page.keyboard.press('End')
  await expect(region.locator('.item').last()).toBeInViewport()
  const scan = await new AxeBuilder({ page }).withRules(['scrollable-region-focusable']).analyze()
  expect(scan.violations).toEqual([])
  await page.keyboard.press('Escape')
  await expect(page.getByRole('dialog')).toHaveCount(0)
  expect(api.state.publications).toHaveLength(0)
})
