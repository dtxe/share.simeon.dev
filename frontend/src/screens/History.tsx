import { useState } from 'react'
import { useLocation, useSearch } from 'wouter'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Receipt } from 'lucide-react'
import { AppHeader } from '../components/AppHeader'
import { ProfileDrawer } from '../components/ProfileDrawer'
import { Button } from '../components/ui/Button'
import { useActiveOwner } from '../hooks/useActiveOwner'
import { useMe } from '../auth/useMe'
import { api, type SessionSummary } from '../lib/api'
import { formatCents } from '../lib/split'

export default function HistoryScreen() {
  const [, navigate] = useLocation()
  const search = useSearch()
  const view = new URLSearchParams(search).get('view') === 'tabs' ? 'tabs' : 'bills'
  const setView = (next: 'tabs' | 'bills') => navigate(next === 'tabs' ? '/history?view=tabs' : '/history')
  const { data: me } = useMe()
  const bills = useQuery({ queryKey: ['myBills'], queryFn: api.getMyBills })
  const tabs = useQuery({ queryKey: ['tabs'], queryFn: api.getTabs })
  const qc = useQueryClient()
  const active = useActiveOwner()
  const [selected, setSelected] = useState<string[]>([])
  const [title, setTitle] = useState('')
  const [profileOpen, setProfileOpen] = useState(false)
  const create = useMutation({
    mutationFn: () => api.createTab(title.trim(), selected),
    onSuccess: tab => { if (!active()) return; void qc.invalidateQueries({ queryKey: ['tabs'] }); navigate(`/tab/${tab.id}/people`) },
  })

  return <div className="mx-auto flex max-w-md flex-col gap-4 px-4 pb-10">
    <AppHeader />
    <nav aria-label="History views" className="flex gap-2">
      <Button variant={view === 'bills' ? 'primary' : 'secondary'} aria-current={view === 'bills' ? 'page' : undefined} onClick={() => setView('bills')}>Bills</Button>
      <Button variant={view === 'tabs' ? 'primary' : 'secondary'} aria-current={view === 'tabs' ? 'page' : undefined} onClick={() => setView('tabs')}>Tabs</Button>
    </nav>
    <h1 className="text-lg font-semibold">Your {view}</h1>
    {me && !me.hasEmail && (me.passkeysEnabled ? !me.hasPasskey : true) && <button type="button" onClick={() => setProfileOpen(true)} className="min-h-11 rounded-lg border border-border bg-surface px-4 py-3 text-left text-sm">
      {me.passkeysEnabled ? 'Add an email or passkey to keep your bills across devices.' : 'Add an email to keep your bills across devices.'}
    </button>}
    {view === 'tabs' ? <>
      {tabs.isLoading && <p>Loading Tabs…</p>}
      {tabs.isError && <div role="alert">Could not load Tabs. <Button variant="secondary" onClick={() => void tabs.refetch()}>Retry</Button></div>}
      {tabs.data?.length === 0 && <p>No Tabs yet. Select bills to create one.</p>}
      {tabs.data?.map(tab => <button className="min-h-11 rounded-lg border border-border bg-surface p-4 text-left" key={tab.id} onClick={() => navigate(`/tab/${tab.id}`)}>{tab.title} · {tab.billCount} bills</button>)}
      <Button variant="secondary" onClick={() => setView('bills')}>Select bills for a new Tab</Button>
    </> : <>
      <p className="text-sm text-foreground-muted">Select at least two bills to create a Tab.</p>
      <label className="text-sm">Tab title <input className="min-h-11 w-full rounded-lg border border-border p-2" value={title} onChange={event => setTitle(Array.from(event.target.value).slice(0, 100).join(''))} /></label>
      <Button disabled={selected.length < 2 || selected.length > 50 || !title.trim() || create.isPending} onClick={() => create.mutate()}>Create Tab ({selected.length})</Button>
      {create.isError && <p role="alert">{create.error.message}</p>}
      {bills.isLoading && <p>Loading bills…</p>}
      {bills.isError && <div role="alert">Could not load bills. <Button variant="secondary" onClick={() => void bills.refetch()}>Retry</Button></div>}
      {bills.data?.length === 0 && <div className="flex flex-col items-center gap-3 py-12 text-center"><p className="text-sm text-foreground-muted">No bills yet.</p><Button onClick={() => navigate('/')}>Start a bill</Button></div>}
      {bills.data && <ul className="flex flex-col gap-2">{bills.data.map(bill => <li key={bill.id} className="flex items-center gap-2">
        <label className="flex min-h-11 min-w-11 items-center justify-center">
          <input aria-label={`Select ${bill.title ?? bill.restaurantName ?? 'Untitled bill'}`} type="checkbox" checked={selected.includes(bill.id)} onChange={event => setSelected(event.target.checked ? [...selected, bill.id] : selected.filter(id => id !== bill.id))} />
        </label>
        <BillRow bill={bill} onOpen={() => navigate(`/bill/${bill.id}/settle`)} />
      </li>)}</ul>}
    </>}
    <ProfileDrawer open={profileOpen} onOpenChange={setProfileOpen} />
  </div>
}

function BillRow({ bill, onOpen }: { bill: SessionSummary; onOpen: () => void }) {
  const title = bill.title ?? bill.restaurantName ?? 'Untitled bill'
  return <button type="button" onClick={onOpen} className="flex min-h-11 w-full items-center justify-between rounded-lg border border-border bg-surface px-4 py-3 text-left">
    <span className="flex items-center gap-2">
      {bill.hasReceipt && <Receipt size={16} className="text-foreground-muted" />}
      <span><span className="block font-medium">{title}</span><span className="block text-xs text-foreground-muted">{new Date(bill.updatedAt).toLocaleDateString()}</span></span>
    </span>
    <span className="font-receipt text-sm font-medium">{bill.totalPaidCents === null ? 'No total paid' : `Paid ${formatCents(bill.totalPaidCents)}`}</span>
  </button>
}
