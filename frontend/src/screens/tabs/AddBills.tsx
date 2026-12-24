import { useEffect, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useLocation } from 'wouter'
import { AppHeader } from '../../components/AppHeader'
import { Button } from '../../components/ui/Button'
import { useActiveOwner } from '../../hooks/useActiveOwner'
import { useUnsavedWarning } from '../../hooks/useUnsavedWarning'
import { api, ApiError, type TabDetail } from '../../lib/api'
import { BillPicker, TAB_BILL_LIMIT } from './BillPicker'
import { errorText } from './tabStyles'

type Props = {
  tab: TabDetail
  onClose: (added: number) => void
}

export function AddBills({ tab, onClose }: Props) {
  const [, navigate] = useLocation()
  const qc = useQueryClient()
  const active = useActiveOwner()
  const heading = useRef<HTMLHeadingElement>(null)
  useEffect(() => { heading.current?.focus() }, [])
  const bills = useQuery({ queryKey: ['myBills'], queryFn: api.getMyBills })
  const [selected, setSelected] = useState<string[]>([])
  const existing = tab.bills.map(bill => bill.id)
  const available = bills.data?.filter(bill => !existing.includes(bill.id)) ?? []
  const additions = selected.filter(id => available.some(bill => bill.id === id))
  useUnsavedWarning(additions.length > 0)

  const add = useMutation({
    mutationFn: (ids: string[]) => api.updateTab(tab.id, { revision: tab.revision, billIds: [...existing, ...ids] }),
    onSuccess: (detail, ids) => {
      if (!active()) return
      qc.setQueryData(['tabs', tab.id], detail)
      void qc.invalidateQueries({ queryKey: ['tabs'] })
      onClose(ids.length)
    },
    onError: async error => {
      if (!active() || !(error instanceof ApiError) || ![404, 409].includes(error.status)) return
      // A guest may have added another bill. Rebuild the proposed additions
      // against the latest membership, then let the owner submit again.
      await Promise.all([
        qc.invalidateQueries({ queryKey: ['tabs', tab.id] }),
        qc.invalidateQueries({ queryKey: ['myBills'] }),
      ])
    },
  })

  const full = existing.length >= TAB_BILL_LIMIT
  return <main className="mx-auto flex max-w-md flex-col gap-4 px-4 pb-52">
    <AppHeader />
    <h1 ref={heading} tabIndex={-1} className="break-words text-lg font-semibold">Add bills to {tab.title}</h1>
    {!full && <>
      <BillAccessNote tab={tab} />
      <Button variant={available.length ? 'secondary' : 'primary'} disabled={add.isPending || additions.length > 0}
        onClick={() => navigate(`/tab/${tab.id}/new`)}>Start a bill</Button>
    </>}
    {bills.isLoading && <p role="status">Loading bills…</p>}
    {bills.isError && <div role="alert">Could not load bills. <Button variant="secondary" onClick={() => void bills.refetch()}>Retry</Button></div>}
    {full ? <p>This Tab already has the maximum of {TAB_BILL_LIMIT} bills.</p> : available.length ? <>
      <h2 className="font-medium">Or choose saved bills</h2>
      <BillPicker bills={available} selected={additions} onChange={setSelected} existingCount={existing.length}
        busy={add.isPending} onCancel={() => onClose(0)} onContinue={() => add.mutate(additions)}
        error={add.isError ? add.error instanceof ApiError && add.error.status === 409
          ? 'This Tab changed. Review the selection before adding bills again.' : errorText(add.error) : undefined} />
    </> : bills.data && <>
      <p>{bills.data.length ? 'All your bills are already in this Tab.' : 'No saved bills yet.'}</p>
    </>}
    {(full || !available.length) && <Button variant="secondary" onClick={() => onClose(0)}>Back to Tab</Button>}
  </main>
}

export function BillAccessNote({ tab }: { tab: TabDetail }) {
  if (!tab.shareLinkExists && !tab.editUrl) return null
  return <p className="text-sm">
    {tab.shareLinkExists && 'Viewers can see totals and receipt photos for added bills. '}
    {tab.editUrl && 'Guests with the edit link can change the original bills you add.'}
  </p>
}
