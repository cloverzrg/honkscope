import { useEffect, useState } from 'react'
import { Check, Copy, X } from 'lucide-react'
import Modal from './Modal'

export default function CopyTarget({ name }: { name: string }) {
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
