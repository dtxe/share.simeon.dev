import { useEffect, useEffectEvent, useRef, useState } from 'react'
import { Layers, Pencil } from 'lucide-react'
import { useParams, useLocation } from 'wouter'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useActiveOwner } from '../hooks/useActiveOwner'
import { AppHeader } from '../components/AppHeader'
import { NotAuthorized } from '../components/NotAuthorized'
import { PersonBreakdownCard } from '../components/PersonBreakdownCard'
import { ReceiptImage } from '../components/ReceiptImage'
import { AllocationExplanation } from '../components/AllocationExplanation'
import { ShareLinkDrawer } from '../components/ShareLinkDrawer'
import { Button } from '../components/ui/Button'
import { api, isAuthError, type Dish, type Person, type Portion, type SessionSummary } from '../lib/api'
import { formatCents } from '../lib/split'
import { splitReadiness } from '../lib/readiness'
import { IncompleteSplit } from '../components/IncompleteSplit'

const EMPTY_PEOPLE: Person[] = []
const EMPTY_DISHES: Dish[] = []
const EMPTY_PORTIONS: Portion[] = []

export default function SettleScreen() {
  const { id } = useParams<{ id: string }>()
  return id ? <Settlement key={id} id={id} /> : null
}

function Settlement({ id }: { id: string }) {
  const [, navigate] = useLocation()
  const qc = useQueryClient()
  const active = useActiveOwner()

  const { data, error } = useQuery({ queryKey: ['session', id], queryFn: () => api.getSession(id), refetchOnWindowFocus: true })
  const { data: breakdown, error: breakdownError, isFetching: calculating } = useQuery({ queryKey: ['breakdown', id], queryFn: () => api.getBreakdown(id), refetchOnWindowFocus: true })

  const [shareOpen, setShareOpen] = useState(false)
  const [shareUrl, setShareUrl] = useState<string | null>(null)
  const [rotateConfirm, setRotateConfirm] = useState(false)
  const [creatingShareLink, setCreatingShareLink] = useState(false)
  const [shareError, setShareError] = useState<string | null>(null)
  const creatingShareLinkRef = useRef(false)

  useEffect(() => {
    setShareUrl(data?.session.shareUrl ?? null)
  }, [data?.session.shareUrl])

  const createShare = useMutation({
    mutationFn: () => api.createShare(id),
    onSuccess: (res) => {
      setShareUrl(res.shareUrl)
      setShareOpen(true)
    },
  })

  const rotateShare = useMutation({
    mutationFn: () => api.rotateShare(id),
    onSuccess: (res) => {
      setShareUrl(res.shareUrl)
      setRotateConfirm(false)
      qc.invalidateQueries({ queryKey: ['session', id] })
      setShareError(null)
    },
    onError: (err) => setShareError(err.message),
  })

  const revokeShare = useMutation({
    mutationFn: () => api.revokeShare(id),
    onSuccess: () => {
      setShareUrl(null)
      setShareOpen(false)
      setRotateConfirm(false)
      setShareError(null)
      qc.invalidateQueries({ queryKey: ['session', id] })
      qc.invalidateQueries({ queryKey: ['breakdown', id] })
    },
    onError: (err) => setShareError(err.message),
  })
  function confirmRevoke() {
    if (window.confirm('Revoke the share link? All existing public URLs will stop working. Your bill stays saved.')) revokeShare.mutate()
  }

  const deleteBill = useMutation({
    mutationFn: () => api.deleteSession(id),
    onSuccess: () => { if (!active()) return; void qc.invalidateQueries({ queryKey: ['myBills'] }); navigate('/history') },
  })

  const session = data?.session
  const suggestion = session
    ? [session.restaurantName, session.billDate ? new Date(session.billDate).toLocaleDateString(undefined, { month: 'short', day: 'numeric' }) : null]
        .filter(Boolean)
        .join(' · ') || `Bill · ${new Date(session.createdAt).toLocaleDateString(undefined, { month: 'short', day: 'numeric', year: 'numeric' })}`
    : ''

  const title = useBillText(session, 'title', suggestion)
  const notes = useBillText(session, 'notes')
  const refreshFailed = !!(error || breakdownError)

  async function saveFields() {
    return await title.save() && active() && await notes.save() && active()
  }

  async function createShareLink() {
    if (creatingShareLinkRef.current || !readiness.canShare || calculating) return
    creatingShareLinkRef.current = true
    setCreatingShareLink(true)
    setShareError(null)
    try {
      if (!await saveFields()) return
      await createShare.mutateAsync()
    } catch (err) {
      setShareError(err instanceof Error ? err.message : 'Could not prepare the share link. Try again.')
      qc.invalidateQueries({ queryKey: ['session', id] })
      qc.invalidateQueries({ queryKey: ['breakdown', id] })
    } finally {
      creatingShareLinkRef.current = false
      setCreatingShareLink(false)
    }
  }

  if (isAuthError(error) || isAuthError(breakdownError)) return <NotAuthorized />
  if (!session || !breakdown) return <div className="mx-auto flex max-w-md flex-col gap-4 p-4">
    <AppHeader />
    <p role="status">{error || breakdownError ? 'Could not load this split.' : 'Calculating split…'}</p>
    <Button variant="secondary" onClick={() => navigate(`/bill/${id}`)}>Edit split</Button>
    {(error || breakdownError) && <Button onClick={() => { qc.invalidateQueries({ queryKey: ['session', id] }); qc.invalidateQueries({ queryKey: ['breakdown', id] }) }}>Try again</Button>}
  </div>

  const people = data?.people ?? EMPTY_PEOPLE
  const dishes = data?.dishes ?? EMPTY_DISHES
  const portions = data?.portions ?? EMPTY_PORTIONS
  const result = breakdown?.result
  const shareLinkExists = session?.shareLinkExists || shareUrl !== null
  const shareLinkAvailable = session?.shareLinkAvailable || shareUrl !== null

  const subtotalCents = breakdown.session.subtotalCents
  const totalPaidCents = breakdown.session.totalPaidCents
  const adjustment = totalPaidCents != null ? totalPaidCents - subtotalCents : null
  const readiness = splitReadiness(result, dishes.length, people.length, totalPaidCents)

  return (
    <div className="mx-auto flex min-h-full max-w-md flex-col gap-4 px-4 pb-28">
      <AppHeader />

      <IncompleteSplit readiness={readiness} />

      {refreshFailed && <div role="alert" className="rounded-lg bg-warning-soft p-3 text-sm text-warning">
        Could not refresh this bill. Your draft is still here.
        <Button variant="ghost" onClick={() => { qc.invalidateQueries({ queryKey: ['session', id] }); qc.invalidateQueries({ queryKey: ['breakdown', id] }) }}>Retry</Button>
      </div>}
      {(session.itemsNeedReview || session.totalNeedsReview || session.totalSource === 'derived') &&
        <div role="status" className="rounded-lg bg-warning-soft p-3 text-sm text-warning">
          <p className="font-medium">These amounts are provisional.</p>
          {session.itemsNeedReview && <p>Check the items against the receipt in Edit split.</p>}
          {(session.totalNeedsReview || session.totalSource === 'derived') &&
            <p>{session.totalNeedsReview ? 'The photo changed.' : 'The total was estimated.'} Confirm the final charge in Edit split.</p>}
        </div>}

      <div className="text-center">
        <label htmlFor="bill-title" className="mb-1 inline-flex cursor-text items-center gap-1 text-xs text-foreground-muted">
          Bill name <Pencil size={12} aria-hidden="true" />
        </label>
        <input id="bill-title" value={title.value} readOnly={title.saving}
          onChange={e => title.change(e.target.value)} onBlur={() => void title.save()}
          className="w-full border-none bg-transparent text-center text-2xl font-semibold focus:outline-primary" />
        <FieldReview field={title} />
      </div>

      <div className="flex flex-col gap-1 rounded-xl border border-border bg-surface p-4 font-receipt text-sm">
        <div className="flex justify-between">
          <span className="text-foreground-muted">Subtotal</span>
          <span>{formatCents(subtotalCents)}</span>
        </div>
        {adjustment != null && (
          <div className="flex justify-between border-t border-dashed border-border pt-1">
            <span className="text-foreground-muted">{adjustment >= 0 ? 'Tax, fees & tip' : 'Discount'}</span>
            <span>{formatCents(adjustment)}</span>
          </div>
        )}
        <div className="flex justify-between border-t border-dashed border-border pt-1 text-base font-semibold">
          <span>Total paid</span>
          <span>{totalPaidCents != null ? formatCents(totalPaidCents) : '—'}</span>
        </div>
      </div>

      <AllocationExplanation />

      <Button variant="secondary" disabled={title.saving || notes.saving || creatingShareLink || deleteBill.isPending}
        onClick={async () => {
          if (await saveFields()) navigate(`/history?newTab=review&bill=${encodeURIComponent(session.id)}`)
        }}>
        <Layers size={16} aria-hidden="true" />Start a Tab with this bill
      </Button>

      <div className="rounded-xl border border-border bg-surface p-4">
        <label htmlFor="bill-notes" className="block text-sm font-medium">Notes</label>
        <textarea id="bill-notes" rows={3} placeholder="Optional" value={notes.value} readOnly={notes.saving}
          onChange={e => notes.change(limitNoteCodePoints(e.target.value))} onBlur={() => void notes.save()}
          className="mt-2 w-full resize-y rounded-lg border border-border bg-background px-3 py-2 text-sm leading-6 outline-none placeholder:text-foreground-subtle focus:border-primary" />
        <div className="mt-2 flex justify-between gap-3 text-xs text-foreground-muted">
          <span>Visible to anyone with the share link.</span>
          <span className="shrink-0">{notes.saving ? 'Saving…' : `${Array.from(notes.value).length}/${NOTE_MAX_CODE_POINTS}`}</span>
        </div>
        <FieldReview field={notes} />
      </div>

      <div className="flex flex-col gap-2">
        {people.map((p, i) => {
          const owed = result?.people.find((r) => r.personId === p.id)?.owedCents ?? 0
          return <PersonBreakdownCard key={p.id} person={p} owedCents={owed} dishes={dishes} portions={portions} adjustmentCents={adjustment} defaultOpen={i === 0} />
        })}
      </div>

      {session?.hasReceipt && id && (
        <div className="flex justify-center">
          <ReceiptImage src={api.receiptUrl(id)} size={128} />
        </div>
      )}

      <button type="button" className="self-start text-sm text-warning" onClick={() => { if (window.confirm('Delete this bill and its receipt? This removes the bill from all Tabs.')) deleteBill.mutate() }}>Delete bill</button>
      {deleteBill.isError && <p role="alert">Could not delete this bill: {deleteBill.error.message}</p>}

      {shareLinkExists && !readiness.canShare && <Button variant="destructive" disabled={revokeShare.isPending} onClick={confirmRevoke}>Revoke existing share link</Button>}
      {calculating && <p role="status" className="text-xs text-foreground-muted">Updating amounts…</p>}
      {readiness.canShare && !shareLinkExists && (
        <p className="text-xs text-foreground-muted">Anyone with the link can view names, amounts, items, notes and any receipt photo.</p>
      )}

      <div className="fixed inset-x-0 bottom-0 mx-auto flex max-w-md flex-col gap-2 border-t border-border bg-background p-4">
        {shareError && <p role="alert" className="text-sm text-danger">{shareError}</p>}
        <div className="flex items-center justify-between gap-2">
        <Button variant="secondary" onClick={async () => { if (await saveFields()) navigate(`/bill/${id}`) }}>
          Edit split
        </Button>
        <Button disabled={creatingShareLink || calculating || refreshFailed || !readiness.canShare} onClick={() => void createShareLink()}>
          {creatingShareLink ? 'Preparing share link…' : shareLinkExists ? 'Share link' : 'Create share link'}
        </Button>
        </div>
      </div>

      <ShareLinkDrawer open={shareOpen} onOpenChange={(open) => {
        setShareOpen(open)
        if (!open) setRotateConfirm(false)
      }} shareUrl={shareUrl}
        shareLinkExists={shareLinkExists}
        shareLinkAvailable={shareLinkAvailable}
        rotateConfirm={rotateConfirm} onRotateConfirmChange={setRotateConfirm}
        onRotate={() => rotateShare.mutate()} rotating={rotateShare.isPending}
        onRevoke={() => revokeShare.mutate()} revoking={revokeShare.isPending} error={shareError} />
    </div>
  )
}

