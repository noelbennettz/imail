/*
 * Login layout and MCP/API settings smoke tests: the split sign-in page,
 * the user-facing opt-in/token flow and the administrator visibility switch.
 */
import assert from 'node:assert/strict'
import {existsSync} from 'node:fs'
import {fileURLToPath} from 'node:url'
import {after, before, test} from 'node:test'
import {createServer} from 'vite'
import puppeteer from 'puppeteer-core'

let server, browser, baseURL

before(async () => {
  const executablePath = process.env.CHROME_BIN || [
    '/usr/bin/google-chrome', '/usr/bin/chromium', '/usr/bin/chromium-browser',
    '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
  ].find(existsSync)
  assert.ok(executablePath, 'Install Chrome/Chromium or set CHROME_BIN to its executable')
  server = await createServer({
    root: fileURLToPath(new URL('../', import.meta.url)),
    server: {host: '127.0.0.1', port: 0},
    logLevel: 'error',
  })
  await server.listen()
  baseURL = `http://127.0.0.1:${server.httpServer.address().port}`
  const args = ['--disable-dev-shm-usage']
  if (process.getuid?.() === 0) args.push('--no-sandbox')
  browser = await puppeteer.launch({executablePath, headless: true, args})
})

after(async () => {
  await browser?.close()
  await server?.close()
})

const GROUPS = [{
  id: 0, label: 'Inbox', tag: '{"type":0,"status":-1,"group_id":0}', unread: 0, children: [],
}]

const API_SCOPES = [
  {id: 'account:read', description: 'Read account'},
  {id: 'mail:read', description: 'Read mail'},
]

async function openPage(options = {}) {
  const page = await browser.newPage()
  if (options.mobile) {
    await page.setViewport({width: 390, height: 844, isMobile: true, hasTouch: true, deviceScaleFactor: 2})
  } else {
    await page.setViewport({width: 1280, height: 800})
  }
  const calls = []
  await page.setRequestInterception(true)
  page.on('request', (request) => {
    const url = new URL(request.url())
    const json = (body, status = 200) => request.respond({
      status, contentType: 'application/json', body: JSON.stringify(body),
    })
    if (!url.pathname.startsWith('/api/')) return request.continue()
    const raw = request.postData()
    let body = null
    try { body = raw ? JSON.parse(raw) : null } catch { body = raw }
    calls.push({path: url.pathname, method: request.method(), body, query: url.search})
    if (url.pathname === '/api/group') return json({errorNo: 0, data: GROUPS})
    if (url.pathname === '/api/email/list') return json({errorNo: 0, data: {current_page: 1, total_page: 0, list: []}})
    if (url.pathname === '/api/login') return json({errorNo: 0, data: options.loginData || {account: 'neo', name: 'Neo', is_admin: false, domain: 'example.com', domains: ['example.com']}})
    if (url.pathname === '/api/user/info') return json(options.userReply || {errorNo: 0, data: options.userInfo || {
      account: 'neo', name: 'Neo', domain: 'example.com', domains: ['example.com'], is_admin: false,
      quota: 0, quota_used: 0, api_available: true, api_enabled: false,
    }})
    if (url.pathname === '/api/settings/api/info') {
      return json({errorNo: 0, data: options.apiInfo || {global_enabled: true, enabled: false, tokens: [], scopes: API_SCOPES}})
    }
    if (url.pathname === '/api/settings/api/enable') return json({errorNo: 0, data: {enabled: body?.enabled === true}})
    if (url.pathname === '/api/settings/api/token/create') {
      return json({errorNo: 0, data: {
        token: 'imail_test_secret_value_once',
        record: {id: 7, name: body?.name || 'laptop', scopes: body?.scopes || ['mail:read'], created_at: 1766500000, last_used_at: 0, expires_at: 0, expired: false},
      }})
    }
    if (url.pathname === '/api/settings/api/token/delete') return json({errorNo: 0, data: {deleted: body?.id}})
    if (url.pathname === '/api/admin/api/info') return json({errorNo: 0, data: {enabled: options.adminEnabled !== false}})
    if (url.pathname === '/api/admin/api/save') return json({errorNo: 0, data: {enabled: body?.enabled === true}})
    return json({errorNo: 0, data: {}})
  })
  return {page, calls}
}

