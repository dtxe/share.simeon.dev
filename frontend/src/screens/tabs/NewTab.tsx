import { useEffect, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useLocation } from 'wouter'
import { AppHeader } from '../../components/AppHeader'
import { Badge } from '../../components/ui/Badge'
import { Button } from '../../components/ui/Button'
import { useActiveOwner } from '../../hooks/useActiveOwner'
import { useUnsavedWarning } from '../../hooks/useUnsavedWarning'
import { api } from '../../lib/api'
import { BillInfo, BillPicker } from './BillPicker'
import { plural } from './tabPresentation'
import { field } from './tabStyles'

export function NewTab({ from, billId }: { from: string; billId: string | null }) {
  const [, navigate] = useLocation()
  const qc = useQueryClient()
  const active = useActiveOwner()
  const bills = useQuery({ queryKey: ['myBills'], queryFn: api.getMyBills })
  const [selected, setSelected] = useState<string[]>(billId ? [billId] : [])
  const [title, setTitle] = useState('')
  const [naming, setNaming] = useState(false)
  const heading = useRef<HTMLHeadingElement>(null)
  const available = bills.data ?? []
  const chosen = available.filter(bill => selected.includes(bill.id))
  const ids = chosen.map(bill => bill.id)
  const source = available.find(bill => bill.id === billId)
  const back = source ? `/bill/${source.id}/settle` : from === 'tabs' ? '/history?view=tabs' : from === 'home' ? '/' : '/history'
  useUnsavedWarning(!!title.trim() || selected.some(id => id !== billId))
  useEffect(() => { if (!naming) heading.current?.focus() }, [naming])

  const create = useMutation({
    mutationFn: () => api.createTab(title.trim(), ids),
    onSuccess: tab => {
      if (!active()) return
      qc.setQueryData(['tabs', tab.id], tab)
      void qc.invalidateQueries({ queryKey: ['tabs'] })
      navigate(`/tab/${tab.id}${tab.billPeople.length ? '/people' : ''}`, { replace: true })
    },
  })
  const canCreate = !create.isPending && !!title.trim() && ids.length > 0 && ids.length === selected.length
  const cancel = () => navigate(back, { replace: true })

  return <main className="mx-auto flex max-w-md flex-col gap-4 px-4 pb-40">
    <AppHeader />
    {naming ? <form className="flex flex-col gap-4" onSubmit={event => { event.preventDefault(); if (canCreate) create.mutate() }}>
      <h1 className="text-lg font-semibold">Name your Tab</h1>
      <label className="grid gap-1">Tab title
        <input autoFocus required placeholder="Weekend trip" disabled={create.isPending} className={field} value={title}
          onChange={event => setTitle(Array.from(event.target.value).slice(0, 100).join(''))} />
      </label>
      {create.isError && <p role="alert">{create.error.message}</p>}
      {ids.length !== selected.length && <p role="alert">A bill is no longer available. Go back to review your selection.</p>}
      <Button type="submit" disabled={!canCreate}>{create.isPending ? 'Creating…' : 'Create Tab'}</Button>
      <div className="flex items-center justify-between">
        <Badge>{plural(ids.length, 'bill')} selected</Badge>
        <Button disabled={create.isPending} variant="ghost" onClick={() => { create.reset(); setNaming(false) }}>Back to bills</Button>
      </div>
      <ul className="divide-y divide-border">{chosen.map(bill => <li key={bill.id} className="flex items-center gap-2 py-3"><BillInfo bill={bill} /></li>)}</ul>
    </form> : <>
      <h1 ref={heading} tabIndex={-1} className="text-lg font-semibold">Bills for your Tab</h1>
      {bills.isLoading && <p role="status">Loading bills…</p>}
      {bills.isError && <div role="alert">Could not load bills. <Button variant="secondary" onClick={() => void bills.refetch()}>Retry</Button></div>}
      {bills.data && !available.length && <>
        <p>Start with a bill, then add more to your Tab as you go.</p>
        <Button onClick={() => navigate('/', { replace: true })}>Start a bill</Button>
      </>}
      {available.length ? <>
        {billId && !source && <p role="status">That bill is no longer available.</p>}
        <BillPicker bills={available} selected={ids} onChange={setSelected} onCancel={cancel}
          onContinue={() => { setSelected(ids); setNaming(true) }} />
      </> : <Button variant="secondary" onClick={cancel}>Cancel</Button>}
    </>}
  </main>
}
