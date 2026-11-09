import { useState } from 'react'
import { useLocation } from 'wouter'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AppHeader } from '../../components/AppHeader'
import { Button } from '../../components/ui/Button'
import { useUnsavedWarning } from '../../hooks/useUnsavedWarning'
import { api, type TabDetail } from '../../lib/api'
import { initialGroups, movePerson } from './tabLogic'
import { card, errorText, field, LoadingError } from './TabCommon'

export function TabPeople({ id }: { id: string }) {
  const query = useQuery({ queryKey: ['tabs', id], queryFn: () => api.getTab(id) })
  if (!query.data) return <LoadingError error={query.error} retry={() => void query.refetch()} />
  return <PeopleEditor key={id} id={id} initialTab={query.data} reload={async () => (await query.refetch()).data} />
}

function PeopleEditor({ id, initialTab, reload }: { id: string; initialTab: TabDetail; reload: () => Promise<TabDetail | undefined> }) {
  const [, navigate] = useLocation()
  const qc = useQueryClient()
  const [snapshot, setSnapshot] = useState(initialTab)
  const [groups, setGroups] = useState(() => initialGroups(initialTab))
  const [dirty, setDirty] = useState(() => initialTab.billPeople.some(person => !person.tabPersonId))
  useUnsavedWarning(dirty)
  const save = useMutation({
    mutationFn: () => api.saveTabPeople(id, snapshot.revision, groups.filter(group => group.personIds.length).map(({ id: groupId, name, personIds }) => ({ id: groupId, name: name.trim(), personIds }))),
    onSuccess: () => { setDirty(false); void qc.invalidateQueries({ queryKey: ['tabs'] }); navigate(`/tab/${id}`) },
  })
  async function reloadEditor() {
    if (!window.confirm('Discard edits and reload the current roster?')) return
    const tab = await reload()
    if (tab) { setSnapshot(tab); setGroups(initialGroups(tab)); setDirty(tab.billPeople.some(person => !person.tabPersonId)); save.reset() }
  }
  return <main className="mx-auto flex max-w-md flex-col gap-4 px-4 pb-28">
    <AppHeader />
    <Button variant="ghost" className="self-start" onClick={() => { if (!dirty || window.confirm('Discard unsaved matching edits?')) navigate(`/tab/${id}`) }}>← Tab</Button>
    <h1 className="text-lg font-semibold">Match people</h1>
    <p className="text-sm text-foreground-muted">Suggestions are not saved until you confirm. Move a person to another group to merge them, or separate them. Renaming a group does not merge groups.</p>
    {groups.every(group => !group.personIds.length) && <p className={card}>There are no people to match. Add people to a member bill first.</p>}
    {groups.map((group, index) => group.personIds.length > 0 && <section key={index} className={`${card} space-y-3`}>
      <label className="block text-sm">Group {index + 1} name
        <input className={field} value={group.name} onChange={event => { const name = Array.from(event.target.value).slice(0, 50).join(''); setGroups(groups.map((item, i) => i === index ? { ...item, name, origin: item.origin === 'suggested' ? 'pending' : item.origin } : item)); setDirty(true) }} />
      </label>
      {group.origin === 'suggested' && <p className="text-xs text-primary">Suggested match · not saved</p>}
      {group.personIds.map(personId => {
        const person = snapshot.billPeople.find(item => item.id === personId)
        if (!person) return null
        const bill = snapshot.bills.find(item => item.id === person.billId)
        return <label key={personId} className="block text-sm">Group for {person.name} on {bill?.title ?? 'bill'}
          <select className={field} value={index} onChange={event => { setGroups(movePerson(groups, personId, person.name, event.target.value === 'separate' ? 'separate' : Number(event.target.value))); setDirty(true) }}>
            {groups.map((item, i) => item.personIds.length > 0 && <option key={i} value={i}>{item.name} (group {i + 1})</option>)}
            <option value="separate">Separate person</option>
          </select>
        </label>
      })}
    </section>)}
    {save.isError && <div role="alert" className="text-warning">{errorText(save.error)} <Button variant="secondary" onClick={() => void reloadEditor()}>Reload roster</Button></div>}
    <div className="fixed inset-x-0 bottom-0 mx-auto flex max-w-md gap-2 border-t border-border bg-background p-4">
      <Button className="w-full" disabled={save.isPending || groups.some(group => group.personIds.length > 0 && !group.name.trim())} onClick={() => save.mutate()}>{save.isPending ? 'Saving…' : 'Save matching'}</Button>
    </div>
  </main>
}
