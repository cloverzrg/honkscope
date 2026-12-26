import { expect, test } from '@playwright/test'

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
      })
  }
  const fits = async () =>
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
  await page.mouse.move(2, 2)
  await shot('home')
  await fits()
  await page.getByText(/^下载峰值/).click()
  await expect(page.getByText('5 秒 / 点')).toBeVisible()
  await expect(page.getByText('已固定', { exact: false })).toBeVisible()
  await page.locator('.rank').filter({ hasText: 'Final' }).click()
  await expect(page.getByText('Final · 下载')).toBeVisible()
  await page.getByText(/^下载峰值/).click()
  await expect(page.getByText('当前为最小统计区间')).toBeVisible()
  await page.locator('.rank').filter({ hasText: '192.0.2.23' }).click()
  await expect(page.locator('.chip')).toHaveCount(2)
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
