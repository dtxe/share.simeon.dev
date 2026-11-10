import { useEffect, useRef, useState } from 'react'
import { Link, useParams, useLocation, useSearch } from 'wouter'
import { useIsMutating, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AppHeader } from '../components/AppHeader'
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
    return err.message || 'Scanning is temporarily limited — add items below.'
  }
  if (err instanceof ApiError && err.status === 503) {
    return "Scanning isn't available right now — add items below."
  }
  return "Couldn't read the receipt — add items below."
}

function uploadErrorMessage(err: unknown): string {
  if (err instanceof ApiError && err.status === 503) {
    return 'Receipt processing is temporarily unavailable. Please try again.'
  }
  if (err instanceof ApiError && err.message) return err.message
  return 'Upload failed. Try again.'
}

function isExtractRefused(err: unknown): boolean {
  return err instanceof ApiError && (err.status === 429 || err.status === 503)
}

export default function BillWorkspace() {
  const { id: routeId } = useParams<{ id?: string }>()
  const [, navigate] = useLocation()
  const qc = useQueryClient()
  const pendingWrites = useIsMutating()
  const context = readTabContext(useSearch())
  const { data: contextTab } = useQuery({ queryKey: ['tabs', context.tabId], queryFn: () => api.getTab(context.tabId!), enabled: !!context.tabId && !!routeId })
  const returnTab = contextTab?.bills.some(bill => bill.id === routeId) ? contextTab : null
  const ensure = useEnsureSession(routeId)

  const { data, error, isLoading } = useQuery({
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
    qc.invalidateQueries({ queryKey: ['session', id] })
  }

  function setReceiptFlow(id: string, flow: ReceiptFlow) {
    if (id === 'new') {
      setNewReceiptFlow(flow)
    } else {
      qc.setQueryData(['receiptFlow', id], flow)
    }
  }

  const displayedReceiptFlow = routeId ? receiptFlow : newReceiptFlow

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

  const initialized = useRef(false)
  useEffect(() => {
    if (initialized.current) return
    if (routeId && !data) return
    initialized.current = true
    const firstIncomplete = SECTION_ORDER.find((id) => !complete[id]) ?? null
    const focus = context.focus === 'assign' && !complete.people ? 'people' : context.focus
    setOpen((prev) => {
      const next = { ...prev }
      for (const id of SECTION_ORDER) next[id] = id === (focus ?? firstIncomplete)
      return next
    })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [data, routeId])

  const prevComplete = useRef(complete)
  useEffect(() => {
    if (!initialized.current) {
      prevComplete.current = complete
      return
    }
    let changed = false
    const next = { ...open }
    for (const id of SECTION_ORDER) {
      if (id !== 'assign' && !prevComplete.current[id] && complete[id] && !userToggled[id]) {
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
    }
  }

  const addDish = async (dish: { name: string; unitPriceCents: number }) => {
    const id = await ensure()
    await api.addDish(id, dish)
    invalidate(id)
  }
  const updateDish = async (dishId: string, patch: Partial<{ name: string; unitPriceCents: number }>) => {
    await api.updateDish(dishId, patch)
    if (routeId) invalidate(routeId)
  }
  const deleteDish = async (dishId: string) => {
    await api.deleteDish(dishId)
    if (routeId) invalidate(routeId)
  }

  const addPeopleMany = async (names: string[]): Promise<string[]> => {
    const id = await ensure()
    const failed: string[] = []
    for (const name of names) {
      try {
        await api.addPerson(id, name)
      } catch {
        failed.push(name)
      }
    }
    invalidate(id)
    return failed
  }
  const renamePerson = async (personId: string, name: string) => {
    await api.renamePerson(personId, name)
    if (routeId) invalidate(routeId)
  }
  const deletePerson = async (personId: string) => {
    await api.deletePerson(personId)
    if (routeId) invalidate(routeId)
  }

  const totalPaidMutation = useMutation({
    mutationFn: async (cents: number) => {
      const id = await ensure()
      await api.updateSession(id, { totalPaidCents: cents })
      invalidate(id)
    },
  })
  const saveTotalPaid = totalPaidMutation.mutateAsync

  const upsertPortion = useMutation({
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
      if (routeId) qc.invalidateQueries({ queryKey: ['session', routeId] })
    },
  })

  function adjust(dishId: string, personId: string, shares: number) {
    upsertPortion.mutate({ dishId, personId, shares: Math.max(0, shares) })
  }
  function splitEvenly(dishId: string) {
    for (const p of people) upsertPortion.mutate({ dishId, personId: p.id, shares: 1 })
  }

  const [confirmUnassigned, setConfirmUnassigned] = useState(false)
  function goToSettle() {
    if (unassigned.length > 0 && !confirmUnassigned) {
      setConfirmUnassigned(true)
      return
    }
    navigate(`/bill/${routeId}/settle`)
  }

  if (isAuthError(error)) return <NotAuthorized />

  const assignedCount = dishes.length - unassigned.length
  const sourceBill = returnTab?.bills.find(bill => bill.id === routeId)
  const returnedIssueResolved = pendingWrites === 0 && !!sourceBill && complete.receipt && complete.people && complete.total && complete.assign && sourceBill.allocationGapCents === 0

  return (
    <div className="mx-auto flex min-h-full max-w-md flex-col gap-4 px-4 pb-28">
      <AppHeader />

      {returnTab && <section className="space-y-2 rounded-lg border border-primary/25 bg-primary-soft p-3 text-sm" aria-label="Tab task context">
        <div className="flex flex-wrap items-center gap-2"><span>Fixing for</span><strong>{returnTab.title}</strong>{returnedIssueResolved && <Badge tone="positive">Bill ready</Badge>}</div>
        <p>{returnedIssueResolved ? 'This bill’s shares are ready. Return to see the updated Tab.' : context.focus === 'total' ? 'Enter the bill’s full total so its shares can be included in the Tab.' : 'Finish this bill’s details, then return to the Tab to see the updated shares.'}</p>
        <Link href={`/tab/${returnTab.id}`} aria-disabled={pendingWrites > 0} onClick={event => { if (pendingWrites > 0) event.preventDefault() }} className="inline-flex min-h-11 items-center text-primary underline">{pendingWrites > 0 ? 'Saving changes…' : 'Back to Tab'}</Link>
      </section>}
      <h1 className="text-base font-semibold">{session?.title ?? session?.restaurantName ?? 'The bill'}</h1>

      <Section
        title="Receipt & items"
        open={open.receipt}
        onToggle={() => toggleSection('receipt')}
        complete={complete.receipt}
        summary={dishes.length > 0 ? `${dishes.length} ${dishes.length === 1 ? 'item' : 'items'}, ${formatCents(session?.subtotalCents ?? 0)} subtotal` : undefined}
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
        complete={complete.total}
        summary={
          session?.totalPaidCents != null ? <span className="font-receipt">{formatCents(session.totalPaidCents)}</span> : undefined
        }
      >
        <TotalPaidSection
          subtotalCents={session?.subtotalCents ?? 0}
          totalPaidCents={session?.totalPaidCents ?? null}
          fromReceipt={dishes.some((d) => d.source === 'llm_extracted')}
          onSave={saveTotalPaid}
        />
      </Section>

      <Section
        title="Divvy up"
        open={open.assign}
        onToggle={() => toggleSection('assign')}
        complete={complete.assign}
        summary={complete.assign ? <Badge tone="positive">All assigned</Badge> : undefined}
        warn={!complete.assign && dishes.length > 0 ? <Badge tone="attention">{unassigned.length} to assign</Badge> : undefined}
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

      {confirmUnassigned && (
        <div className="fixed inset-x-0 bottom-16 z-10 mx-auto max-w-md rounded-lg border border-warning bg-warning-soft p-3 text-sm shadow-lg">
          <Badge tone="attention">{unassigned.length} {unassigned.length === 1 ? 'item needs' : 'items need'} assigning</Badge>
          <p className="my-2">Choose who shared the remaining items. Split them evenly, or keep editing to assign them yourself.</p>
          <div className="flex gap-2">
            <Button
              size="sm"
              onClick={() => {
                for (const dishId of unassigned) splitEvenly(dishId)
                setConfirmUnassigned(false)
              }}
            >
              Split them evenly
            </Button>
            <Button size="sm" variant="secondary" onClick={() => setConfirmUnassigned(false)}>
              Keep editing
            </Button>
          </div>
        </div>
      )}

      <div className="fixed inset-x-0 bottom-0 mx-auto flex max-w-md items-center justify-between border-t border-border bg-background p-4">
        <span className="font-receipt text-sm text-foreground-muted">
          {dishes.length > 0 ? `${assignedCount} of ${dishes.length} assigned` : formatCents(session?.subtotalCents ?? 0)}
        </span>
        {returnTab ? <Button variant={returnedIssueResolved ? 'primary' : 'secondary'} disabled={pendingWrites > 0} onClick={() => navigate(`/tab/${returnTab.id}`)}>{pendingWrites > 0 ? 'Saving changes…' : 'Back to Tab'}</Button> : <Button disabled={dishes.length === 0 || people.length === 0 || pendingWrites > 0} onClick={goToSettle}>{pendingWrites > 0 ? 'Saving changes…' : 'Settle up →'}</Button>}
      </div>
    </div>
  )
}
