import { useEffect, useState } from 'react'
import {
  ArrowDownLeft,
  ArrowLeft,
  ArrowUpRight,
  Ban,
  Check,
  ChevronRight,
  CircleAlert,
  Copy,
  Filter,
  Globe2,
  Laptop,
  Network,
  X,
} from 'lucide-react'
import {
  num,
  size,
  toggleTerm,
  type Term,
  type Filters,
  type Inspector,
  type Site,
  type Traffic,
} from './api'
import { ListCard } from './Traffic'
import Modal from './Modal'
import useNarrow from './useNarrow'

type Props = {
  r: Traffic
  filters: Filters
  displayed: Filters
  inspector: Inspector
  pending: boolean
  error: string
  retry: () => void
  inspect: (next: Inspector) => void
  expand: (domain: string) => void
  paginate: (page: number) => void
  change: (next: Filters) => void
  pick: (term: Term) => void
}

function CopyTarget({ name }: { name: string }) {
  const [state, setState] = useState<'copied' | 'manual'>()
  useEffect(() => {
    if (state !== 'copied') return
    const timer = window.setTimeout(() => setState(undefined), 1800)
    return () => clearTimeout(timer)
  }, [state])
  async function copy() {
    try {
      await navigator.clipboard.writeText(name)
      setState('copied')
    } catch {
      // Clipboard writes may be unavailable on a local HTTP deployment.
      setState('manual')
    }
  }
  return (
    <>
      <button
        className="icon copy-target"
        title={state === 'copied' ? '已复制' : '复制完整目标'}
        aria-label={(state === 'copied' ? '已复制 ' : '复制 ') + name}
        onClick={copy}
      >
        {state === 'copied' ? <Check className="good" /> : <Copy />}
      </button>
      {state === 'manual' && (
        <Modal className="picker card" label="手动复制" close={() => setState(undefined)}>
          <div className="picker-body">
            <div className="heading">
              <h2>手动复制</h2>
              <button className="icon" aria-label="关闭" onClick={() => setState(undefined)}>
                <X />
              </button>
            </div>
            <p className="fine">浏览器无法直接写入剪贴板，请复制下方内容。</p>
            <input aria-label="完整目标" readOnly value={name} onFocus={(e) => e.currentTarget.select()} />
          </div>
        </Modal>
      )}
    </>
  )
}

function SiteActions({ site, filters, change }: { site: Site } & Pick<Props, 'filters' | 'change'>) {
  const selected = filters.terms.find((t) => t.field === site.field && t.value === site.value)
  const full = !selected && filters.terms.length >= 64
  return (
    <div className="site-actions">
      {[false, true].map((exclude) => (
        <button
          key={String(exclude)}
          className="link"
          disabled={full}
          aria-pressed={selected?.exclude === exclude}
          onClick={() => change({ ...filters, terms: toggleTerm(filters.terms, { ...site, exclude }) })}
        >
          {exclude ? <Ban size={13} /> : <Filter size={13} />}
          {selected?.exclude === exclude && '取消'}
          {exclude ? '排除' : '包含'}此项
        </button>
      ))}
      {full && <span className="fine">最多 64 项</span>}
    </div>
  )
}

function siteType(name: string) {
  if (name === '未知目标') return '未知'
  if (name.includes(':') || /^\d+(\.\d+){3}$/.test(name)) return 'IP'
  return ''
}

