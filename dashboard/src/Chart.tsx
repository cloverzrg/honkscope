import { useCallback, useRef, useState } from 'react'
import { ChartNoAxesCombined, Maximize2, X } from 'lucide-react'
import useNarrow from './useNarrow'
import { date, duration, num, size, type ActivePoint, type Point, type Sample, type Traffic } from './api'

type Key = 'Down' | 'Up'
const keys: Key[] = ['Down', 'Up']
const rate = (p: Point, k: Key) => (p.Samples ? p[k] / (p.Samples * 5) : 0)
function ceiling(n: number) {
  const order = 10 ** Math.floor(Math.log10(n || 1))
  return ([1, 2, 2.5, 4, 5, 8, 10].find((x) => x * order >= n) ?? 10) * order
}
function segments(rows: Sample[]) {
  const out: number[][] = []
  rows.forEach((p, i) => {
    if (!p.Samples) return
    if (i === 0 || !rows[i - 1].Samples) out.push([])
    out[out.length - 1].push(i)
  })
  return out
}

export function Spark({ rows, metric }: { rows: Point[]; metric: Key }) {
  const max = Math.max(...rows.map((p) => rate(p, metric)), 1)
  return (
    <svg viewBox="0 0 92 34" preserveAspectRatio="none" className="spark" aria-hidden>
      {segments(rows).map((ids) => (
        <polyline
          key={ids[0]}
          points={ids
            .map(
              (i) => `${(i / Math.max(1, rows.length - 1)) * 92},${32 - (29 * rate(rows[i], metric)) / max}`,
            )
            .join(' ')}
          fill="none"
          stroke="currentColor"
          strokeWidth="1.5"
          strokeLinejoin="round"
        />
      ))}
    </svg>
  )
}

export default function Chart({
  r,
  zoom,
  compact = false,
}: {
  r: Traffic
  zoom: (p: Point) => void
  compact?: boolean
}) {
  const [compare, setCompare] = useState(false)
  const narrow = useNarrow()
  const selectable = compact && r.SelectedTrend !== null
  const sampled = selectable && !compare
  const rows = sampled && r.SelectedTrend ? r.SelectedTrend : r.Trend
  const source = sampled ? '命中采样' : '出站'
  const peak = rows.reduce<Point | undefined>(
    (best, p) => (p.Samples && (!best || rate(p, 'Down') > rate(best, 'Down')) ? p : best),
    undefined,
  )
  const canZoom = rows.length > 1
  const heading = selectable ? (
    <div className="seg trend-source">
      <button aria-pressed={sampled} className={sampled ? 'on' : ''} onClick={() => setCompare(false)}>
        命中采样
      </button>
      <button aria-pressed={!sampled} className={!sampled ? 'on' : ''} onClick={() => setCompare(true)}>
        出站计数
      </button>
    </div>
  ) : (
    <h2>{rows.length === 1 ? '区间流量' : '流量趋势'}</h2>
  )
  if (rows.length === 1 && rows[0].Samples) {
    const p = rows[0]
    return (
      <section className="card chart">
        <div className="heading">
          {heading}
          <span className="subtle">
            {date(p.At, 'hms')} — {date(p.Until, 'hms')}
          </span>
        </div>
        <div className="instant">
          {keys.map((k) => (
            <div key={k}>
              <span>
                <i className={k === 'Down' ? 'down' : 'up'} />
                {k === 'Down' ? '下载' : '上传'}
              </span>
              <strong>{size(p[k])}</strong>
              <div className="bar">
                <b
                  style={{
                    background: 'var(--' + k + ')',
                    width: (100 * p[k]) / Math.max(1, p.Up, p.Down) + '%',
                  }}
                />
              </div>
              <span>{size(rate(p, k))}/s</span>
            </div>
          ))}
        </div>
        <div className="fine">当前为最小统计区间</div>
      </section>
    )
  }
  return (
    <section className={`card chart ${compact ? 'compact' : ''}`}>
      <div className="heading">
        <div className="flex items-center gap-3">
          {heading}
          <span className="subtle">{duration(r.Step)} / 点</span>
        </div>
        <div className="legend">
          <span>
            <i className="down" />
            下载
          </span>
          <span>
            <i className="up" />
            上传
          </span>
        </div>
      </div>
      <TrendPlot
        rows={rows}
        step={r.Step}
        series={rates}
        label={source + '上传和下载速率'}
        empty={`此时段缺少${sampled ? '连接' : '出站'}采样`}
        describe={(p) => `下载 ${size(p.Down)} 上传 ${size(p.Up)}`}
        zoom={zoom}
      />
      <div className="footline">
        <span className="flex gap-2 items-center">
          <Maximize2 size={13} />
          {canZoom ? (narrow ? '轻触曲线查看读数' : '点击曲线查看该时段的流量归属') : '当前为最小统计区间'}
        </span>
        {peak && (
          <button className="link" onClick={() => zoom(peak)}>
            下载峰值 {size(rate(peak, 'Down'))}/s
          </button>
        )}
      </div>
    </section>
  )
}

