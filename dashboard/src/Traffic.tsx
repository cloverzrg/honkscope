import {
  ArrowDownLeft,
  ArrowUpRight,
  ArrowRight,
  CircleAlert,
  Globe2,
  Laptop,
  Network,
  Route,
  X,
  type LucideIcon,
} from 'lucide-react'
import { date, num, size, type Filters, type Job, type Point, type Row, type Traffic } from './api'
import Chart, { Spark } from './Chart'

const colors = ['#dc7957', '#41978b', '#6889c8', '#d5a453', '#9883be', '#65acbd']
type Selector = 'out' | 'device' | 'target'
interface Props {
  r: Traffic
  filters: Filters
  jobs: Job[]
  analysis: boolean
  live: boolean
  pick: (k: Selector, v: string) => void
  sort: (s: Filters['sort']) => void
  paginate: (k: Selector, n: number) => void
  zoom: (p: Point) => void
  analyze: () => void
}

function Metric({
  icon: Icon,
  name,
  value,
  hint,
  accent,
  children,
}: {
  icon: LucideIcon
  name: string
  value: string
  hint: string
  accent: string
  children?: React.ReactNode
}) {
  const [v, unit] = value.split(' ')
  return (
    <div className="card metric" style={{ color: accent }}>
      <div className="flex items-center gap-2">
        <Icon size={17} strokeWidth={2.2} />
        <span>{name}</span>
      </div>
      <strong>
        {v} <small>{unit}</small>
      </strong>
      <div className="fine">{hint}</div>
      {children}
    </div>
  )
}

function Metrics({ r, jobs, live, filters }: { r: Traffic; jobs: Job[]; live: boolean; filters: Filters }) {
  const job = jobs[0],
    has = r.OutStats.Samples > 0
  const speed = (k: 'Down' | 'Up') =>
    live
      ? r.RecentAt && r.To - r.RecentAt <= 5
        ? '当前 ' + size(r.Recent[k] / 5) + '/s'
        : '等待最新采样'
      : has
        ? '均速 ' + size(r.Total[k] / r.OutStats.Samples / 5) + '/s'
        : '暂无采样'
  return (
    <div className="metrics">
      <Metric
        icon={ArrowDownLeft}
        name="下载流量"
        value={has ? size(r.Total.Down) : '—'}
        hint={speed('Down')}
        accent="var(--Down)"
      >
        <Spark rows={r.Trend} metric="Down" />
      </Metric>
      <Metric
        icon={ArrowUpRight}
        name="上传流量"
        value={has ? size(r.Total.Up) : '—'}
        hint={speed('Up')}
        accent="var(--Up)"
      >
        <Spark rows={r.Trend} metric="Up" />
      </Metric>
      <Metric
        icon={Network}
        name="新增连接"
        value={has ? num(r.Total.Connections) : '—'}
        accent="var(--blue)"
        hint={live && !filters.out && job?.State === 'ok' ? `当前活跃 ${num(job.Active)}` : '区间内累计连接'}
      />
      <Metric
        icon={CircleAlert}
        name="出站错误"
        value={has ? num(r.Total.Errors) : '—'}
        accent="var(--sand)"
        hint={
          r.Total.Connections
            ? `错误占比 ${((100 * r.Total.Errors) / r.Total.Connections).toFixed(2)}%`
            : '区间内累计错误'
        }
      />
    </div>
  )
}

