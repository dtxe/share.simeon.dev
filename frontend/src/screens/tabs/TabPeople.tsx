import { useEffect, useState } from 'react'
import { useActiveOwner } from '../../hooks/useActiveOwner'
import { useLocation, useSearch } from 'wouter'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AppHeader } from '../../components/AppHeader'
import { Badge } from '../../components/ui/Badge'
import { Button } from '../../components/ui/Button'
import { useUnsavedWarning } from '../../hooks/useUnsavedWarning'
import { api, ApiError, guestApi, type GuestTabDetail, type TabDetail } from '../../lib/api'
import { formatCents } from '../../lib/split'
import { initialGroups, movePerson, rosterDisposition, sameNameConfirmedGroups } from './tabLogic'
import { LoadingError } from './TabCommon'
import { card, errorText, field } from './tabStyles'

export function TabPeople({ id }: { id: string }) {
  const query = useQuery({ queryKey: ['tabs', id], queryFn: () => api.getTab(id) })
  if (!query.data) return <LoadingError error={query.error} retry={() => void query.refetch()} />
  return <PeopleEditor key={id} id={id} initialTab={query.data} />
}

export function PeopleEditor({ id, initialTab, guestToken }: { id: string; initialTab: GuestTabDetail | TabDetail; guestToken?: string }) {
  const back = guestToken ? '/' : `/tab/${id}`
  const [, navigate] = useLocation()
  const search = useSearch()
  const focusPerson = new URLSearchParams(search).get('person')
  const qc = useQueryClient()
  const active = useActiveOwner()
  const [snapshot, setSnapshot] = useState(initialTab)
  const [groups, setGroups] = useState(() => initialGroups(initialTab))
  const [dirty, setDirty] = useState(() => initialTab.billPeople.some(person => !person.tabPersonId))
  const [touched, setTouched] = useState(false)
  const [separateDecisions, setSeparateDecisions] = useState<string[]>([])
  const [renaming, setRenaming] = useState<string | null>(null)
  const [combining, setCombining] = useState<string | null>(null)
  const [combineTarget, setCombineTarget] = useState<number | null>(null)
  useUnsavedWarning(dirty || combining !== null)
  const save = useMutation<GuestTabDetail | TabDetail>({
    mutationFn: () => {
      const people = groups.filter(group => group.personIds.length).map(({ id: groupId, name, personIds }) => ({ id: groupId, name: name.trim(), personIds }))
      return guestToken ? guestApi(guestToken).saveTabPeople(snapshot.revision, people) : api.saveTabPeople(id, snapshot.revision, people)
    },
    onSuccess: () => { if (!active()) return; setDirty(false); void qc.invalidateQueries({ queryKey: ['tabs'] }); navigate(back) },
  })
  const rosterState = rosterDisposition(snapshot.revision, initialTab.revision, touched, save.isPending)
  useEffect(() => {
    if (rosterState === 'refresh') {
      setSnapshot(initialTab)
      setGroups(initialGroups(initialTab))
      setDirty(initialTab.billPeople.some(person => !person.tabPersonId))
      setSeparateDecisions([])
    }
  }, [initialTab, rosterState])
  useEffect(() => {
    if (!focusPerson) return
    const element = document.getElementById(`person-${focusPerson}`)
    element?.scrollIntoView({ block: 'center' })
    element?.focus()
  }, [focusPerson, snapshot])
  const pendingQuestions = snapshot.billPeople.filter(person => !person.tabPersonId && !separateDecisions.includes(person.id) && groups.some(group => group.origin !== 'confirmed' && group.personIds.includes(person.id)) && sameNameConfirmedGroups(groups, person.name).length > 0)
  const change = () => { setDirty(true); setTouched(true) }
  const paymentPeople = new Set([
    ...snapshot.bills.map(bill => bill.payerId),
    ...('payments' in snapshot ? snapshot.payments.flatMap(payment => [payment.fromId, payment.toId]) : []),
  ])
  const hasPeople = groups.some(group => group.personIds.length > 0)
  return <main className="mx-auto flex max-w-md flex-col gap-4 px-4 pb-28">
    {!guestToken && <AppHeader />}
    <Button disabled={save.isPending} variant="ghost" className="self-start" onClick={() => { if ((!dirty && combining === null) || window.confirm('Discard unsaved person changes?')) navigate(back) }}>← Tab</Button>
    <h1 className="text-lg font-semibold">Check people</h1>
    {rosterState === 'warn' && <div role="status" className="text-warning">This Tab or its bill people changed elsewhere. Your edits are still here, but cannot be saved against the old roster. Return to the Tab and check the current people before trying again.</div>}
    {!hasPeople && <p className={card}>There are no people to check. Add people to a bill, then return here.</p>}
    {groups.map((group, index) => {
      if (!group.personIds.length) return null
      const key = group.personIds[0]
      return <section key={key} className={`${card} space-y-3`}>
        <div className="flex flex-wrap items-center gap-2"><h2 className="font-semibold">{group.name}</h2>{group.origin === 'suggested' && group.personIds.length > 1 && <Badge>Suggested</Badge>}{group.origin === 'separate' && <Badge>New person</Badge>}{renaming !== key && <Button disabled={save.isPending} variant="ghost" onClick={() => setRenaming(key)}>Rename</Button>}</div>
        {renaming === key && <label className="block text-sm">Name on this Tab<input autoFocus disabled={save.isPending} className={field} value={group.name} onChange={event => { const name = Array.from(event.target.value).slice(0, 50).join(''); setGroups(groups.map((item, i) => i === index ? { ...item, name } : item)); change() }} /></label>}
        {group.personIds.map(personId => {
          const person = snapshot.billPeople.find(item => item.id === personId)
          if (!person) return null
          const bill = snapshot.bills.find(item => item.id === person.billId)
          const question = pendingQuestions.some(item => item.id === personId)
          return <div id={`person-${personId}`} tabIndex={-1} key={personId} className={`rounded-lg border p-3 text-sm ${focusPerson === personId ? 'border-primary' : 'border-border'}`}>
            <p className="font-medium">{bill?.title ?? 'Bill'}</p>
            {person.name !== group.name && <p>Entered as {person.name}</p>}
            {bill?.missingTotal || bill?.totalPaidCents === null ? <Badge>Amount not entered</Badge> : <p>{formatCents(person.owedCents)}</p>}
            {group.personIds.length > 1 && <Button disabled={save.isPending} variant="ghost" onClick={() => { setGroups(movePerson(groups, personId, person.name, 'separate')); setRenaming(personId); change() }}>Not the same person</Button>}
            {question && <div className="mt-2 space-y-2"><p>Is {person.name} on {bill?.title ?? 'this bill'} the same person as someone already on this Tab?</p>{sameNameConfirmedGroups(groups, person.name).map(target => <Button key={target} disabled={save.isPending} variant="secondary" onClick={() => { setGroups(movePerson(groups, personId, person.name, target)); change() }}>Add to {groups[target].name} · {groups[target].personIds.map(sourceId => { const source = snapshot.billPeople.find(item => item.id === sourceId); return snapshot.bills.find(item => item.id === source?.billId)?.title }).filter(Boolean).join(', ')}</Button>)}<Button disabled={save.isPending} variant="secondary" onClick={() => { setSeparateDecisions([...separateDecisions, personId]); change() }}>Keep separate</Button></div>}
          </div>
        })}
        {groups.filter(item => item.personIds.length).length > 1 && (group.id && paymentPeople.has(group.id)
          ? <p className="text-xs text-foreground-muted">This person has payment records. Keep this entry when combining people so those records stay with {group.name}.</p>
          : <>
          <Button disabled={save.isPending} variant="secondary" onClick={() => { setCombining(combining === key ? null : key); setCombineTarget(null) }}>Combine with…</Button>
          {combining === key && <fieldset disabled={save.isPending} className="space-y-2 rounded-lg border border-border p-3">
            <legend className="px-1 text-sm font-medium">Who should these bill entries belong to?</legend>
            {groups.map((item, i) => i !== index && item.personIds.length > 0 && <label key={i} className="flex min-h-14 cursor-pointer items-start gap-3 rounded-lg border border-border p-3 text-sm">
              <input type="radio" name={`combine-${key}`} checked={combineTarget === i} onChange={() => setCombineTarget(i)} className="mt-1" />
              <span className="min-w-0"><span className="block font-medium">{item.name}</span><span className="mt-1 block text-xs text-foreground-muted">{item.personIds.map(sourceId => { const source = snapshot.billPeople.find(person => person.id === sourceId); return snapshot.bills.find(bill => bill.id === source?.billId)?.title }).filter(Boolean).join(', ')}</span></span>
            </label>)}
            <div className="flex gap-2"><Button variant="secondary" onClick={() => setCombining(null)}>Cancel</Button><Button disabled={combineTarget === null} onClick={() => { let next = groups; for (const personId of group.personIds) next = movePerson(next, personId, group.name, combineTarget!); setGroups(next); setCombining(null); change() }}>Combine people</Button></div>
          </fieldset>}
        </>)}
      </section>
    })}
    {save.isError && <div role="alert" className="text-warning">{save.error instanceof ApiError && save.error.status === 409 ? 'This Tab or its bill people changed elsewhere. Your edits are still here, but cannot be saved against the old roster.' : errorText(save.error)}</div>}
    {hasPeople && <div className="fixed inset-x-0 bottom-0 mx-auto flex max-w-md flex-col gap-2 border-t border-border bg-background p-4">{pendingQuestions.length > 0 && <p className="text-sm">{pendingQuestions.length} {pendingQuestions.length === 1 ? 'match' : 'matches'} to check</p>}{combining !== null && <p className="text-sm">Finish or cancel the combination above before saving.</p>}<Button className="w-full" disabled={save.isPending || combining !== null || rosterState === 'warn' || pendingQuestions.length > 0 || groups.some(group => group.personIds.length > 0 && !group.name.trim())} onClick={() => dirty ? save.mutate() : navigate(back)}>{save.isPending ? 'Saving…' : !dirty ? 'Back to Tab' : snapshot.billPeople.some(person => !person.tabPersonId) ? 'Confirm people' : 'Save changes'}</Button></div>}
  </main>
}
