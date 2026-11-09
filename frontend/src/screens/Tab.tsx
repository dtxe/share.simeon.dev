import { useEffect, useState } from 'react'
import { Link, useLocation, useRoute } from 'wouter'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AppHeader } from '../components/AppHeader'
import { api, ApiError, type TabDetail, type TabGroup, type TabTotals } from '../lib/api'
import { formatCents } from '../lib/split'

const box = 'rounded-lg border border-border bg-surface p-4'
const input = 'w-full rounded border border-border p-2'
function Warnings({ totals }: { totals: TabTotals }) {
  return <div className="space-y-1 text-sm" role="status">
    {!totals.complete && <p>Amounts are incomplete and may change.</p>}
    {totals.missingTotalCount > 0 && <p>{totals.missingTotalCount} bills missing total paid.</p>}
    {totals.unassignedDishCount > 0 && <p>{totals.unassignedDishCount} unassigned dishes.</p>}
    {totals.pendingPeopleCount > 0 && <p>{totals.pendingPeopleCount} people need matching.</p>}
    {totals.allocationGapCents !== 0 && <p>Allocation gap: {formatCents(totals.allocationGapCents)}</p>}
  </div>
}
function Totals({ totals }: { totals: TabTotals }) {
  return <div className={box}><p>Known total paid: {formatCents(totals.knownTotalPaidCents)}</p><p>Allocated: {formatCents(totals.allocatedCents)}</p><p>Pending matching: {formatCents(totals.pendingCents)}</p><p>Allocation gap: {formatCents(totals.allocationGapCents)}</p><Warnings totals={totals} /></div>
}
function useUnsavedWarning(dirty: boolean) {
  useEffect(() => {
    if (!dirty) return
    const beforeUnload = (event: BeforeUnloadEvent) => { event.preventDefault() }
    const linkClick = (event: MouseEvent) => {
      const target = event.target as Element | null
      if (target?.closest('a[href]') && !window.confirm('Discard unsaved edits?')) { event.preventDefault(); event.stopPropagation() }
    }
    window.addEventListener('beforeunload', beforeUnload)
    document.addEventListener('click', linkClick, true)
    return () => { window.removeEventListener('beforeunload', beforeUnload); document.removeEventListener('click', linkClick, true) }
  }, [dirty])
}
function useTab(id: string) { return useQuery({ queryKey: ['tabs', id], queryFn: () => api.getTab(id) }) }
function errorText(err: unknown) { return err instanceof ApiError && err.status === 409 ? 'This Tab or its bill roster changed. Reload and review your edits before saving.' : err instanceof Error ? err.message : 'Something went wrong.' }

