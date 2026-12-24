import { useEffect, useRef, useState } from 'react'
import { useParams, useLocation, useSearch } from 'wouter'
import { Plus } from 'lucide-react'
import { useIsMutating, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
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
import { ApiError, api, isAuthError, type Person, type Dish, type Portion, type SessionDetail } from '../lib/api'
import { unassignedDishIds, formatCents } from '../lib/split'
import { toUploadableImage } from '../lib/image'
import { EMPTY_ITEM_DRAFT, type ItemDraft } from '../lib/itemDraft'
import { readTabContext } from '../lib/tabContext'

const EMPTY_PEOPLE: Person[] = []
const EMPTY_DISHES: Dish[] = []
const EMPTY_PORTIONS: Portion[] = []
const MAX_CLIENT_RECEIPT_BYTES = 10 * 1024 * 1024

type SectionId = 'receipt' | 'people' | 'total' | 'assign'
const SECTION_ORDER: SectionId[] = ['receipt', 'people', 'total', 'assign']
type ReceiptFlow = { stage: ReceiptStage; error: string | null; retryable: boolean }
const IDLE_RECEIPT_FLOW: ReceiptFlow = { stage: 'idle', error: null, retryable: false }

function extractErrorMessage(err: unknown): string {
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

function HomeTabShortcut({ blocked }: { blocked: boolean }) {
  const { data } = useMe()
  const [, navigate] = useLocation()
  if (blocked || !data?.hasBills) return null
  return <Button variant="ghost" onClick={() => navigate('/history?newTab=home')}><Plus aria-hidden="true" size={16} />New Tab</Button>
}

export default function BillWorkspace() {
  const { id: routeId } = useParams<{ id?: string }>()
  const [, navigate] = useLocation()
  const qc = useQueryClient()
  const mounted = useRef(true)
  useEffect(() => { mounted.current = true; return () => { mounted.current = false } }, [])
  const context = readTabContext(useSearch())
  const { data: contextTab, isFetching: refreshingTab } = useQuery({ queryKey: ['tabs', context.tabId], queryFn: () => api.getTab(context.tabId!), enabled: !!context.tabId && !!routeId })
  const returnTab = contextTab?.bills.some(bill => bill.id === routeId) ? contextTab : null
  const ensure = useEnsureSession(routeId)
  const [writeCount, setWriteCount] = useState(0)
  const [totalHasDraft, setTotalHasDraft] = useState(false)
  const pendingPortions = useIsMutating({ mutationKey: ['portions', routeId] })
  async function write<T>(operation: () => Promise<T>): Promise<T> {
    setWriteCount((count) => count + 1)
    try { return await operation() } finally { setWriteCount((count) => count - 1) }
  }
  const draftKey = ['itemDraft', routeId ?? 'new']
  const initialDraft = useRef(qc.getQueryData<ItemDraft>(draftKey) ?? EMPTY_ITEM_DRAFT).current
  const draftRef = useRef(initialDraft)
  const [receiptHasDraft, setReceiptHasDraft] = useState(!!(initialDraft.name || initialDraft.priceDollars))
  function recordDraft(draft: ItemDraft) {
    draftRef.current = draft
    qc.setQueryData(draftKey, { ...draft, focus: false })
  }
  function openCreatedBill(id: string, focusItemEntry = false) {
    if (!routeId && mounted.current) {
      qc.setQueryData(['itemDraft', id], { ...draftRef.current, focus: focusItemEntry || !!(draftRef.current.name || draftRef.current.priceDollars) })
      qc.setQueryData(['itemDraft', 'new'], EMPTY_ITEM_DRAFT)
      navigate(`/bill/${id}`, { replace: true })
    }
  }

  const { data, error, isLoading, isFetching } = useQuery({
    queryKey: ['session', routeId],
    queryFn: () => api.getSession(routeId!),
    enabled: !!routeId,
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
    prevComplete.current = complete
    const firstIncomplete = (initialDraft.name || initialDraft.priceDollars) || (dishes.length > 0 && people.length === 0)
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

      await api.uploadReceipt(id, uploadable)
      phase = 'extract'
      setReceiptFlow(id, { stage: 'parsing', error: null, retryable: false })
      invalidate(id)
      const result = await api.extract(id)
      invalidate(id)
      setReceiptFlow(id, { stage: 'done', error: result.items.length === 0 ? 'No items detected — add them below.' : null, retryable: false })
    } catch (err) {
      console.error('[receipt] upload failed', { phase, inputType: file.type, inputSize: file.size, error: err })
      setReceiptFlow(id ?? currentKey, { stage: 'failed', error: phase === 'upload' ? uploadErrorMessage(err) : extractErrorMessage(err), retryable: phase === 'extract' ? !isExtractRefused(err) : true })
    } finally {
      if (id) openCreatedBill(id)
    }
  }

  const addDish = (dish: { name: string; unitPriceCents: number }) => write(async () => {
    if (receiptBusy) throw new Error('Wait for the receipt scan to finish before adding items.')
    const id = await ensure()
    await api.addDish(id, dish)
    recordDraft(EMPTY_ITEM_DRAFT)
    await invalidate(id)
    openCreatedBill(id, true)
  })
  const updateDish = (dishId: string, patch: Partial<{ name: string; unitPriceCents: number }>) => write(async () => {
    await api.updateDish(dishId, patch)
    if (routeId) await invalidate(routeId)
  })
  const deleteDish = (dishId: string) => write(async () => {
    await api.deleteDish(dishId)
    if (routeId) await invalidate(routeId)
  })

  const addPeopleMany = (names: string[]): Promise<string[]> => write(async () => {
    const id = await ensure()
    const failed: string[] = []
    for (const name of names) {
      try {
        await api.addPerson(id, name)
      } catch {
        failed.push(name)
      }
    }
    await invalidate(id)
    if (failed.length < names.length) openCreatedBill(id)
    return failed
  })
  const renamePerson = (personId: string, name: string) => write(async () => {
    await api.renamePerson(personId, name)
    if (routeId) await invalidate(routeId)
  })
  const deletePerson = (personId: string) => write(async () => {
    await api.deletePerson(personId)
    if (routeId) await invalidate(routeId)
  })

  const saveTotalPaid = (cents: number) => write(async () => {
    const id = await ensure()
    await api.updateSession(id, { totalPaidCents: cents })
    await invalidate(id)
    openCreatedBill(id)
  })

  const upsertPortion = useMutation({
    mutationKey: ['portions', routeId],
    mutationFn: async (vars: { dishId: string; personId: string; shares: number }) => {
      const id = await ensure()
      await api.upsertPortion(vars.dishId, vars.personId, vars.shares)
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
  function splitEvenly(dishId: string) {
    for (const p of people) upsertPortion.mutate({ dishId, personId: p.id, shares: 1 })
  }

  function goToSettle() {
    if (actionBlocked || !canAssign) return
    navigate(`/bill/${routeId}/settle`)
  }

  if (isAuthError(error)) return <NotAuthorized />

  const assignedCount = dishes.length - unassigned.length
  const saving = writeCount > 0 || pendingPortions > 0 || isFetching || refreshingTab
  const canAssign = complete.receipt && complete.people
  const actionBlocked = receiptBusy || receiptHasDraft || totalHasDraft || saving
  const actionStatus = isLoading ? 'Loading…'
    : saving && !returnTab && !receiptBusy ? 'Saving changes…'
    : receiptHasDraft ? 'Item pending'
    : totalHasDraft ? 'Unsaved total'
    : canAssign ? `${assignedCount}/${dishes.length} assigned`
    : formatCents(session?.subtotalCents ?? 0)
  const sourceBill = returnTab?.bills.find(bill => bill.id === routeId)
  const returnedIssueResolved = !actionBlocked && !!sourceBill && canAssign && complete.total && complete.assign && sourceBill.allocationGapCents === 0

  return (
    <div className="mx-auto flex min-h-full max-w-md flex-col gap-4 px-4 pb-28">
      <AppHeader />

      {returnTab && (
        <section className="flex flex-wrap items-center gap-2 rounded-lg border border-primary/25 bg-primary-soft p-3 text-sm" aria-label="Tab task context">
          <span>Tab</span><strong>{returnTab.title}</strong>
          {returnedIssueResolved && <Badge tone="positive">Bill ready</Badge>}
        </section>
      )}
      <div className="flex items-center justify-between gap-2">
        <h1 className="min-w-0 break-words text-base font-semibold">{session?.title ?? session?.restaurantName ?? 'The bill'}</h1>
        {!routeId && <HomeTabShortcut blocked={actionBlocked} />}
      </div>

      <fieldset disabled={receiptBusy} className="flex min-w-0 flex-col gap-4">
      <Section
        title="Receipt & items"
        open={open.receipt}
        onToggle={() => toggleSection('receipt')}
        complete={complete.receipt && !receiptHasDraft}
        summary={receiptHasDraft ? 'Item pending' : dishes.length > 0 ? `${dishes.length} ${dishes.length === 1 ? 'item' : 'items'} · ${formatCents(session?.subtotalCents ?? 0)}` : undefined}
      >
        <ReceiptSection
          hasReceipt={session?.hasReceipt ?? false}
          loading={isLoading}
          receiptUrl={routeId && session?.hasReceipt ? api.receiptUrl(routeId) : null}
          subtotalCents={session?.subtotalCents ?? 0}
          dishes={dishes}
          hasPortions={portions.some((p) => p.shares > 0)}
          stage={displayedReceiptFlow.stage}
          error={displayedReceiptFlow.error}
          retryable={displayedReceiptFlow.retryable}
          onUpload={uploadReceipt}
          onAddDish={addDish}
          onUpdateDish={updateDish}
          onDeleteDish={deleteDish}
          onDraftChange={setReceiptHasDraft}
          initialDraft={initialDraft}
          onDraftUpdate={recordDraft}
          onDone={() => {
            setUserToggled((prev) => ({ ...prev, receipt: true }))
            setOpen((prev) => ({ ...prev, receipt: false, people: true }))
          }}
        />
      </Section>

      <Section
        title="Who's in"
        open={open.people}
        onToggle={() => toggleSection('people')}
        complete={complete.people}
        summary={people.length > 0 ? `${people.length} ${people.length === 1 ? 'person' : 'people'}` : undefined}
      >
        <PeopleSection people={people} portions={portions} onAddMany={addPeopleMany} onRename={renamePerson} onDelete={deletePerson} />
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
          <AssignSection
            people={people}
            dishes={dishes}
            portions={portions}
            totalForPreview={session?.totalPaidCents ?? session?.subtotalCents ?? 0}
            onAdjust={adjust}
            onSplitEvenly={splitEvenly}
          />
        </Section>
      )}
      </fieldset>
      <div className="fixed inset-x-0 bottom-0 mx-auto flex max-w-md items-center justify-between gap-2 border-t border-border bg-background p-4">
        <span id="bill-status" role="status" className="font-receipt text-xs text-foreground-muted">
          {actionStatus}
          {!returnTab && !canAssign && !actionBlocked && (
            <span className="sr-only"> {complete.receipt ? 'Add people to review.' : 'Add an item to review.'}</span>
          )}
        </span>
        {returnTab ? (
          <Button aria-describedby="bill-status" variant={returnedIssueResolved ? 'primary' : 'secondary'} disabled={actionBlocked} onClick={() => navigate(`/tab/${returnTab.id}`)}>
            {saving ? 'Saving changes…' : 'Back to Tab'}
          </Button>
        ) : (
          <Button aria-describedby="bill-status" disabled={actionBlocked || !canAssign} onClick={goToSettle}>
            {canAssign && (!complete.assign || !complete.total) ? 'Preview incomplete' : 'Review split'}
          </Button>
        )}
      </div>
    </div>
  )
}
