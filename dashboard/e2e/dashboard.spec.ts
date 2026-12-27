import { expect, test } from '@playwright/test'

test('总览独立显示活动连接数，区分零值、缺采与不完整采样', async ({ page }, info) => {
  const login = await page.request.post('/api/dashboard/login', {
    data: { username: 'demo', password: 'demo' },
  })
  expect(login.ok()).toBe(true)
  const chart = page.locator('.activity-chart')
  await page.goto('./')
  await expect(chart.getByRole('heading', { name: '全局活动连接数' })).toBeVisible()
  await expect(chart.getByLabel('全局活动连接数趋势')).toBeVisible()
  await expect(chart.locator('.subtle')).toHaveText('1 分钟内最高值')
  await expect(page.getByText(/^当前全局活跃 /)).toBeVisible()
  await page.getByRole('button', { name: '实时', exact: true }).click()
  await expect(chart.locator('.subtle')).toHaveText('5 秒采样')
  if (info.project.name === 'mobile') {
    const slot = chart.locator('.hit').nth(20)
    await slot.tap()
    const time = await chart.locator('.tip strong').innerText()
    await expect(slot).not.toBeFocused({ timeout: 10000 }) // 自动刷新后，所选采样点向左移动。
    await expect(chart.locator('.tip strong')).toHaveText(time)
  }
  await page.route('**/api/dashboard/traffic?*', async (route) => {
    const response = await route.fetch()
    const traffic = await response.json()
    for (const [i, p] of traffic.ActiveTrend.entries()) {
      p.Active = i === 6 ? 260 : 0
      p.Samples = traffic.Step > 60 || i === 5 ? 0 : i === 6 ? 2 : (p.Until - p.At) / 5
    }
    await route.fulfill({ response, json: traffic })
  })
  await page.getByRole('button', { name: '1 小时', exact: true }).click()
  await expect(chart.locator('.graph g')).toHaveCount(2)
  const hits = chart.locator('.hit')
  await expect(hits.nth(4)).toHaveAttribute('aria-label', /活动连接数 0$/)
  await expect(hits.nth(5)).toHaveAttribute('aria-label', /缺少采样$/)
  await expect(hits.nth(6)).toHaveAttribute('aria-label', /活动连接数 260 采样不完整$/)
  if (info.project.name === 'mobile') await hits.nth(6).tap()
  else await hits.nth(6).hover()
  await expect(chart.locator('.tip')).toContainText('260')
  await expect(chart.locator('.tip')).toContainText('采样不完整')
  if (process.env.HS_SCREENSHOTS)
    await chart.screenshot({ path: process.env.HS_SCREENSHOTS + '/' + info.project.name + '-active.png' })
  const select = (i: number) => (info.project.name === 'mobile' ? hits.nth(i).tap() : hits.nth(i).focus())
  await select(5)
  await expect(chart.locator('.tip')).toContainText('缺少采样')
  await select(4)
  await expect(chart.locator('.tip span')).toHaveText('0')
  await page.getByRole('button', { name: '90 天' }).click()
  await expect(chart).toContainText('此时段缺少活动连接采样')
  await page.goto('./#status')
  await expect(page.getByText('6 / 6 正常')).toBeVisible()
  await expect(page.getByRole('heading', { name: '全局活动连接数' })).toBeVisible()
  await page.request.post('/api/dashboard/logout')
})

