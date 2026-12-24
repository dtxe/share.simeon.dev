import { useState } from 'react'
import { QueryClient, QueryClientProvider, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronRight, Pencil, Plus } from 'lucide-react'
import { Link, Route, Switch, useLocation } from 'wouter'
import { Badge } from '../../components/ui/Badge'
import { Button } from '../../components/ui/Button'
import { useUnsavedWarning } from '../../hooks/useUnsavedWarning'
import { ApiError, guestApi, type GuestTabDetail } from '../../lib/api'
import BillWorkspace from '../BillWorkspace'
import { BalanceList, PaymentHistory, LoadingError, PersonMoney, TabTotalsCard } from './TabCommon'
import { PeopleEditor } from './TabPeople'
import { billFixHref, billIssues, knownPersonAmount, personHasOpenAmounts, plural } from './tabPresentation'
import { card, errorText, field } from './tabStyles'

// An edit link has its own session and draft caches, even when the owner
// opens it in a browser that already has a copy of the original bill.
export function GuestTab({ token }: { token: string }) {
  const [client] = useState(() => new QueryClient({ defaultOptions: { queries: { retry: false } } }))
  return <QueryClientProvider client={client}><GuestRoutes token={token} /></QueryClientProvider>
}

function GuestRoutes({ token }: { token: string }) {
  const query = useQuery({
    queryKey: ['tabs', 'guest'], queryFn: () => guestApi(token).getTab(),
    refetchInterval: 30000, refetchOnWindowFocus: true,
  })
  if (query.error instanceof ApiError && query.error.status === 404) {
    return <main className="mx-auto max-w-md space-y-3 p-6"><h1 className="font-semibold">This edit link is no longer available</h1><p>Ask the Tab owner for a new link.</p></main>
  }
  const tab = query.data
  if (!tab) return <LoadingError error={query.error} retry={() => void query.refetch()} />
  return <Switch>
    <Route path="/new">{() => <BillWorkspace key="new" guest={{ token, tab }} />}</Route>
    <Route path="/bill/:id">{p => <BillWorkspace key={p.id} guest={{ token, tab }} />}</Route>
    <Route path="/people"><PeopleEditor id={tab.id} initialTab={tab} guestToken={token} /></Route>
    <Route><GuestSummary token={token} tab={tab} /></Route>
  </Switch>
}