export function TabScreen() {
  const [, params] = useRoute('/tab/:id'); const id = params!.id
  const [, navigate] = useLocation(); const qc = useQueryClient(); const query = useTab(id)
  const [editing, setEditing] = useState(false); const [editRevision, setEditRevision] = useState(''); const [title, setTitle] = useState(''); const [notes, setNotes] = useState(''); const [members, setMembers] = useState<string[]>([])
  useUnsavedWarning(editing)
  const [shareUrl, setShareUrl] = useState<string | null>(null); const [shareError, setShareError] = useState('')
  const bills = useQuery({ queryKey: ['myBills'], queryFn: api.getMyBills })
  const save = useMutation({ mutationFn: () => api.updateTab(id, { revision: editRevision, title: title.trim(), notes: notes.trim(), billIds: members }), onSuccess: () => { setEditing(false); void qc.invalidateQueries({ queryKey: ['tabs'] }) } })
  const remove = useMutation({ mutationFn: () => api.deleteTab(id), onSuccess: () => { void qc.invalidateQueries({ queryKey: ['tabs'] }); navigate('/history?view=tabs') } })
  const tab = query.data
  if (!tab) return <div className="p-6">{query.isError ? errorText(query.error) : 'Loading Tab…'}</div>
  function edit() { setEditRevision(tab!.revision); setTitle(tab!.title); setNotes(tab!.notes ?? ''); setMembers(tab!.bills.map(b => b.id)); setEditing(true) }
  async function share(action: 'create' | 'rotate' | 'revoke') {
    try { setShareError(''); if (action === 'revoke') { await api.revokeTabShare(id); setShareUrl(null) } else { const result = await (action === 'create' ? api.shareTab(id) : api.rotateTabShare(id)); setShareUrl(result.shareUrl) } await qc.invalidateQueries({ queryKey: ['tabs'] }) } catch (e) { setShareError(errorText(e)) }
  }
  return <main className="mx-auto flex max-w-md flex-col gap-4 px-4 pb-10"><AppHeader /><Link href="/history?view=tabs">← Tabs</Link><h1 className="text-lg font-semibold">{tab.title}</h1><p>{tab.bills.length} bills</p>
    <Totals totals={tab.totals} />{tab.totals.pendingPeopleCount > 0 && <Link className="text-primary" href={`/tab/${id}/people`}>Review pending people</Link>}
    {tab.notes && <div className={box}><strong>Public notes</strong><p className="whitespace-pre-wrap">{tab.notes}</p></div>}
    <h2 className="font-semibold">People</h2>{tab.people.map(person => <details className={box} key={person.id}><summary>{person.name} — {formatCents(person.owedCents)}</summary>{person.contributions.map(c => <p key={c.billId}>{tab.bills.find(b => b.id === c.billId)?.title}: {formatCents(c.owedCents)}</p>)}</details>)}
    {tab.billPeople.filter(p => !p.tabPersonId).map(p => <p key={p.id}>Pending: {p.name} ({tab.bills.find(b => b.id === p.billId)?.title}) — {formatCents(p.owedCents)}</p>)}
    <h2 className="font-semibold">Bills</h2>{tab.bills.length === 0 && <p>No bills in this Tab. Use Add bills to get started.</p>}{tab.bills.map(b => <Link className={box} key={b.id} href={`/bill/${b.id}/settle`}>{b.title} — {b.missingTotal ? 'Total missing' : formatCents(b.totalPaidCents ?? 0)}</Link>)}
    <Link className="text-primary" href={`/tab/${id}/people`}>Match people</Link><button className="text-left text-primary" onClick={edit}>{tab.bills.length ? 'Edit title, notes and bills' : 'Add bills'}</button>
    {editing && <div className={`${box} space-y-3`}><label>Title<input className={input} value={title} onChange={e => setTitle(Array.from(e.target.value).slice(0, 100).join(''))} /></label><label>Notes (visible to anyone with the Tab link)<textarea className={input} value={notes} onChange={e => setNotes(Array.from(e.target.value).slice(0, 500).join(''))} /></label><fieldset><legend>Member bills (up to 50)</legend>{bills.data?.map(b => <label className="block" key={b.id}><input type="checkbox" checked={members.includes(b.id)} onChange={e => setMembers(e.target.checked ? [...members, b.id] : members.filter(x => x !== b.id))} /> {b.title ?? b.restaurantName ?? 'Untitled bill'}</label>)}</fieldset><button disabled={!title.trim() || members.length > 50 || save.isPending} onClick={() => save.mutate()}>Save</button> <button onClick={() => { if (window.confirm('Discard unsaved edits?')) setEditing(false) }}>Cancel</button>{save.isError && <p role="alert">{errorText(save.error)} <button onClick={() => { if (window.confirm('Discard edits and reload?')) { setEditing(false); void query.refetch() } }}>Reload</button></p>}</div>}
    <div className={`${box} space-y-2`}><h2>Share Tab</h2><p>Anyone with this link can see the Tab. Amounts and membership update when you edit this Tab or its bills; the link does not grant access to the underlying bills.</p>{(shareUrl || tab.shareUrl) && <><p className="break-all">{shareUrl || tab.shareUrl}</p><button onClick={() => void navigator.clipboard.writeText((shareUrl || tab.shareUrl)!)}>Copy link</button></>}<button onClick={() => void share('create')}>Get share link</button>{(tab.shareLinkExists || shareUrl) && <><button className="ml-3" onClick={() => { if (window.confirm('Invalidate all previous Tab links and generate a new one?')) void share('rotate') }}>Rotate link</button><button className="ml-3" onClick={() => { if (window.confirm('Revoke the Tab link?')) void share('revoke') }}>Revoke link</button></>}{shareError && <p role="alert">{shareError}</p>}</div>
    <button className="text-left text-warning" onClick={() => { if (window.confirm('Delete this Tab? Its bills will not be deleted.')) remove.mutate() }}>Delete Tab</button>{remove.isError && <p role="alert">{errorText(remove.error)}</p>}
  </main>
}