test('区分缺采、零流量和等待同步，查看采集异常记录', async ({ page }) => {
  const login = await page.request.post('/api/dashboard/login', {
    data: { username: 'demo', password: 'demo' },
  })
  expect(login.ok()).toBe(true)
  const hour = Math.floor(Date.now() / 3600000) * 3600
  await page.route('**/api/dashboard/traffic?*', async (route) => {
    const response = await route.fetch()
    const traffic = await response.json()
    const valid = traffic.Trend[1]
    for (const [i, samples] of [0, (valid.Until - valid.At) / 5].entries()) {
      Object.assign(traffic.Trend[i], { Samples: samples, Down: 0, Up: 0 })
    }
    await route.fulfill({ response, json: traffic })
  })
  await page.route('**/api/dashboard/history', async (route) => {
    const response = await route.fetch()
    const history = await response.json()
    history.Hourly = [{ At: hour - 7200, Hours: 1, Down: 0, Up: 0, Connections: 0 }]
    await route.fulfill({ response, json: history })
  })
  await page.route('**/api/dashboard/calendar?*', async (route) => {
    const response = await route.fetch()
    const calendar = await response.json()
    Object.assign(calendar.Days.at(-1), { Pending: true, Samples: 4, Expected: 5 })
    await route.fulfill({ response, json: calendar })
  })
  await page.route('**/api/dashboard/incidents', (route) => {
    const event = {
      Kind: 'out',
      Started: hour - 30,
      LastFailure: hour - 25,
      Failures: 2,
      Message: '请求超时',
    }
    return route.fulfill({
      json: [
        { ...event, Recovered: 0 },
        { ...event, Kind: 'dns', Recovered: hour },
      ],
    })
  })
  await page.goto('./')
  await expect(page.locator('.hit').first()).toHaveAttribute('aria-label', /缺少采样$/)
  await expect(page.locator('.hit').nth(1)).toHaveAttribute('aria-label', /下载 0 B 上传 0 B$/)
  await page.goto('./#history')
  await page.getByRole('button', { name: '每小时', exact: true }).click()
  const rows = page.locator('tbody tr')
  await expect(rows.first()).toContainText('等待同步')
  await expect(rows.nth(1)).toContainText('缺失')
  await expect(rows.nth(2)).toContainText('0 B')
  await page.goto('./#analysis')
  await page.getByRole('button', { name: '流量日历' }).click()
  await expect(page.locator('.day-summary')).toContainText('当前小时等待同步')
  await expect(page.locator('.week-grid button').last()).not.toHaveClass(/missing|partial/)
  await page.route('**/api/dashboard/status', async (route) => {
    const response = await route.fetch()
    const status = await response.json()
    status.jobs.find((job: { Kind: string }) => job.Kind === 'flows').Truncated = true
    await route.fulfill({ response, json: status })
  })
  await page.goto('./#status')
  await expect(page.getByText('5 / 6 正常')).toBeVisible()
  await expect(page.locator('.job').first()).toContainText('结果截断')
  await expect(page.locator('.connection')).toContainText('采集异常')
  await expect(page.getByRole('heading', { name: '采集异常记录' })).toBeVisible()
  await expect(rows.first()).toContainText('尚未恢复')
  await expect(rows.nth(1)).toContainText('请求超时')
  await expect(rows.nth(1).locator('td').last()).toHaveText(/^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d$/)
  await page.request.post('/api/dashboard/logout')
})

// Only target the dedicated Compose simulation on localhost.
test('登录后定位峰值、设备和目标，退出后拒绝查询', async ({ page, request }, info) => {
  const errors: string[] = []
  page.on('pageerror', (e) => errors.push(e.message))
  expect((await request.get('/api/dashboard/traffic')).status()).toBe(401)
  await page.goto('./')
  await page.getByLabel('管理员账号').fill('demo')
  await page.getByLabel('密码').fill('demo')
  await page.getByRole('button', { name: '登录', exact: true }).click()
  await expect(page.getByText('下载流量', { exact: true })).toBeVisible()
  const shot = async (name: string) => {
    if (process.env.HS_SCREENSHOTS)
      await page.screenshot({
        path: process.env.HS_SCREENSHOTS + '/' + info.project.name + '-' + name + '.png',
        fullPage: true,
        animations: 'disabled',
      })
  }
  const fits = async () =>
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
  await page.mouse.move(2, 2)
  await shot('home')
  await fits()
  await page.getByText(/^下载峰值/).click()
  await expect(page.getByText('5 秒 / 点')).toBeVisible()
  await page.getByLabel('主域名聚合').uncheck()
  await expect(page.getByText('已固定', { exact: false })).toBeVisible()
  await page.locator('.rank').filter({ hasText: 'Final' }).click()
  await expect(page.getByText('Final · 下载')).toBeVisible()
  await page.getByText(/^下载峰值/).click()
  await expect(page.getByText('当前为最小统计区间')).toBeVisible()
  await page.locator('.rank').filter({ hasText: '192.0.2.23' }).click()
  await expect(page.locator('.chip')).toHaveCount(2)
  await expect(page.getByRole('button', { name: '移除设备 192.0.2.23' })).toHaveText('设备 · 192.0.2.23')
  await expect(page.locator('.rank').filter({ hasText: 'cdn.example.org' })).toBeVisible()
  await expect(page.locator('.rank').filter({ hasText: 'static.example.com' })).toHaveCount(0)
  await page.locator('.rank').filter({ hasText: 'cdn.example.org' }).click()
  await expect(page.locator('.chip')).toHaveCount(3)
  await expect(page.locator('.rank').filter({ hasText: '192.0.2.23' })).toBeVisible()
  await fits()
  await shot('detail')
  await page.getByRole('button', { name: '按上传' }).click()
  await page.getByText('清除筛选').click()
  await page.getByText('1 小时', { exact: true }).click()
  const open = async () => {
    if (info.project.name === 'mobile') await page.getByRole('button', { name: '打开菜单' }).click()
  }
  // In a long-running demo the next hourly sync fills the mock's moving gap.
  // Omit one hour only in this browser so the missing-data check is repeatable.
  await page.route('**/api/dashboard/history', async (route) => {
    const response = await route.fetch()
    const history = await response.json()
    history.Hourly.splice(5, 1)
    await route.fulfill({ response, json: history })
  })
  for (const [tab, title] of [
    ['分流规则', '规则流量'],
    ['DNS 统计', '缓存命中率'],
    ['用量与归档', '全局用量'],
    ['采集状态', '采集任务'],
  ]) {
    await open()
    await page.getByRole('link', { name: tab }).click()
    await expect(page.getByText(title, { exact: true })).toBeVisible()
    await fits()
    if (tab === '用量与归档') {
      await page.getByText('每小时', { exact: true }).click()
      await expect(page.getByText('缺失', { exact: true }).first()).toBeVisible()
    }
  }
  await open()
  await page.getByText('深色模式').click()
  await page.getByRole('link', { name: '总览' }).click()
  await expect(page.getByText('下载流量', { exact: true })).toBeVisible()
  await page.mouse.move(2, 2)
  await shot('dark')
  await page.getByRole('button', { name: '自定义时段' }).click()
  await page.getByRole('button', { name: '应用时段' }).click()
  await expect(page.getByText('已固定', { exact: false })).toBeVisible()
  await page.getByRole('button', { name: '90 天' }).click()
  await expect(page.getByText('12 小时 / 点')).toBeVisible()
  await page.getByRole('button', { name: '实时', exact: true }).click()
  await expect(page.getByText('5 秒 / 点')).toBeVisible()
  await open()
  await page.getByRole('button', { name: '退出登录' }).click()
  await expect(page.getByLabel('管理员账号')).toBeVisible()
  expect((await page.request.get('/api/dashboard/traffic')).status()).toBe(401)
  expect(errors).toEqual([])
})

