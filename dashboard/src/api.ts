export interface Session {
  username: string
  timezone: string
}
export interface Values {
  Down: number
  Up: number
  Connections: number
  Errors: number
}
export interface Row extends Values {
  Name: string
  IP: string
  Out: string
  Version: string
  ID: string
}
export interface Sample {
  At: number
  Until: number
  Samples: number
}
export interface Point extends Sample, Values {
  Partial: number
}
export interface ActivePoint extends Sample {
  Active: number
}
export interface Span {
  From: number
  To: number
  Step: number
  Resolution: number
}
interface Coverage {
  Samples: number
  Partial: number
}
export interface Traffic extends Span {
  OutStats: Coverage
  FlowStats: Coverage
  Total: Values
  Sample: Values
  Selected: Values
  Gap: Values
  Recent: Values
  RecentAt: number
  Trend: Point[]
  ActiveTrend: ActivePoint[]
  SelectedTrend: Point[] | null
  Outbounds: Row[]
  Devices: Row[]
  Targets: Row[]
  TargetInfo: Record<string, string>
  Comparable: boolean
  DeviceCount: number
  TargetCount: number
  DevicePage: number
  TargetPage: number
}
export interface Breakdown extends Span, Coverage {
  Rows: Row[]
}
export interface Job {
  Kind: string
  State: string
  Message: string
  Visibility: string
  Epoch: string
  First: number
  Attempt: number
  Success: number
  Records: number
  Active: number
  Seconds: number
  Truncated: boolean
}
export interface Status {
  now: number
  jobs: Job[]
  ipDatabase: { Version: string; Failed: boolean; Sources?: { Name: string; Version: string; Failed: boolean }[] }
}
export interface Incident {
  Kind: string
  Message: string
  Started: number
  LastFailure: number
  Failures: number
  Recovered: number
}
export interface Period extends Values {
  At: number
  Hours: number
}
export interface Archive extends Values {
  At: number
  Start: number
  Epoch: string
  Out: string
  Kind: string
}
export interface History {
  Hourly: Period[]
  Daily: Period[]
  Archives: Archive[]
  Gaps: Archive[]
}
export type Field = 'out' | 'device' | 'target' | 'domain' | 'keyword'
// ip is display-only. Keep the device identity in value for filtering.
export type Term = { field: Field; value: string; exclude: boolean; ip?: string }
export type Tab = 'sites' | 'traffic' | 'paths' | 'calendar'
export type Site = { field: 'domain' | 'target'; value: string }
export function siteType(name: string) {
  if (name === '未知目标') return '未知'
  if (name.includes(':') || /^\d+(\.\d+){3}$/.test(name)) return 'IP'
  return ''
}
export type Inspector = { site: Site | null; page: number }
export type Metric = 'down' | 'up' | 'total'
export type Filters = {
  terms: Term[]
  group: boolean
  expand: string
  devicePage: string
  targetPage: string
  sort: 'down' | 'up'
}
export interface FlowPath {
  Device: string
  Out: string
  Target: string
  Down: number
  Up: number
}
export interface FlowMap extends Span {
  Paths: FlowPath[]
  DeviceIPs: Record<string, string>
  TargetInfo: Record<string, string>
  Selected: Values
  FlowStats: Coverage
}
export interface Day {
  At: number
  Until: number
  Down: number
  Up: number
  Samples: number
  Partial: number
  Expected: number
  Pending?: boolean
}
export type CalendarData = { Filtered: boolean; Days: Day[] }
export type Range = number | { from: number; to: number }
export const empty: Filters = {
  terms: [],
  group: false,
  expand: '',
  devicePage: '0',
  targetPage: '0',
  sort: 'down',
}

export function filterParams(filters: Filters) {
  const { terms, group, ...paging } = filters
  const params = new URLSearchParams({ ...paging, group: group ? 'domain' : 'host' })
  for (const { field, value, exclude } of terms) {
    const key = exclude ? 'exclude' + field[0].toUpperCase() + field.slice(1) : field
    params.append(key, value)
  }
  return params
}

export function toggleTerm(terms: Term[], next: Term) {
  const other = terms.filter((t) => t.field !== next.field || t.value !== next.value)
  if (terms.some((t) => t.field === next.field && t.value === next.value && t.exclude === next.exclude))
    return other
  return [...other, next]
}

export function outLabel(filters: Filters) {
  const outs = filters.terms.filter((t) => t.field === 'out')
  return outs.length === 0 ? '全部出站' : outs.length === 1 && !outs[0].exclude ? outs[0].value : '所选出站'
}

export const jobNames: Record<string, string> = {
  out: '出站计数',
  flows: '连接明细',
  active: '全局活动连接数',
  rules: '分流规则',
  dns: 'DNS 统计',
  usage: '小时用量',
}
export const stateNames: Record<string, string> = {
  ok: '正常',
  waiting: '等待首次采集',
  error: '采集失败',
  unsupported: '不支持',
  stale: '更新延迟',
}
export const healthy = (j: Job) => j.State === 'ok' && !j.Truncated

export class Unauthorized extends Error {}
export async function api<T>(path: string, data?: object, signal?: AbortSignal): Promise<T> {
  const r = await fetch('/api/dashboard/' + path, {
    signal,
    cache: 'no-store',
    method: data ? 'POST' : 'GET',
    ...(data ? { body: JSON.stringify(data), headers: { 'Content-Type': 'application/json' } } : {}),
  })
  if (r.status === 401 && path !== 'login') throw new Unauthorized()
  if (!r.ok) throw Error((await r.json().catch(() => ({}))).error || '面板服务暂时不可用')
  return r.status === 204 ? (undefined as T) : r.json()
}
export const units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB']
export function size(n: number, digits?: number) {
  const i = Math.min(5, Math.floor(Math.log(Math.max(1, n)) / Math.log(1024)))
  const v = n / 1024 ** i
  return `${Number(v.toFixed(digits ?? (i === 0 ? 0 : v >= 100 ? 1 : 2)))} ${units[i]}`
}
export const num = (n: number) => n.toLocaleString('zh-CN')
export const duration = (n: number) =>
  n >= 3600 ? n / 3600 + ' 小时' : n >= 60 ? n / 60 + ' 分钟' : n + ' 秒'
let clock = new Intl.DateTimeFormat()
export function changeZone(zone: string) {
  clock = new Intl.DateTimeFormat('sv-SE', {
    timeZone: zone,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hourCycle: 'h23',
  })
}
export function date(t: number, part: 'full' | 'short' | 'hm' | 'hms' | 'day' | 'input' = 'short') {
  if (!t) return '—'
  const s = clock.format(t * 1000)
  switch (part) {
    case 'input':
      return s.replace(' ', 'T')
    case 'full':
      return s
    case 'day':
      return s.slice(0, 10)
    case 'hm':
      return s.slice(11, 16)
    case 'hms':
      return s.slice(11)
    default:
      return s.slice(5)
  }
}
export function parseLocal(value: string) {
  const wall = Date.parse(value + 'Z') / 1000
  if (!Number.isFinite(wall)) return 0
  let t = wall
  for (let i = 0; i < 2; i++) t += wall - Date.parse(date(t, 'input') + 'Z') / 1000
  return t
}
export function bounds(range: Range, now: number) {
  if (typeof range !== 'number') return range
  const to = Math.floor((now - 1) / 5) * 5
  return { from: to - range, to }
}