const NOTE_MAX_CODE_POINTS = 500

function limitNoteCodePoints(note: string): string {
  return Array.from(note).slice(0, NOTE_MAX_CODE_POINTS).join('')
}

// Clean inputs render the latest query result. Once typing starts, keep the
// original revision until the user explicitly reviews any concurrent update.
function useBillText(session: SessionSummary | undefined, field: 'title' | 'notes', fallback = '') {
  const qc = useQueryClient()
  const active = useActiveOwner()
  const [draft, setDraft] = useState<{ value: string; revision?: string } | null>(null)
  const [failed, setFailed] = useState(false)
  const [saving, setSaving] = useState(false)
  const pending = useRef<Promise<boolean> | null>(null)
  const current = session?.[field] ?? ''
  const revision = session?.billRevision
  const value = draft?.value ?? (current || fallback)
  const review = !!draft && (failed || draft.revision !== revision) && !saving

  function change(next: string) {
    if (next === current && (current || !fallback)) {
      discard()
      return
    }
    setDraft(previous => ({ value: next, revision: previous ? previous.revision : revision }))
  }

  function discard() {
    setDraft(null)
    setFailed(false)
  }

  async function save(mode: 'normal' | 'retry' | 'suggestion' = 'normal'): Promise<boolean> {
    // A click on Share or Start a Tab follows blur. Join the same write.
    if (pending.current) return pending.current
    if (!session || (review && mode !== 'retry')) return false
    if (!draft && mode !== 'suggestion') return true
    const text = field === 'title' ? value.trim().slice(0, 120) : value.trim()
    if (text === current || (!text && field === 'title')) {
      discard()
      return true
    }

    const id = session.id
    async function persist() {
      setSaving(true)
      try {
        await api.updateSession(id, { [field]: text, billRevision: revision })
        await qc.invalidateQueries({ queryKey: ['session', id] })
        if (active()) discard()
        return true
      } catch {
        if (!active()) return false
        setDraft({ value, revision })
        setFailed(true)
        await Promise.all([
          qc.invalidateQueries({ queryKey: ['session', id] }),
          qc.invalidateQueries({ queryKey: ['breakdown', id] }),
        ])
        return false
      } finally {
        pending.current = null
        if (active()) setSaving(false)
      }
    }
    pending.current = persist()
    return pending.current
  }

  // Preserve automatic naming for an untitled bill on first review only.
  const initialized = useRef(false)
  const saveInitialTitle = useEffectEvent(() => { void save('suggestion') })
  useEffect(() => {
    if (initialized.current || !session) return
    initialized.current = true
    if (field === 'title' && !current && fallback) saveInitialTitle()
  }, [current, fallback, field, session])

  return { value, current, change, save, saving, review, discard }
}

function FieldReview({ field }: { field: ReturnType<typeof useBillText> }) {
  if (!field.review) return null
  return <div role="alert" className="mt-2 rounded-lg bg-warning-soft p-3 text-left text-sm text-warning">
    <p>Your draft hasn’t been saved. Review the current value before retrying.</p>
    <p className="my-2 whitespace-pre-wrap break-words font-medium">{field.current || 'Currently empty'}</p>
    <div className="flex flex-wrap gap-2">
      <Button variant="secondary" onClick={field.discard}>Use saved value</Button>
      <Button onClick={() => void field.save('retry')}>Save my draft</Button>
    </div>
  </div>
}