test('排行可复制域名和 IP，IP 显示本地信息，可以筛选但不能展开', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: 'http://127.0.0.1:13070' })
  await page.request.post('/api/dashboard/login', { data: { username: 'demo', password: 'demo' } })
  const ip = '198.51.100.17'
  const label = '中国–浙江–杭州–西湖区 · 阿里巴巴anycast公共DNS'
  // Keep this test independent of the initial GitHub download.
  await page.route('**/api/dashboard/traffic?*', async (route) => {
    const response = await route.fetch()
    const r = await response.json()
    r.TargetInfo[ip] = label
    if (!new URL(route.request().url()).searchParams.has('target')) {
      r.TargetInfo['203.0.113.2'] = '美国-加利福尼亚州-山景城 · 示例公司'
      r.Targets.push({ Name: '203.0.113.2', Down: 11, Up: 2 })
      r.Targets.push({ Name: '2001:db8::5', Down: 10, Up: 1 })
      r.TargetInfo['146.75.44.158'] = '瑞典 · Fastly, Inc.\n纯真 IP：瑞典\nDB-IP：US,California,Los Angeles\nIPtoASN：AS54113,FASTLY - Fastly, Inc.'
      r.Targets.push({ Name: '146.75.44.158', Down: 9, Up: 1 })
      r.TargetInfo['162.159.140.229'] = '美国 · CloudFlare节点\n纯真 IP：美国 · CloudFlare节点\nDB-IP：US,California\nIPtoASN：AS13335,CLOUDFLARENET - Cloudflare, Inc.'
      r.Targets.push({ Name: '162.159.140.229', Down: 8, Up: 1 })
      r.TargetInfo['14.102.231.207'] = '新加坡 · Edgevana\n纯真 IP：新加坡 · Edgevana\nDB-IP：SG,Singapore\nIPtoASN：AS215724,EDGEVANA-AS-RP Edgevana, Inc.'
      r.Targets.push({ Name: '14.102.231.207', Down: 7, Up: 1 })
      r.TargetInfo['2001:db8::5'] = 'SG,,Singapore · Example, Inc.\n纯真 IP：暂无记录\nDB-IP：SG,,Singapore\nIPtoASN：AS123,Example, Inc.'
    }
    await route.fulfill({ response, json: r })
  })
  await page.goto('./#analysis')
  const button = (name: string) => page.getByRole('button', { name, exact: true })
  const rank = page.locator('.rank-target .rank').filter({ hasText: ip })
  await expect(rank.locator('.ip-info')).toHaveText('杭州 · 阿里巴巴')
  await expect(button('查看 203.0.113.2 的 IP 信息')).toHaveText('美国 · 示例公司')
  const fastly = button('查看 146.75.44.158 的 IP 信息')
  await expect(fastly).toHaveText('瑞典 · Fastly, Inc.')
  await expect(fastly).toHaveAttribute('title', '瑞典 · Fastly, Inc.')
  await expect(button('查看 162.159.140.229 的 IP 信息')).toHaveText('美国 · CloudFlare节点')
  await fastly.click()
  const fastlyDetail = page.getByRole('dialog', { name: 'IP 信息' })
  const fields = (source: string) => fastlyDetail.getByRole('region', { name: source }).locator('.ip-fields > div')
  await expect(fastlyDetail.getByRole('heading')).toHaveText(['纯真 IP', 'DB-IP', 'IPtoASN'])
  await expect(fastlyDetail.getByText('瑞典 · Fastly, Inc.', { exact: true })).toHaveCount(0)
  await expect(fields('纯真 IP')).toHaveText(['地区瑞典'])
  await expect(fields('DB-IP')).toHaveText(['国家/地区代码US', '州/省California', '城市Los Angeles'])
  await expect(fields('IPtoASN')).toHaveText(['ASNAS54113', '路由名称FASTLY', '机构Fastly, Inc.'])
  await expect(fastlyDetail).toBeInViewport({ ratio: 0.99 })
  await button('关闭 IP 信息').click()
  const viewport = page.viewportSize()
  if (viewport && test.info().project.name === 'desktop') {
    await page.setViewportSize({ width: 1366, height: 480 })
    await fastly.evaluate((el) => el.scrollIntoView({ block: 'center' }))
    await fastly.click()
    await expect(fastlyDetail).toBeInViewport({ ratio: 0.99 })
    await expect(fastlyDetail.getByText('Fastly, Inc.', { exact: true })).toBeInViewport({ ratio: 1 })
    await button('关闭 IP 信息').click()
    await page.setViewportSize(viewport)
  }
  const edgevana = button('查看 14.102.231.207 的 IP 信息')
  await expect(edgevana).toHaveText('新加坡 · Edgevana')
  await edgevana.click()
  await expect(fastlyDetail.getByText('新加坡 · Edgevana', { exact: true })).toHaveCount(0)
  await expect(fields('纯真 IP')).toHaveText(['地区新加坡', '机构Edgevana'])
  await expect(fields('DB-IP')).toHaveText(['国家/地区代码SG', '州/省Singapore'])
  await expect(fields('IPtoASN')).toHaveText(['ASNAS215724', '路由名称EDGEVANA-AS-RP', '机构Edgevana, Inc.'])
  await expect(fastlyDetail).toBeInViewport({ ratio: 0.99 })
  if (process.env.HS_SCREENSHOTS)
    await fastlyDetail.screenshot({ path: process.env.HS_SCREENSHOTS + '/' + test.info().project.name + '-ip-detail.png' })
  await button('关闭 IP 信息').click()
  await button('查看 2001:db8::5 的 IP 信息').click()
  await expect(fastlyDetail.getByRole('region', { name: '纯真 IP' })).toContainText('暂无记录')
  await expect(fields('DB-IP')).toHaveText(['国家/地区代码SG', '城市Singapore'])
  await expect(fields('IPtoASN')).toHaveText(['ASNAS123', '机构Example, Inc.'])
  await button('关闭 IP 信息').click()
  expect(await rank.locator('.ip-info span').evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true)
  const domain = page.locator('.rank-target .rank[title="example.org"]')
  expect(await rank.evaluate((el) => el.clientHeight)).toBe(await domain.evaluate((el) => el.clientHeight))
  const copyOffsets = await page.locator('.rank-target .copy-target').evaluateAll((buttons) =>
    buttons.map((button) => Math.round(button.getBoundingClientRect().left)),
  )
  expect(new Set(copyOffsets).size).toBe(1)
  await expect(rank.locator('.row-main > button').last()).toHaveClass(/copy-target/)
  for (const name of ['example.org', ip, '2001:db8::5']) {
    await button('复制 ' + name).click()
    await expect(button('已复制 ' + name)).toBeVisible()
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(name)
  }
  await expect(page.locator('.chip')).toHaveCount(0)
  await rank.locator('.ip-info').click()
  const detail = page.getByRole('dialog', { name: 'IP 信息' })
  await expect(detail.getByRole('region', { name: '纯真 IP' }).locator('.ip-fields > div')).toHaveText(['地区中国–浙江–杭州–西湖区', '机构阿里巴巴anycast公共DNS'])
  await expect(detail).toBeInViewport({ ratio: 0.99 })
  await expect(page.locator('.chip')).toHaveCount(0)
  await page.keyboard.press('Escape')
  await expect(detail).toHaveCount(0)
  await expect(page.locator('.rank-target')).toContainText('2001:db8::5')
  await expect(button('展开 ' + ip)).toHaveCount(0)
  await expect(button('展开 2001:db8::5')).toHaveCount(0)
  await expect(button('展开 example.org')).toBeVisible()
  await rank.locator('.rank-pick').click()
  await expect(button('移除原始目标 ' + ip)).toBeVisible()
  await expect(page.locator('.rank-target .rank')).toHaveCount(1)
  await button('站点明细').click()
  await expect(page.locator('.site-name .ip-info')).toHaveText('杭州 · 阿里巴巴')
  await page.locator('.site-name .ip-info').click()
  await expect(detail.getByRole('region', { name: '纯真 IP' }).locator('.ip-fields > div')).toHaveText(['地区中国–浙江–杭州–西湖区', '机构阿里巴巴anycast公共DNS'])
  await button('关闭 IP 信息').click()
  await expect(button('展开 ' + ip)).toHaveCount(0)
  await page.locator('.inspect-site').click()
  await expect(page.locator('.device-scope .ip-info')).toHaveText('杭州 · 阿里巴巴')
  await expect(page.locator('.rank-device .rank')).toHaveCount(1)
  await page.unrouteAll({ behavior: 'wait' })
  await page.request.post('/api/dashboard/logout')
})

