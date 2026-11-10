import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { RefreshCw } from 'lucide-react'
import { Badge } from '../../components/ui/Badge'
import { Button } from '../../components/ui/Button'
import { Section } from '../../components/ui/Section'
import { api, ApiError } from '../../lib/api'
import { BillStatus, PersonMoney, TabCalculationDetails, TabIssues, TabPersonCard, TabTotalsCard } from './TabCommon'
import { billIssues, knownPersonAmount, personHasOpenAmounts, plural } from './tabPresentation'
import { card } from './tabStyles'

export function PublicTab({ token }: { token: string }) {
  const [billsExpanded, setBillsExpanded] = useState<boolean | null>(null)
  const query = useQuery({
    queryKey: ['publicTab', token], queryFn: () => api.getPublicTab(token),
    refetchInterval: 30000, refetchIntervalInBackground: false, refetchOnWindowFocus: true,
    retry: (count, error) => !(error instanceof ApiError && (error.status === 404 || error.status === 410)) && count < 1,
  })
  const unavailable = query.error instanceof ApiError && (query.error.status === 404 || query.error.status === 410)
  if (unavailable) return <main className="mx-auto max-w-md space-y-3 p-6"><h1 className="font-semibold">This link is no longer available</h1><p className="text-sm text-foreground-muted">Ask the person who sent it for a current link.</p></main>
  if (!query.data) return <main className="p-6">{query.isError ? <><p role="alert">Could not load this Tab. Please try again.</p><Button variant="secondary" onClick={() => void query.refetch()}>Retry</Button></> : 'Loading Tab…'}</main>
  const tab = query.data
  const billsOpen = billsExpanded ?? tab.bills.some(bill => billIssues(bill).length > 0)
  return <main className="mx-auto flex max-w-md flex-col gap-4 px-4 py-6">
    <div><h1 className="break-words text-lg font-semibold">{tab.title}</h1><div className="mt-2 flex flex-wrap gap-2"><Badge>{plural(tab.bills.length, 'bill')}</Badge><Badge>Updates when edited</Badge></div></div>
    {tab.notes && <section className={card} aria-label="Note from the sender"><h2 className="mb-2 text-sm font-semibold">Note from the sender</h2><p className="whitespace-pre-wrap text-sm">{tab.notes}</p></section>}
    {query.isRefetchError && <div role="alert" className="space-y-2 rounded-lg border border-warning/30 bg-warning-soft p-3 text-sm"><p>Could not check for updates. These are the last amounts we could retrieve; check again before paying.</p><Button variant="secondary" onClick={() => void query.refetch()}>Retry</Button></div>}
    {tab.bills.length === 0 ? <section className={`${card} space-y-2`}><h2 className="font-semibold">No bills in this Tab yet</h2><p className="text-sm text-foreground-muted">The person who shared it needs to add bills before there are amounts to use.</p></section> : <>
      <TabTotalsCard totals={tab.totals} bills={tab.bills} />
      <TabIssues totals={tab.totals} bills={tab.bills} />
      <h2 className="font-semibold">People</h2>
      {tab.people.length === 0 && <p className="text-sm text-foreground-muted">The sender has not added people to these bills yet.</p>}
      {tab.people.map(person => {
        const personBills = person.contributions.flatMap(line => tab.bills.filter(bill => bill.key === line.billKey))
        const amount = knownPersonAmount(person.owedCents, personBills)
        if (person.pending) return <article key={person.key} className={`${card} space-y-2`}>
          <div className="flex items-start justify-between gap-3"><div className="min-w-0"><h3 className="break-words font-medium">{person.name}</h3><p className="mt-1 text-sm text-foreground-muted">{personBills.map(bill => bill.title).join(', ')}</p></div><PersonMoney amount={amount} /></div>
          <Badge tone="attention">Person not confirmed</Badge>
          <p className="text-sm text-foreground-muted">Shown separately until the person who shared this Tab confirms who it belongs to. Check with them before using this amount.</p>
        </article>
        return <TabPersonCard key={person.key} name={person.name} amount={amount} billCount={person.contributions.length} provisional={personHasOpenAmounts(personBills)}>
          {person.contributions.map(line => {
            const bill = tab.bills.find(item => item.key === line.billKey)
            return <div key={line.billKey} className="flex min-h-12 items-center justify-between gap-3 py-2 text-sm"><span>{bill?.title}</span><PersonMoney amount={knownPersonAmount(line.owedCents, bill ? [bill] : [])} /></div>
          })}
        </TabPersonCard>
      })}
      <Section title="Bills" summary={<Badge>{plural(tab.bills.length, 'bill')}</Badge>} open={billsOpen} onToggle={() => setBillsExpanded(!billsOpen)}>
        <div className="space-y-2">{tab.bills.map(bill => <BillStatus key={bill.key} bill={bill} owner={false} />)}</div>
      </Section>
      <TabCalculationDetails totals={tab.totals} />
    </>}
    <footer className="space-y-2 border-t border-dashed border-border pt-3 text-xs text-foreground-muted">
      <p>Shares update when the sender changes this Tab or its bills.</p>
      <div className="flex items-center justify-between gap-3"><p>Checked {new Date(query.dataUpdatedAt).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' })}</p><Button variant="ghost" disabled={query.isFetching} onClick={() => void query.refetch()}><RefreshCw size={14} aria-hidden="true" />{query.isFetching ? 'Checking…' : 'Refresh'}</Button></div>
    </footer>
  </main>
}
