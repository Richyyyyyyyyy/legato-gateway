import { expect, test, type Page } from '@playwright/test'
import AxeBuilder from '@axe-core/playwright'
import { site } from './fixture'
import { weighted } from './policy-fixture'

const click = (page: Page, name: string) => page.getByRole('button', { name, exact: true }).click()
async function capture(page: Page, name: string) {
  await page.evaluate(() => document.fonts.ready)
  const width = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
  expect(width).toBeLessThanOrEqual(1)
  await page.screenshot({
    path: 'test-results/screens/' + name + '.png',
    fullPage: !(await page.getByRole('dialog').isVisible()),
  })
}
async function scan(page: Page) {
  const result = await new AxeBuilder({ page })
    .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
    .analyze()
  expect(result.violations.map((v) => [v.id, v.nodes.map((n) => n.target)])).toEqual([])
}
for (const role of ['user', 'admin'] as const) {
  test(role + ' login, scope, dashboard and accessibility', async ({ page }) => {
    const { api, login } = await site(page, role)
    await capture(page, role + '-login')
    await login()
    await page.mouse.move(1, 1)
    await capture(page, role + '-overview')
    await scan(page)
    await click(page, '退出登录')
    await expect(page.locator('#token')).toHaveValue('')
    expect(await page.evaluate(() => [localStorage.length, sessionStorage.length])).toEqual([0, 0])
    api.session.audience = role === 'user' ? 'admin' : 'user'
    const count = api.calls.length
    await login(false)
    await expect(page.getByRole('alert')).toContainText('没有这项权限')
    expect(api.calls.slice(count)).toEqual(['session'])
  })
  test(role + ' mobile and request details', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 })
    const { api, login } = await site(page, role)
    await login()
    await page.mouse.move(1, 1)
    await capture(page, role + '-mobile')
    await click(page, '全部请求')
    await click(page, api.requests[0].request_id)
    await expect(page.getByRole('dialog')).toContainText('1,327')
    if (role === 'admin') await expect(page.getByText('实际尝试 · 2 次')).toBeVisible()
    else await expect(page.getByRole('dialog')).not.toContainText('edge-a')
    await capture(page, role + '-details-mobile')
    await page.keyboard.press('Escape')
    await click(page, '下一页')
    await expect(page.getByText('第 2 页 · 20 条')).toBeVisible()
    await page.getByLabel('按请求状态筛选').selectOption('unknown')
    await expect(page.getByText('第 1 页 · 9 条')).toBeVisible()
    await click(page, api.requests[1].request_id)
    await expect(page.getByRole('dialog')).toContainText('网关不会自动重发')
    if (role === 'admin') {
      await expect(page.getByRole('dialog')).toContainText('未尝试备选目标')
      await click(page, '用此请求比较策略')
      await expect(page.getByLabel('历史请求号')).toHaveValue(api.requests[1].request_id)
      await expect(page.locator('.lane.hit')).toHaveCount(1)
      await expect(page.getByText('历史决定')).toBeVisible()
      await capture(page, 'policy-mobile')
    }
  })
}
test('call counts stay separate from text units', async ({ page }) => {
  const { api, login } = await site(page, 'user')
  const { summary } = api
  summary.calls = '27'
  summary.hours[23].calls = '27'
  api.requests[0].evidence = { state: 'verified', units: { calls: '1' } }
  await login()
  const total = BigInt(summary.input) + BigInt(summary.cached) + BigInt(summary.output)
  await expect(page.getByText(total.toLocaleString('en-US'), { exact: true })).toBeVisible()
  await expect(page.getByText('27 次', { exact: true })).toBeVisible()
  await click(page, '用量')
  await expect(page.getByRole('button', { name: /按次用量 27/ })).toHaveCount(1)
  await click(page, '全部请求')
  await click(page, api.requests[0].request_id)
  await expect(page.getByRole('dialog')).toContainText('1 次')
  await expect(page.getByRole('dialog')).not.toContainText('普通输入')
})

