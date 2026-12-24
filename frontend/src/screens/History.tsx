import { useState } from 'react'
import { useLocation, useSearch } from 'wouter'
import { useQuery } from '@tanstack/react-query'
import { Layers, Plus } from 'lucide-react'
import { AppHeader } from '../components/AppHeader'
import { ProfileDrawer } from '../components/ProfileDrawer'
import { Badge } from '../components/ui/Badge'
import { Button } from '../components/ui/Button'
import { NewTab } from './tabs/NewTab'
import { BillInfo } from './tabs/BillPicker'
import { plural } from './tabs/tabPresentation'
import { useMe } from '../auth/useMe'
import { api } from '../lib/api'

export default function HistoryScreen() {
  const search = useSearch()
  const params = new URLSearchParams(search)
  const from = params.get('newTab')
  if (from) return <NewTab key={search} from={from} billId={params.get('bill')} />
  return <History view={params.get('view') === 'tabs' ? 'tabs' : 'bills'} />
}

function History({ view }: { view: 'tabs' | 'bills' }) {
  const [, navigate] = useLocation()
  const { data: me } = useMe()
  const bills = useQuery({ queryKey: ['myBills'], queryFn: api.getMyBills })
  const tabs = useQuery({ queryKey: ['tabs'], queryFn: api.getTabs, enabled: view === 'tabs' })
  const [profileOpen, setProfileOpen] = useState(false)
  const newTab = <Button onClick={() => navigate('/history?newTab=tabs')}><Plus size={16} aria-hidden="true" />New Tab</Button>
  const startBill = <Button onClick={() => navigate('/')}>Start a bill</Button>

  return <main className="mx-auto flex max-w-md flex-col gap-4 px-4 pb-32">
    <AppHeader />
    <nav aria-label="History views" className="flex gap-2">
      <Button variant={view === 'bills' ? 'primary' : 'secondary'} aria-current={view === 'bills' ? 'page' : undefined} onClick={() => navigate('/history')}>Bills</Button>
      <Button variant={view === 'tabs' ? 'primary' : 'secondary'} aria-current={view === 'tabs' ? 'page' : undefined} onClick={() => navigate('/history?view=tabs')}>Tabs</Button>
    </nav>
    {view === 'tabs' ? <>
      <div className="flex items-center justify-between">
        <h1 className="text-lg font-semibold">Your Tabs</h1>
        {tabs.data?.length !== 0 && (bills.data?.length === 0 ? startBill : newTab)}
      </div>
      {tabs.isLoading && <p>Loading Tabs…</p>}
      {tabs.isError && <div role="alert">Could not load Tabs. <Button variant="secondary" onClick={() => void tabs.refetch()}>Retry</Button></div>}
      {tabs.data?.length === 0 && <section className="flex flex-col items-center gap-3 py-8 text-center">
        <Layers aria-hidden="true" className="text-primary" />
        <h2 className="font-semibold">See what each person owes across bills</h2>
        <p className="text-sm text-foreground-muted">Start with one bill and add more as you go.</p>
        {bills.data?.length === 0 ? startBill : newTab}
      </section>}
      {tabs.data?.map(tab => <button className="flex min-h-11 items-center justify-between gap-3 rounded-lg border border-border bg-surface p-4 text-left" key={tab.id} onClick={() => navigate(`/tab/${tab.id}`)}>
        <span className="min-w-0 break-words">{tab.title}</span><Badge>{plural(tab.billCount, 'bill')}</Badge>
      </button>)}
    </> : <>
      <h1 className="text-lg font-semibold">Your bills</h1>
      {!!bills.data?.length && <Button onClick={() => navigate('/history?newTab=bills')}>
        {bills.data.length === 1 ? 'Start a Tab' : 'Combine bills into a Tab'}
      </Button>}
      {bills.isLoading && <p>Loading bills…</p>}
      {bills.isError && <div role="alert">Could not load bills. <Button variant="secondary" onClick={() => void bills.refetch()}>Retry</Button></div>}
      {bills.data?.length === 0 && <div className="flex flex-col items-center gap-3 py-12 text-center"><p className="text-sm text-foreground-muted">No bills yet.</p>{startBill}</div>}
      <ul className="flex flex-col gap-2">{bills.data?.map(bill => <li key={bill.id}>
        <button type="button" className="flex min-h-11 w-full items-center gap-2 rounded-lg border border-border bg-surface px-4 py-3 text-left" onClick={() => navigate(`/bill/${bill.id}/settle`)}>
          <BillInfo bill={bill} />
        </button>
      </li>)}</ul>
    </>}
    {me && !me.hasEmail && (me.passkeysEnabled ? !me.hasPasskey : true) && <div className="rounded-lg border border-border bg-surface p-4 text-sm"><p>{me.passkeysEnabled ? 'Add an email or passkey to keep your bills across devices.' : 'Add an email to keep your bills across devices.'}</p><Button variant="ghost" onClick={() => setProfileOpen(true)}>Set up</Button></div>}
    <ProfileDrawer open={profileOpen} onOpenChange={setProfileOpen} />
  </main>
}