test('剪贴板受限时尝试复制原文，失败时保留选区且不弹窗', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: 'http://127.0.0.1:13070' })
  await page.request.post('/api/dashboard/login', { data: { username: 'demo', password: 'demo' } })
  await page.goto('./#analysis')
  const button = (name: string) => page.getByRole('button', { name, exact: true })
  const ip = '198.51.100.17'
  await page.evaluate(() => {
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: undefined })
  })
  await button('复制 ' + ip).click()
  await expect(button('已复制 ' + ip)).toBeVisible()
  expect(await page.evaluate(() => {
    Reflect.deleteProperty(navigator, 'clipboard')
    return navigator.clipboard.readText()
  })).toBe(ip)
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(page.locator('.chip')).toHaveCount(0)

  await button('站点明细').click()
  await page.evaluate(() => {
    navigator.clipboard.writeText = async () => { throw new DOMException('Denied', 'NotAllowedError') }
    document.execCommand = () => false
  })
  await button('复制 example.org').click()
  await expect(button('复制失败 example.org')).toBeVisible()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  expect(await page.evaluate(() => window.getSelection()?.toString())).toBe('example.org')
  await page.request.post('/api/dashboard/logout')
})

test('点击主域名时保留排行和滚动位置，查询失败后可以原地重试', async ({ page }, info) => {
  if (info.project.name === 'desktop') await page.setViewportSize({ width: 1280, height: 760 })
  await page.request.post('/api/dashboard/login', { data: { username: 'demo', password: 'demo' } })
  await page.goto('./#analysis')
  const rank = page.locator('.rank-target .rank').filter({ hasText: 'example.org' })
  await rank.scrollIntoViewIfNeeded()
  const card = await page.locator('.rank-target').elementHandle()
  const gate = Promise.withResolvers<void>()
  await page.route('**/api/dashboard/traffic?*', async (route) => {
    if (new URL(route.request().url()).searchParams.get('domain') !== 'example.org')
      return route.continue()
    await gate.promise
    await route.fulfill({ status: 503, json: { error: '稍后再试' } })
  })
  try {
    await rank.click()
    await expect(page.locator('.content')).toHaveAttribute('aria-busy', 'true')
    await expect(page.getByText('正在读取数据…')).toHaveCount(0)
    await expect(rank).toBeInViewport()
    expect(await page.evaluate(() => window.scrollY)).toBeGreaterThan(0)
  } finally {
    gate.resolve()
  }
  await expect(page.getByRole('alert')).toContainText('仍显示上次结果')
  await expect(rank).toBeInViewport()
  await page.unrouteAll({ behavior: 'wait' })
  await page.getByRole('button', { name: '重试' }).click()
  await expect(rank).toHaveClass(/selected/)
  await expect(rank).toBeInViewport()
  expect(await card.evaluate((node) => node.isConnected)).toBe(true)
  await page.request.post('/api/dashboard/logout')
})

