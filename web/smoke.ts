// Read-only browser smoke against an isolated control listener. The browser
// loads the built files locally and keeps the listener's real host and origin.
import { chromium, type Browser } from '@playwright/test'
import { readFile } from 'node:fs/promises'

type Audience = 'admin' | 'user'
function settings(role: Audience) {
  const prefix = 'LEGATO_SMOKE_' + role.toUpperCase()
  const token = process.env[prefix + '_TOKEN']
  delete process.env[prefix + '_TOKEN']
  const address = new URL(process.env[prefix + '_ORIGIN'] ?? '')
  if (
    !token ||
    !['http:', 'https:'].includes(address.protocol) ||
    address.username ||
    address.password ||
    address.pathname !== '/' ||
    address.search ||
    address.hash ||
    !/^(?:127\.0\.0\.1|localhost|[a-z\d.-]+\.localhost)$/.test(address.hostname)
  ) {
    throw new Error('Invalid smoke configuration')
  }
  return { role, origin: address.origin, token }
}

async function check(browser: Browser, config: ReturnType<typeof settings>) {
  const { role, origin, token } = config
  const page = await browser.newPage({ serviceWorkers: 'block' })
  page.setDefaultTimeout(10000)
  let failed = false
  const completed = new Set<string>()
  page.on('requestfailed', (request) => {
    console.error('Connection failed in ' + role + ' browser')
    if (request.resourceType() !== 'image') failed = true
  })
  page.on('pageerror', () => {
    console.error('Rendering failed in ' + role + ' browser')
    failed = true
  })
  page.on('response', (response) => {
    const path = new URL(response.url()).pathname
    if (!path.startsWith('/control/v1/')) return
    if (response.status() !== 200) failed = true
    else completed.add(path.slice('/control/v1/'.length))
  })
  await page.route('**/*', async (route) => {
    const request = route.request()
    const url = new URL(request.url())
    const preview =
      process.argv.includes('--preview') &&
      role === 'admin' &&
      url.pathname === '/control/v1/preview' &&
      request.method() === 'POST' &&
      request.headers().origin === origin
    if (url.origin !== origin || (request.method() !== 'GET' && !preview)) {
      failed = true
      return route.abort()
    }
    if (url.pathname.startsWith('/control/v1/')) return route.continue()
    if (url.pathname !== '/' && !/^\/assets\/[A-Za-z0-9_.-]+$/.test(url.pathname)) return route.abort()
    const name = url.pathname === '/' ? 'index.html' : url.pathname.slice(1)
    const file = new URL('./' + role + '/dist/' + name, import.meta.url)
    const body = await readFile(file)
    const mime: Record<string, string> = {
      html: 'text/html; charset=utf-8',
      js: 'text/javascript; charset=utf-8',
      css: 'text/css; charset=utf-8',
      woff2: 'font/woff2',
      svg: 'image/svg+xml',
    }
    return route.fulfill({ contentType: mime[name.split('.').at(-1)!], body })
  })
  await page.goto(origin)
  stage = role + ' login'
  await page.locator('#token').fill(token)
  await page.getByRole('button', { name: '登录', exact: true }).click()
  stage = role + ' session'
  const admin = role === 'admin'
  await page.getByRole('heading', { name: admin ? '运营概览' : '用量概览' }).waitFor()
  const endpoints = ['session', 'keys', 'summary', 'requests']
  const click = (name: string) => page.getByRole('button', { name, exact: true }).click()
  await click(admin ? 'Key 授权' : '我的 Key')
  stage = role + ' pages'
  if (admin) {
    const pages = [
      ['连接与模型', 'resources'],
      ['策略与范围', 'policies', 'drafts', 'scopes'],
      ['发布记录', 'publications'],
    ]
    for (const [label, ...paths] of pages) {
      endpoints.push(...paths)
      const ready = paths.map((path) =>
        page.waitForResponse((r) => new URL(r.url()).pathname === '/control/v1/' + path),
      )
      await click(label)
      await Promise.all(ready)
      if (label === '策略与范围' && process.argv.includes('--preview')) {
        endpoints.push('preview')
        const response = page.waitForResponse((r) => new URL(r.url()).pathname === '/control/v1/preview')
        await page.getByRole('button', { name: '查看与试跑' }).first().click()
        if ((await response).status() !== 200) throw new Error('Preview failed')
        await page.locator('.lane.hit').waitFor()
        console.log('Preview POST accepted with matching browser origin')
      }
      await page.locator('.empty[role=status]').waitFor({ state: 'hidden' })
      if (await page.getByRole('alert').count()) failed = true
    }
  }
  await click('退出登录')
  await page.locator('#token').waitFor()
  if (failed || !endpoints.every((path) => completed.has(path))) throw new Error('Request checks failed')
  await page.close()
  console.log(role + ' read-only smoke passed (' + endpoints.join(', ') + ')')
}

let browser: Browser | undefined
let stage = 'configuration'
try {
  if (process.env.DEBUG || process.env.PWDEBUG) throw new Error('Debug output is disabled')
  const admin = settings('admin')
  const user = settings('user')
  if (admin.origin === user.origin || admin.token === user.token)
    throw new Error('Separate audiences required')
  stage = 'browser'
  browser = await chromium.launch({
    args: ['--no-proxy-server'],
  })
  for (const config of [admin, user]) {
    stage = config.role
    await check(browser, config)
  }
} catch {
  // Avoid printing Playwright call logs or page snapshots containing credentials.
  console.error(
    'Control smoke failed at ' + stage + '. Check the isolated listener, temporary credentials and builds.',
  )
  process.exitCode = 1
} finally {
  await browser?.close()
}
