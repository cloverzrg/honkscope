import { useMemo, useState } from 'react'
import useNarrow from './useNarrow'
import IPInfo from './IPInfo'
import { ArrowLeftRight, GitFork } from 'lucide-react'
import { num, siteType, size, type Term, type FlowMap, type FlowPath, type Metric } from './api'

type Column = 'Device' | 'Out' | 'Target'
type Node = { name: string; field: Column; total: number; top: number; height: number; color: string }
type Focus = { field: Column; name: string }
const titles = { Device: '设备', Out: '出站', Target: '目标' }
const colors = ['var(--Down)', 'var(--Up)', 'var(--blue)', 'var(--sand)', '#9c86cd', '#50a9ba']
const nameOf = (name: string) => name || '其他'
const value = (p: Pick<FlowPath, 'Down' | 'Up'>, metric: Metric) =>
  metric === 'down' ? p.Down : metric === 'up' ? p.Up : p.Down + p.Up

// Lay out the same triples in either order. Each column shares one byte scale.
function layout(data: FlowMap, metric: Metric, outFirst: boolean, compact: boolean) {
  const width = compact ? 354 : 986
  const x = compact ? [1, 144, 346] : [184, 460, 792]
  const bar = compact ? 7 : 10
  const fields: Column[] = outFirst ? ['Device', 'Out', 'Target'] : ['Device', 'Target', 'Out']
  const total = value(data.Selected, metric)
  const columns: Node[][] = fields.map((field, i) => {
    const sums = new Map<string, number>()
    for (const path of data.Paths) {
      const bytes = value(path, metric)
      if (bytes) sums.set(path[field], (sums.get(path[field]) ?? 0) + bytes)
    }
    return Array.from(sums, ([name, amount]) => ({
      field,
      name,
      total: amount,
      top: 0,
      height: 0,
      color: '',
    }))
      .sort((a, b) => b.total - a.total || a.name.localeCompare(b.name))
      .map((node, j) => ({ ...node, color: node.name ? colors[(j + i * 2) % colors.length] : 'var(--fine)' }))
  })
  const count = Math.max(...columns.map((col) => col.length))
  const height = Math.max(334, count * 60)
  const scale = (height - 44 - 40 * (count - 1)) / (total || 1)
  for (const nodes of columns) {
    const gap = (height - 44 - scale * total) / Math.max(1, nodes.length - 1)
    let y = 22 + (nodes.length === 1 ? gap / 2 : 0)
    for (const node of nodes) {
      node.top = y
      node.height = node.total * scale
      y += node.height + gap
    }
  }
  const links = columns.slice(0, 2).flatMap((sources, i) => {
    const destinations = columns[i + 1]
    const starts = destinations.map((d) => d.top)
    // Only adjacent pairs are combined. Reversing columns never invents a path.
    const amounts = new Map<string, Map<string, number>>()
    for (const path of data.Paths) {
      const from = path[fields[i]],
        to = path[fields[i + 1]]
      if (!amounts.has(from)) amounts.set(from, new Map())
      const row = amounts.get(from)!
      row.set(to, (row.get(to) ?? 0) + value(path, metric))
    }
    return sources.flatMap((source) => {
      let y = source.top
      return destinations.flatMap((dest, j) => {
        const amount = amounts.get(source.name)?.get(dest.name)
        if (!amount) return []
        const h = amount * scale
        const from = y + h / 2,
          to = starts[j] + h / 2
        y += h
        starts[j] += h
        const mid = (x[i] + bar + x[i + 1]) / 2
        return [
          {
            source,
            dest,
            amount,
            h,
            curve: `M ${x[i] + bar} ${from} C ${mid} ${from}, ${mid} ${to}, ${x[i + 1]} ${to}`,
          },
        ]
      })
    })
  })
  return { columns, links, height, total, fields, width, x, bar }
}

function short(name: string, max: number) {
  let length = 0,
    label = ''
  for (const ch of nameOf(name)) {
    length += ch.charCodeAt(0) > 255 ? 2 : 1
    if (length > max) return label + '…'
    label += ch
  }
  return label
}

interface Props {
  data: FlowMap
  metric: Metric
  setMetric: (metric: Metric) => void
  outFirst: boolean
  reverse: () => void
  group: boolean
  pick: (term: Term) => void
}