async function clickText(page, selector, text) {
  const clicked = await page.evaluate((sel, label) => {
    const item = [...document.querySelectorAll(sel)].find(el => el.innerText.trim().includes(label))
    if (!item) return false
    item.click()
    return true
  }, selector, text)
  assert.ok(clicked, `could not find ${selector} containing ${text}`)
}

test('the login page uses the split layout and still calls /api/login', async (t) => {
  const {page, calls} = await openPage()
  t.after(() => page.close())
  await page.goto(`${baseURL}/#/login`, {waitUntil: 'domcontentloaded'})
  await page.waitForSelector('.login-shell')
  const layout = await page.evaluate(() => {
    const showcase = document.querySelector('.login-showcase').getBoundingClientRect()
    const card = document.querySelector('.login-card').getBoundingClientRect()
    return {
      showcaseLeft: showcase.left, showcaseWidth: showcase.width,
      cardLeft: card.left, cardWidth: card.width,
      subtitle: document.querySelector('.subtitle').textContent.trim(),
      source: document.querySelector('.source-offer a').getAttribute('href'),
      overflow: document.documentElement.scrollWidth - window.innerWidth,
    }
  })
  assert.ok(layout.showcaseWidth > 400, 'left brand panel should be a full column')
  assert.ok(layout.cardLeft > layout.showcaseWidth, 'card should sit to the right of the brand panel')
  assert.ok(layout.cardWidth <= 430, 'card should stay narrow like the reference layout')
  assert.match(layout.subtitle, /Sign in/)
  assert.equal(layout.source, 'https://github.com/noelbennettz/imail')
  assert.ok(layout.overflow <= 1, `desktop horizontal overflow ${layout.overflow}px`)
  const removed = await page.evaluate(() => ({
    heading: document.querySelector('.show-main h1'),
    pill: document.querySelector('.pill'),
    tile: document.querySelector('.login-card .tile'),
  }))
  assert.equal(removed.heading, null, 'the large Mail heading should be gone')
  assert.equal(removed.pill, null, 'the Mail server pill should be gone')
  assert.equal(removed.tile, null, 'the card envelope tile should be gone')

  await page.type('.auth-form input[autocomplete="username"]', 'neo@example.com')
  await page.type('.auth-form input[autocomplete="current-password"]', 'secret123')
  await clickText(page, '.login-btn', 'Login')
  await page.waitForFunction(() => window.location.hash !== '#/login')
  const loginCall = calls.find(call => call.path === '/api/login')
  assert.ok(loginCall, 'login request missing')
  assert.equal(loginCall.body.account, 'neo@example.com')
  assert.equal(loginCall.body.password, 'secret123')
})

test('the login page stacks without horizontal overflow on mobile', async (t) => {
  const {page} = await openPage({mobile: true})
  t.after(() => page.close())
  await page.goto(`${baseURL}/#/login`, {waitUntil: 'domcontentloaded'})
  await page.waitForSelector('.login-shell')
  const state = await page.evaluate(() => {
    const showcase = document.querySelector('.login-showcase').getBoundingClientRect()
    const card = document.querySelector('.login-card').getBoundingClientRect()
    return {
      stacked: card.top >= showcase.bottom - 1,
      showMainHidden: getComputedStyle(document.querySelector('.show-main')).display === 'none',
      overflow: document.documentElement.scrollWidth - window.innerWidth,
    }
  })
  assert.ok(state.stacked, 'brand header should sit above the card on mobile')
  assert.ok(state.showMainHidden, 'large brand mark should be hidden on mobile')
  assert.ok(state.overflow <= 1, `mobile horizontal overflow ${state.overflow}px`)
})