function initialGroups(tab: TabDetail): TabGroup[] {
  const groups: TabGroup[] = tab.people.map(p => ({ id: p.id, name: p.name, personIds: tab.billPeople.filter(bp => bp.tabPersonId === p.id).map(bp => bp.id) }))
  const used = new Set(groups.flatMap(g => g.personIds))
  for (const suggestion of tab.suggestedPeople) { const ids = suggestion.personIds.filter(id => !used.has(id)); if (ids.length) { groups.push({ name: suggestion.name, personIds: ids }); ids.forEach(id => used.add(id)) } }
  for (const p of tab.billPeople) if (!used.has(p.id)) groups.push({ name: p.name, personIds: [p.id] })
  return groups
}
export function TabPeopleScreen() {
  const [, params] = useRoute('/tab/:id/people'); const id = params!.id; const query = useTab(id); const qc = useQueryClient(); const [, navigate] = useLocation()
  const [groups, setGroups] = useState<TabGroup[] | null>(null); const [revision, setRevision] = useState(''); const [dirty, setDirty] = useState(false)
  useEffect(() => { if (query.data && groups === null) { setGroups(initialGroups(query.data)); setRevision(query.data.revision) } }, [query.data, groups])
  useUnsavedWarning(dirty)
  const save = useMutation({ mutationFn: () => api.saveTabPeople(id, revision, groups!.filter(g => g.personIds.length).map(g => ({ ...g, name: g.name.trim() }))), onSuccess: () => { setDirty(false); void qc.invalidateQueries({ queryKey: ['tabs'] }); navigate(`/tab/${id}`) } })
  if (!query.data || !groups) return <div className="p-6">{query.isError ? errorText(query.error) : 'Loading people…'}</div>
  const tab = query.data
  function move(personId: string, target: number | 'separate') { const source = tab.billPeople.find(p => p.id === personId)!; const next = groups!.map(g => ({ ...g, personIds: g.personIds.filter(id => id !== personId) })); if (target === 'separate') next.push({ name: source.name, personIds: [personId] }); else next[target].personIds.push(personId); setGroups(next); setDirty(true) }
  return <main className="mx-auto flex max-w-md flex-col gap-4 px-4 pb-10"><AppHeader /><button className="text-left" onClick={() => { if (!dirty || window.confirm('Discard unsaved matching edits?')) navigate(`/tab/${id}`) }}>← Tab</button><h1 className="text-lg font-semibold">Match people</h1><p>Suggestions are not saved until you confirm. Choose a group or separate each person; rename groups to merge or distinguish people.</p>
    {groups.map((g, index) => g.personIds.length > 0 && <section className={`${box} space-y-2`} key={index}><label>Group name<input className={input} value={g.name} onChange={e => { const name = Array.from(e.target.value).slice(0, 50).join(''); setGroups(groups.map((x, i) => i === index ? { ...x, name } : x)); setDirty(true) }} /></label>{!g.id && <p className="text-xs">Suggested / unsaved group</p>}{g.personIds.map(personId => { const person = tab.billPeople.find(p => p.id === personId)!; return <label key={personId} className="block text-sm">{person.name} — {tab.bills.find(b => b.id === person.billId)?.title}<select className={input} value={index} onChange={e => move(personId, e.target.value === 'separate' ? 'separate' : Number(e.target.value))}>{groups.map((group, i) => group.personIds.length > 0 && <option key={i} value={i}>{group.name}</option>)}<option value="separate">Separate person</option></select></label> })}</section>)}
    <button className="rounded bg-primary p-3 text-primary-foreground" disabled={save.isPending || groups.some(g => g.personIds.length > 0 && !g.name.trim())} onClick={() => save.mutate()}>Save matching</button>{save.isError && <p role="alert">{errorText(save.error)} <button onClick={() => { if (window.confirm('Discard edits and reload?')) { void query.refetch().then(result => { if (result.data) { setGroups(initialGroups(result.data)); setRevision(result.data.revision); setDirty(false) } }) } }}>Reload</button></p>}
  </main>
}
export function PublicTabScreen() {
  const [, params] = useRoute('/t/:token'); const token = params!.token
  const query = useQuery({ queryKey: ['publicTab', token], queryFn: () => api.getPublicTab(token), refetchInterval: 30000, refetchIntervalInBackground: false, refetchOnWindowFocus: true })
  if (!query.data) return <main className="p-6">{query.isError ? 'This Tab link is invalid or has been revoked.' : 'Loading Tab…'}</main>
  const tab = query.data
  return <main className="mx-auto flex max-w-md flex-col gap-4 px-4 py-8"><h1 className="text-lg font-semibold">{tab.title}</h1><p>This is a live Tab. Amounts and membership update when the owner edits the Tab or its bills.</p><p className="text-xs">Last checked: {new Date(query.dataUpdatedAt).toLocaleTimeString()}</p>{query.isRefetchError && <p role="alert">Could not refresh; showing the last successful view.</p>}<Totals totals={tab.totals} />{tab.notes && <div className={box}><strong>Notes</strong><p className="whitespace-pre-wrap">{tab.notes}</p></div>}<h2>People</h2>{tab.people.map(p => <details className={box} key={p.key}><summary>{p.name} {p.pending && `(pending match · ${tab.bills.find(b => b.key === p.contributions[0]?.billKey)?.title ?? 'bill'})`} — {formatCents(p.owedCents)}</summary>{p.contributions.map(c => <p key={c.billKey}>{tab.bills.find(b => b.key === c.billKey)?.title}: {formatCents(c.owedCents)}</p>)}</details>)}<h2>Bills</h2>{tab.bills.length === 0 && <p>No bills yet.</p>}{tab.bills.map(b => <p className={box} key={b.key}>{b.title} — {b.missingTotal ? 'Total missing' : formatCents(b.totalPaidCents ?? 0)}</p>)}</main>
}
