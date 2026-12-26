import { useEffect, useRef, useState, type FormEvent } from 'react'
import {
  AlertCircle,
  ArrowRight,
  ArrowLeft,
  CalendarDays,
  GitFork,
  CircleUserRound,
  Clock3,
  ChartNoAxesCombined,
  Database,
  Globe2,
  HeartPulse,
  LayoutGrid,
  LogOut,
  Menu,
  Moon,
  RefreshCw,
  Route,
  Sun,
  X,
} from 'lucide-react'
import {
  api,
  bounds,
  changeZone,
  date,
  empty,
  filterParams,
  toggleTerm,
  type Tab,
  type Metric,
  type CalendarData,
  type FlowMap,
  type Field,
  jobNames,
  parseLocal,
  Unauthorized,
  type Breakdown,
  type Filters,
  type History,
  type Incident,
  type Point,
  type Range,
  type Session,
  type Status,
  type Traffic,
} from './api'
import TrafficView from './Traffic'
import FiltersBar from './Filters'
import FlowDiagram from './FlowDiagram'
import CalendarView from './CalendarView'
import { Collection, Report, Usage } from './Reports'

const pages = [
  ['overview', '总览', LayoutGrid],
  ['analysis', '流量分析', ChartNoAxesCombined],
  ['rules', '分流规则', Route],
  ['dns', 'DNS 统计', Globe2],
  ['history', '用量与归档', Database],
  ['status', '采集状态', HeartPulse],
] as const
type Page = (typeof pages)[number][0]
const intervals = [
  [300, '实时'],
  [3600, '1 小时'],
  [86400, '24 小时'],
  [604800, '7 天'],
  [7776000, '90 天'],
] as const
const currentPage = () => pages.find((p) => p[0] === location.hash.slice(1)) ?? pages[0]

function Brand() {
  return (
    <div className="brand">
      <img src="/dashboard/mark.svg" alt="" />
      HonkScope
    </div>
  )
}

async function session() {
  const data = await api<Session>('session')
  changeZone(data.timezone)
  return data
}
function Login({ enter, offline }: { enter: (s: Session) => void; offline: string }) {
  const [error, setError] = useState(offline)
  const [pending, setPending] = useState(false)
  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    setError('')
    setPending(true)
    try {
      await api('login', Object.fromEntries(new FormData(e.currentTarget)))
      enter(await session())
    } catch (e) {
      setError(e instanceof Error ? e.message : '登录失败')
    } finally {
      setPending(false)
    }
  }
  return (
    <div className="login-page">
      <form className="card login" onSubmit={submit}>
        <Brand />
        <h1>登录监控面板</h1>
        <label>
          管理员账号
          <input name="username" autoComplete="username" required placeholder="请输入面板账号" />
        </label>
        <label>
          密码
          <input
            name="password"
            type="password"
            autoComplete="current-password"
            required
            placeholder="请输入面板密码"
          />
        </label>
        {error && (
          <p className="warn" role="alert">
            {error}
          </p>
        )}
        <button className="primary" disabled={pending}>
          {pending ? '登录中…' : '登录'}
          <ArrowRight size={16} />
        </button>
        <p className="fine">请使用 HonkScope 独立账号</p>
      </form>
    </div>
  )
}

function TimePicker({
  range,
  now,
  onChange,
  zone,
}: {
  range: Range
  now: number
  onChange: (r: Range) => void
  zone: string
}) {
  const [show, toggle] = useState(false)
  const [error, setError] = useState('')
  const dates = bounds(range, now)
  function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    const data = new FormData(e.currentTarget)
    const from = parseLocal(String(data.get('from'))),
      to = parseLocal(String(data.get('to')))
    if (from >= to || to > now + 5 || from < now - 7776000 - 60) {
      setError('请选择最近 90 天内的有效时段')
      return
    }
    onChange({ from, to })
    toggle(false)
  }
  return (
    <div className="time-picker">
      <div className="seg">
        {intervals.map(([n, label]) => (
          <button key={n} className={range === n ? 'on' : ''} onClick={() => onChange(n)}>
            {label}
          </button>
        ))}
      </div>
      <button
        className={`date-btn ${typeof range !== 'number' ? 'chosen' : ''}`}
        onClick={() => {
          toggle(true)
          setError('')
        }}
        title="自定义时段"
        aria-label="自定义时段"
      >
        <CalendarDays size={15} />
        <span>自定义</span>
      </button>
      {show && (
        <div className="modal" onClick={() => toggle(false)}>
          <form
            className="card time-form"
            role="dialog"
            aria-label="自定义时段"
            onSubmit={submit}
            onClick={(e) => e.stopPropagation()}
          >
            <div className="heading">
              <h2>自定义时段</h2>
              <button type="button" className="icon" onClick={() => toggle(false)} aria-label="关闭">
                <X />
              </button>
            </div>
            <label>
              开始时间
              <input
                name="from"
                type="datetime-local"
                step="1"
                required
                defaultValue={date(dates.from, 'input')}
              />
            </label>
            <label>
              结束时间
              <input
                name="to"
                type="datetime-local"
                step="1"
                required
                defaultValue={date(dates.to, 'input')}
              />
            </label>
            <span className="fine">{zone} · 最近 7 天可查看 5 秒明细</span>
            {error && <p className="warn">{error}</p>}
            <button className="primary">应用时段</button>
          </form>
        </div>
      )}
    </div>
  )
}

