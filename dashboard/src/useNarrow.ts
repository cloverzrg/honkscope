import { useSyncExternalStore } from 'react'

const narrow = window.matchMedia('(max-width: 760px)')
function subscribe(change: () => void) {
  narrow.addEventListener('change', change)
  return () => narrow.removeEventListener('change', change)
}

export default function useNarrow() {
  return useSyncExternalStore(subscribe, () => narrow.matches)
}