export default function Sites({
  r,
  filters,
  displayed,
  inspector,
  pending,
  error,
  retry,
  inspect,
  expand,
  paginate,
  change,
  pick,
}: Props) {
  const narrow = useNarrow()
  const { site } = inspector
  const grouped = displayed.group && !displayed.expand
  const down = displayed.sort === 'down'
  const metric = down ? 'Down' : 'Up'
  const denominator = r.Selected[metric]
  const coverage = r.FlowStats
  const sampled = coverage.Samples > 0
  const expected = (r.To - r.From) / 5
  const incomplete = coverage.Samples < expected || coverage.Partial > 0
  const empty = sampled ? '当前条件下无匹配流量' : '此时段缺少连接采样'
  const reset = () => inspect({ site: null, page: 0 })
  const devices = (
    <ListCard
      field="device"
      title="来源设备"
      icon={Laptop}
      rows={pending ? [] : r.Devices}
      count={r.DeviceCount}
      page={r.DevicePage}
      action={
        site ? (
          <button className="icon" aria-label="关闭站点详情" onClick={reset}>
            <X />
          </button>
        ) : pending ? (
          <span className="fine">更新中…</span>
        ) : undefined
      }
      description={
        <div className="device-scope">
          {site ? (
            <>
              <div className="scope-title">
                <strong>{site.value}</strong>
                {!pending && <span className="fine">{num(r.DeviceCount)} 台设备</span>}
              </div>
              <SiteActions site={site} filters={filters} change={change} />
            </>
          ) : (
            <span className="fine">当前筛选范围 · 选择站点查看对应设备</span>
          )}
        </div>
      }
      placeholder={pending ? error || '正在读取设备…' : sampled ? '未采样到相关设备' : empty}
      filters={displayed}
      pick={pick}
      paginate={(_, page) => inspect({ site, page })}
    />
  )
  return (
    <>
      <section className="card site-summary" aria-label="当前筛选的连接采样">
        {(
          [
            ['命中采样', size(r.Selected.Down + r.Selected.Up), Network, 'brand'],
            ['下载流量', size(r.Selected.Down), ArrowDownLeft, 'Down'],
            ['上传流量', size(r.Selected.Up), ArrowUpRight, 'Up'],
            [
              displayed.expand ? '域内目标数' : grouped ? '站点数' : '目标数',
              num(r.TargetCount),
              Globe2,
              'blue',
            ],
          ] as const
        ).map(([label, amount, Icon, color]) => (
          <div key={label}>
            <span>
              <Icon size={16} style={{ color: 'var(--' + color + ')' }} />
              {label}
            </span>
            <strong>{sampled ? amount : '—'}</strong>
          </div>
        ))}
      </section>
      {incomplete && (
        <div className="notice">
          <CircleAlert size={15} />
          {!sampled
            ? empty
            : '连接采样覆盖 ' +
              num(coverage.Samples) +
              ' / ' +
              num(expected) +
              '，其中 ' +
              num(coverage.Partial) +
              ' 次不完整。仅展示已采集的流量。'}
        </div>
      )}
      <div className="site-layout">
        <section className="card site-list">
          <div className="heading">
            {displayed.expand ? (
              <button className="link back-domain" onClick={() => expand('')}>
                <ArrowLeft size={15} />
                <span>{displayed.expand} · 返回主域名</span>
              </button>
            ) : (
              <h2>
                <Globe2 size={17} />
                {grouped ? '站点清单' : '原始目标'}
              </h2>
            )}
            <span className="fine">{num(r.TargetCount)} 项</span>
          </div>
          {!r.Targets.length ? (
            <div className="blank">{empty}</div>
          ) : (
            <div className="site-scroll" key={r.TargetPage}>
              <table>
                <thead>
                  <tr>
                    <th>{grouped ? '主域名或 IP' : '域名或 IP'}</th>
                    {(['down', 'up'] as const).map((sort) => (
                      <th scope="col" key={sort} aria-sort={displayed.sort === sort ? 'descending' : undefined}>
                        <button onClick={() => change({ ...filters, sort })}>
                          {sort === 'down' ? '下载' : '上传'}
                          {displayed.sort === sort && ' ↓'}
                        </button>
                      </th>
                    ))}
                    <th>{down ? '下载' : '上传'}占比</th>
                  </tr>
                </thead>
                <tbody>
                  {r.Targets.map((row) => {
                    const name = row.Name
                    const kind = siteType(name)
                    const canExpand = grouped && !kind
                    const field = canExpand ? 'domain' : 'target'
                    const selected = site?.field === field && site.value === name
                    const share = denominator ? (row[metric] / denominator) * 100 : 0
                    return (
                      <tr key={name} className={selected ? 'chosen-site' : ''}>
                        <td>
                          <div className="site-name">
                            {canExpand && (
                              <button
                                className="icon expand-site"
                                aria-label={'展开 ' + name}
                                title="查看原始目标"
                                onClick={() => expand(name)}
                              >
                                <ChevronRight />
                              </button>
                            )}
                            {kind === 'IP' && <span className="subtle">IP</span>}
                            <button
                              className="inspect-site"
                              aria-pressed={selected}
                              title={'查看 ' + name + ' 的来源设备'}
                              onClick={() =>
                                selected ? reset() : inspect({ site: { field, value: name }, page: 0 })
                              }
                            >
                              {name}
                            </button>
                            {kind !== '未知' && <CopyTarget name={name} />}
                          </div>
                        </td>
                        <td>{size(row.Down, 1)}</td>
                        <td>{size(row.Up, 1)}</td>
                        <td>
                          <div className="site-share">
                            <i>
                              <b style={{ width: share + '%', background: 'var(--' + metric + ')' }} />
                            </i>
                            {denominator
                              ? share > 0 && share < 0.1
                                ? '<0.1%'
                                : share.toFixed(1) + '%'
                              : '—'}
                          </div>
                        </td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            </div>
          )}
          {r.TargetCount > 100 && (
            <div className="pager">
              <button className="link" disabled={r.TargetPage < 1} onClick={() => paginate(r.TargetPage - 1)}>
                上一页
              </button>
              {r.TargetPage + 1} / {Math.ceil(r.TargetCount / 100)}
              <button
                className="link"
                disabled={(r.TargetPage + 1) * 100 >= r.TargetCount}
                onClick={() => paginate(r.TargetPage + 1)}
              >
                下一页
              </button>
            </div>
          )}
        </section>
        {narrow && site && !(filters.expand && site.field === 'domain') ? (
          <Modal className="device-dialog" label="来源设备" close={reset}>
            {devices}
            {pending && error && (
              <button className="link w-full pb-4" onClick={retry}>
                重试
              </button>
            )}
          </Modal>
        ) : (
          devices
        )}
      </div>
      <div className="fine footnote">
        按实际出站的连接采样统计，短连接可能漏采。占比按当前筛选命中的{down ? '下载' : '上传'}量计算。
        {' · '}
        {r.Resolution === 5 ? '5 秒明细' : '分钟汇总'} · 采样 {num(coverage.Samples)} / {num(expected)} 次
      </div>
    </>
  )
}
