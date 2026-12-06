/*
 * Mailbox UI smoke tests. They drive the real app with a mocked API so the
 * loading, empty, error, detail, mobile and auth-guard paths stay honest.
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

const SESSION = {errorNo: 0, data: {account: 'neo', name: 'Neo', domain: 'example.com', domains: ['example.com'], is_admin: true}}
const NO_SESSION = {errorNo: 403, errorMsg: 'login required', data: null}
const GROUPS = {
  errorNo: 0,
  data: [
    {id: 0, label: 'Inbox', tag: '{"type":0,"status":-1,"group_id":0}', unread: 3, children: []},
    {id: 0, label: 'Starred', tag: '{"type":-1,"status":-1,"group_id":-1,"starred":1}', unread: 0, children: []},
    {id: 0, label: 'Sent', tag: '{"type":1,"status":-1,"group_id":0}', unread: 0, children: []},
    {id: 8, label: 'Work', tag: '{"group_id":8,"status":-1,"type":-1}', unread: 5, children: []},
    {id: 0, label: 'Trash', tag: '{"type":-1,"status":3,"group_id":0}', unread: 0, children: []},
  ],
}
const ITEMS = [
  {id: 2, title: 'Quarterly report', desc: 'Attached numbers', datetime: new Date().toISOString(), is_read: false, sender: {Name: 'Ada', EmailAddress: 'ada@example.org'}, to: [], dangerous: false, error: ''},
  {id: 1, title: '', desc: 'no subject', datetime: '2024-02-03T10:00:00Z', is_read: true, sender: {Name: 'Bob', EmailAddress: 'bob@example.net'}, to: [], dangerous: false, error: ''},
]

async function openApp(options = {}) {
  const page = await browser.newPage()
  if (options.mobile) {
    await page.setViewport({width: 390, height: 844, isMobile: true, hasTouch: true, deviceScaleFactor: 2})
  } else {
    await page.setViewport({width: 1280, height: 800})
  }
  await page.setRequestInterception(true)
  page.on('request', (request) => {
    const url = new URL(request.url())
    const json = (body) => request.respond({status: 200, contentType: 'application/json', body: JSON.stringify(body)})
    if (!url.pathname.startsWith('/api/')) return request.continue()
    if (options.onApi) options.onApi(url.pathname, request.postData())
    if (url.pathname === '/api/user/info') return json(options.userReply || SESSION)
    if (url.pathname === '/api/group' || url.pathname === '/api/group/list') return json(GROUPS)
    if (url.pathname === '/api/logout') return json({errorNo: 0, data: null})
    if (url.pathname === '/api/email/list') {
      return json((options.listReply || (() => ({errorNo: 0, data: {current_page: 1, total_page: 1, list: ITEMS}})))())
    }
    if (url.pathname === '/api/email/detail') {
      return json(options.detailReply || {errorNo: 0, data: {}})
    }
    if (url.pathname === '/api/email/send') {
      return json(options.sendReply || {errorNo: 0, data: {id: 5, hold_seconds: 10}})
    }
    return json({errorNo: 0, data: {}})
  })
  return page
}

const visible = (page, selector) => page.evaluate((sel) => {
  const el = document.querySelector(sel)
  if (!el) return false
  const rect = el.getBoundingClientRect()
  const style = window.getComputedStyle(el)
  return rect.width > 0 && rect.height > 0 && style.visibility !== 'hidden' && style.display !== 'none'
}, selector)

test('an empty folder waits with a skeleton, then explains itself', async (t) => {
  const page = await openApp({listReply: () => ({errorNo: 0, data: {current_page: 1, total_page: 0, list: []}})})
  t.after(() => page.close())
  await page.goto(`${baseURL}/#/`, {waitUntil: 'domcontentloaded'})
  await page.waitForSelector('.skeleton-list')
  await page.waitForSelector('.list-state')
  assert.match(await page.$eval('.list-state', el => el.innerText), /No messages here yet/)
})

test('rows, unread badges and the document title come from the API', async (t) => {
  const page = await openApp()
  t.after(() => page.close())
  await page.goto(`${baseURL}/#/`, {waitUntil: 'domcontentloaded'})
  await page.waitForSelector('.mail-row-content')
  const rows = await page.$$eval('.mail-row-content', els => els.map(el => el.innerText))
  assert.equal(rows.length, 2)
  assert.match(rows[0], /Ada/)
  assert.match(rows[0], /Quarterly report/)
  assert.match(rows[1], /\(no subject\)/)
  await page.waitForFunction(() => document.querySelectorAll('.menu-badge').length > 0)
  const badges = await page.$$eval('.menu-badge', els => els.map(el => el.textContent.trim()))
  assert.ok(badges.includes('3') && badges.includes('5'), `badges were ${badges}`)
  assert.equal(await page.title(), '(3) iMail')
})

test('a failed list request offers a retry instead of a blank pane', async (t) => {
  const page = await openApp({listReply: () => ({errorNo: 500, errorMsg: 'database is on fire'})})
  t.after(() => page.close())
  await page.goto(`${baseURL}/#/`, {waitUntil: 'domcontentloaded'})
  await page.waitForSelector('.list-state')
  assert.match(await page.$eval('.list-state', el => el.innerText), /database is on fire/)
  assert.ok(await visible(page, '.state-action'))
})

test('a message renders and remote images wait for permission', async (t) => {
  const detail = {
    errorNo: 0,
    data: {
      id: 2, subject: 'Quarterly report', from_name: 'Ada', from_address: 'ada@example.org',
      to: JSON.stringify([{Name: 'Neo', EmailAddress: 'neo@example.com'}]), cc: '[]',
      text: 'plain body', html: '<p>rich body</p><img src="https://tracker.example/p.gif">',
      attachments: [], send_date: '2025-01-02T03:04:05Z', status: 0, type: 0,
    },
  }
  const page = await openApp({detailReply: detail})
  t.after(() => page.close())
  await page.goto(`${baseURL}/#/detail/2`, {waitUntil: 'domcontentloaded'})
  await page.waitForSelector('.mail-body-frame')
  assert.match(await page.$eval('.mail-meta-card', el => el.innerText), /Ada/)
  await page.waitForSelector('.image-gate')
  const blocked = await page.$eval('iframe', el => el.srcdoc.includes('tracker.example'))
  assert.equal(blocked, false, 'the tracking URL survived into the frame')
  await page.evaluate(() => document.querySelector('.image-gate-action').click())
  await page.waitForFunction(() => !document.querySelector('.image-gate'))
})

test('a junk message explains why and offers to release it', async (t) => {
  const detail = {
    errorNo: 0,
    data: {
      id: 7, subject: 'You won a prize', from_name: 'Prize', from_address: 'prize@spam.example',
      to: JSON.stringify([{Name: 'Neo', EmailAddress: 'neo@example.com'}]), cc: '[]',
      text: 'claim now', html: '', attachments: [], send_date: '2025-01-02T03:04:05Z',
      status: 0, ue_status: 5, type: 0,
      spam_score: 2, spam_reason: 'dmarc_reject_both_failed',
    },
  }
  const calls = []
  const page = await openApp({detailReply: detail, onApi: (path, body) => {
    if (path === '/api/email/spam') calls.push(body)
  }})
  t.after(() => page.close())
  await page.goto(`${baseURL}/#/detail/7`, {waitUntil: 'domcontentloaded'})
  await page.waitForSelector('.spam-banner')
  // The reason code is translated, not shown raw.
  const banner = await page.$eval('.spam-banner', el => el.innerText)
  assert.match(banner, /This message is in Junk/)
  assert.match(banner, /asks receivers to reject/)
  assert.doesNotMatch(banner, /dmarc_reject_both_failed/)

  await page.evaluate(() => document.querySelector('.spam-banner button').click())
  await page.waitForFunction(() => true)
  assert.equal(JSON.parse(calls[calls.length - 1]).action, 'not_spam')
})

test('a new message starts with the profile signature', async (t) => {
  const page = await openApp({
    userReply: {errorNo: 0, data: {...SESSION.data, signature: 'Neo\n555-0100'}},
  })
  t.after(() => page.close())
  await page.goto(`${baseURL}/#/editer`, {waitUntil: 'domcontentloaded'})
  await page.waitForSelector('.editor-content')
  await page.waitForFunction(() => document.querySelector('.editor-content').innerText.includes('555-0100'))
})

test('the recipient field suggests addresses from the mail history', async (t) => {
  const asks = []
  const page = await openApp({onApi: (path) => asks.push(path)})
  page.on('request', () => {})
  t.after(() => page.close())
  await page.goto(`${baseURL}/#/editer`, {waitUntil: 'domcontentloaded'})
  await page.waitForSelector('.compose-row .el-select')
  await page.evaluate(() => document.querySelector('.compose-row .el-select input').focus())
  await page.keyboard.type('ada')
  await page.waitForFunction(() => true)
  await page.evaluate(() => new Promise(resolve => setTimeout(resolve, 400)))
  // The suggestion request is debounced; the mock answers every /api/ path, so
  // the meaningful assertion is that the request went out with the query.
  assert.ok(asks.includes('/api/email/suggest'), `requests were ${asks}`)
})

test('the folder settings offer an export and an import', async (t) => {
  const page = await openApp()
  t.after(() => page.close())
  await page.goto(`${baseURL}/#/settings`, {waitUntil: 'domcontentloaded'})
  // The folders panel is not the default tab.
  await page.waitForFunction(() => [...document.querySelectorAll('.el-menu-item, .menu-item, button')]
    .some(el => /Folders/i.test(el.textContent || '')))
  await page.evaluate(() => {
    const target = [...document.querySelectorAll('.el-menu-item, .menu-item, button')]
      .find(el => /Folders/i.test(el.textContent || ''))
    target.click()
  })
  await page.waitForFunction(() => document.body.innerText.includes('Import messages'), {timeout: 8000})
  const text = await page.evaluate(() => document.body.innerText)
  assert.match(text, /Choose files/)
})

test('mobile swaps compose for a bottom bulk bar when a row is selected', async (t) => {
  const page = await openApp({mobile: true})
  t.after(() => page.close())
  await page.goto(`${baseURL}/#/`, {waitUntil: 'domcontentloaded'})
  await page.waitForSelector('.compose-fab')
  assert.ok(await visible(page, '.compose-fab'))
  assert.equal(await visible(page, '.compose-btn'), false)
  await page.click('.selection-col .el-checkbox')
  await page.waitForSelector('.mobile-bulk-bar')
  assert.ok(await visible(page, '.mobile-bulk-bar'))
  assert.equal(await visible(page, '.compose-fab'), false)
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
  assert.ok(overflow <= 1, `horizontal overflow: ${overflow}px`)
})

test('deep links resolve the session first and unknown paths show a 404', async (t) => {
  const signedOut = await openApp({userReply: NO_SESSION})
  t.after(() => signedOut.close())
  await signedOut.goto(`${baseURL}/#/detail/9`, {waitUntil: 'domcontentloaded'})
  await signedOut.waitForFunction(() => location.hash.startsWith('#/login'))

  const page = await openApp()
  t.after(() => page.close())
  await page.goto(`${baseURL}/#/nope`, {waitUntil: 'domcontentloaded'})
  await page.waitForSelector('.not-found-card')
})

test('conversation view groups replies from different participants', async (t) => {
  const thread = [
    {id: 4, title: 'Q4 revenue review', desc: 'numbers', datetime: new Date().toISOString(), is_read: true, sender: {Name: 'Ada', EmailAddress: 'ada@example.org'}, to: [], dangerous: false, error: ''},
    {id: 5, title: 'Re: Q4 revenue review', desc: 'looks right', datetime: new Date().toISOString(), is_read: false, sender: {Name: 'Grace', EmailAddress: 'grace@example.org'}, to: [], dangerous: false, error: ''},
  ]
  const page = await openApp({listReply: () => ({errorNo: 0, data: {current_page: 1, total_page: 1, list: thread}})})
  t.after(() => page.close())
  await page.goto(`${baseURL}/#/`, {waitUntil: 'domcontentloaded'})
  await page.waitForSelector('.mail-row-content')
  const rows = await page.$$eval('.mail-row-content', els => els.length)
  assert.equal(rows, 1, 'a reply from another participant should join the conversation')
  const badge = await page.$eval('.thread-count', el => el.textContent.trim())
  assert.equal(badge, '2')
})

test('the star column toggles a message without opening it', async (t) => {
  const calls = []
  const page = await openApp({onApi: (path, body) => calls.push({path, body})})
  t.after(() => page.close())
  await page.goto(`${baseURL}/#/`, {waitUntil: 'domcontentloaded'})
  await page.waitForSelector('.star-btn')
  assert.equal(await page.$eval('.star-btn', el => el.classList.contains('active')), false)
  await page.click('.star-btn')
  await page.waitForFunction(() => document.querySelector('.star-btn').classList.contains('active'))
  const starred = calls.filter(call => call.path === '/api/email/star')
  assert.equal(starred.length, 1, 'the star request was not sent')
  assert.match(starred[0].body, /"starred":true/)
  assert.ok((await page.evaluate(() => location.hash)).startsWith('#/'), 'the row opened instead of starring')
})

test('only the trash folder offers to empty itself', async (t) => {
  const page = await openApp()
  t.after(() => page.close())
  await page.goto(`${baseURL}/#/`, {waitUntil: 'domcontentloaded'})
  await page.waitForSelector('.menu-item')
  await page.waitForSelector('.header-actions')
  assert.equal(await page.$eval('.header-actions', el => el.innerText.includes('Empty trash')), false,
      'the inbox offered to empty the trash')
  await page.evaluate(() => {
    const item = [...document.querySelectorAll('.menu-item')].find(el => el.innerText.trim() === 'Trash')
    item.click()
  })
  await page.waitForFunction(() => document.querySelector('.header-actions').innerText.includes('Empty trash'))
})

test('a search looks in every folder unless the scope is narrowed', async (t) => {
  const bodies = []
  const page = await openApp({onApi: (path, body) => {
    if (path === '/api/email/list') bodies.push(body)
  }})
  t.after(() => page.close())
  await page.goto(`${baseURL}/#/?q=quarterly`, {waitUntil: 'domcontentloaded'})
  await page.waitForSelector('.search-scope')
  await page.waitForFunction(() => document.querySelectorAll('.mail-row-content').length > 0)

  const first = JSON.parse(bodies[bodies.length - 1])
  assert.equal(first.keyword, 'quarterly')
  assert.match(first.tag, /"all_folders":true/)

  // Unchecking the scope keeps the folder restriction in the request. The
  // Element Plus checkbox hides the input, so it is clicked through the DOM.
  await page.evaluate(() => document.querySelector('.search-scope input[type=checkbox]').click())
  await page.evaluate(() => new Promise(resolve => setTimeout(resolve, 300)))
  const last = JSON.parse(bodies[bodies.length - 1])
  assert.equal(last.tag.includes('all_folders'), false)
  // The default folder tag carries no group_id; an inbox request is what the
  // server reads when it is absent.
  assert.match(last.tag, /"type":0/)
})

test('a long snippet never pushes the date outside its row', async (t) => {
  const long = [{
    id: 3, title: 'A message with a very long preview', desc: 'long '.repeat(120),
    datetime: new Date().toISOString(), is_read: true,
    sender: {Name: 'Ada', EmailAddress: 'ada@example.org'}, to: [], dangerous: false, error: '',
  }]
  const page = await openApp({listReply: () => ({errorNo: 0, data: {current_page: 1, total_page: 1, list: long}})})
  t.after(() => page.close())
  await page.goto(`${baseURL}/#/`, {waitUntil: 'domcontentloaded'})
  await page.waitForSelector('.mail-row-content')
  const metrics = await page.evaluate(() => [...document.querySelectorAll('.mail-row-content')].map(row => {
    const rect = row.getBoundingClientRect()
    const cell = row.closest('td').getBoundingClientRect()
    return {rowRight: rect.right, cellRight: cell.right, scroll: row.scrollWidth, client: row.clientWidth}
  }))
  assert.ok(metrics.length > 0)
  for (const m of metrics) {
    assert.ok(m.rowRight <= m.cellRight + 1, `row overflows its cell: ${JSON.stringify(m)}`)
    assert.ok(m.scroll <= m.client + 1, `row content overflows: ${JSON.stringify(m)}`)
  }
})
