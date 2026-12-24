import { useCallback, useEffect, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { api, ApiError, type DishChange, type SessionDetail } from '../lib/api'
import { identityGeneration, isOwnerActive } from '../lib/identity'

type Change = { kind: 'delete'; dishId: string; saved: Promise<boolean> }
  | { kind: 'undo'; item: DishChange }

export function useDishUndo(
  billId: string | undefined,
  data: Omit<SessionDetail, 'session'> | undefined,
  blocked: boolean,
  write: (operation: () => Promise<void>) => Promise<void>,
  invalidate: (id: string) => Promise<unknown>,
  editor: Pick<typeof api, 'deleteDish'>,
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
  const now = Date.now()
  const unexpired = (item: DishChange) => Date.parse(item.expiresAt) > now
  const items = data?.recentlyRemoved?.filter(unexpired) ?? []
  const edits = data?.recentEdits?.filter(unexpired) ?? []
  const nextExpiry = Math.min(...[...items, ...edits].map(item => Date.parse(item.expiresAt)))
  useEffect(() => {
    if (!Number.isFinite(nextExpiry)) return
    const timer = window.setTimeout(() => tick(n => n + 1), Math.max(0, nextExpiry - Date.now()))
    return () => window.clearTimeout(timer)
  }, [nextExpiry])

  // A blur save can finish while the user is already removing that row.
  // Give the pending removal precedence over its intermediate edit notice.
  function editSaved(editId: string) {
    if (!editId || running.current || !mounted.current) return
    const current = qc.getQueryData<SessionDetail>(['session', billId])
    const edit = current?.recentEdits?.find(row => row.editId === editId)
    if (!edit) return
    setError('')
    setNoticeId(editId)
    setAnnouncement(`Edited ${edit.name}. Undo available.`)
  }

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
          if (action.kind === 'delete') {
            const latest = qc.getQueryData<SessionDetail>(['session', billId])
            await editor.deleteDish(action.dishId, latest?.session.billRevision)
          }
          else if ('editId' in action.item) await api.undoDishEdit(billId, action.item.editId)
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
          return
        }
        const { item } = action
        const edit = 'editId' in item
        if (!failure) {
          setAnnouncement(edit ? `Undid edit to ${item.name}.` : `Restored ${item.name}.`)
        } else if (failure instanceof ApiError && [404, 409].includes(failure.status)) {
          setError(edit ? 'This edit can no longer be undone. Check recent edits.' : 'This item can no longer be restored.')
        } else {
          const retryable = edit
            ? current.data?.recentEdits?.some(row => row.editId === item.editId)
            : recent.some(row => row.deletionId === item.deletionId)
          setError(retryable
            ? 'Could not undo this change. Try Undo again.'
            : 'Could not confirm the undo. Check the updated item list.')
        }
      })
    } finally {
      running.current = false
      if (active()) setPending(false)
    }
  }

  return {
    items, edits, editSaved, pending, error, announcement, dismiss, noticeId,
    notice: items.find(row => row.deletionId === noticeId) ?? edits.find(row => row.editId === noticeId),
    clearError: () => setError(''),
    remove: (dishId: string, saved: Promise<boolean>) => change({ kind: 'delete', dishId, saved }),
    apply: (item: DishChange) => void change({ kind: 'undo', item }),
  }
}
