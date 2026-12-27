import { useId } from 'react'
import { Info, X } from 'lucide-react'

function locationLabel(region: string, organization: string) {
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

export default function IPInfo({ ip, info }: { ip: string; info: string }) {
  const id = useId()
  const [region, organization = ''] = info.split(' · ')
  const location = locationLabel(region, organization)
  const company = organization.replace(/\s*(?:anycast\s*)?(?:公共)?DNS(?:服务器)?$/i, '') || organization
  const label = region === 'IANA' ? location + ' · IANA' : company ? location + ' · ' + company : location
  return (
    <>
      <button
        type="button"
        className="ip-info"
        popoverTarget={id}
        aria-label={'查看 ' + ip + ' 的 IP 信息'}
        title={info}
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
        <p>{info}</p>
      </div>
    </>
  )
}
