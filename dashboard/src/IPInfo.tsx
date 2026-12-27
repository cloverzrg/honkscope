import { useId } from 'react'
import { Info, X } from 'lucide-react'

function locationLabel(region: string, organization: string) {
  if (/^[A-Z]{2}(,|$)/.test(region)) {
    const [code, province, city] = region.split(',')
    if (code === 'CN' && (city || province)) return city || province
    return new Intl.DisplayNames(['zh-CN'], { type: 'region' }).of(code) || code
  }
  const [country, province, city] = region.split(/\s*[-–—]\s*/)
  if (country === 'IANA') {
    if (organization.includes('局域网')) return '内网'
    if (organization.includes('本机')) return '本机'
    return '保留'
  }
  if (country !== '中国') return country
  if (['北京', '天津', '上海', '重庆', '香港', '澳门', '台湾'].includes(province)) return province
  return city || province || country
}

type DetailField = [label: string, value: string]
type DetailSource = { name: string; fields: DetailField[] }

function splitFirst(value: string, separator: string): [string, string] {
  const index = value.indexOf(separator)
  return index < 0 ? [value, ''] : [value.slice(0, index), value.slice(index + separator.length)]
}

function sourceFields(name: string, value: string): DetailField[] {
  if (!value.trim() || value.trim() === '暂无记录') return []
  switch (name) {
    case '纯真 IP': {
      const [region, organization] = splitFirst(value, ' · ')
      return [['地区', region], ['机构', organization]]
    }
    case 'DB-IP': {
      const [country, rest] = splitFirst(value, ',')
      const [province, city] = splitFirst(rest, ',')
      return [['国家/地区代码', country], ['州/省', province], ['城市', city]]
    }
    case 'IPtoASN': {
      const [asn, description] = splitFirst(value, ',')
      // The database combines the routing name and organization in one field.
      // Split explicit delimiters, or a symbolic name such as EDGEVANA-AS-RP
      // followed by a space. Leave ambiguous organization names intact.
      const explicit = description.match(/^([A-Z0-9_.-]+) - (.+)$/)
      const symbolic = description.match(/^([A-Z0-9_.-]*[-_.][A-Z0-9_.-]*)\s+(.+)$/)
      const match = explicit || symbolic
      return [['ASN', asn], ['路由名称', match?.[1] || ''], ['机构', match?.[2] || description]]
    }
    default:
      return [['信息', value]]
  }
}

function detailSources(summary: string, sources: string[]): DetailSource[] {
  // Local/reserved addresses and older responses contain only the QQWry label.
  const records = sources.length ? sources : ['纯真 IP：' + summary]
  return records.map((record) => {
    const [name, value] = splitFirst(record, '：')
    return { name, fields: sourceFields(name, value).filter(([, field]) => field.trim()) }
  })
}

export default function IPInfo({ ip, info }: { ip: string; info: string }) {
  const id = useId()
  const [summary, ...sources] = info.split('\n')
  const [region, organization = ''] = summary.split(' · ')
  const location = locationLabel(region, organization)
  const company = organization.replace(/\s*(?:anycast\s*)?(?:公共)?DNS(?:服务器)?$/i, '') || organization
  const label = region === 'IANA' ? location + ' · IANA' : [location, company].filter(Boolean).join(' · ')
  return (
    <>
      <button
        type="button"
        className="ip-info"
        popoverTarget={id}
        aria-label={'查看 ' + ip + ' 的 IP 信息'}
        title={label}
      >
        <span>{label}</span>
        <Info size={14} />
      </button>
      <div id={id} className="ip-detail card" role="dialog" aria-label="IP 信息" popover="auto">
        <div className="flex items-center justify-between">
          <strong>{ip}</strong>
          <button
            type="button"
            className="icon"
            popoverTarget={id}
            popoverTargetAction="hide"
            aria-label="关闭 IP 信息"
          >
            <X />
          </button>
        </div>
        {detailSources(summary, sources).map(({ name, fields }) => (
          <section className="ip-source" key={name} aria-label={name}>
            <h3>{name}</h3>
            {fields.length ? (
              <dl className="ip-fields">
                {fields.map(([label, value]) => (
                  <div key={label}>
                    <dt>{label}</dt>
                    <dd>{value}</dd>
                  </div>
                ))}
              </dl>
            ) : <p className="ip-no-record">暂无记录</p>}
          </section>
        ))}
      </div>
    </>
  )
}
