import { useEffect, useRef, useState } from 'react'
import { useParams, useLocation, useSearch } from 'wouter'
import { Plus } from 'lucide-react'
import { useIsMutating, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { DishHistory, UndoNotice } from '../components/DishUndo'
import { useDishUndo } from '../hooks/useDishUndo'
import { AppHeader } from '../components/AppHeader'
import { useMe } from '../auth/useMe'
import { NotAuthorized } from '../components/NotAuthorized'
import { Section } from '../components/ui/Section'
import { Button } from '../components/ui/Button'
import { Badge } from '../components/ui/Badge'
import { ReceiptSection, type ReceiptStage } from '../sections/ReceiptSection'
import { PeopleSection } from '../sections/PeopleSection'
import { TotalPaidSection } from '../sections/TotalPaidSection'
import { AssignSection } from '../sections/AssignSection'
import { useEnsureSession } from '../hooks/useEnsureSession'
import { ApiError, api, guestApi, isAuthError, type GuestTabDetail, type Person, type Dish, type Portion, type SessionDetail, type DishChange } from '../lib/api'
import { unassignedDishIds, formatCents } from '../lib/split'
import { toUploadableImage } from '../lib/image'
import { EMPTY_ITEM_DRAFT, type ItemDraft } from '../lib/itemDraft'
import { readTabContext } from '../lib/tabContext'
import { BillAccessNote } from './tabs/AddBills'
import { LoadingError } from './tabs/TabCommon'
import { billFixHref, billRoster, plural } from './tabs/tabPresentation'

const EMPTY_PEOPLE: Person[] = []
const EMPTY_DISHES: Dish[] = []
const EMPTY_PORTIONS: Portion[] = []
const MAX_CLIENT_RECEIPT_BYTES = 10 * 1024 * 1024

type SectionId = 'receipt' | 'people' | 'total' | 'assign'
const SECTION_ORDER: SectionId[] = ['receipt', 'people', 'total', 'assign']
type ReceiptFlow = { stage: ReceiptStage; error: string | null; retryable: boolean }
const IDLE_RECEIPT_FLOW: ReceiptFlow = { stage: 'idle', error: null, retryable: false }

function extractErrorMessage(err: unknown): string {
  if (err instanceof ApiError && err.status === 409) return err.message + ' Review the refreshed bill.'
  if (err instanceof ApiError && err.status === 429) {
    return `Photo uploaded. ${err.message || 'Scanning is temporarily limited'}. Add items below.`
  }
  if (err instanceof ApiError && err.status === 503) {
    return 'Photo uploaded, but scanning is temporarily unavailable. Add items below.'
  }
  return "Photo uploaded, but we couldn't read the receipt. Try another photo or add items below."
}

function uploadErrorMessage(err: unknown): string {
  if (err instanceof ApiError && err.status === 503) {
    return 'Upload failed. Please try again later.'
  }
  if (err instanceof ApiError && err.message) return err.message
  return 'Upload failed. Try again.'
}

function isExtractRefused(err: unknown): boolean {
  return err instanceof ApiError && (err.status === 429 || err.status === 503)
}

function HomeAgentGuide() {
  const { data } = useMe()
  if (!data?.agentEnabled) return null
  return <footer className="text-center">
    <a className="inline-flex min-h-11 items-center text-sm text-foreground-muted underline underline-offset-4 hover:text-foreground"
      href="/agent.md" target="_blank" rel="noreferrer">Agent guide</a>
  </footer>
}

function HomeTabShortcut({ blocked }: { blocked: boolean }) {
  const { data } = useMe()
  const [, navigate] = useLocation()
  if (blocked || !data?.hasBills) return null
  return <Button variant="ghost" onClick={() => navigate('/history?newTab=home')}><Plus aria-hidden="true" size={16} />New Tab</Button>
}

export default function BillWorkspace({ guest, newTabId }: { newTabId?: string; guest?: { token: string; tab: GuestTabDetail } }) {
  const editor = guest ? guestApi(guest.token) : api
  const { id: routeId } = useParams<{ id?: string }>()
  const [, navigate] = useLocation()
  const qc = useQueryClient()
  const mounted = useRef(true)
  useEffect(() => { mounted.current = true; return () => { mounted.current = false } }, [])
  const context = readTabContext(useSearch())
  const tabId = newTabId ?? context.tabId
  const tabQuery = useQuery({
    queryKey: ['tabs', tabId], queryFn: () => api.getTab(tabId!),
    enabled: !guest && !!tabId && (!!newTabId || !!routeId),
  })
  const { data: contextTab, isFetching: refreshingTab, isRefetchError: tabRefreshFailed } = tabQuery
  const returnTab = guest?.tab ?? (newTabId || contextTab?.bills.some(bill => bill.id === routeId) ? contextTab : null)
  const { preview, labels: billLabels } = billRoster(returnTab, routeId)
  const ensure = useEnsureSession(routeId, newTabId ? () => api.createTabBill(newTabId) : editor.createSession)
  const [writeCount, setWriteCount] = useState(0)
  const [billName, setBillName] = useState<string | null>(null)
  const [nameRevision, setNameRevision] = useState<string>()
  const [nameError, setNameError] = useState('')
  const [totalHasDraft, setTotalHasDraft] = useState(false)
  const pendingPortions = useIsMutating({ mutationKey: ['portions', routeId] })
  async function write<T>(operation: () => Promise<T>): Promise<T> {
    setWriteCount((count) => count + 1)
    try { return await operation() } finally { setWriteCount((count) => count - 1) }
  }
  const draftKey = newTabId ? ['itemDraft', 'new', newTabId] : ['itemDraft', routeId ?? 'new']
  const initialDraft = useRef(qc.getQueryData<ItemDraft>(draftKey) ?? EMPTY_ITEM_DRAFT).current
  const draftRef = useRef(initialDraft)
  const [receiptHasDraft, setReceiptHasDraft] = useState(!!(initialDraft.name || initialDraft.priceDollars))
  function recordDraft(draft: ItemDraft) {
    draftRef.current = draft
    qc.setQueryData(draftKey, { ...draft, focus: false })
  }
  function openCreatedBill(id: string, focus?: 'item' | 'people') {
    if (!routeId && mounted.current) {
      qc.setQueryData(['itemDraft', id], { ...draftRef.current, focus: focus === 'item' || !!(draftRef.current.name || draftRef.current.priceDollars) })
      qc.setQueryData(draftKey, EMPTY_ITEM_DRAFT)
      const destination = focus === 'people' && returnTab ? billFixHref(id, returnTab.id, 'people')
        : newTabId ? `/bill/${id}?tab=${encodeURIComponent(newTabId)}` : `/bill/${id}`
      navigate(destination, { replace: true })
    }
  }

  const { data, error, isLoading, isFetching, isRefetchError, isPaused } = useQuery({
    queryKey: ['session', routeId],
    queryFn: () => editor.getSession(routeId!),
    enabled: !!routeId,
    refetchOnWindowFocus: true,
  })

  const session = data?.session
  const people = data?.people ?? EMPTY_PEOPLE
  const dishes = data?.dishes ?? EMPTY_DISHES
  const portions = data?.portions ?? EMPTY_PORTIONS
  const [newReceiptFlow, setNewReceiptFlow] = useState<ReceiptFlow>(IDLE_RECEIPT_FLOW)
  const { data: receiptFlow = IDLE_RECEIPT_FLOW } = useQuery<ReceiptFlow>({
    queryKey: ['receiptFlow', routeId],
    queryFn: () => Promise.resolve(IDLE_RECEIPT_FLOW),
    enabled: !!routeId,
    staleTime: Infinity,
    gcTime: 5 * 60 * 1000,
  })

  function invalidate(id: string) {
    return Promise.all([
      qc.invalidateQueries({ queryKey: ['session', id] }),
      qc.invalidateQueries({ queryKey: ['breakdown', id] }),
      qc.invalidateQueries({ queryKey: ['tabs'] }),
      qc.invalidateQueries({ queryKey: ['myBills'] }),
    ])
  }

  function setReceiptFlow(id: string, flow: ReceiptFlow) {
    // A newly created bill stays on / until the scan completes. Keep the
    // visible progress and the eventual route's cache in sync during that gap.
    if (!routeId || id === 'new') setNewReceiptFlow(flow)
    if (id !== 'new') qc.setQueryData(['receiptFlow', id], flow)
  }

  const displayedReceiptFlow = routeId ? receiptFlow : newReceiptFlow
  const receiptBusy = displayedReceiptFlow.stage === 'uploading' || displayedReceiptFlow.stage === 'parsing'

  const refreshFailed = isRefetchError || tabRefreshFailed || (isPaused && !!data)
  const undoBlocked = receiptBusy || pendingPortions > 0 || refreshFailed
  const undo = useDishUndo(routeId, guest ? undefined : data, undoBlocked, write, invalidate, editor)
  const fields = useRef<HTMLFieldSetElement>(null)
  const focusIndex = useRef<number | null>(null)

  // Only move focus for keyboard activation, and only if the user hasn't
  // moved elsewhere while the bill was saving. Touch must not open the IME.
  function rememberFocus(index = -1) {
    if (document.activeElement?.matches('button:focus-visible')) focusIndex.current = index
  }
  useEffect(() => {
    if (undo.pending || focusIndex.current === null) return
    const index = focusIndex.current
    focusIndex.current = null
    if (document.activeElement !== document.body || !fields.current) return
    const names = fields.current.querySelectorAll<HTMLInputElement>('[data-item-name]')
    const target = names[index] ?? names[names.length - 1]
    if (target && !target.closest('[hidden]')) target.focus()
    else fields.current.querySelector('button')?.focus()
  }, [undo.pending])

  const undoControls = {
    disabled: undoBlocked || undo.pending || writeCount > 0,
    onUndo: (item: DishChange) => {
      rememberFocus(dishes.findIndex(d => d.id === item.dishId))
      undo.apply(item)
    },
  }

  // --- section open/collapse orchestration ---
  const [open, setOpen] = useState<Record<SectionId, boolean>>({
    receipt: true,
    people: false,
    total: false,
    assign: false,
  })
  const [userToggled, setUserToggled] = useState<Record<SectionId, boolean>>({
    receipt: false,
    people: false,
    total: false,
    assign: false,
  })

  const unassigned = unassignedDishIds(dishes, portions)
  const complete: Record<SectionId, boolean> = {
    receipt: dishes.length > 0,
    people: people.length > 0,
    total: session?.totalPaidCents != null,
    assign: dishes.length > 0 && unassigned.length === 0,
  }

  const prevComplete = useRef(complete)
  const initialized = useRef(false)
  useEffect(() => {
    if (initialized.current) return
    if (routeId && !data) return
    initialized.current = true
    if (initialDraft.focus) qc.setQueryData(draftKey, { ...draftRef.current, focus: false })
    prevComplete.current = complete
    const firstIncomplete = (initialDraft.focus || initialDraft.name || initialDraft.priceDollars) || (dishes.length > 0 && people.length === 0)
      ? 'receipt'
      : SECTION_ORDER.find((id) => !complete[id]) ?? 'assign'
    const focus = context.focus === 'assign' && !complete.people ? 'people' : context.focus
    setOpen((prev) => {
      const next = { ...prev }
      for (const id of SECTION_ORDER) next[id] = id === (focus ?? firstIncomplete)
      return next
    })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [data, routeId])

  useEffect(() => {
    if (!initialized.current) {
      prevComplete.current = complete
      return
    }
    let changed = false
    const next = { ...open }
    for (const id of SECTION_ORDER) {
      if (id !== 'assign' && id !== 'receipt' && !prevComplete.current[id] && complete[id] && !userToggled[id]) {
        next[id] = false
        const idx = SECTION_ORDER.indexOf(id)
        for (let i = idx + 1; i < SECTION_ORDER.length; i++) {
          if (!complete[SECTION_ORDER[i]]) {
            next[SECTION_ORDER[i]] = true
            break
          }
        }
        changed = true
      }
    }
    prevComplete.current = complete
    if (changed) setOpen(next)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [complete.receipt, complete.people, complete.total, complete.assign])

  function toggleSection(id: SectionId) {
    setUserToggled((prev) => ({ ...prev, [id]: true }))
    setOpen((prev) => ({ ...prev, [id]: !prev[id] }))
  }

  // --- mutations ---
  const uploadReceipt = async (file: File) => {
    if (undo.pending) return
    const currentKey = routeId ?? 'new'
    let id: string | null = null
    let phase: 'upload' | 'extract' = 'upload'

    setReceiptFlow(currentKey, { stage: 'uploading', error: null, retryable: false })
    try {
      const uploadable = await toUploadableImage(file)
      if (uploadable.size > MAX_CLIENT_RECEIPT_BYTES) {
        setReceiptFlow(currentKey, {
          stage: 'failed',
          error: 'The processed photo is over the 10 MiB upload limit. Choose a smaller photo and try again.',
          retryable: true,
        })
        return
      }

      id = await ensure()
      setReceiptFlow(id, { stage: 'uploading', error: null, retryable: false })

      const revision = await editor.uploadReceipt(id, uploadable, session?.billRevision)
      phase = 'extract'
      setReceiptFlow(id, { stage: 'parsing', error: null, retryable: false })
      invalidate(id)
      const result = await editor.extract(id, revision)
      invalidate(id)
      setReceiptFlow(id, { stage: 'done', error: result.items.length === 0 ? 'No items detected — add them below.' : null, retryable: false })
    } catch (err) {
      console.error('[receipt] upload failed', { phase, inputType: file.type, inputSize: file.size, error: err })
      setReceiptFlow(id ?? currentKey, { stage: 'failed', error: phase === 'upload' ? uploadErrorMessage(err) : extractErrorMessage(err), retryable: !(err instanceof ApiError && err.status === 409) && (phase !== 'extract' || !isExtractRefused(err)) })
    } finally {
      if (id) void invalidate(id)
      if (id) openCreatedBill(id)
    }
  }

  const addDish = (dish: { name: string; unitPriceCents: number }) => write(async () => {
    if (receiptBusy) throw new Error('Wait for the receipt scan to finish before adding items.')
    const id = await ensure()
    await editor.addDish(id, dish)
    recordDraft(EMPTY_ITEM_DRAFT)
    await invalidate(id)
    openCreatedBill(id, 'item')
  })
  const updateDish = (dishId: string, patch: Partial<{ name: string; unitPriceCents: number }>, revision?: string) => write(async () => {
    const result = await editor.updateDish(dishId, patch, revision).catch(async error => {
      if (routeId && error instanceof ApiError && error.status === 409) await invalidate(routeId)
      throw error
    })
    if (routeId) {
      await invalidate(routeId)
      if (qc.getQueryState(['session', routeId])?.status === 'error') throw new Error('Could not refresh item')
      if (result?.editId) undo.editSaved(result.editId)
    }
  })

  const editTabPeople = useMutation({
    mutationFn: ensure,
    onSuccess: id => {
      void invalidate(id)
      openCreatedBill(id, 'people')
    },
  })

  const addPeopleMany = (names: string[]): Promise<string[]> => write(async () => {
    const id = await ensure()
    const failed: string[] = []
    for (const name of names) {
      try {
        await editor.addPerson(id, name)
      } catch {
        failed.push(name)
      }
    }
    await invalidate(id)
    if (failed.length < names.length) openCreatedBill(id)
    return failed
  })
  const renamePerson = (personId: string, name: string, revision?: string) => write(async () => {
    try { await editor.renamePerson(personId, name, revision) } finally { if (routeId) await invalidate(routeId) }
  })
  const deletePerson = (personId: string, revision?: string) => write(async () => {
    try { await editor.deletePerson(personId, revision) } finally { if (routeId) await invalidate(routeId) }
  })

  async function renameBill() {
    const title = billName?.trim()
    if (!routeId || !title) return
    setNameError('')
    try {
      await write(async () => {
        await editor.updateSession(routeId, { title, billRevision: nameRevision })
        await invalidate(routeId)
      })
      setBillName(null)
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        await invalidate(routeId)
        setNameError('The bill changed. Compare the saved name below before retrying.')
      } else setNameError('Could not save the bill name. Try again.')
    }
  }

  const saveTotalPaid = (cents: number, revision?: string) => write(async () => {
    const id = await ensure()
    try {
      await editor.updateSession(id, { totalPaidCents: cents, billRevision: revision })
    } finally { await invalidate(id) }
    openCreatedBill(id)
  })

  const upsertPortion = useMutation({
    mutationKey: ['portions', routeId],
    mutationFn: async (vars: { dishId: string; personId: string; shares: number }) => {
      const id = await ensure()
      await editor.upsertPortion(vars.dishId, vars.personId, vars.shares, session?.billRevision)
      return id
    },
    onMutate: async (vars) => {
      if (!routeId) return undefined
      await qc.cancelQueries({ queryKey: ['session', routeId] })
      const prev = qc.getQueryData<SessionDetail>(['session', routeId])
      if (prev) {
        const idx = prev.portions.findIndex((p) => p.dishId === vars.dishId && p.personId === vars.personId)
        const nextPortions =
          idx >= 0
            ? prev.portions.map((p, i) => (i === idx ? { ...p, shares: vars.shares } : p))
            : [...prev.portions, { dishId: vars.dishId, personId: vars.personId, shares: vars.shares }]
        qc.setQueryData(['session', routeId], { ...prev, portions: nextPortions })
      }
      return { prev }
    },
    onError: (_err, _vars, ctx) => {
      if (ctx?.prev && routeId) qc.setQueryData(['session', routeId], ctx.prev)
    },
    onSettled: () => {
      if (routeId) return invalidate(routeId)
    },
  })

  function adjust(dishId: string, personId: string, shares: number) {
    upsertPortion.mutate({ dishId, personId, shares: Math.max(0, shares) })
  }
  const review = useMutation({
    mutationFn: (change: { totalPaidCents?: number; confirmItems?: boolean }) =>
      editor.updateSession(routeId!, { ...change, billRevision: session?.billRevision }),
    onSettled: () => invalidate(routeId!),
  })
  const evenly = useMutation({
    mutationKey: ['portions', routeId],
    mutationFn: (dishId: string) => editor.splitEvenly(routeId!, session!.billRevision!, dishId, people),
    onSettled: () => invalidate(routeId!),
  })
  function splitEvenly(dishId: string) {
    if (routeId && session?.billRevision) evenly.mutate(dishId)
  }

  function goToSettle() {
    if (actionBlocked || !canAssign) return
    navigate(`/bill/${routeId}/settle`)
  }

  if (newTabId && !contextTab) {
    return <LoadingError error={tabQuery.error} retry={() => void tabQuery.refetch()} />
  }
  if (guest && error) return <main className="mx-auto max-w-md space-y-4 p-6">
    <p role="alert">{error instanceof ApiError && error.status === 404 ? 'This bill is no longer available through this link.' : 'Could not load this bill.'}</p>
    <Button onClick={() => navigate('/')}>Back to Tab</Button>
  </main>
  if (isAuthError(error)) return <NotAuthorized />

  const assignedCount = dishes.length - unassigned.length
  const saving = editTabPeople.isPending || review.isPending || writeCount > 0 || pendingPortions > 0 || isFetching || refreshingTab
  const canAssign = complete.receipt && complete.people
  const actionBlocked = refreshFailed || billName !== null || receiptBusy || receiptHasDraft || totalHasDraft || saving
  const actionStatus = isLoading ? 'Loading…'
    : saving && !returnTab && !receiptBusy ? 'Saving changes…'
    : billName !== null ? 'Editing name'
    : receiptHasDraft ? 'Item pending'
    : totalHasDraft ? 'Unsaved total'
    : canAssign ? `${assignedCount}/${dishes.length} assigned`
    : formatCents(session?.subtotalCents ?? 0)
  const sourceBill = returnTab?.bills.find(bill => bill.id === routeId)
  const provisional = session?.itemsNeedReview || session?.totalNeedsReview || session?.totalSource === 'derived'
  const returnedIssueResolved = !provisional && !actionBlocked && !!sourceBill && canAssign && complete.total && complete.assign && sourceBill.allocationGapCents === 0

  return (
    <div className="mx-auto flex min-h-full max-w-md flex-col gap-4 px-4 pb-48">
      {!guest && <AppHeader />}

      {returnTab && (
        <section className="mt-3 flex flex-wrap items-center gap-2 rounded-lg border border-primary/25 bg-primary-soft p-3 text-sm" aria-label="Tab task context">
          <span>{guest ? 'Guest editor' : 'Tab'}</span><strong>{returnTab.title}</strong>
          {returnedIssueResolved && <Badge tone="positive">Bill ready</Badge>}
        </section>
      )}
      {billName === null ? <div className="flex items-center justify-between gap-2">
        <h1 className="min-w-0 break-words text-base font-semibold">{session?.title || session?.restaurantName || (guest || newTabId ? 'New bill' : 'The bill')}</h1>
        {!returnTab && !routeId && <HomeTabShortcut blocked={actionBlocked} />}
        {guest && session && <Button size="sm" variant="ghost" disabled={saving || receiptBusy} onClick={() => { setNameError(''); setNameRevision(session.billRevision); setBillName(session.title ?? session.restaurantName ?? '') }}>Rename</Button>}
      </div> : <form className="space-y-2" onSubmit={event => { event.preventDefault(); void renameBill() }}>
        <label className="text-sm">Bill name<input autoFocus className="mt-1 min-h-11 w-full rounded-lg border border-border bg-surface px-3" value={billName} onChange={event => setBillName(event.target.value)} disabled={saving} maxLength={120} /></label>
        {nameError && <p role="alert" className="text-sm text-danger">{nameError}</p>}
        {nameRevision !== session?.billRevision && <Button variant="secondary" onClick={() => { setNameRevision(session?.billRevision); setNameError('') }}>Keep my draft · Saved name is {session?.title || session?.restaurantName || 'untitled'}</Button>}
        <div className="flex gap-2"><Button variant="secondary" disabled={saving} onClick={() => setBillName(null)}>Cancel</Button><Button type="submit" disabled={saving || !billName.trim()}>Save name</Button></div>
      </form>}

      {newTabId && contextTab && <BillAccessNote tab={contextTab} />}
      {guest && !routeId && <p className="text-sm text-foreground-muted">New bills are saved to this Tab. Anyone with a Tab link can see the receipt photo.</p>}
      {session?.currencyReview && <p className="text-sm text-warning">This receipt uses another currency. Enter all items and the final charge manually in USD.</p>}
      {session?.receiptKind === 'pdf_preview' && <Badge>PDF · first page only</Badge>}
      {session && provisional &&
        <section className="space-y-2 rounded-xl border border-warning/30 bg-warning-soft p-3 text-sm">
          <h2 className="font-semibold">Provisional split</h2>
          {session.itemsNeedReview && <p>Check the saved items against the new photo.</p>}
          {session.totalSource === 'derived' && <p>The total was calculated from the receipt. Check it against the final charge.</p>}
          {session.totalNeedsReview && <p>The total was saved before the photo changed. Check the new receipt.</p>}
          <div className="flex flex-wrap gap-2">
            {session.itemsNeedReview && <Button variant="secondary" disabled={saving || receiptBusy || review.isPending} onClick={() => review.mutate({ confirmItems: true })}>Items checked</Button>}
            {(session.totalNeedsReview || session.totalSource === 'derived') && session.totalPaidCents != null &&
              <Button variant="secondary" disabled={saving || receiptBusy || review.isPending || totalHasDraft} onClick={() => review.mutate({ totalPaidCents: session.totalPaidCents! })}>Confirm {formatCents(session.totalPaidCents)}</Button>}
          </div>
        </section>}
      {(evenly.isError || review.isError || upsertPortion.isError) && <p role="alert" className="text-sm text-danger">That change wasn’t saved. Review the latest bill and try again.</p>}
      <fieldset ref={fields} disabled={(!!newTabId && tabRefreshFailed) || receiptBusy || editTabPeople.isPending || undo.pending || billName !== null || (!!guest && isLoading)} className="flex min-w-0 flex-col gap-4">
      <Section
        title="Receipt & items"
        open={open.receipt}
        onToggle={() => toggleSection('receipt')}
        complete={complete.receipt && !receiptHasDraft}
        summary={receiptHasDraft ? 'Item pending' : dishes.length > 0 ? `${dishes.length} ${dishes.length === 1 ? 'item' : 'items'} · ${formatCents(session?.subtotalCents ?? 0)}` : undefined}
      >
        <ReceiptSection
          billRevision={session?.billRevision}
          hasReceipt={session?.hasReceipt ?? false}
          loading={isLoading}
          receiptUrl={routeId && session?.hasReceipt ? editor.receiptUrl(routeId, session.receiptVersion) : null}
          subtotalCents={session?.subtotalCents ?? 0}
          dishes={dishes}
          hasPortions={portions.some((p) => p.shares > 0)}
          stage={displayedReceiptFlow.stage}
          error={displayedReceiptFlow.error}
          retryable={displayedReceiptFlow.retryable}
          onUpload={uploadReceipt}
          onAddDish={addDish}
          onUpdateDish={updateDish}
          onDeleteDish={(id, saved) => {
            rememberFocus(dishes.findIndex(d => d.id === id))
            return undo.remove(id, saved)
          }}
          deleteDisabled={undoBlocked}
          onDraftChange={setReceiptHasDraft}
          initialDraft={initialDraft}
          onDraftUpdate={recordDraft}
          onDone={() => {
            setUserToggled((prev) => ({ ...prev, receipt: true }))
            setOpen((prev) => ({ ...prev, receipt: false, people: true }))
          }}
        />
        <DishHistory kind="edits" items={undo.edits} {...undoControls} />
        <DishHistory kind="removals" items={undo.items} {...undoControls} />
      </Section>

      <Section
        title="Who's in"
        open={open.people}
        onToggle={() => toggleSection('people')}
        complete={complete.people || preview.length > 0}
        summary={preview.length ? `${plural(preview.length, 'person', 'people')} from Tab` : people.length ? plural(people.length, 'person', 'people') : undefined}
      >
        <PeopleSection billRevision={session?.billRevision} people={people} portions={portions} tabLabels={billLabels}
          preview={preview.length ? { people: preview, busy: saving, error: editTabPeople.error, edit: () => editTabPeople.mutate() } : undefined}
          onAddMany={addPeopleMany} onRename={renamePerson} onDelete={deletePerson} />
      </Section>

      <Section
        title="Total paid"
        open={open.total}
        onToggle={() => toggleSection('total')}
        complete={complete.total && !totalHasDraft}
        summary={
          totalHasDraft ? 'Unsaved total' : session?.totalPaidCents != null ? <span className="font-receipt">{formatCents(session.totalPaidCents)}</span> : undefined
        }
      >
        <TotalPaidSection
          billRevision={session?.billRevision}
          subtotalCents={session?.subtotalCents ?? 0}
          totalPaidCents={session?.totalPaidCents ?? null}
          onSave={saveTotalPaid}
          onDirtyChange={setTotalHasDraft}
        />
      </Section>

      {canAssign && (
        <Section
          title="Divvy up"
          open={open.assign}
          onToggle={() => toggleSection('assign')}
          complete={complete.assign}
          summary={complete.assign ? <Badge tone="positive">All assigned</Badge> : undefined}
          warn={!complete.assign ? <Badge tone="attention">{unassigned.length} to assign</Badge> : undefined}
        >
          {/* All assignments share one bill revision, including changes for different people. */}
          <fieldset disabled={saving || refreshFailed} className="min-w-0 disabled:opacity-60">
            <AssignSection
              people={billLabels.size ? people.map(p => ({ ...p, name: billLabels.get(p.id) ?? p.name })) : people}
              dishes={dishes}
              portions={portions}
              totalForPreview={session?.totalPaidCents ?? session?.subtotalCents ?? 0}
              onAdjust={adjust}
              onSplitEvenly={splitEvenly}
            />
          </fieldset>
        </Section>
      )}
      </fieldset>
      {!guest && !routeId && !newTabId && <HomeAgentGuide />}
      <div className="fixed inset-x-0 bottom-0 mx-auto flex max-w-md flex-col gap-2 border-t border-border bg-background p-4">
        <span className="sr-only" aria-live="polite">{undo.announcement}</span>
        {refreshFailed ? (
          <div role="alert" className="flex items-center justify-between gap-2 text-xs text-danger">
            Could not refresh the bill.
            <Button variant="secondary" disabled={saving} onClick={() => newTabId ? void tabQuery.refetch() : routeId && void invalidate(routeId)}>Retry</Button>
          </div>
        ) : (
          <>
            {undo.error && <div role="alert" className="flex items-center gap-2 text-xs text-danger">
              {undo.error}<Button variant="ghost" size="sm" onClick={undo.clearError}>Dismiss</Button>
            </div>}
            {undo.notice && <UndoNotice key={undo.noticeId} item={undo.notice} onDismiss={undo.dismiss} {...undoControls} />}
          </>
        )}
        <div className="flex items-center justify-between gap-2">
          <span id="bill-status" role="status" className="font-receipt text-xs text-foreground-muted">
            {actionStatus}
            {!returnTab && !canAssign && !actionBlocked && (
              <span className="sr-only"> {complete.receipt ? 'Add people to review.' : 'Add an item to review.'}</span>
            )}
          </span>
          {returnTab ? (
            <Button aria-describedby="bill-status" variant={returnedIssueResolved ? 'primary' : 'secondary'} disabled={actionBlocked} onClick={() => navigate(guest ? '/' : `/tab/${returnTab.id}`)}>
              {saving ? 'Saving changes…' : 'Back to Tab'}
            </Button>
          ) : (
            <Button aria-describedby="bill-status" disabled={actionBlocked || !canAssign} onClick={goToSettle}>
              {canAssign && (!complete.assign || !complete.total) ? 'Preview incomplete' : 'Review split'}
            </Button>
          )}
        </div>
      </div>
    </div>
  )
}
