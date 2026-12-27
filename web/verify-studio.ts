// Exercise an extracted synthetic Studio instance. Read the launch banner
// from a private pipe. Never print the tokens, browser state or a call log.
import { chromium, expect, type Browser, type Page } from '@playwright/test'
import { createInterface } from 'node:readline'
import type { Schema } from './shared/sdk/types'

let stage = 'startup'
async function banner() {
  const lines: string[] = []
  for await (const line of createInterface({ input: process.stdin })) {
    lines.push(line)
    if (lines.length === 6) break
  }
  // Studio stays alive until the caller receives this process's exit status.
  // Release our end now so the open banner pipe cannot keep Node running.
  process.stdin.destroy()
  const port = /^Admin http:\/\/admin\.localhost:(\d+)$/.exec(lines[1])?.[1]
  const admin = /^Admin token ([A-Za-z0-9]+)$/.exec(lines[2])?.[1]
  const user = /^User token ([A-Za-z0-9]+)$/.exec(lines[4])?.[1]
  if (!admin || !user || user === admin || !port || lines[3] !== 'User http://user.localhost:' + port)
    throw new Error()
  return { port, admin, user }
}
const click = (page: Page, name: string) => page.getByRole('button', { name, exact: true }).click()

async function login(browser: Browser, role: 'admin' | 'user', config: Awaited<ReturnType<typeof banner>>) {
  stage = role + ' sign-in'
  const origin = 'http://' + role + '.localhost:' + config.port
  const page = await browser.newPage({
    serviceWorkers: 'block',
    locale: 'zh-CN',
    viewport: { width: 1440, height: 960 },
  })
  page.setDefaultTimeout(10000)
  await page.route('**/*', (route) =>
    new URL(route.request().url()).origin === origin ? route.continue() : route.abort(),
  )
  await page.goto(origin)
  await page.locator('#token').fill(config[role])
  await click(page, '登录')
  await page.getByRole('heading', { name: role === 'admin' ? '运营概览' : '用量概览' }).waitFor()
  return page
}
async function exercise(browser: Browser, config: Awaited<ReturnType<typeof banner>>) {
  const owner = await login(browser, 'user', config)
  stage = 'one Key'
  await click(owner, '我的 Key')
  await expect(owner.getByText('studio-text', { exact: true })).toBeVisible()
  await expect(owner.getByText('共享测试点数不在 Key 页显示。')).toBeVisible()
  await owner.getByRole('button', { name: /只尝试一次.*once/ }).click()
  await expect(owner.getByRole('dialog')).toContainText('优先沿用会话')
  await expect(owner.getByRole('dialog')).toContainText('恢复继承')
  await owner.getByLabel('变更原因').fill('单次合成请求')
  await click(owner, '确认切换预设')
  await expect(owner.getByRole('status')).toContainText('v2')

  const admin = await login(browser, 'admin', config)
  stage = 'shared resources'
  await click(admin, '连接与模型')
  await click(admin, '展开核对')
  await expect(admin.getByRole('table', { name: '模型别名' })).toContainText('studio-text')
  await click(admin, '共享钱包 1')
  await expect(admin.getByRole('table', { name: '共享钱包' })).toContainText('one、two')
  await click(admin, '共享池 1')
  await expect(admin.getByRole('table', { name: '共享池' })).toContainText('shared-slot')
  stage = 'policy preview'
  await click(admin, '策略与范围')
  const card = (name: RegExp) =>
    admin.getByRole('article').filter({ has: admin.getByRole('heading', { name }) })
  await card(/优先沿用会话/)
    .getByRole('button', { name: '查看与试跑' })
    .click()
  await expect(admin.locator('.lane.hit')).toHaveCount(1)
  await admin.getByRole('button', { name: /编辑第 2 条切换/ }).click()
  await click(admin, '停止，不再发送')
  await click(admin, '完成编辑')
  const preview = admin.waitForResponse((r) => r.url().endsWith('/control/v1/preview'))
  await click(admin, '试跑并比较')
  const sample = (await (await preview).json()) as Schema['Comparison']
  expect(sample.predicted).toBe(true)
  expect(sample.decision.on_decline).toBeFalsy()
  expect(sample.facts.candidates.find((v) => v.id === 'c')?.excluded).toBe('region')
  await admin.getByText('候选、排除原因与排序').click()
  await expect(admin.getByRole('table', { name: '候选与排除依据' })).toContainText('超出授权区域')
  admin.once('dialog', (dialog) => dialog.accept())
  await click(admin, '返回策略库')
  stage = 'group impact'
  await card(/采购上限较低/)
    .getByRole('button', { name: '应用策略' })
    .click()
  await admin.getByText('高级范围（实验）').click()
  await click(admin, '按分组')
  const impact = admin.waitForResponse((r) => r.url().endsWith('/control/v1/impact'))
  await click(admin, '查看影响')
  const proposed = (await (await impact).json()) as Schema['Impact']
  expect(proposed.items.map((i) => [i.key, i.status, i.after]).sort()).toEqual([
    ['one', 'preserved', 'once'],
    ['two', 'change', 'economy'],
  ])
  await admin.getByLabel('变更原因').fill('核对合成分组')
  await click(admin, '确认发布')
  await expect(admin.getByText(/已发布 v3/)).toBeVisible()

  stage = 'rollback'
  await click(admin, '发布记录')
  await click(admin, '回滚 v3')
  await admin.getByLabel('变更原因').fill('恢复合成分组设置')
  await click(admin, '确认回滚')
  await expect(admin.getByText(/已发布 v4/)).toBeVisible()
  const reload = admin.waitForResponse((r) => r.url().endsWith('/control/v1/scopes'))
  await click(admin, '策略与范围')
  const current = (await (await reload).json()) as Schema['Scopes']
  expect(current.revision).toBe('4')
  expect(current.keys.find((k) => k.id === 'one')?.effective).toBe('once')
  expect(current.keys.find((k) => k.id === 'two')?.effective).toBe('session')
}

let browser: Browser | undefined
try {
  if (process.env.DEBUG || process.env.PWDEBUG) throw new Error()
  const config = await banner()
  stage = 'browser'
  browser = await chromium.launch({
    args: ['--no-proxy-server', '--host-resolver-rules=MAP *.localhost 127.0.0.1'],
  })
  await exercise(browser, config)
  console.log(
    'Studio verified owner choice, shared resources, node preview, group impact, publication and rollback',
  )
} catch {
  console.error('Studio verification failed at ' + stage)
  process.exitCode = 1
} finally {
  await browser?.close()
}