test('separate cache writes in totals, sparse hourly data and receipts', async ({ page }) => {
  const { api, login } = await site(page, 'user')
  const { summary } = api
  summary.cache_write = '927'
  summary.hours[23].cache_write = '927'
  const units = { input: '1', cached: '2', cache_write: '927', output: '3' }
  api.requests[0].evidence = { state: 'verified', units }
  await login()
  const total = BigInt(summary.input) + BigInt(summary.cached) + BigInt(summary.output) + 927n
  await expect(page.getByText(total.toLocaleString('en-US'), { exact: true })).toBeVisible()
  await click(page, '用量')
  await expect(page.getByRole('button', { name: /缓存写入 927/ })).toHaveCount(1)
  await expect(page.getByRole('button', { name: /缓存写入 0/ })).toHaveCount(23)
  await click(page, '全部请求')
  await click(page, api.requests[0].request_id)
  await expect(page.getByRole('dialog')).toContainText('927 单位')
})

test('user can change only an authorized standalone preset', async ({ page }) => {
  const { api, login } = await site(page, 'user')
  await login()
  await click(page, '我的 Key')
  await expect(page.getByText('9,007,199,254,740,993')).toHaveCount(2)
  await expect(
    page.locator('section').filter({ hasText: 'delegated-group' }).getByRole('button'),
  ).toHaveCount(1)
  await capture(page, 'keys')
  await scan(page)
  await click(page, 'single-pass')
  await page.getByLabel('变更原因').fill('当前任务仅执行一次')
  await click(page, '确认切换预设')
  await expect(page.getByRole('status')).toContainText('v18')
  expect(api.keys.map((k) => k.policy)).toEqual(['single-pass', 'session-first', 'fixed'])
  expect(api.writes).toEqual(['bindings'])
  await page.setViewportSize({ width: 360, height: 780 })
  await capture(page, 'keys-mobile')
  api.expired = true
  await click(page, '刷新')
  await expect(page.getByRole('alert')).toContainText('凭证无效')
})
test('administrator choice outside the owner list remains visible and read-only', async ({ page }) => {
  const { api, login } = await site(page, 'user')
  api.keys[0].policy = 'team-default'
  await login()
  await click(page, '我的 Key')
  const key = page.locator('section').filter({ has: page.getByRole('heading', { name: 'workspace-a' }) })
  await expect(key.getByText('team-default', { exact: true })).toBeVisible()
  await expect(key.getByRole('button', { name: /team-default/ })).toHaveCount(0)
  await expect(key.getByRole('button', { name: 'single-pass' })).toBeEnabled()
  expect(api.writes).toEqual([])
})