test('the user MCP/API tab is off by default and reveals tokens after opting in', async (t) => {
  const {page, calls} = await openPage()
  t.after(() => page.close())
  await page.goto(`${baseURL}/#/settings`, {waitUntil: 'domcontentloaded'})
  await page.waitForSelector('.admin-nav')
  await clickText(page, '.admin-nav-item', 'MCP / API')
  await page.waitForSelector('.setting-row .el-switch')
  assert.match(await page.$eval('.setting-row', el => el.innerText), /Enable MCP \/ API for this account/)
  assert.equal(await page.$eval('.setting-row .el-switch', el => el.classList.contains('is-checked')), false, 'switch must default to off')
  assert.equal(await page.$('.token-form'), null, 'token controls stay hidden until the switch is on')

  await page.click('.setting-row .el-switch')
  await page.waitForSelector('.token-form')
  const enableCall = calls.find(call => call.path === '/api/settings/api/enable')
  assert.ok(enableCall && enableCall.body.enabled === true, 'enable request missing or wrong')
  assert.match(await page.$eval('.endpoint-list', el => el.innerText), /\/mcp/)
  assert.match(await page.$eval('.endpoint-list', el => el.innerText), /\/api\/v1\/call/)

  await page.type('.token-form input[maxlength="64"]', 'laptop')
  await page.click('.scope-option')
  await clickText(page, '.token-form button', 'Create token')
  await page.waitForSelector('.token-reveal')
  assert.match(await page.$eval('.token-reveal code', el => el.innerText), /^imail_test_secret_value_once$/)
  const createCall = calls.find(call => call.path === '/api/settings/api/token/create')
  assert.equal(createCall.body.name, 'laptop')
  assert.deepEqual(createCall.body.scopes, ['account:read'])
  assert.match(await page.$eval('.token-list', el => el.innerText), /laptop/)
})

test('the MCP/API tab is hidden for users when the administrator turns it off', async (t) => {
  const {page} = await openPage({userInfo: {
    account: 'neo', name: 'Neo', domain: 'example.com', domains: ['example.com'], is_admin: false,
    quota: 0, quota_used: 0, api_available: false, api_enabled: false,
  }})
  t.after(() => page.close())
  await page.goto(`${baseURL}/#/settings`, {waitUntil: 'domcontentloaded'})
  await page.waitForSelector('.admin-nav')
  const labels = await page.$$eval('.admin-nav-item', els => els.map(el => el.innerText.trim()))
  assert.ok(!labels.some(label => label.includes('MCP / API')), `tab still visible: ${labels}`)
  assert.ok(labels.some(label => label.includes('Password')))
})

test('an administrator keeps a separate MCP/API switch even when hidden from users', async (t) => {
  const {page, calls} = await openPage({userInfo: {
    account: 'root', name: 'Root', domain: 'example.com', domains: ['example.com'], is_admin: true,
    quota: 0, quota_used: 0, api_available: false, api_enabled: false,
  }, adminEnabled: true})
  t.after(() => page.close())
  await page.goto(`${baseURL}/#/settings`, {waitUntil: 'domcontentloaded'})
  await page.waitForSelector('.admin-nav')
  const labels = await page.$$eval('.admin-nav-item', els => els.map(el => el.innerText.trim()))
  assert.equal(labels.filter(label => label.includes('MCP / API')).length, 1, `expected only the admin entry: ${labels}`)
  await clickText(page, '.admin-nav-item', 'MCP / API')
  await page.waitForSelector('.setting-row .el-switch')
  assert.match(await page.$eval('.setting-row', el => el.innerText), /Allow MCP \/ API access for users/)
  await Promise.all([
    page.waitForResponse(response => response.url().includes('/api/admin/api/save')),
    page.click('.setting-row .el-switch'),
  ])
  const call = calls.find(item => item.path === '/api/admin/api/save')
  assert.ok(call && call.body.enabled === false, `admin save call wrong: ${JSON.stringify(call)}`)
})
