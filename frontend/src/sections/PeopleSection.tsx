import { useState } from 'react'
import { Trash2 } from 'lucide-react'
import type { Person, Portion } from '../lib/api'
import { Avatar } from '../components/ui/Avatar'
import { Button } from '../components/ui/Button'

export function PeopleSection({
  billRevision,
  preview,
  tabLabels,
  people,
  portions,
  onAddMany,
  onRename,
  onDelete,
}: {
  billRevision?: string
  preview?: {
    people: { id: string; label: string }[]
    busy: boolean
    error: Error | null
    edit: () => void
  }
  tabLabels?: Map<string, string>
  people: Person[]
  portions: Portion[]
  onAddMany: (names: string[]) => Promise<string[]>
  onRename: (personId: string, name: string, revision?: string) => Promise<void>
  onDelete: (personId: string, revision?: string) => Promise<void>
}) {
  const [bulkOpen, setBulkOpen] = useState<boolean | null>(null)
  const [bulkText, setBulkText] = useState('')
  const [bulkError, setBulkError] = useState<string | null>(null)
  const [pending, setPending] = useState(false)
  const [confirmDelete, setConfirmDelete] = useState<{ id: string; revision?: string } | null>(null)
  const [failedRemoval, setFailedRemoval] = useState(false)
  async function remove(id: string, revision?: string) {
    setConfirmDelete(null)
    setFailedRemoval(false)
    try { await onDelete(id, revision) } catch { setFailedRemoval(true) }
  }

  async function submitBulk() {
    const seen = new Set<string>()
    const names = bulkText
      .split('\n')
      .map((n) => n.trim())
      .filter((n) => n.length > 0 && n.length <= 50)
      .filter((n) => {
        const key = n.toLowerCase()
        if (seen.has(key)) return false
        seen.add(key)
        return true
      })
    if (names.length === 0) return
    setPending(true)
    setBulkError(null)
    let failed: string[]
    try {
      failed = await onAddMany(names)
    } catch (error) {
      setBulkError(error instanceof Error ? error.message : 'Could not add people. Try again.')
      return
    } finally {
      setPending(false)
    }
    if (failed.length > 0) {
      setBulkText(failed.join('\n'))
      setBulkError(`Couldn't add: ${failed.join(', ')}`)
    } else {
      setBulkText('')
      setBulkOpen(false)
    }
  }

  function personHasPortions(personId: string) {
    return portions.some((p) => p.personId === personId && p.shares > 0)
  }

  return (
    <div className="flex flex-col gap-3">
      {preview && <>
        <p className="text-sm text-foreground-muted">These people from the Tab will be included in this bill.</p>
        <ul className="divide-y divide-border">
          {preview.people.map(person => <li className="break-words py-2" key={person.id}>{person.label}</li>)}
        </ul>
        {!bulkOpen && <Button variant="secondary" disabled={preview.busy} onClick={preview.edit}>Save bill and edit people</Button>}
        {preview.error && <p role="alert" className="text-sm text-danger">{preview.error.message}</p>}
      </>}
      {!!tabLabels?.size && <p className="text-sm text-foreground-muted">Renaming keeps the same Tab person. To replace someone, remove them and add a new person.</p>}
      {failedRemoval && <p role="alert" className="text-sm text-danger">Could not remove that person. Check the current bill and try again.</p>}
      {people.length > 0 && (
        <ul className="flex flex-col divide-y divide-border rounded-lg border border-border bg-surface">
          {people.map((p) => (
            <li key={p.id} className="flex items-center gap-3 p-3">
              <Avatar name={p.name} sortOrder={p.sortOrder} size={36} />
              <PersonName person={p} tabLabel={tabLabels?.get(p.id)} billRevision={billRevision} onRename={onRename} />
              {confirmDelete?.id === p.id ? (
                <div className="flex items-center gap-2 text-xs">
                  <span className="text-danger">Remove?</span>
                  <button type="button" className="font-medium text-danger" onClick={() => void remove(p.id, confirmDelete.revision)}>
                    Yes
                  </button>
                  <button type="button" className="text-foreground-subtle" onClick={() => setConfirmDelete(null)}>
                    No
                  </button>
                </div>
              ) : (
                <button
                  type="button"
                  aria-label={`Remove ${tabLabels?.get(p.id) ?? p.name}`}
                  className="text-foreground-subtle"
                  onClick={() => {
                    if (personHasPortions(p.id)) setConfirmDelete({ id: p.id, revision: billRevision })
                    else void remove(p.id, billRevision)
                  }}
                >
                  <Trash2 size={16} />
                </button>
              )}
            </li>
          ))}
        </ul>
      )}

      {(bulkOpen ?? (people.length === 0 && !preview)) ? (
        <div className="flex flex-col gap-2">
          <textarea
            value={bulkText}
            onChange={(e) => { setBulkOpen(true); setBulkText(e.target.value) }}
            placeholder="One name per line"
            rows={4}
            className="rounded-lg border border-border bg-surface px-3 py-2"
          />
          {bulkError && <p className="text-sm text-danger">{bulkError}</p>}
          <div className="flex gap-2">
            <Button size="sm" disabled={pending} onClick={() => void submitBulk()}>
              {pending ? 'Adding…' : 'Add everyone'}
            </Button>
            {(people.length > 0 || !!preview) && (
              <Button size="sm" variant="secondary" onClick={() => setBulkOpen(false)}>
                Cancel
              </Button>
            )}
          </div>
        </div>
      ) : (
        <button type="button" onClick={() => setBulkOpen(true)} className="self-start text-sm font-medium text-primary">
          + Add people
        </button>
      )}
    </div>
  )
}

function PersonName({ person, tabLabel, billRevision, onRename }: {
  tabLabel?: string
  person: Person
  billRevision?: string
  onRename: (id: string, name: string, revision?: string) => Promise<void>
}) {
  const [draft, setDraft] = useState<{ value: string; revision?: string }>()
  const [failed, setFailed] = useState(false)
  const [busy, setBusy] = useState(false)
  async function save(revision?: string) {
    const name = draft?.value.trim()
    if (!name || name === person.name) {
      setDraft(undefined)
      setFailed(false)
      return
    }
    setBusy(true)
    try {
      await onRename(person.id, name, revision)
      setDraft(undefined)
      setFailed(false)
    } catch {
      setFailed(true)
    } finally {
      setBusy(false)
    }
  }
  return <div className="min-w-0 flex-1">
    <input aria-label={`Name for ${tabLabel ?? person.name}`} value={draft?.value ?? person.name} readOnly={busy}
      onChange={event => setDraft({ value: event.target.value, revision: draft ? draft.revision : billRevision })}
      onBlur={() => { if (draft && !failed) void save(draft.revision) }}
      className="w-full border-none bg-transparent focus:outline-none" />
    {tabLabel && tabLabel !== person.name && <p className="break-words text-xs text-foreground-muted">Tab · {tabLabel}</p>}
    {failed && <div className="text-xs">
      <p role="alert">Couldn’t save. Current name is {person.name}.</p>
      <Button variant="ghost" disabled={busy} onClick={() => void save(billRevision)}>Retry</Button>
      <Button variant="ghost" disabled={busy} onClick={() => { setDraft(undefined); setFailed(false) }}>Discard</Button>
    </div>}
  </div>
}
