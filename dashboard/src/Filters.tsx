import { useEffect, useState } from 'react'
import {
  ArrowRight,
  Ban,
  Check,
  ChevronDown,
  Globe2,
  Laptop,
  Route,
  Search,
  SlidersHorizontal,
  X,
} from 'lucide-react'
import { api, siteType, toggleTerm, Unauthorized, type Field, type Filters, type Term } from './api'
import Modal from './Modal'
import IPInfo from './IPInfo'

const labels = { device: '设备', out: '出站', target: '原始目标', domain: '主域名', keyword: '域名关键词' }
const icons = { device: Laptop, out: Route, target: Globe2, domain: Globe2, keyword: Search }

type Option = { Name: string; IP?: string; IPInfo?: string }

function matchesField(term: Term, field: Field) {
  return term.field === field || (field === 'domain' && term.field === 'target' && !!siteType(term.value))
}

interface Props {
  filters: Filters
  change: (filters: Filters) => void
  exit: () => void
}

function Picker({
  field,
  filters,
  change,
  close,
  exit,
  initial,
}: Props & { field: Field; close: () => void; initial: string }) {
  const [terms, setTerms] = useState(filters.terms)
  const [input, setInput] = useState(initial)
  const [result, setResult] = useState<{ search: string; rows: Option[] }>()
  const [error, setError] = useState('')
  const search = input.trim()
  const keyword = field === 'keyword'
  const options = result?.search === search ? result.rows : undefined
  const chosen = terms.filter((t) => matchesField(t, field))
  const select = (value: string, exclude: boolean, ip?: string) => {
    const key = field === 'domain' && siteType(value) ? 'target' : field
    setTerms(toggleTerm(terms, { field: key, value, exclude, ip }))
    if (keyword) setInput('')
  }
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
    <Modal className="picker card" label={'筛选' + labels[field]} close={close}>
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
          {error && (
            <p className="warn" role="alert">
              {error}
            </p>
          )}
          {!keyword && !options?.length && !error && (
            <p className="fine">{options ? '没有匹配项' : '正在搜索…'}</p>
          )}
          {choices.map(({ Name: value, IP: ip, IPInfo: info }) => {
            const picked = chosen.find((t) => t.value === value)
            return (
              <div key={value} className="choice">
                <div className={info ? 'flex items-center gap-1' : ''} title={ip || value}>
                  {ip && ip !== value ? (
                    <>
                      {ip}
                      <small>{value}</small>
                    </>
                  ) : (
                    value
                  )}
                  {info && <IPInfo ip={value} info={info} />}
                </div>
                <button aria-pressed={picked?.exclude === false} onClick={() => select(value, false, ip)}>
                  <Check size={14} />
                  包含
                </button>
                <button aria-pressed={picked?.exclude === true} onClick={() => select(value, true, ip)}>
                  <Ban size={13} />
                  排除
                </button>
              </div>
            )
          })}
        </div>
        <div className="heading">
          <button className="link" onClick={() => setTerms(terms.filter((t) => !matchesField(t, field)))}>
            清空此项
          </button>
          {terms.length > 64 && <span className="warn">最多 64 项</span>}
          <button className="primary" disabled={terms.length > 64 || !!pending} onClick={apply}>
            应用筛选
          </button>
        </div>
      </div>
    </Modal>
  )
}

function Chips({ terms, limit, remove }: { terms: Term[]; limit?: number; remove: (term: Term) => void }) {
  return terms.slice(0, limit).map((t) => {
    const ip = t.ip || t.value
    const shared =
      t.field === 'device' &&
      terms.some((other) => other.field === 'device' && other.value !== t.value && (other.ip || other.value) === ip)
    const label = shared && ip !== t.value ? ip + '\n' + t.value : ip
    return (
      <button
        key={t.field + ':' + t.value}
        title={label}
        aria-label={`移除${t.exclude ? '排除' : ''}${labels[t.field]} ${label}`}
        className={'chip' + (t.exclude ? ' exclude' : '')}
        onClick={() => remove(t)}
      >
        {t.exclude && <Ban size={12} />}
        <span className="overflow-hidden text-ellipsis whitespace-pre">
          {t.exclude ? '排除' : ''}
          {labels[t.field]} · {label}
        </span>
        <X size={13} />
      </button>
    )
  })
}

