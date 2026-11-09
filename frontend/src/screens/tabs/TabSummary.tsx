import { useRef, useState } from 'react'
import { Link, useLocation } from 'wouter'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AppHeader } from '../../components/AppHeader'
import { ShareLinkDrawer } from '../../components/ShareLinkDrawer'
import { Button } from '../../components/ui/Button'
import { Section } from '../../components/ui/Section'
import { useActiveOwner } from '../../hooks/useActiveOwner'
import { useUnsavedWarning } from '../../hooks/useUnsavedWarning'
import { api, type TabDetail } from '../../lib/api'
import { formatCents } from '../../lib/split'
import { BillStatus, LoadingError, TabTotalsCard } from './TabCommon'
import { card, errorText, field } from './tabStyles'

export function TabSummary({ id }: { id: string }) {
  const query = useQuery({ queryKey: ['tabs', id], queryFn: () => api.getTab(id) })
  if (!query.data) return <LoadingError error={query.error} retry={() => void query.refetch()} />
  return <Summary key={id} id={id} tab={query.data} reload={() => void query.refetch()} />
}
function Summary({ id, tab, reload }: { id: string; tab: TabDetail; reload: () => void }) {
  const [, navigate] = useLocation()
  const qc = useQueryClient()
  const active = useActiveOwner()
  const bills = useQuery({ queryKey: ['myBills'], queryFn: api.getMyBills })
  const [billsOpen, setBillsOpen] = useState(true)
  const [editing, setEditing] = useState(false)
  const [editRevision, setEditRevision] = useState('')
  const [title, setTitle] = useState('')
  const [notes, setNotes] = useState('')
  const [members, setMembers] = useState<string[]>([])
  const [shareOpen, setShareOpen] = useState(false)
  const [shareUrl, setShareUrl] = useState<string | null>(tab.shareUrl)
  const [shareExists, setShareExists] = useState(tab.shareLinkExists)
  const [rotateConfirm, setRotateConfirm] = useState(false)
  const [shareBusy, setShareBusy] = useState(false)
  const shareBusyRef = useRef(false)
  const [shareError, setShareError] = useState('')
  useUnsavedWarning(editing)
  const save = useMutation({ mutationFn: () => api.updateTab(id, { revision: editRevision, title: title.trim(), notes: notes.trim(), billIds: members }), onSuccess: () => { if (!active()) return; setEditing(false); void qc.invalidateQueries({ queryKey: ['tabs'] }) } })
  const remove = useMutation({ mutationFn: () => api.deleteTab(id), onSuccess: () => { if (!active()) return; void qc.invalidateQueries({ queryKey: ['tabs'] }); navigate('/history?view=tabs') } })
  function edit() { setEditRevision(tab.revision); setTitle(tab.title); setNotes(tab.notes ?? ''); setMembers(tab.bills.map(bill => bill.id)); setEditing(true) }
  async function share(action: 'create' | 'rotate' | 'revoke') {
    if (shareBusyRef.current) return
    shareBusyRef.current = true
    setShareBusy(true)
    setShareError('')
    try {
      if (action === 'revoke') { await api.revokeTabShare(id); if (!active()) return; setShareUrl(null); setShareExists(false); setShareOpen(false) }
      else { const result = await (action === 'create' ? api.shareTab(id) : api.rotateTabShare(id)); if (!active()) return; setShareUrl(result.shareUrl); setShareExists(result.shareLinkExists) }
      setRotateConfirm(false)
      await qc.invalidateQueries({ queryKey: ['tabs'] })
    } catch (error) { if (active()) setShareError(errorText(error)) }
    finally { shareBusyRef.current = false; if (active()) setShareBusy(false) }
  }
  return <main className="mx-auto flex max-w-md flex-col gap-4 px-4 pb-28">
    <AppHeader />
    <Link href="/history?view=tabs" className="inline-flex min-h-11 items-center text-sm">← Tabs</Link>
    <div><h1 className="text-lg font-semibold">{tab.title}</h1><p className="text-sm text-foreground-muted">{tab.bills.length} bills</p></div>
    <TabTotalsCard totals={tab.totals} />
    {tab.totals.pendingPeopleCount > 0 && <Link className="inline-flex min-h-11 items-center text-warning underline" href={`/tab/${id}/people`}>{tab.totals.pendingPeopleCount} people need matching · Review</Link>}
    {tab.notes && <div className={card}><strong>Public notes</strong><p className="whitespace-pre-wrap">{tab.notes}</p></div>}
    <h2 className="font-semibold">People</h2>
    {tab.people.length === 0 && tab.totals.pendingPeopleCount === 0 && <p className="text-sm text-foreground-muted">No people yet. Add people to a bill to see their contributions.</p>}
    {tab.people.map(person => <details className={card} key={person.id}>
      <summary className="min-h-11 cursor-pointer">{person.name} — <span className="font-receipt">{formatCents(person.owedCents)}</span></summary>
      {person.contributions.map(contribution => <Link className="flex min-h-11 items-center justify-between border-t border-dashed border-border text-sm text-primary" key={contribution.billId} href={`/bill/${contribution.billId}/settle`}><span>{tab.bills.find(bill => bill.id === contribution.billId)?.title}</span><span className="font-receipt">{formatCents(contribution.owedCents)}</span></Link>)}
    </details>)}
    {tab.billPeople.filter(person => !person.tabPersonId).map(person => <p className={`${card} text-sm`} key={person.id}>Pending: {person.name} ({tab.bills.find(bill => bill.id === person.billId)?.title}) — <span className="font-receipt">{formatCents(person.owedCents)}</span></p>)}
    <Section title="Bills" summary={`${tab.bills.length} bills`} open={billsOpen} onToggle={() => setBillsOpen(!billsOpen)}>
      <div className="space-y-2">
        {tab.bills.length === 0 && <div><p>No bills in this Tab yet.</p>{!editing && <Button variant="secondary" onClick={edit}>Add bills</Button>}</div>}
        {tab.bills.map(bill => <BillStatus key={bill.id} bill={bill} owner />)}
      </div>
    </Section>
    {!editing && <Button variant="secondary" onClick={edit}>Edit title, notes and bills</Button>}
    {editing && <section className={`${card} space-y-3`}>
      <label className="block text-sm">Title<input disabled={save.isPending} className={field} value={title} onChange={event => setTitle(Array.from(event.target.value).slice(0, 100).join(''))} /></label>
      <label className="block text-sm">Notes (visible to anyone with the Tab link)<textarea disabled={save.isPending} className={field} value={notes} onChange={event => setNotes(Array.from(event.target.value).slice(0, 500).join(''))} /></label>
      <fieldset disabled={save.isPending}><legend>Member bills (up to 50)</legend>
        {bills.isLoading && <p>Loading bills…</p>}{bills.isError && <div role="alert">Could not load bills. <Button variant="secondary" onClick={() => void bills.refetch()}>Retry</Button></div>}
        {bills.data?.map(bill => <label className="flex min-h-11 items-center gap-3" key={bill.id}><input type="checkbox" checked={members.includes(bill.id)} onChange={event => setMembers(event.target.checked ? [...members, bill.id] : members.filter(item => item !== bill.id))} /> {bill.title ?? bill.restaurantName ?? 'Untitled bill'}</label>)}
      </fieldset>
      <div className="flex gap-2"><Button disabled={!title.trim() || members.length > 50 || save.isPending || !bills.data} onClick={() => save.mutate()}>Save</Button><Button disabled={save.isPending} variant="secondary" onClick={() => { if (window.confirm('Discard unsaved edits?')) setEditing(false) }}>Cancel</Button></div>
      {save.isError && <div role="alert" className="text-warning">{errorText(save.error)} <Button variant="secondary" onClick={() => { if (window.confirm('Discard edits and reload?')) { setEditing(false); reload() } }}>Reload</Button></div>}
    </section>}
    <Button variant="destructive" className="self-start" onClick={() => { if (window.confirm('Delete this Tab? Its bills will not be deleted.')) remove.mutate() }}>Delete Tab</Button>
    {remove.isError && <p role="alert">{errorText(remove.error)}</p>}
    <div className="fixed inset-x-0 bottom-0 mx-auto flex max-w-md gap-2 border-t border-border bg-background p-4">
      <Button variant="secondary" className="flex-1" onClick={() => { if (!editing || window.confirm('Discard unsaved edits?')) navigate(`/tab/${id}/people`) }}>Match people</Button>
      <Button className="flex-1" disabled={shareBusy} onClick={() => { setShareOpen(true); void share('create') }}>Share Tab</Button>
    </div>
    <ShareLinkDrawer open={shareOpen} onOpenChange={setShareOpen} title="Share this Tab" disclosure="Anyone with the link can see this live Tab. Amounts and membership update as you edit the Tab or its bills. This does not share the underlying bills." shareUrl={shareUrl} shareLinkExists={shareExists} shareLinkAvailable={!!shareUrl} rotateConfirm={rotateConfirm} onRotateConfirmChange={setRotateConfirm} onRotate={() => void share('rotate')} onRevoke={() => void share('revoke')} onCreate={() => void share('create')} rotating={shareBusy} error={shareError} />
  </main>
}
