import { useRef, useState } from 'react'
import { Link, useLocation } from 'wouter'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft, MoreHorizontal, Pencil, Plus, Share2, Trash2 } from 'lucide-react'
import { AppHeader } from '../../components/AppHeader'
import { ShareLinkDrawer } from '../../components/ShareLinkDrawer'
import { Badge } from '../../components/ui/Badge'
import { Button } from '../../components/ui/Button'
import { SegmentedControl } from '../../components/ui/SegmentedControl'
import { TabPayments } from './TabPayments'
import { useActiveOwner } from '../../hooks/useActiveOwner'
import { useUnsavedWarning } from '../../hooks/useUnsavedWarning'
import { api, ApiError, type TabDetail, type TabPaymentChange } from '../../lib/api'
import { AddBills, BillAccessNote } from './AddBills'
import { ConfirmPerson, PendingPerson } from './ConfirmPerson'
import { LoadingError, PersonMoney, TabCalculationDetails, TabIssues, TabPersonCard, TabTotalsCard } from './TabCommon'
import { knownPersonAmount, personHasOpenAmounts, plural } from './tabPresentation'
import { card, errorText, field } from './tabStyles'

type Draft = { revision: string; title: string; notes: string; billIds: string[]; original: string }
const draftValue = (title: string, notes: string, billIds: string[]) => JSON.stringify([title.trim(), notes.trim(), [...billIds].sort()])
function startDraft(tab: TabDetail): Draft {
  const billIds = tab.bills.map(bill => bill.id)
  return { revision: tab.revision, title: tab.title, notes: tab.notes ?? '', billIds, original: draftValue(tab.title, tab.notes ?? '', billIds) }
}

export function TabSummary({ id }: { id: string }) {
  const query = useQuery({ queryKey: ['tabs', id], queryFn: () => api.getTab(id), refetchOnWindowFocus: true, refetchInterval: query => query.state.data?.editUrl ? 30000 : false })
  if (!query.data) return <LoadingError error={query.error} retry={() => void query.refetch()} />
  return <Summary key={id} id={id} tab={query.data} />
}