interface Series<T> {
  color: string
  name: string
  value: (point: T) => number
}
const rates: Series<Point>[] = keys.map((k) => ({
  color: k,
  name: k === 'Down' ? '下载' : '上传',
  value: (p) => rate(p, k),
}))
const active: Series<ActivePoint>[] = [{ color: 'blue', name: '连接数', value: (p) => p.Active }]

export function ActiveChart({ r }: { r: Traffic }) {
  const samples = r.ActiveTrend.reduce((total, p) => total + p.Samples, 0)
  const expected = (r.To - r.From) / 5
  return (
    <section className="card chart compact activity-chart">
      <div className="heading">
        <div className="flex items-center gap-3">
          <h2>全局活动连接数</h2>
          <span className="subtle">{r.Step === 5 ? '5 秒采样' : duration(r.Step) + '内最高值'}</span>
        </div>
        {samples > 0 && (
          <span className={samples < expected ? 'fine warn' : 'fine'}>
            {samples < expected ? '采样不完整' : '采样'} {num(samples)} / {num(expected)}
          </span>
        )}
      </div>
      <TrendPlot
        rows={r.ActiveTrend}
        step={r.Step}
        series={active}
        label="全局活动连接数趋势"
        empty="此时段缺少活动连接采样"
        describe={(p) => '活动连接数 ' + num(p.Active)}
        count
      />
    </section>
  )
}

