import { useQuery } from '@tanstack/react-query'
import { Button } from '../../components/ui/Button'
import { api, ApiError } from '../../lib/api'
import { formatCents } from '../../lib/split'
import { BillStatus, TabTotalsCard } from './TabCommon'
import { card } from './tabStyles'

export function PublicTab({ token }: { token: string }) {
  const query = useQuery({ queryKey: ['publicTab', token], queryFn: () => api.getPublicTab(token), refetchInterval: 30000, refetchIntervalInBackground: false, refetchOnWindowFocus: true, retry: (count, error) => !(error instanceof ApiError && (error.status === 404 || error.status === 410)) && count < 1 })
  const unavailable = query.error instanceof ApiError && (query.error.status === 404 || query.error.status === 410)
  if (unavailable) return <main className="p-6">This Tab link is invalid or has been revoked.</main>
  if (!query.data) return <main className="p-6">{query.isError ? <><p role="alert">Could not load this Tab. Please try again.</p><Button variant="secondary" onClick={() => void query.refetch()}>Retry</Button></> : 'Loading Tab…'}</main>
  const tab = query.data
  return <main className="mx-auto flex max-w-md flex-col gap-4 px-4 py-8">
    <h1 className="text-lg font-semibold">{tab.title}</h1>
    <p className="text-sm text-foreground-muted">This is a live Tab. Amounts and membership update when the owner edits the Tab or its bills.</p>
    <p className="text-xs">Last checked: {new Date(query.dataUpdatedAt).toLocaleTimeString()}</p>
    {query.isRefetchError && <div role="alert">Could not refresh; showing the last successful view. <Button variant="secondary" onClick={() => void query.refetch()}>Retry</Button></div>}
    <TabTotalsCard totals={tab.totals} />
    {tab.notes && <div className={card}><strong>Notes</strong><p className="whitespace-pre-wrap">{tab.notes}</p></div>}
    <h2 className="font-semibold">People</h2>
    {tab.people.length === 0 && <p>No people yet.</p>}
    {tab.people.map(person => <details className={card} key={person.key}>
      <summary className="min-h-11 cursor-pointer">{person.name} {person.pending && `(pending match · ${tab.bills.find(bill => bill.key === person.contributions[0]?.billKey)?.title ?? 'bill'})`} — <span className="font-receipt">{formatCents(person.owedCents)}</span></summary>
      {person.contributions.map(contribution => <p key={contribution.billKey} className="flex justify-between border-t border-dashed border-border py-2"><span>{tab.bills.find(bill => bill.key === contribution.billKey)?.title}</span><span className="font-receipt">{formatCents(contribution.owedCents)}</span></p>)}
    </details>)}
    <h2 className="font-semibold">Bills</h2>
    {tab.bills.length === 0 && <p>No bills yet.</p>}
    {tab.bills.map(bill => <BillStatus key={bill.key} bill={{ ...bill, id: '' }} owner={false} />)}
  </main>
}
