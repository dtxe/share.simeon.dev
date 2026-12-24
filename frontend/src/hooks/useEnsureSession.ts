import { useCallback, useRef } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { api } from '../lib/api'

// Lazily creates a bill session on the first meaningful user action (file
// picked, first person/item committed, total paid saved) rather than on
// every load of `/` — create-session is per-IP rate-limited, and eagerly
// creating one per page view would spam empty rows.
export function useEnsureSession(routeId: string | undefined, create: () => Promise<{ id: string }> = api.createSession) {
  const inflight = useRef<Promise<string> | null>(null)
  const qc = useQueryClient()

  const ensure = useCallback((): Promise<string> => {
    if (routeId) return Promise.resolve(routeId)
    if (!inflight.current) {
      inflight.current = create()
        .then((sess) => {
          qc.invalidateQueries({ queryKey: ['myBills'] })
          // The caller navigates only after its first write succeeds. Navigating
          // here unmounts the unsaved item form and loses its draft on failure.
          return sess.id
        })
        .catch((err) => {
          inflight.current = null
          throw err
        })
    }
    return inflight.current
  }, [routeId, qc, create])

  return ensure
}