export function Sort({ filters, change }: Pick<Props, 'filters' | 'change'>) {
  return (
    <div className="seg">
      {(['down', 'up'] as const).map((sort) => (
        <button
          key={sort}
          aria-pressed={filters.sort === sort}
          className={filters.sort === sort ? 'on' : ''}
          onClick={() => change({ ...filters, sort })}
        >
          {sort === 'down' ? '按下载' : '按上传'}
        </button>
      ))}
    </div>
  )
}

export default function FiltersBar(props: Props & { sort?: boolean; fields?: Field[] }) {
  const { filters, change, sort } = props
  const [field, open] = useState<Field>()
  const [expanded, showAll] = useState(false)
  const [query, setQuery] = useState('')
  const fields: Field[] = props.fields ?? ['out', 'device', filters.group ? 'domain' : 'target']
  const terms = filters.terms
  const value = query.trim().toLowerCase()
  const keyword = terms.find((t) => t.field === 'keyword' && t.value === value)
  const limit = !keyword && terms.length >= 64
  return (
    <div className="analysis-controls">
      <div className="condition-row">
        {fields.map((key) => {
          const Icon = icons[key]
          const count = terms.filter((t) => matchesField(t, key)).length
          return (
            <button
              className="date-btn"
              key={key}
              onClick={() => open(key)}
              aria-label={labels[key]}
              aria-haspopup="dialog"
            >
              <Icon size={15} /> {labels[key]} {count > 0 && <b className="filter-count">{count}</b>}{' '}
              <ChevronDown size={13} />
            </button>
          )
        })}
        {!props.fields && (
          <form
            className="quick-search"
            onSubmit={(e) => {
              e.preventDefault()
              if (!value || limit) return
              if (!keyword || keyword.exclude)
                change({ ...filters, terms: toggleTerm(terms, { field: 'keyword', value, exclude: false }) })
              setQuery('')
            }}
          >
            <Search size={15} />
            <input
              type="search"
              aria-label="快速搜索域名"
              placeholder={limit ? '已达 64 项上限' : '搜索域名或 IP'}
              value={query}
              maxLength={120}
              onChange={(e) => setQuery(e.target.value)}
            />
            {value && (
              <button
                className="icon"
                type="submit"
                disabled={limit}
                title={limit ? '最多 64 项' : '添加关键词'}
                aria-label="添加关键词"
              >
                <ArrowRight />
              </button>
            )}
            <button
              className="icon"
              type="button"
              aria-haspopup="dialog"
              aria-label="域名关键词"
              title="域名关键词包含与排除"
              onClick={() => open('keyword')}
            >
              <SlidersHorizontal />
            </button>
          </form>
        )}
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
      {terms.length > 0 && (
        <div className="condition-row applied-filters">
          <Chips
            terms={terms}
            limit={expanded ? undefined : 3}
            remove={(t) => change({ ...filters, terms: toggleTerm(filters.terms, t) })}
          />
          {terms.length > 3 && (
            <button className="link" aria-expanded={expanded} onClick={() => showAll(!expanded)}>
              {expanded ? '收起' : `展开全部 ${terms.length} 项`}
            </button>
          )}
          <button
            className="link"
            onClick={() => {
              setQuery('')
              showAll(false)
              change({ ...filters, terms: [], expand: '' })
            }}
          >
            清除筛选
          </button>
          {terms.length >= 64 && (
            <span className="fine warn" role="status">
              已达 64 项上限，请移除条件后再添加
            </span>
          )}
        </div>
      )}
      {field && (
        <Picker
          {...props}
          field={field}
          initial={field === 'keyword' ? query : ''}
          change={(next) => {
            if (field === 'keyword') setQuery('')
            change(next)
          }}
          close={() => open(undefined)}
        />
      )}
    </div>
  )
}