type Data = {
  key: string
  status: Status
  traffic?: Traffic
  paths?: FlowMap
  calendar?: CalendarData
  report?: Breakdown
  history?: History
  incidents?: Incident[]
}
const tabs = [
  ['traffic', '趋势与排行', ChartNoAxesCombined],
  ['paths', '桑基流向图', GitFork],
  ['calendar', '流量日历', CalendarDays],
] as const
function useData(page: Page, range: Range, filters: Filters, tab: Tab, metric: Metric, exit: () => void) {
  const [n, refresh] = useState(0)
  const [data, setData] = useState<Data>()
  const [error, setError] = useState('')
  const key = JSON.stringify([page, range, filters, tab, metric])
  useEffect(() => {
    const ctrl = new AbortController()
    const get = <T,>(path: string) => api<T>(path, undefined, ctrl.signal)
    let timer = 0
    const fixed = typeof range !== 'number'
    const delay =
      page === 'history' || tab === 'calendar'
        ? 60000
        : page === 'status'
          ? 5000
          : fixed
            ? 0
            : range > 86400
              ? 60000
              : range > 3600
                ? 15000
                : 5000
    async function load() {
      try {
        const status = await get<Status>('status')
        const result: Data = { status, key }
        const { from, to } = bounds(range, status.now)
        const params = filterParams(filters)
        if (tab !== 'calendar') {
          params.set('from', String(from))
          params.set('to', String(to))
        }
        if (page === 'overview' || page === 'analysis') {
          if (tab === 'calendar') result.calendar = await get<CalendarData>('calendar?' + params)
          else if (tab === 'paths') {
            params.set('metric', metric)
            result.paths = await get<FlowMap>('paths?' + params)
          } else result.traffic = await get<Traffic>('traffic?' + params)
        }
        if (page === 'history') result.history = await get<History>('history')
        if (page === 'status') result.incidents = await get<Incident[]>('incidents')
        if (page === 'dns' || page === 'rules') result.report = await get<Breakdown>(page + '?' + params)
        if (!ctrl.signal.aborted) {
          setData(result)
          setError('')
        }
      } catch (e) {
        if (ctrl.signal.aborted) return
        if (e instanceof Unauthorized) {
          exit()
          return
        }
        setError(e instanceof Error ? e.message : '无法载入数据')
      }
      if (delay && !ctrl.signal.aborted) timer = window.setTimeout(load, delay)
    }
    void load()
    return () => {
      ctrl.abort()
      clearTimeout(timer)
    }
  }, [page, range, filters, tab, metric, key, n, exit])
  return {
    view: data?.key === key ? data : undefined,
    status: data?.status,
    error,
    reload: () => refresh(n + 1),
  }
}