test('组合条件联动域名、流向和日历，返回后保留条件', async ({ page }, info) => {
  const errors: string[] = []
  page.on('pageerror', (e) => errors.push(e.message))
  await page.goto('./')
  const button = (name: string) => page.getByRole('button', { name, exact: true })
  const shot = async (name: string) => {
    await expect
      .poll(() => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth))
      .toBe(true)
    if (process.env.HS_SCREENSHOTS) {
      await page.screenshot({
        path: process.env.HS_SCREENSHOTS + '/' + info.project.name + '-' + name + '.png',
        fullPage: true,
        animations: 'disabled',
      })
    }
  }
  await page.getByLabel('管理员账号').fill('demo')
  await page.getByLabel('密码').fill('demo')
  await button('登录').click()
  await button('流量分析').click()
  await expect(page.locator('.analysis-tabs button').first()).toHaveAccessibleName('趋势与排行')
  await expect(button('趋势与排行')).toHaveAttribute('aria-pressed', 'true')
  await page.getByLabel('主域名聚合').check()
  await button('展开 example.org').click()
  await expect(page.locator('.rank').filter({ hasText: 'cdn.example.org' })).toBeVisible()
  await expect(page.locator('.rank').filter({ hasText: 'files.example.org' })).toBeVisible()
  await expect(page.locator('.rank').filter({ hasText: 'example.com' })).toHaveCount(0)
  await button('example.org · 返回主域名').click()
  await page.locator('.rank-target .rank[title="example.org"]').click()
  await button('出站').click()
  const dialog = page.getByRole('dialog')
  await dialog.locator('.choice').filter({ hasText: 'Direct' }).getByText('排除').click()
  await button('应用筛选').click()
  await button('设备').click()
  for (const mac of ['0b:17', '0b:12']) {
    await dialog.locator('.choice').filter({ hasText: mac }).getByText('包含').click()
  }
  await expect(dialog.locator('.chip')).toHaveText(['设备 · 192.0.2.23', '设备 · 192.0.2.18'])
  await button('应用筛选').click()
  await button('域名关键词').click()
  await page.getByLabel('搜索域名关键词').fill('CDN')
  await dialog.getByText('包含', { exact: true }).click()
  await button('应用筛选').click()
  await expect(page.locator('.chip')).toHaveCount(3)
  await button('展开全部 5 项').click()
  await expect(page.locator('.chip')).toHaveCount(5)
  await expect(button('命中采样')).toBeVisible()
  await expect(page.locator('.rank').filter({ hasText: 'Direct' })).toHaveCount(0)
  await button('出站计数').click()
  await expect(page.getByLabel('出站上传和下载速率')).toBeVisible()
  await button('命中采样').click()
  await expect(page.locator('.rank').filter({ hasText: '192.0.2.23' })).toBeVisible()
  await shot('filters')
  await button('桑基流向图').click()
  await expect(page.getByRole('heading', { name: '设备 → 出站 → 目标' })).toBeVisible()
  await expect(page.locator('.flow-node')).toHaveCount(3)
  await button('切换顺序').click()
  await expect(page.getByRole('heading', { name: '设备 → 目标 → 出站' })).toBeVisible()
  await button('上传').click()
  await expect(button('上传')).toHaveAttribute('aria-pressed', 'true')
  await button('流量日历').click()
  await expect(page.getByText('筛选后的连接采样', { exact: true })).toBeVisible()
  const days = page.locator('.week-grid button')
  await expect(days).toHaveCount(90)
  await expect(days.first()).toHaveClass(/missing/)
  await days.last().click()
  await expect(button('命中采样')).toBeVisible()
  await expect(page.locator('.chip')).toHaveCount(5)
  await button('返回').click()
  await expect(days).toHaveCount(90)
  await button('清除筛选').click()
  await expect(page.getByText('Honk 全局用量', { exact: true })).toBeVisible()
  await shot('calendar')
  await button('桑基流向图').click()
  await button('合计').click()
  await button('切换顺序').click()
  await expect(page.locator('.flow-node').first()).toBeVisible()
  await shot('paths')
  if (info.project.name === 'mobile') await button('打开菜单').click()
  await button('深色模式').click()
  if (info.project.name === 'mobile') await page.getByRole('link', { name: '流量分析' }).click()
  await expect(page.locator('html')).toHaveClass(/dark/)
  await shot('paths-dark')
  const node = page.locator('.flow-node').filter({ hasText: 'Final' })
  if (info.project.name === 'mobile') {
    await node.tap()
    await button('筛选此项').click()
  } else await node.click()
  await expect(page.locator('.chip')).toHaveCount(1)
  await expect(page.locator('.flow-node').filter({ hasText: 'Direct' })).toHaveCount(0)
  await button('清除筛选').click()
  await button('域名关键词').click()
  await page.getByLabel('搜索域名关键词').fill('no-match.invalid')
  await dialog.getByText('包含', { exact: true }).click()
  await button('应用筛选').click()
  await expect(page.getByText('当前条件下无匹配流量')).toBeVisible()
  await button('流量日历').click()
  await expect(days.last()).toHaveAttribute('aria-label', /0 B/)
  await button('清除筛选').click()
  await expect(page.getByText('Honk 全局用量', { exact: true })).toBeVisible()
  await shot('calendar-dark')
  await button('设备').click()
  await page.getByLabel('搜索设备').fill('192.0.2.23')
  await expect(dialog.locator('.choice')).toHaveCount(1)
  await expect(dialog.locator('.choice')).toContainText('0b:17')
  // Native search inputs consume Escape to clear text before the dialog can close.
  await page.keyboard.press('Escape')
  await expect(page.getByLabel('搜索设备')).toHaveValue('')
  await page.keyboard.press('Escape')
  await expect(dialog).not.toBeVisible()
  expect(errors).toEqual([])
})

