import {
  ArrowDownLeft,
  ArrowUpRight,
  ArrowRight,
  CircleAlert,
  Globe2,
  Laptop,
  Network,
  Route,
  ChevronRight,
  ArrowLeft,
  type LucideIcon,
} from 'lucide-react'
import {
  date,
  num,
  size,
  outLabel,
  siteType,
  type Term,
  type Filters,
  type Job,
  type Point,
  type Row,
  type Traffic,
} from './api'
import Chart, { ActiveChart, Spark } from './Chart'
import CopyTarget from './CopyTarget'
import IPInfo from './IPInfo'

const colors = ['var(--Down)', 'var(--Up)', 'var(--blue)', 'var(--sand)', '#9883be', '#65acbd']
type Selector = 'out' | 'device' | 'target'
interface Props {
  r: Traffic
  filters: Filters
  jobs: Job[]
  analysis: boolean
  live: boolean
  pick: (term: Term) => void
  expand: (name: string) => void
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
  const job = jobs.find((j) => j.Kind === 'active'),
    has = r.OutStats.Samples > 0
  const speed = (k: 'Down' | 'Up') =>
    live && r.Resolution === 5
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
        hint={
          live && !filters.terms.some((t) => t.field === 'out') && job?.State === 'ok'
            ? `当前全局活跃 ${num(job.Active)}`
            : '区间内累计连接'
        }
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

export function ListCard({
  field,
  targetInfo,
  rows = [],
  filters,
  pick,
  limit,
  title,
  icon: Icon,
  count,
  action,
  description,
  placeholder,
  overview = false,
  page = 0,
  expand,
  paginate,
}: {
  page?: number
  expand?: Props['expand']
  paginate?: Props['paginate']
  field: Selector
  targetInfo?: Traffic['TargetInfo']
  rows: Row[]
  filters: Filters
  pick: Props['pick']
  limit?: number
  title: string
  icon: LucideIcon
  count?: number
  action?: React.ReactNode
  description?: React.ReactNode
  placeholder?: string
  overview?: boolean
}) {
  const grouped = field === 'target' && filters.group && !filters.expand
  const metric = filters.sort === 'down' ? 'Down' : 'Up'
  const total = rows.reduce((a, b) => a + b[metric], 0)
  return (
    <section className={`card ranking rank-${field}`}>
      <div className="heading">
        <h2>
          <Icon size={17} />
          {title}
        </h2>
        {action ?? (
          <span className="fine">
            {count ?? rows.length} {field === 'device' ? '台' : '项'}
          </span>
        )}
      </div>
      {description}
      {field === 'target' && filters.expand && (
        <button className="link back-domain" onClick={() => expand?.('')}>
          <ArrowLeft size={14} />
          <span className="truncate">{filters.expand} · 返回主域名</span>
        </button>
      )}
      {!rows.length ? (
        <div className="blank">{placeholder ?? '没有匹配的流量记录'}</div>
      ) : (
        <>
          {field === 'out' && total > 0 && (
            <div className="stack">
              {rows.map((v, i) => (
                <button
                  key={v.Name}
                  onClick={() => pick({ field, value: v.Name, exclude: false })}
                  aria-label={v.Name + ' · ' + size(v[metric])}
                  title={v.Name + ' · ' + size(v[metric])}
                  style={{ width: (v[metric] / total) * 100 + '%', background: colors[i % colors.length] }}
                />
              ))}
            </div>
          )}
          <div className="row-head">
            <span>
              {field === 'out'
                ? '出站名称'
                : field === 'device'
                  ? '来源 IP / MAC'
                  : grouped
                    ? '主域名或 IP'
                    : '域名或 IP'}
            </span>
            <span>下载</span>
            <span>上传</span>
            {overview && <span>下载占比</span>}
          </div>
          <div className="list-scroll" key={page}>
            {rows.slice(0, limit).map((v, i) => {
              const ip = field === 'device' && v.IP !== v.Name ? v.IP : undefined
              const kind = field === 'target' && siteType(v.Name)
              const dimension = grouped && !kind ? 'domain' : field
              const info = kind === 'IP' && targetInfo?.[v.Name]
              return (
                <div key={v.Name} className="rank-item">
                  {grouped && kind && <span className="icon invisible" aria-hidden="true" />}
                  {dimension === 'domain' && (
                    <button
                      className="icon"
                      title={'展开 ' + v.Name}
                      aria-label={'展开 ' + v.Name}
                      onClick={() => expand?.(v.Name)}
                    >
                      <ChevronRight />
                    </button>
                  )}
                  <div
                    className={`rank ${filters.terms.some((t) => t.field === dimension && !t.exclude && t.value === v.Name) ? 'selected' : ''}`}
                    title={overview ? '查看 ' + v.Name + ' 的站点' : ip || v.Name}
                  >
                    <div className="row-main">
                      {field === 'out' ? (
                        <i className="dot" style={{ background: colors[i % colors.length] }} />
                      ) : (
                        <span className="index">{100 * page + i + 1}</span>
                      )}
                      <button
                        className="rank-pick"
                        onClick={() => pick({ field: dimension, value: v.Name, exclude: false, ip })}
                      >
                        <span data-copy-value className="block truncate">{ip || v.Name}</span>
                        {ip && <small>{v.Name}</small>}
                      </button>
                      {info && <IPInfo ip={v.Name} info={info} />}
                      {field === 'target' && kind !== '未知' && <CopyTarget name={v.Name} />}
                    </div>
                    <span>{size(v.Down, 1)}</span>
                    <span>{size(v.Up, 1)}</span>
                    {overview && (
                      <span className="out-share">
                        {total ? ((v[metric] * 100) / total).toFixed(1) + '%' : '—'}
                        <ChevronRight size={14} />
                      </span>
                    )}
                    {field !== 'out' && (
                      <i
                        className="rank-line"
                        style={{
                          background: 'var(--' + metric + ')',
                          width: Math.max(0, (v[metric] / (rows[0][metric] || 1)) * 95) + '%',
                        }}
                      />
                    )}
                  </div>
                </div>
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
            {outLabel(filters)} · {k === 'Up' ? '上传' : '下载'}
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

export default function TrafficView({
  r,
  filters,
  jobs,
  analysis,
  live,
  pick,
  paginate,
  expand,
  zoom,
  analyze,
}: Props) {
  const out = jobs.find((j) => j.Kind === 'out'),
    flows = jobs.find((j) => j.Kind === 'flows')
  const expected = (r.To - r.From) / 5
  const start = flows?.First ?? 0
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
      {analysis && <Chart key={r.SelectedTrend === null ? 'all' : 'filtered'} r={r} zoom={zoom} compact />}
      {analysis && <Attribution r={r} filters={filters} />}
      <div className={analysis ? 'ranks three' : 'overview-grid'}>
        {!analysis && <Chart r={r} zoom={zoom} />}
        <ListCard
          {...lists}
          rows={r.Outbounds ?? []}
          field="out"
          title="出站分布"
          overview={!analysis}
          icon={Route}
          action={
            !analysis ? (
              <button className="link flex items-center gap-1" onClick={analyze}>
                流量分析 <ArrowRight size={14} />
              </button>
            ) : null
          }
        />
        {!analysis && <ActiveChart r={r} />}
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
            targetInfo={r.TargetInfo}
            field="target"
            title={filters.group && !filters.expand ? '主域名排行' : '目标排行'}
            expand={expand}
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