function GuestSummary({ token, tab }: { token: string; tab: GuestTabDetail }) {
  const [, navigate] = useLocation()
  const qc = useQueryClient()
  const [draft, setDraft] = useState<{ title: string; notes: string; revision: string } | null>(null)
  const dirty = !!draft && (draft.title !== tab.title || draft.notes !== (tab.notes ?? ''))
  useUnsavedWarning(dirty)
  const save = useMutation({
    mutationFn: () => guestApi(token).updateTab(draft!),
    onSuccess: detail => {
      qc.setQueryData(['tabs', 'guest'], detail)
      setDraft(null)
    },
    onError: () => void qc.invalidateQueries({ queryKey: ['tabs'] }),
  })
  const conflict = draft && draft.revision !== tab.revision
  if (draft) return <main className="mx-auto flex max-w-md flex-col gap-4 p-4">
    <h1 className="text-lg font-semibold">Edit Tab</h1>
    <label className="text-sm">Title<input className={field} value={draft.title} disabled={save.isPending} maxLength={100} onChange={event => setDraft({ ...draft, title: event.target.value })} /></label>
    <label className="text-sm">Note<textarea className={`${field} min-h-28`} value={draft.notes} disabled={save.isPending} maxLength={500} onChange={event => setDraft({ ...draft, notes: event.target.value })} />Anyone with a Tab link can read this note.</label>
    {conflict ? <section className={`${card} space-y-2 text-sm`}>
      <p role="alert">The Tab changed. Review the current title and note before saving your draft.</p>
      <strong>{tab.title}</strong><p className="whitespace-pre-wrap">{tab.notes || 'No note'}</p>
      <Button variant="secondary" onClick={() => { save.reset(); setDraft({ ...draft, revision: tab.revision }) }}>Keep my draft</Button>
    </section> : save.isError && <p role="alert">{errorText(save.error)}</p>}
    <div className="flex gap-2">
      <Button variant="secondary" disabled={save.isPending} onClick={() => { if (!dirty || window.confirm('Discard these unsaved changes?')) setDraft(null) }}>Cancel</Button>
      <Button className="flex-1" disabled={!dirty || !draft.title.trim() || save.isPending || !!conflict} onClick={() => save.mutate()}>Save changes</Button>
    </div>
  </main>

  const people = tab.people.map(p => ({ ...p, name: p.displayName ?? p.name }))
  return <main className="mx-auto flex max-w-md flex-col gap-4 px-4 pb-28 pt-5">
    <div className="flex items-center justify-between"><Badge tone="positive">Guest editor</Badge>
      <Button variant="ghost" onClick={() => { save.reset(); setDraft({ title: tab.title, notes: tab.notes ?? '', revision: tab.revision }) }}><Pencil size={16} />Edit Tab</Button>
    </div>
    <h1 className="break-words text-xl font-semibold">{tab.title}</h1>
    {tab.agentEnabled && <a href="/agent.md" rel="help noreferrer" className="text-sm text-primary underline">Agent instructions</a>}
    {tab.notes && <p className="whitespace-pre-wrap break-words text-sm">{tab.notes}</p>}
    <TabTotalsCard bills={tab.bills} totals={tab.totals} />
    {people[0]?.balanceCents != null && <section className={card}><BalanceList people={people} /></section>}
    <PaymentHistory payments={tab.paymentHistory} />
    <h2 className="flex items-center gap-2 font-semibold">Bills <Badge>{tab.bills.length}</Badge></h2>
    {!tab.bills.length && <p className="text-sm text-foreground-muted">Add the first receipt to this Tab.</p>}
    <div className="space-y-2">
      {tab.bills.map(bill => <Link key={bill.id} href={billFixHref(bill.id, tab.id, 'receipt')} className={`${card} flex items-center gap-3`}>
        <div className="min-w-0 flex-1 space-y-1"><strong className="block break-words">{bill.title}</strong>
          {bill.billDate && <p className="text-xs text-foreground-muted">{bill.billDate}</p>}
          {bill.payerId && <p className="text-sm text-primary">Paid by {people.find(person => person.id === bill.payerId)?.name}</p>}
          {billIssues(bill).map(issue => <Badge key={issue.kind} tone="attention">{issue.badge}</Badge>)}
          <span className="block text-xs text-primary">Edit bill</span>
        </div>
        <PersonMoney amount={bill.totalPaidCents} /><ChevronRight className="shrink-0 text-foreground-muted" size={16} />
      </Link>)}
    </div>
    {!!tab.billPeople.length && <>
      <hr className="border-border" />
      <div className="flex items-center justify-between"><h2 className="font-semibold">People</h2><Button variant="ghost" onClick={() => navigate('/people')}>{tab.totals.pendingPeopleCount ? 'Review people' : 'Edit people'}</Button></div>
      {tab.totals.pendingPeopleCount > 0 && <p className="text-sm text-warning">{plural(tab.totals.pendingPeopleCount, 'person', 'people')} to confirm</p>}
      {tab.billPeople.filter(person => !person.tabPersonId).map(person => {
        const bill = tab.bills.find(b => b.id === person.billId)
        return <div key={person.id} className="flex justify-between gap-2">
          <div className="min-w-0 break-words">{person.name}<p className="text-xs text-foreground-muted">{bill?.title}</p></div>
          <PersonMoney amount={bill?.missingTotal ? null : person.owedCents} provisional />
        </div>
      })}
      {people.filter(person => person.contributions.length).map(person => {
        const bills = tab.bills.filter(b => person.contributions.some(line => line.billId === b.id))
        return <div key={person.id} className="flex justify-between gap-2"><span>{person.name}</span><PersonMoney amount={knownPersonAmount(person.owedCents, bills)} provisional={personHasOpenAmounts(bills)} /></div>
      })}
    </>}
    <div className="fixed inset-x-0 bottom-0 mx-auto max-w-md border-t border-border bg-background p-4">
      <Button className="w-full" disabled={tab.bills.length >= 50} onClick={() => navigate('/new')}><Plus size={17} />{tab.bills.length >= 50 ? '50-bill limit reached' : 'Add receipt'}</Button>
    </div>
  </main>
}
