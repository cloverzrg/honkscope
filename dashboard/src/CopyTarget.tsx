import { useEffect, useState } from 'react'
import { Check, CircleAlert, Copy } from 'lucide-react'

// HTTP dashboards may lack the Clipboard API. Leave the address selected if
// the browser also refuses the copy command, without opening a dialog.
function copySelection(button: HTMLButtonElement, name: string) {
  const source = button.parentElement?.querySelector('[data-copy-value]')
  const selection = window.getSelection()
  if (!selection || !source || source.textContent !== name) return false
  try {
    selection.selectAllChildren(source)
    if (selection.toString() !== name || !document.execCommand('copy')) return false
    selection.removeAllRanges()
    return true
  } catch {
    return false
  }
}

export default function CopyTarget({ name }: { name: string }) {
  const [state, setState] = useState<'copied' | 'failed'>()
  useEffect(() => {
    if (!state) return
    const timer = window.setTimeout(() => setState(undefined), 1800)
    return () => clearTimeout(timer)
  }, [state])

  async function copy(button: HTMLButtonElement) {
    try {
      await navigator.clipboard.writeText(name)
      setState('copied')
    } catch {
      setState(copySelection(button, name) ? 'copied' : 'failed')
    }
  }

  const label = state === 'copied' ? '已复制' : state === 'failed' ? '复制失败' : '复制'
  return (
    <button
      type="button"
      className="icon copy-target"
      title={state === 'failed' ? '自动复制失败，请手动复制地址' : label}
      aria-label={label + ' ' + name}
      onClick={(event) => copy(event.currentTarget)}
    >
      {state === 'copied' ? <Check className="good" /> : state === 'failed' ? <CircleAlert className="warn" /> : <Copy />}
    </button>
  )
}
