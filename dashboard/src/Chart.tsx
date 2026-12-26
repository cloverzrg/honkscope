import { useState } from 'react'
import { ChartNoAxesCombined, Maximize2 } from 'lucide-react'
import { date, duration, size, type Point, type Traffic } from './api'

type Key = 'Down' | 'Up'
const keys: Key[] = ['Down', 'Up']
const rate = (p: Point, k: Key) => (p.Samples ? p[k] / (p.Samples * 5) : 0)
function ceiling(n: number) {
  const order = 10 ** Math.floor(Math.log10(n || 1))
  return ([1, 2, 2.5, 4, 5, 8, 10].find((x) => x * order >= n) ?? 10) * order
}
function segments(rows: Point[]) {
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
  const [hover, setHover] = useState<number | null>(null)
  const [compare, setCompare] = useState(false)
  const selectable = compact && r.SelectedTrend !== null
  const sampled = selectable && !compare
  const rows = sampled && r.SelectedTrend ? r.SelectedTrend : r.Trend
  const source = sampled ? '命中采样' : '出站'
  const max = ceiling(Math.max(1, ...rows.flatMap((p) => keys.map((k) => rate(p, k)))))
  const valid = segments(rows)
  const x = (i: number) => (rows.length === 1 ? 500 : (i / (rows.length - 1)) * 1000)
  const y = (i: number, k: Key) => 200 - (rate(rows[i], k) / max) * 197
  const peak = rows.reduce<Point | undefined>(
    (best, p) => (p.Samples && (!best || rate(p, 'Down') > rate(best, 'Down')) ? p : best),
    undefined,
  )
  const label = r.Step < 60 ? 'hms' : r.Step >= 43200 ? 'day' : r.Step >= 900 ? 'short' : 'hm'
  const point = hover === null ? null : rows[hover]
  const pos = hover === null ? 0 : x(hover) / 10
  const format = (t: number) =>
    label === 'short'
      ? date(t, label).slice(0, 11)
      : label === 'day'
        ? date(t, label).slice(5)
        : date(t, label)
  const canZoom = rows.length > 1
  const heading = selectable ? (
    <div className="seg trend-source">
      <button className={sampled ? 'on' : ''} onClick={() => setCompare(false)}>
        命中采样
      </button>
      <button className={!sampled ? 'on' : ''} onClick={() => setCompare(true)}>
        出站计数
      </button>
    </div>
  ) : (
    <h2>{rows.length === 1 ? '区间流量' : '流量趋势'}</h2>
  )
  if (rows.length === 1 && valid.length) {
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
      {!valid.length ? (
        <div className="blank graph-empty">
          <ChartNoAxesCombined size={30} />
          此时段缺少{sampled ? '连接' : '出站'}采样
        </div>
      ) : (
        <div className="plot">
          {[0, 1, 2, 3, 4].map((i) => (
            <div key={i} className="guide" style={{ top: i * 25 + '%' }}>
              <span>{i === 4 ? '0' : size((max * (4 - i)) / 4, 1) + '/s'}</span>
            </div>
          ))}
          <svg
            className="graph"
            viewBox="0 0 1000 200"
            preserveAspectRatio="none"
            aria-label={source + '上传和下载速率'}
          >
            <defs>
              {keys.map((k) => (
                <linearGradient id={k} key={k} x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0%" stopColor={`var(--${k})`} stopOpacity=".26" />
                  <stop offset="100%" stopColor={`var(--${k})`} stopOpacity=".015" />
                </linearGradient>
              ))}
            </defs>
            {keys.map((k) =>
              valid.map((ids) => {
                const line = 'M' + ids.map((i) => `${x(i)},${y(i, k)}`).join(' L')
                const start = x(ids[0]),
                  end = x(ids[ids.length - 1])
                return (
                  <g key={k + ids[0]}>
                    <path d={line + ` L${end},200 L${start},200 Z`} fill={`url(#${k})`} />
                    <path
                      d={ids.length === 1 ? `M${start - 2},${y(ids[0], k)}h4` : line}
                      stroke={`var(--${k})`}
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
              style={{
                left: (i ? (x(i - 1) + x(i)) / 20 : 0) + '%',
                right: (i === rows.length - 1 ? 0 : 100 - (x(i) + x(i + 1)) / 20) + '%',
              }}
              aria-label={
                date(p.At) + (p.Samples ? ' 下载 ' + size(p.Down) + ' 上传 ' + size(p.Up) : ' 缺少采样')
              }
              onMouseEnter={() => setHover(i)}
              onMouseLeave={() => setHover(null)}
              onFocus={() => setHover(i)}
              onBlur={() => setHover(null)}
              onClick={() => {
                setHover(null)
                zoom(p)
              }}
            />
          ))}
          {point && hover !== null && (
            <div className="cross" style={{ left: pos + '%' }}>
              {point.Samples > 0 &&
                keys.map((k) => (
                  <b key={k} style={{ top: y(hover, k) / 2 + '%', background: `var(--${k})` }} />
                ))}
              <div className={`tip ${pos > 55 ? 'right-tip' : ''}`}>
                <strong>{date(point.At)}</strong>
                {point.Samples ? (
                  <>
                    <div>
                      下载 <span>{size(rate(point, 'Down'))}/s</span>
                    </div>
                    <div>
                      上传 <span>{size(rate(point, 'Up'))}/s</span>
                    </div>
                    {point.Partial || point.Samples * 5 < point.Until - point.At ? (
                      <small>采样不完整</small>
                    ) : null}
                  </>
                ) : (
                  <div>缺少采样</div>
                )}
              </div>
            </div>
          )}
          <div className="axis">
            {Array.from({ length: Math.min(6, rows.length) }, (_, i) => (
              <span key={i}>
                {format(rows[Math.round((i * (rows.length - 1)) / Math.min(5, rows.length - 1))].At)}
              </span>
            ))}
          </div>
        </div>
      )}
      <div className="footline">
        <span className="flex gap-2 items-center">
          <Maximize2 size={13} />
          {canZoom ? '点击曲线查看该时段的流量归属' : '当前为最小统计区间'}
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