function ListCard({
  field,
  rows = [],
  filters,
  pick,
  limit,
  title,
  icon: Icon,
  count,
  action,
  page = 0,
  paginate,
}: {
  page?: number
  paginate?: Props['paginate']
  field: Selector
  rows: Row[]
  filters: Filters
  pick: Props['pick']
  limit?: number
  title: string
  icon: LucideIcon
  count?: number
  action?: React.ReactNode
}) {
  const metric = filters.sort === 'down' ? 'Down' : 'Up'
  const total = rows.reduce((a, b) => a + b[metric], 0)
  return (
    <section className="card ranking">
      <div className="heading">
        <h2>
          <Icon size={17} />
          {title}
        </h2>
        {action ?? <span className="fine">{count ?? rows.length} 项</span>}
      </div>
      {!rows.length ? (
        <div className="blank">没有匹配的流量记录</div>
      ) : (
        <>
          {field === 'out' && total > 0 && (
            <div className="stack">
              {rows.map((v, i) => (
                <button
                  key={v.Name}
                  onClick={() => pick(field, v.Name)}
                  title={v.Name + ' · ' + size(v[metric])}
                  style={{ width: (v[metric] / total) * 100 + '%', background: colors[i % colors.length] }}
                />
              ))}
            </div>
          )}
          <div className="row-head">
            <span>{field === 'out' ? '出站名称' : field === 'device' ? '来源 IP / MAC' : '域名或 IP'}</span>
            <span>下载</span>
            <span>上传</span>
          </div>
          <div className="list-scroll">
            {rows.slice(0, limit).map((v, i) => {
              const ip = field === 'device' && v.IP && v.IP !== v.Name
              return (
                <button
                  key={v.Name}
                  className={`rank ${filters[field] === v.Name ? 'selected' : ''}`}
                  onClick={() => pick(field, v.Name)}
                  title={v.Name}
                >
                  <div className="row-main">
                    {field === 'out' ? (
                      <i className="dot" style={{ background: colors[i % colors.length] }} />
                    ) : (
                      <span className="index">{100 * page + i + 1}</span>
                    )}
                    <div className="min-w-0">
                      <div className="truncate">{ip ? v.IP : v.Name}</div>
                      {ip && <small>{v.Name}</small>}
                    </div>
                  </div>
                  <span>{size(v.Down, 1)}</span>
                  <span>{size(v.Up, 1)}</span>
                  {field !== 'out' && (
                    <i
                      className="rank-line"
                      style={{ width: Math.max(0, (v[metric] / (rows[0][metric] || 1)) * 95) + '%' }}
                    />
                  )}
                </button>
              )
            })}
          </div>
          {paginate && count && count > 100 ? (
            <div className="pager">
              <button className="link" disabled={page < 1} onClick={() => paginate(field, page - 1)}>
                上一页
              </button>
              <span className="fine">
                {page + 1} / {Math.ceil(count / 100)}
              </span>
              <button
                className="link"
                disabled={(page + 1) * 100 >= count}
                onClick={() => paginate(field, page + 1)}
              >
                下一页
              </button>
            </div>
          ) : null}
        </>
      )}
    </section>
  )
}

function Attribution({ r, filters }: { r: Traffic; filters: Filters }) {
  const k = filters.sort === 'up' ? 'Up' : 'Down'
  const has = r.OutStats.Samples > 0
  const sampled = r.FlowStats.Samples > 0
  return (
    <section className="card compare">
      <div className="compare-grid">
        <div>
          <span>
            {filters.out || '全部出站'} · {k === 'Up' ? '上传' : '下载'}
          </span>
          <b>{has ? size(r.Total[k]) : '—'}</b>
        </div>
        <div>
          <span>连接采样量</span>
          <b>{sampled ? size(r.Sample[k]) : '—'}</b>
        </div>
        <div>
          <span>未归属差额</span>
          <b>{r.Comparable ? size(r.Total[k] - r.Sample[k]) : '—'}</b>
        </div>
        <div>
          <span>当前筛选命中</span>
          <b className="accent">{sampled ? size(r.Selected[k]) : '—'}</b>
        </div>
      </div>
      <p className="fine">
        {r.Comparable
          ? '连接采样可能漏掉短连接。未归属差额不分配给设备。'
          : '采样不完整或与出站读数不一致，暂不计算差额。'}{' '}
        设备和目标筛选只影响连接采样。
      </p>
    </section>
  )
}

