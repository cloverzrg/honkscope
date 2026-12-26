import { useState } from 'react'
import { CalendarDays } from 'lucide-react'
import { date, size, num, type CalendarData, type Day } from './api'

const amount = (day: Day) => day.Down + day.Up
const partial = (day: Day) => day.Partial > 0 || day.Samples + (day.Pending ? 1 : 0) < day.Expected
function coverage(day: Day, filtered: boolean) {
  if (!day.Samples && !day.Pending) return filtered ? '缺少采样' : '未同步'
  const count = num(day.Samples) + ' / ' + num(day.Expected) + (filtered ? ' 次采样' : ' 小时')
  return (partial(day) ? '不完整 · ' : '') + (day.Pending ? '当前小时等待同步 · ' : '') + count
}

export default function CalendarView({ data, open }: { data: CalendarData; open: (d: Day) => void }) {
  const { Days: days, Filtered: filtered } = data
  const [at, focus] = useState<number>()
  const today = days[days.length - 1]
  const active = days.find((d) => d.At === at) ?? today
  const positive = days
    .map(amount)
    .filter((n) => n > 0)
    .sort((a, b) => a - b)
  // Use quantiles so a single spike does not flatten the rest of the calendar.
  const levels = [1, 2, 3, 4].map((n) => positive[Math.floor((positive.length * n) / 5)])
  const months = new Map<string, Day[]>()
  for (const day of days) {
    const key = date(day.At, 'day').slice(0, 7)
    if (!months.has(key)) months.set(key, [])
    months.get(key)!.push(day)
  }

  return (
    <section className="card calendar">
      <div className="heading flex-wrap">
        <h2>
          <CalendarDays size={17} />
          {filtered ? '筛选后的连接采样' : 'Honk 全局用量'}
        </h2>
        <div className="heat-legend fine">
          <i className="missing" />
          缺失
          <i className="partial" />
          不完整
          <span>少</span>
          {[0, 1, 2, 3, 4, 5].map((n) => (
            <i key={n} data-heat={n} />
          ))}
          多
        </div>
      </div>
      <p className="fine mt-2">
        {filtered
          ? '仅统计符合筛选条件的连接采样。短连接可能漏采，开始采集前没有设备明细。'
          : '根据 Honk 每小时用量汇总。添加筛选条件后，日历显示连接采样量。'}
      </p>
      <div className="day-summary" aria-live="polite">
        <div>
          <strong>
            {date(active.At, 'day')} {active === today && '· 今天尚未结束'}
          </strong>
          <div className="fine">{coverage(active, filtered)}</div>
        </div>
        {(['合计', '下载', '上传'] as const).map((label, index) => (
          <div key={label}>
            <div className="fine">{label}</div>
            <strong>{active.Samples ? size([amount(active), active.Down, active.Up][index]) : '—'}</strong>
          </div>
        ))}
      </div>
      <div className="months">
        {Array.from(months, ([month, dates]) => {
          // The server defines the day in the panel time zone. Only derive its weekday here.
          const offset = (new Date(date(dates[0].At, 'day')).getUTCDay() + 6) % 7
          return (
            <div key={month}>
              <div className="heading">
                <h3>
                  {month.slice(0, 4)} 年 {Number(month.slice(5))} 月
                </h3>
                <span className="fine">
                  {dates.some((d) => d.Samples) ? size(dates.reduce((n, d) => n + amount(d), 0)) : '—'}
                </span>
              </div>
              <div className="week-grid">
                {'一二三四五六日'.split('').map((label) => (
                  <span key={label}>{label}</span>
                ))}
                {dates.map((d, i) => {
                  const label = date(d.At, 'day')
                  const value = amount(d)
                  const level = value > 0 ? 1 + levels.filter((cut) => value >= cut).length : 0
                  const description = [label, d.Samples ? size(value) : '', coverage(d, filtered)].join(' ')
                  return (
                    <button
                      key={d.At}
                      data-heat={level}
                      aria-label={description}
                      title={description}
                      style={{ gridColumnStart: i ? undefined : offset + 1 }}
                      className={
                        (!d.Samples && !d.Pending ? 'missing' : partial(d) ? 'partial' : '') +
                        (d === active ? ' current' : '')
                      }
                      disabled={d.Until <= d.At}
                      onFocus={() => focus(d.At)}
                      onMouseEnter={() => focus(d.At)}
                      onClick={() => open(d)}
                    >
                      {Number(label.slice(-2))}
                      <small>
                        {d.Samples
                          ? size(value, 0)
                              .replace(' ', '')
                              .replace(/([KMGT])B$/, '$1')
                          : '—'}
                      </small>
                    </button>
                  )
                })}
              </div>
            </div>
          )
        })}
      </div>
      <p className="fine mt-5">
        点击日期查看当天趋势与排行。颜色按每日总量在近 90 天中的相对高低分级。斜纹表示缺失，0 B
        表示已采样且无匹配流量。
      </p>
    </section>
  )
}