export default function FlowDiagram({ data, metric, setMetric, outFirst, reverse, group, pick }: Props) {
  const [focus, setFocus] = useState<Focus | null>(null)
  const compact = useNarrow()
  const { columns, links, height, total, fields, width, x, bar } = useMemo(
    () => layout(data, metric, outFirst, compact),
    [data, metric, outFirst, compact],
  )
  const deviceIP = (node: Node) =>
    node.field === 'Device' && Object.hasOwn(data.DeviceIPs, node.name)
      ? data.DeviceIPs[node.name]
      : undefined
  const labelFor = (node: Node) => deviceIP(node) || nameOf(node.name)
  const matches = (n: Node) => n.field === focus?.field && n.name === focus.name
  const active = columns.flat().find(matches)
  const info = active?.field === 'Target' && siteType(active.name) === 'IP' && data.TargetInfo?.[active.name]
  const select = (node: Node) => {
    const target = group && !siteType(node.name) ? 'domain' : 'target'
    if (node.name)
      pick({
        field: node.field === 'Device' ? 'device' : node.field === 'Out' ? 'out' : target,
        value: node.name,
        exclude: false,
        ip: deviceIP(node),
      })
  }
  const describe = (amount: number) => size(amount) + ' · ' + ((100 * amount) / total).toFixed(1) + '%'
  const expected = (data.To - data.From) / 5
  return (
    <section
      className="card flow-diagram"
      onPointerLeave={(e) => {
        if (e.pointerType === 'mouse') setFocus(null)
      }}
    >
      <div className="heading flex-wrap">
        <h2>
          <GitFork size={17} />
          {fields.map((k) => titles[k]).join(' → ')}
        </h2>
        <div className="flex gap-2 items-center flex-wrap">
          <button className="date-btn" onClick={reverse}>
            <ArrowLeftRight size={14} />
            切换顺序
          </button>
          <div className="seg">
            {(['total', 'down', 'up'] as const).map((m, i) => (
              <button
                key={m}
                aria-pressed={metric === m}
                className={metric === m ? 'on' : ''}
                onClick={() => setMetric(m)}
              >
                {['合计', '下载', '上传'][i]}
              </button>
            ))}
          </div>
        </div>
      </div>
      <div className="flow-readout">
        {active ? (
          <>
            <strong>
              {titles[active.field]} · {labelFor(active)}
            </strong>
            {info && <IPInfo ip={active.name} info={info} />}
            <span>{describe(active.total)}</span>
            {active.name && (
              <button className="link" onClick={() => select(active)}>
                筛选此项
              </button>
            )}
            <button className="link" onClick={() => setFocus(null)}>
              取消
            </button>
          </>
        ) : (
          <>
            <strong>命中采样 · {data.FlowStats.Samples ? size(total) : '—'}</strong>
            <span>点击节点筛选，轻触或悬停查看占比</span>
          </>
        )}
      </div>
      {!total ? (
        <div className="blank">{data.FlowStats.Samples ? '当前条件下无匹配流量' : '此时段缺少连接采样'}</div>
      ) : (
        <div className="flow-scroll" role="region" aria-label="流量路径" tabIndex={0}>
          <svg viewBox={`0 0 ${width} ${height}`} aria-label="连接采样流向图" role="group">
            {links.map(({ source, dest, amount, h, curve }, i) => (
              <path
                key={i}
                d={curve}
                fill="none"
                stroke={source.color}
                strokeWidth={Math.max(h, 0.5)}
                opacity={!active ? 0.33 : matches(source) || matches(dest) ? 0.7 : 0.08}
              >
                <title>
                  {labelFor(source)} → {labelFor(dest)} · {describe(amount)}
                </title>
              </path>
            ))}
            {columns.map((col, i) =>
              col.map((node) => {
                const y = node.top + node.height / 2
                const left = compact ? i === 2 : i === 0
                const padding = compact ? 5 : 12
                const label = left ? x[i] - padding : x[i] + bar + padding
                const hit = compact ? 113 : 192
                const inspect = () => setFocus({ field: node.field, name: node.name })
                return (
                  <g
                    key={node.field + node.name}
                    className="flow-node"
                    role="button"
                    tabIndex={0}
                    aria-label={titles[node.field] + ' ' + labelFor(node) + ' ' + describe(node.total)}
                    onFocus={inspect}
                    onPointerEnter={(e) => {
                      if (e.pointerType === 'mouse') inspect()
                    }}
                    onClick={(e) => {
                      if (e.nativeEvent instanceof PointerEvent && e.nativeEvent.pointerType === 'touch')
                        inspect()
                      else select(node)
                    }}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter' || e.key === ' ') {
                        e.preventDefault()
                        select(node)
                      }
                    }}
                  >
                    <rect
                      x={x[i]}
                      y={y - Math.max(3, node.height) / 2}
                      width={bar}
                      height={Math.max(3, node.height)}
                      rx={3}
                      fill={node.color}
                    />
                    <rect
                      x={left ? x[i] + bar - hit : x[i]}
                      y={y - 19}
                      width={hit}
                      height={38}
                      fill="transparent"
                    />
                    <g textAnchor={left ? 'end' : 'start'} className="flow-text">
                      <text x={label} y={y - 2} fill="var(--text)">
                        {short(labelFor(node), compact ? 13 : 18)}
                      </text>
                      <text x={label} y={y + 14} fontSize={12} fill="var(--muted)">
                        {size(node.total)}
                      </text>
                    </g>
                  </g>
                )
              }),
            )}
          </svg>
        </div>
      )}
      <div className="fine mt-3">
        连接采样 {num(data.FlowStats.Samples)} / {num(expected)} 次
        {data.FlowStats.Partial > 0 && ' · ' + num(data.FlowStats.Partial) + ' 次不完整'}
        {' · '}每列最多展示前 10 项，其余并入「其他」。连线表示相邻两列的合计。
      </div>
    </section>
  )
}
