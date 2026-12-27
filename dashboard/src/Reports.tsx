import { useState } from 'react'
import { CheckCircle2, CircleAlert, Database, HardDrive, ChevronRight, ChevronLeft } from 'lucide-react'
import {
  date,
  duration,
  healthy,
  jobNames,
  num,
  size,
  stateNames,
  type Breakdown,
  type History,
  type Incident,
  type Job,
  type Period,
  type Status,
} from './api'

function Table({
  titles,
  numeric,
  rows,
  empty = '此时段没有记录',
}: {
  titles: string[]
  numeric: number[]
  rows: React.ReactNode[][]
  empty?: string
}) {
  const [p, setPage] = useState(0)
  const max = Math.ceil(rows.length / 48)
  const page = Math.max(0, Math.min(p, max - 1))
  return !rows.length ? (
    <div className="blank">{empty}</div>
  ) : (
    <>
      <div className="table-scroll" key={page}>
        <table>
          <thead>
            <tr>
              {titles.map((t, j) => (
                <th key={t} scope="col" className={numeric.includes(j) ? 'number' : undefined}>
                  {t}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.slice(page * 48, page * 48 + 48).map((r, i) => (
              <tr key={i}>
                {r.map((v, j) => (
                  <td key={j} className={numeric.includes(j) ? 'number' : undefined}>
                    {v}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {max > 1 && (
        <div className="pager">
          <button className="icon" disabled={!page} onClick={() => setPage(page - 1)} aria-label="上一页">
            <ChevronLeft />
          </button>
          {page + 1} / {max}
          <button
            className="icon"
            disabled={page === max - 1}
            onClick={() => setPage(page + 1)}
            aria-label="下一页"
          >
            <ChevronRight />
          </button>
        </div>
      )}
    </>
  )
}
const dnsNames: Record<string, string> = {
  cache_hit: '缓存命中',
  cache_miss: '缓存未命中',
  cache_stale: '过期缓存',
  outcome_positive: '正向应答',
  outcome_nodata: '无记录',
  outcome_nxdomain: '域名不存在',
  outcome_servfail: '服务器失败',
  outcome_rejected: '已拒绝',
  outcome_error: '其他错误',
}

export function Report({ data, j, dns }: { data: Breakdown; j: Job; dns: boolean }) {
  const rows = data.Rows ?? []
  const values = Object.fromEntries(rows.map((r) => [r.Name, r.Connections]))
  const hit = values.cache_hit ?? 0,
    miss = values.cache_miss ?? 0
  const outcomes = rows.filter((r) => r.Name.startsWith('outcome_')).reduce((a, v) => a + v.Connections, 0)
  const expected = Math.floor((data.To - data.From) / j.Seconds)
  const empty = !j.Success ? '尚未开始采集' : data.Samples ? '未记录到计数变化' : '此时段缺少采样'
  return (
    <>
      {dns && (
        <div className="metrics">
          {[
            ['缓存命中率', hit + miss ? ((hit * 100) / (hit + miss)).toFixed(1) + '%' : '—'],
            ['缓存命中', num(hit)],
            ['缓存未命中', num(miss)],
            ['查询结果', num(outcomes)],
          ].map(([k, v]) => (
            <div className="card metric" key={k}>
              <span>{k}</span>
              <strong>{data.Samples ? v : '—'}</strong>
            </div>
          ))}
        </div>
      )}
      <section className="card report">
        <div className="heading">
          <h2>{dns ? 'DNS 查询明细' : '规则流量'}</h2>
          <span className="fine">
            采样 {data.Samples} / {expected} 次
          </span>
        </div>
        {dns ? (
          <Table
            titles={['指标', '计数器', '次数']}
            numeric={[2]}
            empty={empty}
            rows={rows.map((r) => [dnsNames[r.Name] ?? r.Name, r.Name, num(r.Connections)])}
          />
        ) : (
          <Table
            titles={['匹配规则', '出站', '下载', '上传', '版本 / ID']}
            numeric={[2, 3]}
            empty={empty}
            rows={rows.map((r) => [
              <span className="expr">{r.Name}</span>,
              r.Out,
              size(r.Down),
              size(r.Up),
              r.Version + ' / ' + r.ID,
            ])}
          />
        )}
      </section>
      <details className="fine report-note">
        <summary>{dns ? '全局 DNS 统计' : '用户态规则流量'} · 统计说明</summary>
        <p>
          {dns
            ? '缓存命中率按命中数除以命中与未命中之和计算。'
            : '规则只统计 honk 可跟踪的用户态流量。不同规则版本分别记账。'}
        </p>
        采集起点 {date(j.First, 'full')} · 分钟汇总 · 仅列出有变化的计数器
      </details>
    </>
  )
}

function fillHours(rows: Period[], now: number) {
  const periods = new Map(rows.map((h) => [h.At, h]))
  const latest = Math.floor(now / 3600) * 3600
  const oldest = rows[rows.length - 1]?.At ?? latest
  const result: Period[] = []
  for (let t = latest; t >= oldest; t -= 3600) {
    result.push(periods.get(t) ?? { At: t, Hours: 0, Down: 0, Up: 0, Connections: 0, Errors: 0 })
  }
  return result
}

export function Usage({ history, now }: { history: History; now: number }) {
  const [hourly, setHourly] = useState(false)
  const rows = hourly ? fillHours(history.Hourly ?? [], now) : (history.Daily ?? [])
  return (
    <>
      <div className="notice neutral">
        <Database size={15} />
        全局用量来自 honk 原生小时记录。缺失小时留空，当前小时尚未结束。此处用量独立统计。
      </div>
      <section className="card report">
        <div className="heading">
          <h2>全局用量</h2>
          <div className="seg">
            <button aria-pressed={!hourly} className={!hourly ? 'on' : ''} onClick={() => setHourly(false)}>
              每日
            </button>
            <button aria-pressed={hourly} className={hourly ? 'on' : ''} onClick={() => setHourly(true)}>
              每小时
            </button>
          </div>
        </div>
        <Table
          key={String(hourly)}
          titles={[hourly ? '小时' : '日期', '下载', '上传', '合计', '连接数', '已同步']}
          numeric={[1, 2, 3, 4, 5]}
          rows={rows.map((p) => [
            date(p.At, hourly ? 'full' : 'day'),
            ...(p.Hours
              ? [size(p.Down), size(p.Up), size(p.Down + p.Up), num(p.Connections), p.Hours + ' 小时']
              : ['—', '—', '—', '—', p.At === Math.floor(now / 3600) * 3600 ? '等待同步' : '缺失']),
          ])}
        />
      </section>
      <section className="card report">
        <div className="heading">
          <h2>重启与计数重置归档</h2>
        </div>
        <Table
          titles={['最后成功读取', '出站', '累计下载', '累计上传', '连接数', '错误', '计数起点']}
          numeric={[2, 3, 4, 5]}
          empty="暂未检测到出站计数周期变化"
          rows={(history.Archives ?? []).map((a) => [
            date(a.At, 'full'),
            a.Out,
            size(a.Down),
            size(a.Up),
            num(a.Connections),
            num(a.Errors),
            a.Epoch,
          ])}
        />
      </section>
      <section className="card report">
        <div className="heading">
          <h2>断线区间增量</h2>
          <span className="fine">最近 500 条</span>
        </div>
        <Table
          titles={['起止时间', '来源', '出站或指标', '下载', '上传', '计数', '错误']}
          numeric={[3, 4, 5, 6]}
          empty="没有需要单列的断线增量"
          rows={(history.Gaps ?? []).map((a) => [
            date(a.Start) + ' — ' + date(a.At),
            jobNames[a.Kind],
            a.Out || '全局',
            size(a.Down),
            size(a.Up),
            num(a.Connections),
            num(a.Errors),
          ])}
        />
      </section>
    </>
  )
}

export function Collection({ status, incidents, zone }: { status: Status; incidents: Incident[]; zone: string }) {
  const { jobs, ipDatabase } = status
  return (
    <>
      <section className="card report">
        <div className="heading">
          <h2>采集任务</h2>
          <span className="fine">
            {jobs.filter(healthy).length} / {jobs.length} 正常
          </span>
        </div>
        <div className="jobs">
          {jobs
            .toSorted((a, b) => Number(healthy(a)) - Number(healthy(b)))
            .map((j) => (
              <div className="job" key={j.Kind}>
                <div className="job-title">
                  <h3>{jobNames[j.Kind]}</h3>
                  <span className={`state ${healthy(j) ? 'good' : 'warn'}`}>
                    {healthy(j) ? <CheckCircle2 /> : <CircleAlert />}
                    {j.Truncated && j.State === 'ok' ? '结果截断' : stateNames[j.State]}
                  </span>
                </div>
                <div className="job-grid">
                  <span>
                    周期<b>{duration(j.Seconds)}</b>
                  </span>
                  <span>
                    上次尝试<b>{date(j.Attempt)}</b>
                  </span>
                  <span>
                    上次成功<b>{date(j.Success)}</b>
                  </span>
                  <span>
                    {j.Kind === 'active' ? '上次连接数' : '记录数'}
                    <b>{j.Success ? num(j.Kind === 'active' ? j.Active : j.Records) : '—'}</b>
                  </span>
                  <span>
                    首次成功<b>{date(j.First)}</b>
                  </span>
                </div>
                {j.Kind === 'flows' && j.Success > 0 && (
                  <p className="fine">
                    连接可见性 {j.Visibility || '未知'} · 列表{j.Truncated ? '已截断' : '未截断'} · 单次上限
                    1,000 条
                  </p>
                )}
                {j.Message && <p className="warn">{j.Message}</p>}
              </div>
            ))}
        </div>
        <p className="fine mt-3">
          本地 IP 库 ·{' '}
          <a
            className="underline underline-offset-2"
            href="https://github.com/metowolf/qqwry.dat"
            target="_blank"
            rel="noreferrer"
          >
            纯真 IP（metowolf/qqwry.dat）
          </a>
          {' · '}
          {ipDatabase.Version || (ipDatabase.Failed ? '尚未下载' : '加载中…')}
          {ipDatabase.Failed ? <span className="warn"> · 更新失败，稍后重试</span> : ' · 每日检查更新'}
        </p>
        {ipDatabase.Sources?.map((source) => (
          <p key={source.Name} className="fine mt-1">
            <a className="underline underline-offset-2" href="https://github.com/sapics/ip-location-db" target="_blank" rel="noreferrer">
              {({ 'dbip-city-ipv4.mmdb': 'DB-IP IPv4', 'dbip-city-ipv6.mmdb': 'DB-IP IPv6', 'iptoasn-asn.mmdb': 'IPtoASN' } as Record<string, string>)[source.Name] || source.Name}
            </a>
            {' · '}{source.Version || (source.Failed ? '尚未下载' : '加载中…')}
            {source.Failed ? <span className="warn"> · 更新失败，稍后重试</span> : ' · 每日检查更新'}
          </p>
        ))}
      </section>
      <section className="card report">
        <div className="heading">
          <h2>采集异常记录</h2>
          <span className="fine">最近 100 条</span>
        </div>
        <Table
          titles={['采集任务', '首次失败', '末次失败', '失败次数', '最近原因', '恢复时间']}
          numeric={[3]}
          empty="暂无采集异常记录"
          rows={incidents.map((event) => [
            jobNames[event.Kind],
            date(event.Started, 'full'),
            date(event.LastFailure, 'full'),
            num(event.Failures),
            <span className="expr">{event.Message}</span>,
            event.Recovered ? date(event.Recovered, 'full') : <span className="warn">尚未恢复</span>,
          ])}
        />
      </section>
      <section className="card report">
        <h2>
          <HardDrive size={17} />
          数据保留
        </h2>
        <p className="fine mt-3">
          5 秒明细保留 7 天。分钟汇总、全局用量和归档保留 90 天。时间按 {zone} 显示。
        </p>
      </section>
    </>
  )
}
