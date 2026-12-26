import { useEffect, useRef, useState } from 'react'
import { Ban, Check, ChevronDown, Globe2, Laptop, Route, Search, X } from 'lucide-react'
import { api, toggleTerm, Unauthorized, type Field, type Filters, type Term } from './api'

const labels = { device: '设备', out: '出站', target: '原始目标', domain: '主域名', keyword: '域名关键词' }
const icons = { device: Laptop, out: Route, target: Globe2, domain: Globe2, keyword: Search }

type Option = { Name: string; IP?: string }

interface Props {
  filters: Filters
  change: (filters: Filters) => void
  exit: () => void
}

function Picker({ field, filters, change, close, exit }: Props & { field: Field; close: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const [terms, setTerms] = useState(filters.terms)
  const [input, setInput] = useState('')
  const [result, setResult] = useState<{ search: string; rows: Option[] }>()
  const [error, setError] = useState('')
  const search = input.trim()
  const keyword = field === 'keyword'
  const options = result?.search === search ? result.rows : undefined
  const chosen = terms.filter((t) => t.field === field)
  const select = (value: string, exclude: boolean) => {
    setTerms(toggleTerm(terms, { field, value, exclude }))
    if (keyword) setInput('')
  }
  useEffect(() => {
    const el = dialog.current!
    el.showModal()
    return () => el.close()
  }, [])
  useEffect(() => {
    if (keyword) return
    const ctrl = new AbortController()
    const timer = setTimeout(
      async () => {
        try {
          const rows = await api<Option[]>(
            'options?' + new URLSearchParams({ field, search }),
            undefined,
            ctrl.signal,
          )
          if (!ctrl.signal.aborted) {
            setResult({ search, rows })
            setError('')
          }
        } catch (e) {
          if (ctrl.signal.aborted) return
          if (e instanceof Unauthorized) exit()
          else setError('无法读取筛选项')
        }
      },
      search ? 180 : 0,
    )
    return () => {
      clearTimeout(timer)
      ctrl.abort()
    }
  }, [field, search, keyword, exit])

  const apply = () => {
    change({ ...filters, terms })
    close()
  }
  const pending = keyword && search && !chosen.some((t) => t.value === search.toLowerCase())
  const choices: Option[] = keyword ? (pending ? [{ Name: search.toLowerCase() }] : []) : (options ?? [])
  return (
    <dialog
      className="picker card"
      ref={dialog}
      aria-label={'筛选' + labels[field]}
      onCancel={close}
      onClick={(e) => {
        if (e.target === e.currentTarget) close()
      }}
    >
      <div className="picker-body">
        <div className="heading">
          <h2>{labels[field]}筛选</h2>
          <button className="icon" onClick={close} aria-label="关闭">
            <X />
          </button>
        </div>
        <input
          type="search"
          aria-label={'搜索' + labels[field]}
          placeholder={
            keyword ? '输入域名中的文字' : field === 'device' ? '搜索设备 IP 或 MAC' : '搜索' + labels[field]
          }
          maxLength={120}
          value={input}
          onChange={(e) => setInput(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && pending && !e.nativeEvent.isComposing)
              select(search.toLowerCase(), false)
          }}
        />
        <p className="fine">
          {keyword
            ? '按原始域名匹配，忽略大小写。可添加多个关键词。'
            : '可多选，排除优先。显示近 90 天内的前 50 个匹配项。'}
        </p>
        {chosen.length > 0 && <Chips terms={chosen} remove={(t) => setTerms(toggleTerm(terms, t))} />}
        <div className="choice-list">
          {error && <p className="warn">{error}</p>}
          {!keyword && !options?.length && !error && (
            <p className="fine">{options ? '没有匹配项' : '正在搜索…'}</p>
          )}
          {choices.map(({ Name: value, IP: ip }) => {
            const picked = chosen.find((t) => t.value === value)
            return (
              <div key={value} className="choice">
                <span title={value}>
                  {ip && ip !== value ? (
                    <>
                      {ip}
                      <small>{value}</small>
                    </>
                  ) : (
                    value
                  )}
                </span>
                <button aria-pressed={picked?.exclude === false} onClick={() => select(value, false)}>
                  <Check size={14} />
                  包含
                </button>
                <button aria-pressed={picked?.exclude === true} onClick={() => select(value, true)}>
                  <Ban size={13} />
                  排除
                </button>
              </div>
            )
          })}
        </div>
        <div className="heading">
          <button className="link" onClick={() => setTerms(terms.filter((t) => t.field !== field))}>
            清空此项
          </button>
          {terms.length > 64 && <span className="warn">最多 64 项</span>}
          <button className="primary" disabled={terms.length > 64 || !!pending} onClick={apply}>
            应用筛选
          </button>
        </div>
      </div>
    </dialog>
  )
}

function Chips({ terms, remove }: { terms: Term[]; remove: (term: Term) => void }) {
  return terms.map((t) => (
    <button
      key={t.field + ':' + t.value}
      title={t.value}
      className={'chip' + (t.exclude ? ' exclude' : '')}
      onClick={() => remove(t)}
    >
      {t.exclude && <Ban size={12} />}
      <span className="truncate">
        {t.exclude ? '排除' : ''}
        {labels[t.field]} · {t.value}
      </span>
      <X size={13} />
    </button>
  ))
}

export function Sort({ filters, change }: Pick<Props, 'filters' | 'change'>) {
  return (
    <div className="seg">
      {(['down', 'up'] as const).map((sort) => (
        <button
          key={sort}
          className={filters.sort === sort ? 'on' : ''}
          onClick={() => change({ ...filters, sort })}
        >
          {sort === 'down' ? '按下载' : '按上传'}
        </button>
      ))}
    </div>
  )
}

export default function FiltersBar(props: Props & { compact?: boolean; sort?: boolean; fields?: Field[] }) {
  const { filters, change, compact, sort } = props
  const [field, open] = useState<Field>()
  const fields: Field[] = props.fields ?? ['device', 'out', filters.group ? 'domain' : 'target', 'keyword']
  return (
    <div className="analysis-controls">
      {!compact && (
        <div className="condition-row">
          {fields.map((key) => {
            const Icon = icons[key]
            return (
              <button className="date-btn" key={key} onClick={() => open(key)}>
                <Icon size={15} /> {labels[key]} <ChevronDown size={13} />
              </button>
            )
          })}
          {!props.fields && (
            <label className="group-switch">
              <input
                type="checkbox"
                checked={filters.group}
                onChange={() => change({ ...filters, group: !filters.group, expand: '' })}
              />
              主域名聚合
            </label>
          )}
          {sort && <Sort filters={filters} change={change} />}
        </div>
      )}
      {filters.terms.length > 0 && (
        <div className="condition-row">
          <Chips
            terms={filters.terms}
            remove={(t) => change({ ...filters, terms: toggleTerm(filters.terms, t) })}
          />
          <button className="link" onClick={() => change({ ...filters, terms: [], expand: '' })}>
            清除筛选
          </button>
        </div>
      )}
      {field && <Picker {...props} field={field} close={() => open(undefined)} />}
    </div>
  )
}