test('从总览、来源设备和桑基图筛选设备时显示 IP，查询保留同一设备标识', async ({ page }, info) => {
  await page.request.post('/api/dashboard/login', { data: { username: 'demo', password: 'demo' } })
  await page.goto('./')
  const device = page.locator('.rank-device .rank').filter({ hasText: '192.0.2.23' })
  const chip = page.getByRole('button', { name: '移除设备 192.0.2.23' })
  const filtered = page.waitForRequest((req) => new URL(req.url()).searchParams.has('device'))
  await device.click()
  await expect(chip).toHaveText('设备 · 192.0.2.23')
  expect(new URL((await filtered).url()).searchParams.get('device')).toBe('02:00:00:aa:0b:17')
  await expect(page.getByRole('button', { name: '站点明细' })).toHaveAttribute('aria-pressed', 'true')
  await chip.click()
  await expect(page.locator('.rank-device .rank')).toHaveCount(6)
  await device.click()
  await expect(chip).toHaveText('设备 · 192.0.2.23')
  await chip.click()
  await page.getByRole('button', { name: '桑基流向图' }).click()
  const node = page.getByRole('button', { name: /^设备 192\.0\.2\.23 / })
  if (info.project.name === 'mobile') await node.tap()
  else await node.hover()
  await expect(page.locator('.flow-readout strong')).toHaveText('设备 · 192.0.2.23')
  await page.getByRole('button', { name: '筛选此项' }).click()
  await expect(chip).toHaveText('设备 · 192.0.2.23')
  await page.request.post('/api/dashboard/logout')
})