function Dashboard({ user, exit }: { user: Session; exit: () => void }) {
  const [[page, title], changePage] = useState(currentPage)
  const [menu, setMenu] = useState(false)
  const [dark, setDark] = useState(document.documentElement.classList.contains('dark'))
  const [range, setRange] = useState<Range>(3600)
  const [past, setPast] = useState<{ range: Range; tab: Tab }[]>([])
  const [tab, setTab] = useState<Tab>('traffic')
  const [metric, setMetric] = useState<Metric>('total')
  const [outFirst, setOutFirst] = useState(true)
  const [calendarScroll, setCalendarScroll] = useState(0)
  const resume = useRef(false)
  const current = page === 'analysis' ? tab : 'traffic'
  const [filters, setFilters] = useState(empty)
  const [ruleFilters, setRuleFilters] = useState(empty)
  const applied = page === 'rules' ? ruleFilters : page === 'dns' ? empty : filters
  const { view, status, error, reload } = useData(page, range, applied, current, metric, exit)
  useEffect(() => {
    if (view?.calendar && resume.current) {
      window.scrollTo(0, calendarScroll)
      resume.current = false
    }
  }, [view, calendarScroll])
  useEffect(() => {
    const hash = () => {
      changePage(currentPage())
      setMenu(false)
      window.scrollTo(0, 0)
    }
    window.addEventListener('hashchange', hash)
    return () => window.removeEventListener('hashchange', hash)
  }, [])
  const go = (next: Page) => {
    location.hash = next
    setMenu(false)
  }
  const analyze = () => {
    setTab('traffic')
    go('analysis')
  }
  const jobs = status?.jobs ?? []
  const issues = jobs.filter((j) => j.State !== 'ok' || j.Truncated)
  const live = typeof range === 'number'
  const active = page === 'overview' || page === 'analysis'
  const time = (active && current !== 'calendar') || page === 'rules' || page === 'dns'
  const now = status?.now ?? 0
  const span = view?.traffic ?? view?.paths ?? view?.report
  const changeFilters = (next: Filters) => {
    setFilters({
      ...next,
      expand: next.terms === filters.terms ? next.expand : '',
      devicePage: '0',
      targetPage: '0',
    })
    const outs = next.terms.filter((t) => t.field === 'out')
    setRuleFilters({ ...empty, sort: next.sort, terms: outs.length === 1 && !outs[0].exclude ? outs : [] })
  }
  const pick = (field: Field, value: string) => {
    changeFilters({ ...filters, terms: toggleTerm(filters.terms, { field, value, exclude: false }) })
    if (page === 'overview') analyze()
  }
  const focusNode = (field: Field, value: string) => {
    const remaining = filters.terms.filter((t) => t.exclude || t.field !== field)
    changeFilters({ ...filters, terms: [...remaining, { field, value, exclude: false }] })
  }
  const zoom = (p: Pick<Point, 'At' | 'Until'>) => {
    if (current !== 'calendar' && !live && range.from === p.At && range.to === p.Until) return
    if (current === 'calendar') {
      setCalendarScroll(window.scrollY)
      window.scrollTo(0, 0)
    }
    setPast([...past, { range, tab: current }])
    setRange({ from: p.At, to: p.Until })
    analyze()
  }
  const undo = () => {
    const last = past.at(-1)
    setRange(last?.range ?? 3600)
    if (page === 'analysis') {
      resume.current = last?.tab === 'calendar'
      setTab(last?.tab ?? 'traffic')
    }
    setPast(past.slice(0, -1))
  }
  const toggle = () => {
    document.documentElement.classList.toggle('dark')
    localStorage.setItem('theme', dark ? 'light' : 'dark')
    setDark(!dark)
  }
  return (
    <div className="app">
      {menu && <button className="shade" onClick={() => setMenu(false)} aria-label="关闭菜单" />}
      <aside className={menu ? 'opened' : ''}>
        <Brand />
        <nav>
          {pages.map(([k, name, Icon], i) => (
            <div key={k}>
              {i === 0 && <div className="nav-group">流量监控</div>}
              {i === 4 && <div className="nav-group">数据管理</div>}
              <a href={'#' + k} className={k === page ? 'active' : ''} onClick={() => setMenu(false)}>
                <Icon size={17} />
                {name}
                {k === 'status' && issues.length > 0 && <i className="warn-dot" />}
              </a>
            </div>
          ))}
        </nav>
        <div className="sidebar-footer">
          <button onClick={toggle}>
            {dark ? <Sun /> : <Moon />}
            {dark ? '浅色模式' : '深色模式'}
          </button>
          <div className="user">
            <CircleUserRound />
            <span className="truncate">{user.username}</span>
            <button
              className="icon ml-auto"
              title="退出登录"
              aria-label="退出登录"
              onClick={async () => {
                try {
                  await api('logout', {})
                  exit()
                } catch {
                  reload()
                }
              }}
            >
              <LogOut />
            </button>
          </div>
        </div>
      </aside>
      <main>
        <header>
          <button className="icon mobile" aria-label="打开菜单" onClick={() => setMenu(true)}>
            <Menu />
          </button>
          <div className="mobile">
            <Brand />
          </div>
          <button className="connection" onClick={() => go('status')}>
            <i className={issues.length || error || !status ? 'warn-dot' : 'healthy'} />
            {error ? '请求失败' : !status ? '正在连接' : issues.length ? '采集异常' : '采集正常'}
          </button>
          <div className="top-time">
            <Clock3 size={13} />
            {now ? date(now, 'hms') + ' 更新' : '等待更新'}
          </div>
          <button className="icon" title="刷新" aria-label="刷新" onClick={reload}>
            <RefreshCw />
          </button>
        </header>
        <div className="content">
          <div className="page-title">
            <div>
              <h1>{title}</h1>
              <div className="caption">
                {time && span ? (
                  <>
                    {!live && (
                      <button className="link" onClick={undo}>
                        <ArrowLeft size={13} />
                        返回
                      </button>
                    )}
                    {date(span.From)} —{' '}
                    {date(span.To, date(span.From, 'day') === date(span.To, 'day') ? 'hms' : 'short')}
                    {!live && <span> · 已固定</span>}
                  </>
                ) : time ? (
                  '读取时段…'
                ) : page === 'history' || current === 'calendar' ? (
                  '最近 90 天 · ' + user.timezone
                ) : (
                  '后台任务与数据保留策略'
                )}
              </div>
            </div>
            {time && now > 0 && (
              <TimePicker
                range={range}
                now={now}
                zone={user.timezone}
                onChange={(r) => {
                  setRange(r)
                  setPast([])
                }}
              />
            )}
          </div>
          {error && (
            <p className="notice warn" role="alert">
              {error}
              <button className="link" onClick={reload}>
                重试
              </button>
            </p>
          )}
          {page !== 'status' && issues.length > 0 && (
            <button className="notice" onClick={() => go('status')}>
              <AlertCircle size={16} />
              {issues.map((j) => jobNames[j.Kind]).join('、')} 采集异常，查看状态 <ArrowRight size={14} />
            </button>
          )}
          {page === 'analysis' && (
            <>
              <FiltersBar filters={filters} change={changeFilters} exit={exit} sort={current === 'traffic'} />
              <div className="analysis-tabs" role="group" aria-label="分析视图">
                {tabs.map(([k, name, Icon]) => (
                  <button key={k} aria-pressed={current === k} onClick={() => setTab(k)}>
                    <Icon size={16} />
                    {name}
                  </button>
                ))}
              </div>
            </>
          )}
          {page === 'overview' && filters.terms.length > 0 && (
            <FiltersBar compact filters={filters} change={changeFilters} exit={exit} />
          )}
          {page === 'rules' && (
            <FiltersBar filters={ruleFilters} change={setRuleFilters} exit={exit} sort fields={['out']} />
          )}
          {view?.paths && (
            <FlowDiagram
              data={view.paths}
              metric={metric}
              setMetric={setMetric}
              outFirst={outFirst}
              reverse={() => setOutFirst(!outFirst)}
              group={filters.group}
              pick={focusNode}
            />
          )}
          {view?.calendar && <CalendarView data={view.calendar} open={zoom} />}
          {!view && !error && <div className="blank">正在读取数据…</div>}
          {view?.traffic && (
            <TrafficView
              r={view.traffic}
              jobs={jobs}
              analysis={page === 'analysis'}
              filters={filters}
              live={live}
              pick={pick}
              expand={(expand) => setFilters({ ...filters, targetPage: '0', expand })}
              paginate={(k, n) => setFilters({ ...filters, [k + 'Page']: String(n) })}
              zoom={zoom}
              analyze={analyze}
            />
          )}
          {view?.report && (
            <Report data={view.report} dns={page === 'dns'} j={jobs.find((j) => j.Kind === page)!} />
          )}
          {view?.history && <Usage history={view.history} now={now} />}
          {page === 'status' && view?.incidents && (
            <Collection jobs={jobs} incidents={view.incidents} zone={user.timezone} />
          )}
        </div>
      </main>
    </div>
  )
}

export default function App() {
  const [user, enter] = useState<Session | null>()
  const [error, setError] = useState('')
  useEffect(() => {
    session()
      .then(enter)
      .catch((e) => {
        if (!(e instanceof Unauthorized)) setError('连接面板失败')
        enter(null)
      })
  }, [])
  if (user === undefined) return null
  return user ? <Dashboard user={user} exit={() => enter(null)} /> : <Login enter={enter} offline={error} />
}