function TrendPlot<T extends Sample>({
  rows,
  step,
  series,
  label,
  empty,
  describe,
  zoom,
  count = false,
}: {
  rows: T[]
  step: number
  series: Series<T>[]
  label: string
  empty: string
  describe: (point: T) => string
  zoom?: (point: T) => void
  count?: boolean
}) {
  const [selectedAt, setSelectedAt] = useState<number | null>(null)
  const [touched, setTouched] = useState(false)
  const touchStart = useRef(false)
  const [plotWidth, setPlotWidth] = useState(0)
  const measure = useCallback((plot: HTMLDivElement | null) => {
    if (!plot) return
    const observer = new ResizeObserver(([entry]) => setPlotWidth(entry.contentRect.width))
    observer.observe(plot)
    return () => observer.disconnect()
  }, [])
  const valid = segments(rows)
  if (!valid.length) {
    return (
      <div className="blank graph-empty">
        <ChartNoAxesCombined size={30} />
        {empty}
      </div>
    )
  }
  const top = Math.max(1, ...rows.flatMap((p) => series.map((s) => s.value(p))))
  const max = count ? 4 * Math.ceil(ceiling(top / 4)) : ceiling(top)
  const last = rows.length - 1
  const x = (i: number) => (last ? ((rows[i].At - rows[0].At) / (rows[last].At - rows[0].At)) * 1000 : 500)
  const y = (i: number, line: Series<T>) => 200 - (line.value(rows[i]) / max) * 197
  const hover = rows.findIndex((p) => p.At === selectedAt)
  const point = rows[hover]
  const pos = point ? x(hover) / 10 : 0
  // Leave room for edge labels and dates on narrower, two-column plots.
  const spacing = step < 60 ? 80 : step >= 900 && step < 43200 ? 110 : 60
  const ticks = Math.min(6, rows.length, Math.max(2, Math.floor(plotWidth / spacing) + 1))
  const format = (t: number) =>
    step < 60
      ? date(t, 'hms')
      : step < 900
        ? date(t, 'hm')
        : step < 43200
          ? date(t).slice(0, 11)
          : date(t, 'day').slice(5)
  const time = (p: T) =>
    count && step > 5
      ? date(p.At) + ' – ' + date(p.Until, date(p.At, 'day') === date(p.Until, 'day') ? 'hms' : 'short')
      : date(p.At)
  const incomplete = (p: T) => ('Partial' in p && !!p.Partial) || p.Samples * 5 < p.Until - p.At
  const clearHover = (at: number) => setSelectedAt((current) => (current === at ? null : current))
  return (
    <>
      <div className="plot" ref={measure}>
        {[0, 1, 2, 3, 4].map((i) => {
          const tick = (max * (4 - i)) / 4
          return (
            <div key={i} className="guide" style={{ top: i * 25 + '%' }}>
              <span>{count ? num(tick) : tick ? size(tick, 1) + '/s' : '0'}</span>
            </div>
          )
        })}
        <svg className="graph" viewBox="0 0 1000 200" preserveAspectRatio="none" aria-label={label}>
          <defs>
            {series.map(({ color }) => (
              <linearGradient id={color} key={color} x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stopColor={`var(--${color})`} stopOpacity=".26" />
                <stop offset="100%" stopColor={`var(--${color})`} stopOpacity=".015" />
              </linearGradient>
            ))}
          </defs>
          {series.map((s) =>
            valid.map((ids) => {
              const line = 'M' + ids.map((i) => `${x(i)},${y(i, s)}`).join(' L')
              const start = x(ids[0]),
                end = x(ids[ids.length - 1])
              return (
                <g key={s.color + ids[0]}>
                  <path d={line + ` L${end},200 L${start},200 Z`} fill={`url(#${s.color})`} />
                  <path
                    d={ids.length === 1 ? `M${start - 2},${y(ids[0], s)}h4` : line}
                    stroke={`var(--${s.color})`}
                    strokeWidth="2.1"
                    vectorEffect="non-scaling-stroke"
                    fill="none"
                    strokeLinecap="round"
                    strokeLinejoin="round"
                  />
                </g>
              )
            }),
          )}
        </svg>
        {rows.map((p, i) => (
          <button
            key={p.At}
            className="hit"
            type="button"
            tabIndex={i === Math.max(0, hover) ? 0 : -1}
            style={{
              left: (i ? (x(i - 1) + x(i)) / 20 : 0) + '%',
              right: (i === rows.length - 1 ? 0 : 100 - (x(i) + x(i + 1)) / 20) + '%',
            }}
            aria-label={
              time(p) + ' ' + (p.Samples ? describe(p) + (incomplete(p) ? ' 采样不完整' : '') : '缺少采样')
            }
            onPointerDown={(event) => {
              touchStart.current = event.pointerType === 'touch'
            }}
            onPointerEnter={(event) => {
              if (event.pointerType !== 'touch') {
                setTouched(false)
                setSelectedAt(p.At)
              }
            }}
            onPointerLeave={(event) => {
              if (event.pointerType !== 'touch') clearHover(p.At)
            }}
            onFocus={() => setSelectedAt(p.At)}
            onBlur={(e) => {
              if (!e.relatedTarget?.closest('.touch-action')) clearHover(p.At)
            }}
            onKeyDown={(e) => {
              if (e.key === 'Escape') clearHover(p.At)
              if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return
              e.preventDefault()
              const sibling =
                e.key === 'ArrowLeft'
                  ? e.currentTarget.previousElementSibling
                  : e.currentTarget.nextElementSibling
              if (sibling instanceof HTMLButtonElement) sibling.focus({ preventScroll: true })
            }}
            onClick={(event) => {
              const touch = event.detail > 0 && touchStart.current
              if (!zoom || touch) {
                setTouched(touch)
                event.currentTarget.focus({ preventScroll: true })
                setSelectedAt(p.At)
                return
              }
              setSelectedAt(null)
              zoom(p)
            }}
          />
        ))}
        {point && (
          <div className="cross" style={{ left: pos + '%' }}>
            {point.Samples > 0 &&
              series.map((s) => (
                <b key={s.color} style={{ top: y(hover, s) / 2 + '%', background: `var(--${s.color})` }} />
              ))}
            <div className={`tip ${pos > 55 ? 'right-tip' : ''}`}>
              <strong>{time(point)}</strong>
              {point.Samples ? (
                <>
                  {series.map((s) => (
                    <div key={s.color}>
                      {s.name} <span>{count ? num(s.value(point)) : size(s.value(point)) + '/s'}</span>
                    </div>
                  ))}
                  {incomplete(point) && <small>采样不完整</small>}
                </>
              ) : (
                <div>缺少采样</div>
              )}
            </div>
          </div>
        )}
        <div className="axis">
          {Array.from({ length: ticks }, (_, i) => {
            const index = Math.round((i * last) / Math.max(1, ticks - 1))
            const at = x(index)
            if (index && index < last && (Math.min(at, 1000 - at) * plotWidth) / 1000 < spacing - 6)
              return null
            return (
              <span key={index} style={{ left: at / 10 + '%' }}>
                {format(rows[index].At)}
              </span>
            )
          })}
        </div>
      </div>
      {touched && point && zoom && (
        <div className="touch-action">
          <button className="link" onClick={() => zoom(point)}>
            查看此时段的流量归属
          </button>
          <button className="icon" aria-label="关闭读数" onClick={() => setSelectedAt(null)}>
            <X />
          </button>
        </div>
      )}
    </>
  )
}