export function FiltersBar({
  filters,
  pick,
  sort,
  clear,
}: {
  filters: Filters
  pick: Props['pick']
  sort: Props['sort']
  clear: () => void
}) {
  return (
    <div className="filterbar">
      <div className="flex flex-wrap gap-2 min-w-0">
        {(['out', 'device', 'target'] as const).map(
          (k) =>
            filters[k] && (
              <button className="chip" key={k} onClick={() => pick(k, '')}>
                <span className="truncate">{filters[k]}</span>
                <X size={13} />
              </button>
            ),
        )}
        {filters.out || filters.device || filters.target ? (
          <button className="link" onClick={clear}>
            清除筛选
          </button>
        ) : (
          <span className="fine">点击出站、设备或目标进行筛选</span>
        )}
      </div>
      <div className="seg">
        <button className={filters.sort === 'down' ? 'on' : ''} onClick={() => sort('down')}>
          按下载
        </button>
        <button className={filters.sort === 'up' ? 'on' : ''} onClick={() => sort('up')}>
          按上传
        </button>
      </div>
    </div>
  )
}

export default function TrafficView({
  r,
  filters,
  jobs,
  analysis,
  live,
  pick,
  paginate,
  zoom,
  analyze,
}: Props) {
  const out = jobs[0],
    flows = jobs[1]
  const expected = (r.To - r.From) / 5
  const start = flows?.First
  const lists = { filters, pick }
  const gap = r.Gap.Down + r.Gap.Up
  return (
    <>
      {!analysis && <Metrics r={r} jobs={jobs} live={live} filters={filters} />}
      {(!out?.Success ||
        !r.OutStats.Samples ||
        r.OutStats.Samples < expected ||
        r.OutStats.Partial > 0 ||
        gap > 0) && (
        <div className="notice">
          <CircleAlert size={15} />
          <span>
            {!out?.Success
              ? out?.Message || '等待首次采集'
              : !r.OutStats.Samples
                ? out.First >= r.To
                  ? '该时段尚未开始采集'
                  : '该时段缺少出站采样'
                : `出站采样覆盖 ${r.OutStats.Samples} / ${expected}，其中 ${r.OutStats.Partial} 次不完整。用量只统计已采集区间。`}
            {gap > 0 ? ` 另有断线区间下载 ${size(r.Gap.Down)}、上传 ${size(r.Gap.Up)}，详见用量与归档。` : ''}
          </span>
        </div>
      )}
      <Chart r={r} zoom={zoom} compact={analysis} />
      {analysis && <Attribution r={r} filters={filters} />}
      <div className={analysis ? 'ranks three' : 'ranks'}>
        <ListCard
          {...lists}
          rows={r.Outbounds ?? []}
          field="out"
          title="出站分布"
          icon={Route}
          action={
            !analysis ? (
              <button className="link flex items-center gap-1" onClick={analyze}>
                流量分析 <ArrowRight size={14} />
              </button>
            ) : null
          }
        />
        <ListCard
          {...lists}
          rows={r.Devices}
          field="device"
          title="设备排行"
          icon={Laptop}
          count={r.DeviceCount}
          page={r.DevicePage}
          paginate={analysis ? paginate : undefined}
          limit={analysis ? undefined : 5}
        />
        {analysis && (
          <ListCard
            {...lists}
            rows={r.Targets}
            field="target"
            title="目标排行"
            icon={Globe2}
            count={r.TargetCount}
            page={r.TargetPage}
            paginate={paginate}
          />
        )}
      </div>
      <div className="fine footnote">
        设备与目标开始采集于 {date(start, 'full')} · 连接采样 {r.FlowStats.Samples} / {expected} 次
        {r.FlowStats.Partial > 0 ? ` · ${r.FlowStats.Partial} 次不完整` : ''} ·{' '}
        {r.Resolution === 5 ? '5 秒明细' : '分钟汇总'}
      </div>
    </>
  )
}
