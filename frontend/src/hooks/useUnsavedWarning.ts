import { useEffect } from 'react'
import { guardUnsavedHistory } from './unsavedHistory'

export function useUnsavedWarning(dirty: boolean) {
  useEffect(() => {
    if (!dirty) return
    const beforeUnload = (event: BeforeUnloadEvent) => { event.preventDefault() }
    const linkClick = (event: MouseEvent) => {
      const target = event.target as Element | null
      if (target?.closest('a[href]') && !window.confirm('Discard unsaved edits?')) {
        event.preventDefault()
        event.stopPropagation()
      }
    }
    const unguard = guardUnsavedHistory(window, () => window.confirm('Discard unsaved edits?'))
    window.addEventListener('beforeunload', beforeUnload)
    document.addEventListener('click', linkClick, true)
    return () => {
      unguard()
      window.removeEventListener('beforeunload', beforeUnload)
      document.removeEventListener('click', linkClick, true)
    }
  }, [dirty])
}
