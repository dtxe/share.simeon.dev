import { useState } from 'react'
import { useLocation } from 'wouter'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Receipt } from 'lucide-react'
import { AppHeader } from '../components/AppHeader'
import { ProfileDrawer } from '../components/ProfileDrawer'
import { Button } from '../components/ui/Button'
import { useMe } from '../auth/useMe'
import { api, type SessionSummary } from '../lib/api'
import { formatCents } from '../lib/split'

export default function HistoryScreen() {
  const [, navigate] = useLocation()
  const { data: me } = useMe()
  const { data: bills } = useQuery({ queryKey: ['myBills'], queryFn: api.getMyBills })
  const qc = useQueryClient()
  const [view, setView] = useState(() => new URLSearchParams(window.location.search).get('view') === 'tabs' ? 'tabs' : 'bills')
  const [selected, setSelected] = useState<string[]>([])
  const [title, setTitle] = useState('')
  const { data: tabs } = useQuery({ queryKey: ['tabs'], queryFn: api.getTabs })
  const create = useMutation({ mutationFn: () => api.createTab(title.trim(), selected), onSuccess: (tab) => { void qc.invalidateQueries({ queryKey: ['tabs'] }); navigate(`/tab/${tab.id}/people`) } })
  const [profileOpen, setProfileOpen] = useState(false)

  return (
    <div className="mx-auto flex max-w-md flex-col gap-4 px-4 pb-10">
      <AppHeader />
      <nav aria-label="History views" className="flex gap-4"><button type="button" aria-current={view === 'bills' ? 'page' : undefined} onClick={() => setView('bills')}>Bills</button><button type="button" aria-current={view === 'tabs' ? 'page' : undefined} onClick={() => setView('tabs')}>Tabs</button></nav>
      <h1 className="text-lg font-semibold">Your {view}</h1>
      {view === 'tabs' && <div className="space-y-3">{tabs?.length === 0 && <p>No Tabs yet. Select bills to create one.</p>}{tabs?.map(tab => <button className="block w-full rounded-lg border border-border bg-surface p-4 text-left" key={tab.id} onClick={() => navigate(`/tab/${tab.id}`)}>{tab.title} · {tab.billCount} bills</button>)}<button className="text-primary" onClick={() => setView('bills')}>Select bills for a new Tab</button></div>}
      {view === 'bills' && <><p className="text-sm">Select at least two bills to create a Tab.</p><label className="text-sm">Tab title <input className="w-full rounded border border-border p-2" value={title} onChange={e => setTitle(Array.from(e.target.value).slice(0, 100).join(''))} /></label><Button disabled={selected.length < 2 || selected.length > 50 || !title.trim() || create.isPending} onClick={() => create.mutate()}>Create Tab ({selected.length})</Button>{create.isError && <p role="alert">{create.error.message}</p>}</>}

      {me && !me.hasEmail && (me.passkeysEnabled ? !me.hasPasskey : true) && (
        <button
          type="button"
          onClick={() => setProfileOpen(true)}
          className="rounded-lg border border-border bg-surface px-4 py-3 text-left text-sm"
        >
          {me.passkeysEnabled
            ? 'Add an email or passkey to keep your bills across devices.'
            : 'Add an email to keep your bills across devices.'}
        </button>
      )}

      {view === 'bills' && bills && bills.length === 0 && (
        <div className="flex flex-col items-center gap-3 py-12 text-center">
          <p className="text-sm text-foreground-muted">No bills yet.</p>
          <Button onClick={() => navigate('/')}>Start a bill</Button>
        </div>
      )}

      {view === 'bills' && bills && bills.length > 0 && (
        <ul className="flex flex-col gap-2">
          {bills.map((b) => (
            <li key={b.id} className="flex items-center gap-2"><input aria-label={`Select ${b.title ?? b.restaurantName ?? 'Untitled bill'}`} type="checkbox" checked={selected.includes(b.id)} onChange={e => setSelected(e.target.checked ? [...selected, b.id] : selected.filter(id => id !== b.id))} /><div className="flex-1"><BillRow bill={b} onOpen={() => navigate(`/bill/${b.id}/settle`)} /></div></li>
          ))}
        </ul>
      )}

      <ProfileDrawer open={profileOpen} onOpenChange={setProfileOpen} />
    </div>
  )
}

function BillRow({ bill, onOpen }: { bill: SessionSummary; onOpen: () => void }) {
  const title = bill.title ?? bill.restaurantName ?? 'Untitled bill'
  return (
    <>
      <button
        type="button"
        onClick={onOpen}
        className="flex w-full items-center justify-between rounded-lg border border-border bg-surface px-4 py-3 text-left"
      >
        <span className="flex items-center gap-2">
          {bill.hasReceipt && <Receipt size={16} className="text-foreground-muted" />}
          <span>
            <span className="block font-medium">{title}</span>
            <span className="block text-xs text-foreground-muted">{new Date(bill.updatedAt).toLocaleDateString()}</span>
          </span>
        </span>
        <span className="font-receipt text-sm font-medium">{formatCents(bill.subtotalCents)}</span>
      </button>
    </>
  )
}