test('从总览核对代理站点、子域名和来源设备，隔离分析条件', async ({ page, context }, info) => {
  const mobile = info.project.name === 'mobile'
  if (!mobile) await page.setViewportSize({ width: 1280, height: 800 })
  await context.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: 'http://127.0.0.1:13070' })
  const login = await page.request.post('/api/dashboard/login', {
    data: { username: 'demo', password: 'demo' },
  })
  expect(login.ok()).toBe(true)
  const button = (name: string) => page.getByRole('button', { name, exact: true })
  const nav = async (name: string) => {
    if (mobile) await button('打开菜单').click()
    await page.getByRole('link', { name, exact: true }).click()
  }
  await page.goto('./')
  const proxy = page.locator('.rank-out .rank').filter({ hasText: 'Proxy' })
  if (!mobile) await expect(proxy).toBeInViewport()
  await proxy.click()
  await expect(button('站点明细')).toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByLabel('主域名聚合')).toBeChecked()
  const list = page.locator('.inspect-site')
  await expect(list).toHaveCount(2)
  if (!mobile) await expect(list.first()).toBeInViewport()
  await expect(page.getByText('出站 · Proxy')).toBeVisible()
  const devices = page.locator('.rank-device .rank')
  await expect(devices).toHaveCount(3)
  await button('example.org').click()
  await expect(devices).toHaveCount(2)
  await expect(page.locator('.rank-device')).toContainText('192.0.2.23')
  await expect(page.locator('.rank-device')).not.toContainText('192.0.2.29')
  await expect(list).toHaveCount(2)
  if (process.env.HS_SCREENSHOTS)
    await page.screenshot({
      path: process.env.HS_SCREENSHOTS + '/' + info.project.name + '-sites.png',
      fullPage: true,
    })
  await button('关闭站点详情').click()
  await button('展开 example.org').click()
  await expect(button('files.example.org')).toBeVisible()
  await expect(button('git.example.org')).toBeVisible()
  await expect(page.locator('.site-list')).not.toContainText('cdn.example.org')
  await button('复制 files.example.org').click()
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe('files.example.org')
  await button('files.example.org').click()
  await expect(devices).toHaveCount(1)
  await expect(devices).toContainText('192.0.2.23')
  if (mobile) await button('关闭站点详情').click()
  await button('example.org · 返回主域名').click()
  await button('按上传').click()
  await expect(page.locator('.site-list')).toContainText('上传占比')
  await page.getByLabel('快速搜索域名').fill('FILES')
  await page.getByLabel('快速搜索域名').press('Enter')
  await expect(list).toHaveCount(1)
  await expect(list).toHaveText('example.org')
  await button('桑基流向图').click()
  await expect(page.locator('.flow-node')).toHaveCount(3)
  await button('站点明细').click()
  await expect(list).toHaveCount(1)
  await nav('总览')
  await expect(page.locator('.rank-out .rank')).toHaveCount(4)
  await expect(page.locator('.chip')).toHaveCount(0)
  await nav('流量分析')
  await expect(list).toHaveCount(1)
  await expect(page.locator('.chip')).toHaveCount(2)
  await nav('总览')
  await page.locator('.rank-out .rank').filter({ hasText: 'Direct' }).click()
  await expect(page.locator('.chip')).toHaveCount(1)
  await expect(page.locator('.chip')).toContainText('Direct')
  await expect(page.locator('.site-list')).toContainText('198.51.100.17')
  await expect(button('展开 198.51.100.17')).toHaveCount(0)
  await expect(button('按下载')).toHaveAttribute('aria-pressed', 'true')
  await page.request.post('/api/dashboard/logout')
})

