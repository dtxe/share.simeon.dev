import { useEffect, useState } from 'react'
import { Drawer } from 'vaul'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { UserRoundCheck } from 'lucide-react'
import { Badge } from '../../components/ui/Badge'
import { Button } from '../../components/ui/Button'
import { useActiveOwner } from '../../hooks/useActiveOwner'
import { api, ApiError, type TabDetail } from '../../lib/api'
import { PersonMoney } from './TabCommon'
import { knownPersonAmount, sameNameCandidates } from './tabPresentation'
import { card, field } from './tabStyles'

type BillPerson = TabDetail['billPeople'][number]

export function PendingPerson({ person, tab, onConfirm }: { person: BillPerson; tab: TabDetail; onConfirm: () => void }) {
  const bill = tab.bills.find(item => item.id === person.billId)
  return <article className={`${card} space-y-3`}>
    <div className="flex items-start justify-between gap-3">
      <div className="min-w-0"><h3 className="break-words font-medium">{person.name}</h3><p className="mt-1 text-sm text-foreground-muted">{bill?.title}</p></div>
      <PersonMoney amount={knownPersonAmount(person.owedCents, bill ? [bill] : [])} />
    </div>
    <Badge tone="attention">Person not confirmed</Badge>
    <p className="text-sm text-foreground-muted">This entry is shown separately. Confirm whether it belongs to someone already in this Tab or a different person.</p>
    <Button variant="secondary" onClick={onConfirm}><UserRoundCheck size={16} aria-hidden="true" />Confirm {person.name}</Button>
  </article>
}

export function ConfirmPerson({ tab, personId, onClose, onConfirmed }: {
  tab: TabDetail
  personId: string | null
  onClose: () => void
  onConfirmed: (message: string) => void
}) {
  const qc = useQueryClient()
  const active = useActiveOwner()
  const [snapshot, setSnapshot] = useState(tab)
  const [choice, setChoice] = useState('')
  const [name, setName] = useState('')
  const [refreshing, setRefreshing] = useState(false)
  const [refreshError, setRefreshError] = useState('')
  const person = snapshot.billPeople.find(item => item.id === personId)
  const bill = snapshot.bills.find(item => item.id === person?.billId)
  const resolve = useMutation({
    mutationFn: () => api.resolveTabPerson(tab.id, {
      revision: snapshot.revision,
      personId: personId!,
      ...(choice === 'separate' ? { name: name.trim() } : { tabPersonId: choice }),
    }),
    onSuccess: detail => {
      if (!active()) return
      qc.setQueryData(['tabs', tab.id], detail)
      void qc.invalidateQueries({ queryKey: ['tabs'] })
      onConfirmed(choice === 'separate' ? `${name.trim()} from ${bill?.title} is confirmed as a different person.` : `${person?.name} from ${bill?.title} is confirmed as ${snapshot.people.find(item => item.id === choice)?.name}.`)
      onClose()
    },
  })
  useEffect(() => {
    if (!personId) return
    const source = tab.billPeople.find(item => item.id === personId)
    const candidates = sameNameCandidates(source?.name ?? '', tab.people)
    setSnapshot(tab)
    setChoice(candidates.length === 1 ? candidates[0].id : '')
    setName(source?.name ?? '')
    setRefreshError('')
    resolve.reset()
    // Snapshot and revision are captured when this question opens, not silently
    // replaced by a background refresh while the user is making a decision.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [personId])

  async function refresh() {
    setRefreshing(true)
    setRefreshError('')
    try {
      const detail = await api.getTab(tab.id)
      if (!active()) return
      const source = detail.billPeople.find(item => item.id === personId)
      qc.setQueryData(['tabs', tab.id], detail)
      if (!source || source.tabPersonId) {
        onConfirmed(source ? 'This person has already been confirmed.' : 'This bill entry is no longer in the Tab.')
        onClose()
        return
      }
      setSnapshot(detail)
      if (choice !== 'separate' && !detail.people.some(item => item.id === choice)) setChoice('')
      resolve.reset()
    } catch { if (active()) setRefreshError('Could not refresh the Tab. Your choice is still here. Try again.') }
    finally { if (active()) { setRefreshing(false) } }
  }

  const busy = resolve.isPending || refreshing
  return <Drawer.Root open={!!personId} onOpenChange={open => { if (!open && !busy) onClose() }}>
    <Drawer.Portal>
      <Drawer.Overlay className="fixed inset-0 z-40 bg-overlay" />
      <Drawer.Content className="fixed inset-x-0 bottom-0 z-50 mx-auto flex max-h-[90dvh] max-w-md flex-col rounded-t-2xl bg-surface p-5">
        <Drawer.Title className="text-lg font-semibold">Confirm {person?.name ?? 'person'}</Drawer.Title>
        <Drawer.Description className="mt-2 text-sm text-foreground-muted">Who is {person?.name} from {bill?.title ?? 'this bill'}? Choose an existing person, or keep this entry separate.</Drawer.Description>
        <fieldset disabled={busy} className="my-4 space-y-2 overflow-y-auto">
          <legend className="sr-only">Who this bill entry belongs to</legend>
          {snapshot.people.map(target => <label key={target.id} className="flex min-h-14 cursor-pointer items-start gap-3 rounded-lg border border-border p-3">
            <input type="radio" name="confirm-person" value={target.id} checked={choice === target.id} onChange={() => setChoice(target.id)} className="mt-1" />
            <span className="min-w-0"><span className="block font-medium">{target.name}</span><span className="mt-1 block text-xs text-foreground-muted">{target.contributions.map(line => snapshot.bills.find(item => item.id === line.billId)?.title).filter(Boolean).join(', ')}</span></span>
          </label>)}
          <label className="flex min-h-14 cursor-pointer items-center gap-3 rounded-lg border border-border p-3">
            <input type="radio" name="confirm-person" value="separate" checked={choice === 'separate'} onChange={() => setChoice('separate')} />
            <span>A different person</span>
          </label>
          {choice === 'separate' && <label className="block pt-2 text-sm">Name in this Tab<input className={field} value={name} onChange={event => setName(Array.from(event.target.value).slice(0, 50).join(''))} /><span className="mt-1 block text-xs text-foreground-muted">Use a distinct name if people would otherwise be hard to tell apart.</span></label>}
        </fieldset>
        {resolve.isError && <div role="alert" className="mb-3 space-y-2 text-sm text-warning">
          <p>{resolve.error instanceof ApiError && resolve.error.status === 409 ? 'The Tab changed while you were choosing. Your choice is still here. Refresh it, then confirm again.' : 'Could not confirm this person. Your choice is still here; try again.'}</p>
          {resolve.error instanceof ApiError && resolve.error.status === 409 && <Button variant="secondary" disabled={busy} onClick={() => void refresh()}>Refresh Tab</Button>}
        </div>}
        {refreshError && <p role="alert" className="mb-3 text-sm text-warning">{refreshError}</p>}
        <div className="flex gap-2 border-t border-border pt-3">
          <Button variant="secondary" className="flex-1" disabled={busy} onClick={onClose}>Cancel</Button>
          <Button className="flex-1" disabled={busy || !choice || (choice === 'separate' && !name.trim())} onClick={() => resolve.mutate()}>{busy ? 'Confirming…' : 'Confirm person'}</Button>
        </div>
      </Drawer.Content>
    </Drawer.Portal>
  </Drawer.Root>
}