function Summary({ id, tab }: { id: string; tab: TabDetail }) {
  const [, navigate] = useLocation()
  const qc = useQueryClient()
  const active = useActiveOwner()
  const bills = useQuery({ queryKey: ['myBills'], queryFn: api.getMyBills, refetchOnWindowFocus: true })
  const [adding, setAdding] = useState(false)
  const [draft, setDraft] = useState<Draft | null>(null)
  const [latest, setLatest] = useState<TabDetail | null>(null)
  const [refreshError, setRefreshError] = useState('')
  const [refreshing, setRefreshing] = useState(false)
  const [notice, setNotice] = useState('')
  const [confirmPerson, setConfirmPerson] = useState<string | null>(null)
  const [access, setAccess] = useState<'view' | 'edit'>('view')
  const editing = access === 'edit'
  const [shareOpen, setShareOpen] = useState(false)
  const [shareUrl, setShareUrl] = useState<string | null>(tab.shareUrl)
  const [shareExists, setShareExists] = useState(tab.shareLinkExists)
  const [rotateConfirm, setRotateConfirm] = useState(false)
  const [shareBusy, setShareBusy] = useState(false)
  const shareBusyRef = useRef(false)
  const [shareError, setShareError] = useState('')
  const dirty = draft !== null && draftValue(draft.title, draft.notes, draft.billIds) !== draft.original
  useUnsavedWarning(dirty)

  const save = useMutation({
    mutationFn: (value: Draft) => api.updateTab(id, { revision: value.revision, title: value.title.trim(), notes: value.notes.trim(), billIds: value.billIds }),
    onSuccess: detail => {
      if (!active()) return
      qc.setQueryData(['tabs', id], detail)
      void qc.invalidateQueries({ queryKey: ['tabs'] })
      setDraft(null)
      setNotice('Changes saved.')
    },
  })
  const remove = useMutation({
    mutationFn: () => api.deleteTab(id),
    onSuccess: () => { if (!active()) return; void qc.invalidateQueries({ queryKey: ['tabs'] }); navigate('/history?view=tabs') },
  })
  const payment = useMutation({
    mutationFn: (change: TabPaymentChange) => api.updateTab(id, change),
    onSuccess: detail => {
      if (!active()) return
      qc.setQueryData(['tabs', id], detail)
      void qc.invalidateQueries({ queryKey: ['tabs'] })
    },
    onError: error => {
      if (active() && error instanceof ApiError && error.status === 409) void qc.invalidateQueries({ queryKey: ['tabs'] })
    },
  })
  function edit() {
    if (tab.editUrl) void bills.refetch()
    save.reset()
    setLatest(null)
    setRefreshError('')
    setDraft(startDraft(tab))
    window.scrollTo({ top: 0 })
  }
  function cancel() {
    if (save.isPending || (dirty && !window.confirm('Discard these unsaved changes?'))) return
    setDraft(null)
    save.reset()
    window.scrollTo({ top: 0 })
  }
  async function reviewLatest() {
    setRefreshing(true)
    setRefreshError('')
    try {
      const [detail, ownedBills] = await Promise.all([api.getTab(id), api.getMyBills()])
      if (!active()) return
      qc.setQueryData(['tabs', id], detail)
      qc.setQueryData(['myBills'], ownedBills)
      setLatest(detail)
    } catch { if (active()) setRefreshError('Could not load the latest Tab. Your edits are still here. Try again.') }
    finally { if (active()) setRefreshing(false) }
  }
  const pendingPeople = tab.billPeople.filter(person => !person.tabPersonId)
  function reviewPeople() {
    if (pendingPeople.length === 1) setConfirmPerson(pendingPeople[0].id)
    else navigate(`/tab/${id}/people`)
  }
  function openSharing(mode: 'view' | 'edit') {
    if (shareBusyRef.current) return
    setAccess(mode)
    setShareUrl(mode === 'edit' ? tab.editUrl ?? null : tab.shareUrl)
    setShareExists(mode === 'edit' ? !!tab.editUrl : tab.shareLinkExists)
    setShareError('')
    setShareOpen(true)
  }
  async function share(action: 'create' | 'rotate' | 'revoke') {
    if (draft || shareBusyRef.current) return
    shareBusyRef.current = true
    setShareBusy(true)
    setShareError('')
    try {
      if (action === 'revoke') {
        if (editing) await api.revokeTabEditLink(id)
        else await api.revokeTabShare(id)
        if (!active()) return
        setShareUrl(null)
        setShareExists(false)
        setShareOpen(false)
        setNotice(editing ? 'Guest editing turned off.' : 'View-only link turned off.')
      } else if (editing) {
        const result = await api.tabEditLink(id, action === 'rotate')
        if (!active()) return
        setShareUrl(result.editUrl)
        setShareExists(true)
      } else {
        const result = await (action === 'create' ? api.shareTab(id) : api.rotateTabShare(id))
        if (!active()) return
        setShareUrl(result.shareUrl)
        setShareExists(result.shareLinkExists)
      }
      setRotateConfirm(false)
      await qc.invalidateQueries({ queryKey: ['tabs'] })
    } catch (error) { if (active()) setShareError(errorText(error)) }
    finally { shareBusyRef.current = false; if (active()) setShareBusy(false) }
  }

  if (adding) return <AddBills tab={tab} onClose={count => {
    setAdding(false)
    if (count) setNotice(`${plural(count, 'bill')} added.`)
    window.scrollTo({ top: 0 })
  }} />

  // Editing is a separate mode, not a form below the last saved summary. Its
  // only primary actions are Cancel and Save; sharing cannot publish stale edits.
  if (draft) return <main className="mx-auto flex max-w-md flex-col gap-4 px-4 pb-32">
    <AppHeader />
    <div className="flex items-center justify-between gap-3"><h1 className="text-lg font-semibold">Edit Tab</h1><Badge tone={dirty ? 'attention' : 'neutral'}>{dirty ? 'Unsaved changes' : 'Editing'}</Badge></div>
    <label className="block text-sm">Title<input autoFocus disabled={save.isPending} className={field} value={draft.title} onChange={event => setDraft({ ...draft, title: Array.from(event.target.value).slice(0, 100).join('') })} /></label>
    <label className="block text-sm">Note<textarea disabled={save.isPending} className={`${field} min-h-28`} value={draft.notes} onChange={event => setDraft({ ...draft, notes: Array.from(event.target.value).slice(0, 500).join('') })} /><span className="mt-1 block text-xs text-foreground-muted">Anyone with this Tab’s link can read this note.</span></label>
    <fieldset disabled={save.isPending} className="space-y-2">
      <legend className="mb-2 flex items-center gap-2 font-semibold">Bills in this Tab <Badge>{plural(draft.billIds.length, 'bill')}</Badge></legend>
      <p className="text-sm text-foreground-muted">Removing a bill clears its payer on this Tab. The original bill and recorded payments stay intact.</p>
      {draft.billIds.some(billId => !tab.bills.some(bill => bill.id === billId)) && <BillAccessNote tab={tab} />}
      {bills.isLoading && <p>Loading bills…</p>}
      {bills.isError && <div role="alert">Could not load bills. <Button variant="secondary" onClick={() => void bills.refetch()}>Retry</Button></div>}
      {bills.data?.map(bill => <label className={`${card} flex min-h-14 cursor-pointer items-start gap-3`} key={bill.id}>
        <input type="checkbox" className="mt-1" checked={draft.billIds.includes(bill.id)} onChange={event => setDraft({ ...draft, billIds: event.target.checked ? [...draft.billIds, bill.id] : draft.billIds.filter(item => item !== bill.id) })} />
        <span className="min-w-0 flex-1"><span className="block font-medium">{bill.title ?? bill.restaurantName ?? 'Untitled bill'}</span><span className="mt-1 block text-xs text-foreground-muted">{new Date(bill.billDate ?? bill.updatedAt).toLocaleDateString()}</span>{tab.bills.some(item => item.id === bill.id) && !draft.billIds.includes(bill.id) && <Badge className="mt-2" tone="attention">Will be removed</Badge>}</span>
        <PersonMoney amount={bill.totalPaidCents} />
      </label>)}
      {draft.billIds.length >= 40 && <Badge tone="attention">{draft.billIds.length} of 50 bills selected</Badge>}
      {draft.billIds.length > 50 && <p role="alert" className="text-warning">Choose up to 50 bills for one Tab.</p>}
    </fieldset>
    {save.isError && <div role="alert" className={`${card} space-y-2 border-warning/30 text-sm`}>
      <p>{save.error instanceof ApiError && save.error.status === 409 ? 'This Tab changed while you were editing. Your draft is still here. Review the saved version before applying your changes.' : errorText(save.error)}</p>
      {save.error instanceof ApiError && save.error.status === 409 && <Button variant="secondary" disabled={refreshing} onClick={() => void reviewLatest()}>Review latest Tab</Button>}
    </div>}
    {refreshError && <p role="alert" className="text-sm text-warning">{refreshError}</p>}
    {latest && <section className={`${card} space-y-2 text-sm`} aria-label="Latest saved Tab">
      <h2 className="font-semibold">Latest saved version</h2><p>{latest.title}</p>{latest.notes && <p className="whitespace-pre-wrap">{latest.notes}</p>}<p>{latest.bills.map(bill => bill.title).join(', ') || 'No bills'}</p>
      <p>Applying your draft will replace these details and the selected bills. Your draft has not been removed.</p>
      {draft.billIds.some(billId => !bills.data?.some(bill => bill.id === billId)) && <p className="text-warning">A selected bill is no longer available. It will be removed from this draft; your title and note will be kept.</p>}
      <Button variant="secondary" onClick={() => { setDraft({ ...draft, revision: latest.revision, billIds: draft.billIds.filter(billId => bills.data?.some(bill => bill.id === billId)), original: startDraft(latest).original }); setLatest(null); save.reset() }}>Keep my draft for saving</Button>
    </section>}
    <div className="fixed inset-x-0 bottom-0 z-10 mx-auto flex max-w-md gap-2 border-t border-border bg-background p-4">
      <Button variant="secondary" className="flex-1" disabled={save.isPending} onClick={cancel}>Cancel</Button>
      <Button className="flex-1" disabled={!dirty || !draft.title.trim() || draft.billIds.length > 50 || save.isPending || refreshing || !bills.data || !!latest || (save.isError && save.error instanceof ApiError && save.error.status === 409)} onClick={() => save.mutate(draft)}>{save.isPending ? 'Saving…' : 'Save changes'}</Button>
    </div>
  </main>

  const addBills = <Button variant={tab.bills.length ? 'ghost' : 'primary'} className={tab.bills.length ? "px-2" : "w-full"} disabled={payment.isPending} onClick={() => setAdding(true)}>
    <Plus size={16} aria-hidden="true" />Add bills
  </Button>
  return <main className="mx-auto flex max-w-md flex-col gap-4 px-4 pb-28">
    <AppHeader />
    <Link href="/history?view=tabs" className="inline-flex min-h-11 items-center gap-2 self-start text-sm"><ArrowLeft size={16} aria-hidden="true" />Tabs</Link>
    <div>
      <h1 className="break-words text-lg font-semibold">{tab.title}</h1>
      <div className="mt-2 flex flex-wrap items-center justify-between gap-1"><Badge>{plural(tab.bills.length, 'bill')}</Badge><div className="flex items-center gap-1">
      {tab.bills.length > 0 && addBills}
      <Button variant="ghost" className="px-2" disabled={payment.isPending} onClick={edit}><Pencil size={16} aria-hidden="true" />Edit Tab</Button>
      <details className="relative"><summary className="flex min-h-11 min-w-11 cursor-pointer list-none items-center justify-center rounded-lg text-foreground-muted [&::-webkit-details-marker]:hidden" aria-label="More Tab actions"><MoreHorizontal size={20} aria-hidden="true" /></summary><div className="absolute right-0 z-20 w-48 rounded-lg border border-border bg-surface p-2 shadow-lg"><Button variant="destructive" disabled={remove.isPending || payment.isPending} onClick={() => { if (window.confirm('Delete this Tab and its payment history? Its original bills will not be deleted.')) remove.mutate() }}><Trash2 size={16} aria-hidden="true" />Delete Tab</Button></div></details>
      </div></div>
    </div>
    {tab.editUrl && <Button variant="secondary" className="self-start" onClick={() => openSharing('edit')}>Guest editing is on · Manage</Button>}
    {notice && <p role="status" className="text-sm text-primary">{notice}</p>}
    {remove.isError && <p role="alert">{errorText(remove.error)}</p>}
    {tab.bills.length === 0 ? <section className={`${card} space-y-3 text-center`}>
      <h2 className="font-semibold">This Tab has no bills yet</h2><p className="text-sm text-foreground-muted">Add your bills or invite guests to add receipts.</p>
      {addBills}
      {!tab.editUrl && <Button className="w-full" variant="secondary" onClick={() => openSharing('edit')}>Invite guests</Button>}
    </section> : <>
      <TabTotalsCard totals={tab.totals} bills={tab.bills} />
      <TabIssues totals={tab.totals} bills={tab.bills} tabId={id} onReviewPeople={reviewPeople} />
      {tab.notes && <div className={card}><div className="mb-2 flex items-center gap-2"><h2 className="font-semibold">Note</h2><Badge>Visible via link</Badge></div><p className="whitespace-pre-wrap text-sm">{tab.notes}</p></div>}
      <div className="flex items-center justify-between gap-3"><h2 className="font-semibold">People’s shares</h2><Button variant="ghost" disabled={payment.isPending} onClick={() => navigate(`/tab/${id}/people`)}>Edit people</Button></div>
      {tab.people.length === 0 && pendingPeople.length === 0 && <p className="text-sm text-foreground-muted">Add people to a bill to see their shares here.</p>}
      {pendingPeople.length > 0 && <section id="people-to-confirm" className="scroll-mt-4 space-y-3" aria-label="People to confirm">
        {pendingPeople.map(person => <PendingPerson key={person.id} person={person} tab={tab} onConfirm={() => setConfirmPerson(person.id)} />)}
      </section>}
      {tab.people.map(person => {
        const personBills = person.contributions.flatMap(line => tab.bills.filter(bill => bill.id === line.billId))
        return <TabPersonCard key={person.id} name={person.name} amount={knownPersonAmount(person.owedCents, personBills)} billCount={person.contributions.length} provisional={personHasOpenAmounts(personBills)}>
          {person.contributions.map(line => {
            const bill = tab.bills.find(item => item.id === line.billId)
            return <Link key={line.billId} href={`/bill/${line.billId}/settle`} className="flex min-h-12 items-center justify-between gap-3 py-2 text-sm text-primary"><span>{bill?.title}</span><PersonMoney amount={knownPersonAmount(line.owedCents, bill ? [bill] : [])} /></Link>
          })}
        </TabPersonCard>
      })}
      <hr className="border-border" />
    </>}
    <TabPayments tab={tab} write={payment} />
    {tab.bills.length > 0 && <>
      <TabCalculationDetails totals={tab.totals} />
      <div className="fixed inset-x-0 bottom-0 z-10 mx-auto flex max-w-md gap-2 border-t border-border bg-background p-4">
        {pendingPeople.length > 0 && <Button variant="secondary" className="flex-1" disabled={payment.isPending} onClick={reviewPeople}>Review people<Badge>{pendingPeople.length}</Badge></Button>}
        <Button className="flex-1" disabled={shareBusy || payment.isPending} onClick={() => openSharing('view')}><Share2 size={16} aria-hidden="true" />Share Tab</Button>
      </div>
    </>}
    <ConfirmPerson tab={tab} personId={confirmPerson} onClose={() => setConfirmPerson(null)} onConfirmed={setNotice} />
    <ShareLinkDrawer open={shareOpen} onOpenChange={setShareOpen} title="Share this Tab"
      accessOptions={<SegmentedControl aria-label="Link access" value={access} onChange={openSharing} options={[{ value: 'view', label: 'View only' }, { value: 'edit', label: 'Can edit' }]} />}
      editing={editing}
      disclosure={editing
        ? 'Anyone with this link can edit the Tab, change its original bills and splits, and add or replace receipts. Changes also appear wherever those bills are shared. Guests can see payers and balances. Only you can record payments and see payment history.'
        : 'Anyone with this link can see the Tab note, shares, payers, balances and receipt photos. Payment history stays private.'}
      shareUrl={shareUrl} shareLinkExists={shareExists} shareLinkAvailable={!!shareUrl} rotateConfirm={rotateConfirm} onRotateConfirmChange={setRotateConfirm} onRotate={() => void share('rotate')} onRevoke={() => void share('revoke')} onCreate={() => void share('create')} rotating={shareBusy} error={shareError} />
  </main>
}