test('owner sees explicit preset names but submits the original ID', async ({ page }) => {
  const { api, login } = await site(page, 'user')
  api.presets[0].name = '优先沿用会话，明确未受理才换线'
  api.presets[1].name = '按优先级选择，只尝试一次'
  await page.setViewportSize({ width: 360, height: 780 })
  await login()
  await click(page, '我的 Key')
  await expect(page.getByText('重新跟随分组或站点设置', { exact: false })).toBeVisible()
  await expect(page.getByText('固定委托线路')).toHaveCount(0)
  await capture(page, 'preset-names-mobile')
  await page.getByRole('button', { name: /只尝试一次.*single-pass/ }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('优先沿用会话')
  await expect(dialog).toContainText('按优先级选择')
  await expect(dialog).toContainText('single-pass')
  await expect(dialog).toContainText('session-first')
  await expect(dialog).toContainText('切回原预设也不会恢复继承')
  expect(api.writes).toEqual([])
  await page.getByLabel('变更原因').fill('这把 Key 不换线')
  await click(page, '确认切换预设')
  await expect(page.getByRole('status')).toContainText('只尝试一次')
  expect(api.keys.map((k) => k.policy)).toEqual(['single-pass', 'session-first', 'fixed'])
  expect(api.writes).toEqual(['bindings'])
})

test('an approved purchasing pool displays exact decimal units and cumulative permits', async ({ page }) => {
  const { api, login } = await site(page, 'admin')
  Object.assign(api.resources.procurement, {
    pool: 'contract-a',
    currency: 'USD',
    scale: 8,
    attempt_limit: '30',
  })
  await login()
  await click(page, '连接与模型')
  await expect(page.getByText('90,071,992.54740993')).toBeVisible()
  await expect(page.getByText('已发许可 17 / 30 · contract-a')).toBeVisible()
  await expect(page.getByText('1 个采购单位 = 0.00000001 USD')).toBeVisible()
  await expect(page.getByText('已确认 0.00091127 · 待确认 0.00018931')).toBeVisible()
  await page.setViewportSize({ width: 360, height: 780 })
  await expect(page.getByText('90,071,992.54740993')).toBeVisible()
})
test('late invoice alert preserves integer totals beyond 64 bits', async ({ page }) => {
  const { api, login } = await site(page, 'admin')
  Object.assign(api.resources.procurement, {
    pool: 'isolated',
    currency: 'USD',
    scale: 8,
    attempt_limit: '3',
    purchases_stopped: true,
    confirmed: '18446744073709551614',
    excess: '18446744073709551582',
  })
  await login()
  await click(page, '连接与模型')
  const alert = page.getByRole('alert')
  await expect(alert).toContainText('已暂停新增采购')
  await expect(alert).toContainText('184,467,440,737.09551582 USD')
  await expect(page.getByText(/已确认 184,467,440,737.09551614/)).toBeVisible()
  await page.setViewportSize({ width: 360, height: 780 })
  await expect(alert).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
})
test('diagnostic record, resources and historical comparison', async ({ page }) => {
  const { api, login } = await site(page, 'admin')
  await login()
  await click(page, '连接与模型')
  await expect(page.getByText('9,007,199,254,740,993')).toBeVisible()
  await expect(page.getByText(/1 个采购单位 = 1 个测试点/)).toBeVisible()
  await capture(page, 'resources')
  await page.getByLabel('仅暂停').check()
  await expect(page.getByRole('table', { name: '连接明细' }).locator('tbody tr')).toHaveCount(1)
  await click(page, '请求诊断')
  await page.getByLabel('完整请求号').fill(api.requests[0].request_id)
  await click(page, '查找')
  await expect(page.getByRole('dialog')).toContainText('实际尝试 · 2 次')
  await capture(page, 'trace')
  await click(page, '定位第 2 次尝试')
  await capture(page, 'attempts')
  await scan(page)
  api.trialGeneration = '9007199254740993'
  await click(page, '用此请求比较策略')
  await expect(page.locator('.lane.hit')).toHaveCount(1)
  await page.getByText('候选、排除原因与排序', { exact: true }).click()
  await expect(page.getByText(/隔离演练 · 入口代次 9007199254740993/)).toBeVisible()
  await expect(page.getByText(/入口再次授权后，可切换一次/)).toBeVisible()
  await expect(page.getByText('历史决定')).toBeVisible()
  expect(api.writes).toEqual(['preview'])
})

for (const [reason, description] of [
  ['dispatch_withheld', '未获得有效的入口授权，未向模型发送请求'],
  ['connector_suspended', '网关复核时连接已暂停，未向模型发送请求'],
] as const) {
  test(`a local permit does not imply a model send: ${reason}`, async ({ page }) => {
    const { api, login } = await site(page, 'admin')
    api.declineReason = reason
    Object.assign(api.requests[1], { state: 'sent', settlement: 'open' })
    Object.assign(api.requests[0], {
      key: 'delegated-group',
      state: 'declined',
      settlement: 'delegated',
      delivery: 'none',
      evidence: undefined,
      posted: null,
    })
    await login()
    await click(page, '请求诊断')
    await expect(page.locator('.status').filter({ hasText: '已获网关许可' }).first()).toBeVisible()
    await page.getByLabel('完整请求号').fill(api.requests[0].request_id)
    await click(page, '查找')
    const dialog = page.getByRole('dialog')
    await expect(dialog).toContainText('网关许可时间')
    await expect(dialog).toContainText(description)
    await expect(dialog.getByText('0 个采购单位', { exact: true })).toBeVisible()
    await expect(dialog).not.toContainText('上游已确认执行前未受理')
    await expect(dialog).not.toContainText('客户费用上限')
    expect(api.writes).toEqual([])
  })
}

async function openPolicy(page: Page, name = '优先沿用会话') {
  await click(page, '策略与范围')
  await page
    .getByRole('article')
    .filter({ has: page.getByRole('heading', { name, exact: true }) })
    .getByRole('button', { name: '查看与试跑' })
    .click()
  await expect(page.locator('.lane.hit')).toHaveCount(1)
}
test('node, form and JSON share the same weighted document', async ({ page }) => {
  const { api, login } = await site(page, 'admin')
  await login()
  await openPolicy(page, '兼顾负载与速度')
  await click(page, '高级 JSON')
  const field = page.getByLabel('策略 JSON')
  expect(JSON.parse(await field.inputValue())).toEqual(weighted)
  await click(page, '表单')
  await expect(page.getByLabel('错误率上限（0 至 1）')).toHaveValue('0.08')
  await click(page, '节点编排')
  await page.getByRole('button', { name: /编辑第 1 条排序/ }).click()
  await expect(page.getByLabel('短队列')).toHaveValue('0.3')
  await capture(page, 'weighted')
  await click(page, '完成编辑')
  await click(page, '高级 JSON')
  expect(JSON.parse(await field.inputValue())).toEqual(weighted)
  await click(page, '节点编排')
  await page.getByRole('button', { name: /编辑第 1 条排序/ }).click()
  await page.getByLabel('短队列').fill('1.25')
  await click(page, '完成编辑')
  await click(page, '表单')
  await expect(page.getByLabel('短队列')).toHaveValue('1.25')
  await click(page, '高级 JSON')
  const edited = structuredClone(weighted)
  edited.rules[0].strategy!.weights!.queue = 1.25
  expect(JSON.parse(await field.inputValue())).toEqual(edited)
  await click(page, '试跑并比较')
  await expect(page.getByText('当前做法')).toBeVisible()
  expect(api.writes).toEqual(['preview', 'preview'])
})
for (const view of ['节点编排', '表单']) {
  test(view + ' disables the same fallback and previews without writing', async ({ page }) => {
    const { api, login } = await site(page, 'admin')
    await login()
    await openPolicy(page)
    if (view === '节点编排') {
      await capture(page, 'policy')
      await scan(page)
      await page.getByRole('button', { name: /编辑第 2 条切换/ }).click()
      await capture(page, 'node-inspector')
    } else {
      await click(page, '表单')
      await page.getByRole('button', { name: /其余请求/ }).click()
      await capture(page, 'rule-form')
    }
    await click(page, '停止，不再发送')
    if (view === '节点编排') await click(page, '完成编辑')
    await click(page, '试跑并比较')
    await expect(page.getByText(/但明确未受理时不再切换/)).toBeVisible()
    if (view === '节点编排') await capture(page, 'policy-compare')
    expect(api.previews[1].policy.rules[1]).toEqual({
      id: 'warm',
      when: 'always',
      order: ['affinity', 'priority'],
      attempts: 1,
    })
    expect(api.writes).toEqual(['preview', 'preview'])
    expect(api.state.publications).toHaveLength(0)
    expect(api.drafts).toHaveLength(0)
    expect(api.previews[0]).toMatchObject({ limit: '4' })
  })
}
test('branch editing, JSON rejection, draft and separate approval', async ({ page }) => {
  const { api, login } = await site(page, 'admin')
  await login()
  await openPolicy(page)
  await click(page, '高级 JSON')
  const field = page.getByLabel('策略 JSON')
  const initial = await field.inputValue()
  for (const invalid of [
    '{',
    '{"id":"one","id":"two","rules":[]}',
    initial.replace('"rules"', '"foreign":1,"rules"'),
  ]) {
    await field.fill(invalid)
    await expect(page.getByRole('alert')).toBeVisible()
    await expect(page.getByRole('button', { name: '试跑并比较' })).toBeDisabled()
    await expect(page.getByRole('button', { name: '保存草稿' })).toBeDisabled()
  }
  await field.fill(initial.replace('session-first', 'invalid'))
  await click(page, '试跑并比较')
  await expect(page.getByRole('alert')).toContainText('policy.id')
  await click(page, '撤销修改')
  await click(page, '节点编排')
  await click(page, '添加条件分支')
  await expect(page.getByRole('combobox', { name: '匹配条件' })).toHaveValue('stream')
  await click(page, '上移第 2 条规则')
  await click(page, '完成编辑')
  await click(page, '流式文本')
  await expect(page.locator('.lane.hit')).toContainText('流式输出')
  await page.getByRole('button', { name: /编辑第 1 条条件/ }).click()
  await click(page, '删除第 1 条规则')
  await page.getByRole('button', { name: /编辑第 2 条排序/ }).click()
  await page.getByLabel('沿用会话允许多花的采购单位数').fill('25')
  await click(page, '完成编辑')
  await expect(page.getByText(/沿用会话最多多花 25 个采购单位/)).toBeVisible()
  await click(page, '保存草稿')
  await expect(page.getByText(/已校验并保存草稿/)).toBeVisible()
  expect(api.drafts[0].policy.rules[1].max_affinity_premium).toBe(25)
  await click(page, '试跑并比较')
  await click(page, '批准新策略')
  await page.getByLabel('策略名称').fill('会话价差上限')
  await click(page, '确认批准')
  await expect(page.getByText(/已批准并加入策略库/)).toBeVisible()
  expect(api.state.publications).toHaveLength(0)
})
test('publication impact, blocked ranges, per-Key conflict and rollback', async ({ page }) => {
  const { api, login } = await site(page, 'admin')
  await login()
  await click(page, '策略与范围')
  await expect(page.getByRole('heading', { name: '仅尝试一次' })).toBeVisible()
  await capture(page, 'library')
  await click(page, '生效范围')
  await page.getByRole('button', { name: /分组策略/ }).click()
  await capture(page, 'scope')
  await page.getByRole('button', { name: /策略库/ }).click()
  const open = async () => {
    await page
      .getByRole('article')
      .filter({ has: page.getByRole('heading', { name: '仅尝试一次' }) })
      .getByRole('button', { name: '应用策略' })
      .click()
  }
  await open()
  await page.getByText('高级范围（实验）').click()
  await click(page, '按分组')
  await click(page, '查看影响')
  await expect(page.getByText('保留例外', { exact: true })).toBeVisible()
  await capture(page, 'impact')
  await click(page, '重新选择范围')
  await click(page, '多把 Key')
  await page.getByLabel(/workspace-a/).check()
  await page.getByLabel(/workspace-b/).check()
  api.state.blocked = true
  await click(page, '查看影响')
  await expect(page.getByText(/存在冲突/)).toBeVisible()
  await expect(page.getByRole('button', { name: '确认发布' })).toHaveCount(0)
  api.state.blocked = false
  await click(page, '关闭')
  const submit = async () => {
    await open()
    await page.getByLabel('应用到哪把 Key？').selectOption('workspace-a')
    await click(page, '查看影响')
    await page.getByLabel('变更原因').fill('文本任务仅一次')
    await click(page, '确认发布')
  }
  api.conflict = true
  await submit()
  await expect(page.getByRole('alert')).toContainText('版本发生冲突')
  await click(page, '刷新版本')
  api.conflict = false
  await submit()
  await expect(page.getByText(/已发布 v18/)).toBeVisible()
  expect(api.keys.map((k) => k.policy)).toEqual(['single-pass', 'session-first', 'fixed'])
  await click(page, '发布记录')
  await click(page, '回滚 v18')
  await page.getByLabel('变更原因').fill('恢复原策略')
  await click(page, '确认回滚')
  await expect(page.getByText(/已发布 v19/)).toBeVisible()
  expect(api.keys.map((k) => k.policy)).toEqual(['session-first', 'session-first', 'fixed'])
})