test('站点翻页与设备查询互相独立，刷新和重试保留选择与滚动位置', async ({ page }, info) => {
  await page.request.post('/api/dashboard/login', { data: { username: 'demo', password: 'demo' } })
  const longName = 'distribution-' + 'very-long-'.repeat(5) + 'edge.example.net'
  let fail = false
  await page.route('**/api/dashboard/traffic?*', async (route) => {
    if (fail) return route.fulfill({ status: 503, json: { error: '稍后再试' } })
    const response = await route.fetch()
    const r = await response.json()
    const query = new URL(route.request().url()).searchParams
    const n = Number(query.get('targetPage'))
    const names = ['2001:db8::5', '未知目标', longName]
    r.TargetPage = n
    r.TargetCount = 200
    r.Targets = Array.from({ length: 100 }, (_, i) => ({
      Name: (n ? names[i] : undefined) ?? 'host-' + (n * 100 + i) + '.org',
      Down: 100 - i,
      Up: 30,
    }))
    r.Selected.Down = 10100
    r.Selected.Up = 6000
    if (query.get('deviceForDomain') === 'host-150.org') {
      r.Devices = [{ Name: '192.0.2.50', Down: 50, Up: 30 }]
    }
    r.DeviceCount = r.Devices.length
    await route.fulfill({ response, json: r })
  })
  await page.goto('./#analysis')
  await page.getByRole('button', { name: '站点明细' }).click()
  const list = page.locator('.site-scroll')
  await expect(list.locator('.inspect-site')).toHaveCount(100)
  await page.locator('.site-list').getByText('下一页').click()
  await expect(list).toContainText('2001:db8::5')
  await expect(list).toContainText('未知目标')
  await expect(list).toContainText(longName)
  await expect(list.locator('.site-share').first()).toContainText('1.0%')
  expect(await list.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true)
  const item = page.getByRole('button', { name: 'host-150.org', exact: true })
  await item.scrollIntoViewIfNeeded()
  const top = await list.evaluate((el) => el.scrollTop)
  expect(top).toBeGreaterThan(0)
  await item.click()
  await expect(page.locator('.rank-device .rank')).toHaveCount(1)
  await expect(page.locator('.site-list .pager')).toContainText('2 / 2')
  if (info.project.name === 'desktop') {
    fail = true
    await page.getByRole('button', { name: '刷新', exact: true }).click()
    await expect(page.getByRole('alert')).toContainText('稍后再试')
    fail = false
    await page.getByText('重试').click()
    await expect(page.getByRole('alert')).toHaveCount(0)
    await expect(item).toHaveAttribute('aria-pressed', 'true')
  } else {
    await page.keyboard.press('Escape')
    await expect(page.getByRole('dialog')).not.toBeVisible()
    await expect(page.locator('.rank-device .rank')).toHaveCount(6)
  }
  expect(await list.evaluate((el) => el.scrollTop)).toBe(top)
  await page.unrouteAll({ behavior: 'wait' })
  await page.request.post('/api/dashboard/logout')
})

test('时段对话框支持键盘关闭，触屏查看读数后再进入归属', async ({ page }, info) => {
  await page.request.post('/api/dashboard/login', { data: { username: 'demo', password: 'demo' } })
  await page.goto('./')
  const custom = page.getByRole('button', { name: '自定义时段' })
  await custom.click()
  await expect(page.getByLabel('开始时间')).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(custom).toBeFocused()
  const chart = page.locator('.overview-grid > .chart').first()
  const hit = chart.locator('.hit').nth(20)
  if (info.project.name === 'mobile') {
    await hit.tap()
    await expect(chart.locator('.tip')).toBeVisible()
    await expect(page.getByRole('heading', { name: '总览' })).toBeVisible()
    await page.getByRole('button', { name: '查看此时段的流量归属' }).tap()
  } else {
    await hit.focus()
    await page.keyboard.press('ArrowRight')
    await expect(chart.locator('.hit').nth(21)).toBeFocused()
    await page.keyboard.press('Enter')
  }
  await expect(page.getByText('5 秒 / 点')).toBeVisible()
  await expect(page.getByRole('button', { name: '趋势与排行' })).toHaveAttribute('aria-pressed', 'true')
  await page.request.post('/api/dashboard/logout')
})

test('不同图宽下时间刻度与采样点对齐且文字不重叠', async ({ page }, info) => {
  await page.request.post('/api/dashboard/login', { data: { username: 'demo', password: 'demo' } })
  await page.goto('./')
  await page.getByRole('button', { name: '24 小时', exact: true }).click()
  await expect(page.getByText('15 分钟 / 点')).toBeVisible()
  const plot = page.locator('.plot').first()
  for (const width of info.project.name === 'desktop' ? [1440, 1280, 1024, 971, 768] : [390, 320]) {
    await page.setViewportSize({ width, height: 800 })
    await expect
      .poll(() =>
        plot.evaluate((el) => {
          const ticks = [...el.querySelectorAll('.axis span')].map((x) => x.getBoundingClientRect())
          return ticks.length >= 2 && ticks.slice(1).every((tick, i) => tick.left >= ticks[i].right + 2)
        }),
      )
      .toBe(true)
  }
  await page.getByRole('button', { name: '1 小时', exact: true }).click()
  await expect(page.getByText('1 分钟 / 点')).toBeVisible()
  await expect
    .poll(() =>
      plot.evaluate((el) => {
        const ticks = Array.from(el.querySelectorAll<HTMLElement>('.axis span'))
        const hits = Array.from(el.querySelectorAll<HTMLButtonElement>('.hit'))
        return (
          ticks.length >= 3 &&
          ticks.slice(1, -1).every((tick) => {
            const x = tick.getBoundingClientRect().left + tick.getBoundingClientRect().width / 2
            return hits.some((hit) => {
              const box = hit.getBoundingClientRect()
              return (
                x >= box.left && x <= box.right && hit.getAttribute('aria-label')?.includes(tick.innerText)
              )
            })
          })
        )
      }),
    )
    .toBe(true)
  await page.request.post('/api/dashboard/logout')
})
