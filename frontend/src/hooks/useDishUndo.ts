import { useCallback, useEffect, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { api, ApiError, type RemovedDish, type SessionDetail } from '../lib/api'
import { identityGeneration, isOwnerActive } from '../lib/identity'

type Change = { kind: 'delete'; dishId: string; saved: Promise<boolean> }
  | { kind: 'restore'; item: RemovedDish }

export function useDishUndo(
  billId: string | undefined,
  removed: RemovedDish[] = [],
  blocked: boolean,
  write: (operation: () => Promise<void>) => Promise<void>,
  invalidate: (id: string) => Promise<unknown>,
) {
  const qc = useQueryClient()
  const mounted = useRef(false)
  useEffect(() => {
    mounted.current = true
    return () => { mounted.current = false }
  }, [])
  const running = useRef(false)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const [announcement, setAnnouncement] = useState('')
  const [noticeId, setNoticeId] = useState<string>()
  const dismiss = useCallback(() => setNoticeId(undefined), [])

  // Refresh the visible list at the next deadline, even if the user stays
  // on this bill. The server checks the actual deadline again on restore.
  const [, tick] = useState(0)
  const items = removed.filter(item => Date.parse(item.expiresAt) > Date.now())
  const nextExpiry = Math.min(...items.map(item => Date.parse(item.expiresAt)))
  useEffect(() => {
    if (!Number.isFinite(nextExpiry)) return
    const timer = window.setTimeout(() => tick(n => n + 1), Math.max(0, nextExpiry - Date.now()))
    return () => window.clearTimeout(timer)
  }, [nextExpiry])

  async function change(action: Change) {
    if (!billId || running.current || blocked) return
    const generation = identityGeneration()
    const active = () => isOwnerActive(generation, mounted.current)
    running.current = true
    setPending(true)
    setError('')
    setAnnouncement('')
    try {
      await write(async () => {
        if (action.kind === 'delete') {
          const saved = await action.saved
          if (!saved || !active()) return
        }
        let failure: unknown
        try {
          if (action.kind === 'delete') await api.deleteDish(action.dishId)
          else await api.restoreDish(billId, action.item.deletionId)
        } catch (err) {
          // The server may have committed before we lost the response.
          failure = err
        }
        if (generation !== identityGeneration()) return
        await invalidate(billId)
        if (!active()) return
        const current = qc.getQueryState<SessionDetail>(['session', billId])
        if (current?.status !== 'success' || current.fetchStatus === 'paused') return
        const recent = current.data?.recentlyRemoved ?? []
        if (action.kind === 'delete') {
          const item = recent.find(row => row.dishId === action.dishId)
          if (item) {
            setNoticeId(item.deletionId)
            setAnnouncement(`Removed ${item.name}. Undo available.`)
          } else if (failure) {
            setError('Could not confirm removal. Check the item list and try again.')
          }
        } else if (!failure) {
          setAnnouncement(`Restored ${action.item.name}.`)
        } else if (failure instanceof ApiError && [404, 409].includes(failure.status)) {
          setError('This item can no longer be restored.')
        } else {
          setError(recent.some(row => row.deletionId === action.item.deletionId)
            ? 'Could not restore the item. Try Undo again.'
            : 'Could not confirm the restore. Check the updated item list.')
        }
      })
    } finally {
      running.current = false
      if (active()) setPending(false)
    }
  }

  return {
    items, pending, error, announcement, dismiss,
    notice: items.find(row => row.deletionId === noticeId),
    clearError: () => setError(''),
    remove: (dishId: string, saved: Promise<boolean>) => change({ kind: 'delete', dishId, saved }),
    restore: (item: RemovedDish) => void change({ kind: 'restore', item }),
  }
}
