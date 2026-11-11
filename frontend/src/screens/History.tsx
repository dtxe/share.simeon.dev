import { useState } from 'react'
import { useLocation, useSearch } from 'wouter'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Receipt } from 'lucide-react'
import { AppHeader } from '../components/AppHeader'
import { ProfileDrawer } from '../components/ProfileDrawer'
import { Badge } from '../components/ui/Badge'
import { Button } from '../components/ui/Button'
import { useActiveOwner } from '../hooks/useActiveOwner'
import { useMe } from '../auth/useMe'
import { api, type SessionSummary } from '../lib/api'
import { formatCents } from '../lib/split'
import { formatDate } from '../lib/date'

export default function HistoryScreen() {
  const [, navigate] = useLocation()
  const search = useSearch()
  const view = new URLSearchParams(search).get('view') === 'tabs' ? 'tabs' : 'bills'
  const [step, setStep] = useState<'browse' | 'select' | 'name'>('browse')
  const setView = (next: 'tabs' | 'bills') => { setStep('browse'); navigate(next === 'tabs' ? '/history?view=tabs' : '/history') }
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
  const cancel = () => { setStep('browse'); setSelected([]); setTitle(''); create.reset() }

  return <div className="mx-auto flex max-w-md flex-col gap-4 px-4 pb-32">
    <AppHeader />
    <nav aria-label="History views" className="flex gap-2">
      <Button disabled={create.isPending} variant={view === 'bills' ? 'primary' : 'secondary'} aria-current={view === 'bills' ? 'page' : undefined} onClick={() => setView('bills')}>Bills</Button>
      <Button disabled={create.isPending} variant={view === 'tabs' ? 'primary' : 'secondary'} aria-current={view === 'tabs' ? 'page' : undefined} onClick={() => setView('tabs')}>Tabs</Button>
    </nav>
    <h1 className="text-lg font-semibold">{step === 'name' && view === 'bills' ? 'Name your Tab' : `Your ${view}`}</h1>
    {view === 'tabs' ? <>
      <p className="text-sm text-foreground-muted">A Tab combines two or more bills.</p>
      {tabs.isLoading && <p>Loading Tabs…</p>}
      {tabs.isError && <div role="alert">Could not load Tabs. <Button variant="secondary" onClick={() => void tabs.refetch()}>Retry</Button></div>}
      {tabs.data?.length === 0 && <p>No Tabs yet.</p>}
      {tabs.data?.map(tab => <button className="min-h-11 rounded-lg border border-border bg-surface p-4 text-left" key={tab.id} onClick={() => navigate(`/tab/${tab.id}`)}><span className="block">{tab.title}</span><Badge>{tab.billCount} {tab.billCount === 1 ? 'bill' : 'bills'}</Badge></button>)}
      <Button variant="secondary" onClick={() => setView('bills')}>View bills</Button>
    </> : <>
      {step === 'name' ? <>
        <label className="text-sm">Tab title <input autoFocus disabled={create.isPending} className="min-h-11 w-full rounded-lg border border-border p-2" value={title} onChange={event => setTitle(Array.from(event.target.value).slice(0, 100).join(''))} /></label>
        {create.isError && <p role="alert">{create.error.message}</p>}
        <Button disabled={create.isPending || !title.trim()} onClick={() => create.mutate()}>{create.isPending ? 'Creating…' : 'Create Tab'}</Button>
        <Button disabled={create.isPending} variant="secondary" onClick={() => setStep('select')}>Back to bills</Button>
      </> : <>
        {step === 'browse' && !!bills.data?.length && <p className="text-sm text-foreground-muted">A Tab combines two or more bills.</p>}
        {step === 'browse' && (bills.data?.length ?? 0) >= 2 && <Button onClick={() => { setSelected([]); setStep('select') }}>New Tab</Button>}
        {step === 'select' && <p>Choose the bills to combine in your Tab.</p>}
        {bills.isLoading && <p>Loading bills…</p>}
        {bills.isError && <div role="alert">Could not load bills. <Button variant="secondary" onClick={() => void bills.refetch()}>Retry</Button></div>}
        {bills.data?.length === 0 && <div className="flex flex-col items-center gap-3 py-12 text-center"><p className="text-sm text-foreground-muted">No bills yet.</p><Button onClick={() => navigate('/')}>Start a bill</Button></div>}
        {bills.data && <ul className="flex flex-col gap-2">{bills.data.map(bill => <li key={bill.id}><BillRow bill={bill} selecting={step === 'select'} selected={selected.includes(bill.id)} onOpen={() => step === 'select' ? setSelected(selected.includes(bill.id) ? selected.filter(id => id !== bill.id) : selected.length < 50 ? [...selected, bill.id] : selected) : navigate(`/bill/${bill.id}/settle`)} /></li>)}</ul>}
        {step === 'select' && <div className="fixed inset-x-0 bottom-0 mx-auto flex max-w-md flex-col gap-2 border-t border-border bg-background p-4"><div><Badge>{selected.length} selected</Badge>{selected.length < 2 && <span className="ml-2 text-sm">Choose at least 2 bills</span>}</div><div className="flex gap-2"><Button variant="secondary" onClick={cancel}>Cancel</Button><Button className="flex-1" disabled={selected.length < 2} onClick={() => { setTitle('New Tab'); setStep('name') }}>Next</Button></div></div>}
      </>}
    </>}
    {me && !me.hasEmail && (me.passkeysEnabled ? !me.hasPasskey : true) && step === 'browse' && <div className="rounded-lg border border-border bg-surface p-4 text-sm"><p>{me.passkeysEnabled ? 'Add an email or passkey to keep your bills across devices.' : 'Add an email to keep your bills across devices.'}</p><Button variant="ghost" onClick={() => setProfileOpen(true)}>Set up</Button></div>}
    <ProfileDrawer open={profileOpen} onOpenChange={setProfileOpen} />
  </div>
}

function BillRow({ bill, onOpen, selecting, selected }: { bill: SessionSummary; onOpen: () => void; selecting: boolean; selected: boolean }) {
  const title = bill.title ?? bill.restaurantName ?? 'Untitled bill'
  return <button type="button" aria-pressed={selecting ? selected : undefined} onClick={onOpen} className="flex min-h-11 w-full items-center justify-between rounded-lg border border-border bg-surface px-4 py-3 text-left">
    <span className="flex items-center gap-2">{selecting && <span aria-hidden="true">{selected ? '☑' : '☐'}</span>}{bill.hasReceipt && <Receipt size={16} className="text-foreground-muted" />}<span><span className="block font-medium">{title}</span><span className="block text-xs text-foreground-muted">{bill.billDate ? formatDate(bill.billDate, true) : `Updated ${formatDate(bill.updatedAt)}`}</span></span></span>
    {bill.totalPaidCents == null ? <Badge tone="attention">No total</Badge> : <span className="shrink-0 text-right"><span className="block font-receipt text-sm font-medium">{formatCents(bill.totalPaidCents)}</span><span className="block text-xs text-foreground-muted">Total paid</span></span>}
  </button>
}
