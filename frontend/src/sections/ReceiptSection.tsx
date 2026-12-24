import { useCallback, useEffect, useRef, useState } from 'react'
import { Circle, CircleCheck, Loader2, Trash2, Upload } from 'lucide-react'
import { ApiError, type Dish } from '../lib/api'
import { formatCents } from '../lib/split'
import { parseMoney } from '../lib/money'
import { EMPTY_ITEM_DRAFT, type ItemDraft } from '../lib/itemDraft'
import { Button } from '../components/ui/Button'
import { ReceiptImage } from '../components/ReceiptImage'

export type ReceiptStage = 'idle' | 'uploading' | 'parsing' | 'done' | 'failed'

function ReceiptProgress({ stage }: { stage: ReceiptStage }) {
  const processing = stage === 'parsing'
  const spinner = <Loader2 aria-hidden="true" size={16} className="text-primary motion-safe:animate-spin" />
  return (
    <div role="status" aria-label="Receipt scan" aria-atomic="true" className="empty:sr-only">
      {(stage === 'uploading' || processing) && (
        <ol className="space-y-2 rounded-lg border border-border bg-surface p-3 text-sm">
          <li className="flex items-center gap-2 font-medium" aria-current={processing ? undefined : 'step'}>
            {processing ? <CircleCheck aria-hidden="true" size={16} className="text-primary" /> : spinner}
            {processing ? 'Photo uploaded' : 'Uploading photo…'}
          </li>
          <li aria-current={processing ? 'step' : undefined}>
            {processing ? (
              <>
                <div className="flex items-center gap-2 font-medium">{spinner} Processing receipt…</div>
                <p className="mt-0.5 pl-6 text-xs text-foreground-muted">Reading items and prices</p>
              </>
            ) : (
              <div className="flex items-center gap-2 text-foreground-muted">
                <Circle aria-hidden="true" size={16} />
                <span><span className="sr-only">Next step, </span>Processing receipt</span>
              </div>
            )}
          </li>
        </ol>
      )}
    </div>
  )
}

export function ReceiptSection({
  billRevision,
  hasReceipt,
  loading,
  receiptUrl,
  subtotalCents,
  dishes,
  hasPortions,
  stage,
  error,
  retryable,
  onUpload,
  onAddDish,
  onUpdateDish,
  onDeleteDish,
  deleteDisabled,
  onDraftChange,
  initialDraft = EMPTY_ITEM_DRAFT,
  onDraftUpdate,
  onDone,
}: {
  billRevision?: string
  hasReceipt: boolean
  loading: boolean
  receiptUrl: string | null
  subtotalCents: number
  dishes: Dish[]
  hasPortions: boolean
  stage: ReceiptStage
  error: string | null
  retryable: boolean
  onUpload: (file: File) => Promise<void>
  onAddDish: (dish: { name: string; unitPriceCents: number }) => Promise<void>
  onUpdateDish: (dishId: string, patch: Partial<{ name: string; unitPriceCents: number }>, revision?: string) => Promise<void>
  onDeleteDish: (dishId: string, saved: Promise<boolean>) => Promise<void>
  deleteDisabled?: boolean
  onDraftChange: (pending: boolean) => void
  initialDraft?: ItemDraft
  onDraftUpdate?: (draft: ItemDraft) => void
  onDone: () => void
}) {
  const fileInputRef = useRef<HTMLInputElement>(null)
  const [confirmReupload, setConfirmReupload] = useState(false)
  const [pendingUpload, setPendingUpload] = useState(false)
  const [isDragOver, setIsDragOver] = useState(false)
  const [adding, setAdding] = useState(!!(initialDraft.name || initialDraft.priceDollars))
  const [pendingEdits, setPendingEdits] = useState(0)
  const trackEdit = useCallback(() => {
    setPendingEdits(count => count + 1)
    return () => setPendingEdits(count => count - 1)
  }, [])
  const hasDraft = adding || pendingEdits > 0
  useEffect(() => { onDraftChange(hasDraft) }, [hasDraft, onDraftChange])
  const scanning = stage === 'uploading' || stage === 'parsing'
  const busy = pendingUpload || scanning

  async function startUpload(file: File) {
    if (busy || hasDraft) return
    setConfirmReupload(false)
    setPendingUpload(true)
    try {
      await onUpload(file)
    } finally {
      setPendingUpload(false)
    }
  }

  async function handleFile(e: React.ChangeEvent<HTMLInputElement>) {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file) return
    await startUpload(file)
  }

  function handleDrop(e: React.DragEvent<HTMLButtonElement>) {
    e.preventDefault()
    setIsDragOver(false)
    if (busy || hasDraft) return
    const file = e.dataTransfer.files[0]
    if (file) void startUpload(file)
  }

  function handleReuploadClick() {
    if (hasDraft || busy) return
    if (hasPortions) {
      setConfirmReupload(true)
      return
    }
    fileInputRef.current?.click()
  }

  return (
    <div className="flex flex-col gap-3">
      <input ref={fileInputRef} disabled={busy || hasDraft} type="file" accept="image/*" className="hidden" onChange={handleFile} />

      <ReceiptProgress stage={stage} />
      {!scanning && loading && !hasReceipt ? (
        <div className="loading-box h-12 rounded-lg border border-border" aria-label="Loading receipt" />
      ) : !scanning && !hasReceipt && (
        <button
          type="button"
          onClick={() => fileInputRef.current?.click()}
          onDragOver={(e) => {
            e.preventDefault()
            if (!busy) setIsDragOver(true)
          }}
          onDragLeave={() => setIsDragOver(false)}
          onDrop={handleDrop}
          disabled={busy || hasDraft}
          className={`flex items-center justify-center gap-2 rounded-lg border border-dashed px-4 py-4 text-center text-sm font-medium text-primary disabled:opacity-60 ${isDragOver ? 'border-primary bg-surface-hover' : 'border-border bg-surface'}`}
        >
          Scan receipt — photo or upload
        </button>
      )}

      {!scanning && hasReceipt && (
        <div className="flex items-center gap-3 rounded-lg border border-border bg-surface p-3">
          {receiptUrl && <ReceiptImage src={receiptUrl} size={64} />}
          <div className="flex flex-1 flex-col gap-1">
            {confirmReupload ? (
              <div className="flex flex-col gap-2 text-sm">
                <span>Re-uploading replaces all items and clears the split.</span>
                <div className="flex gap-2">
                  <Button
                    size="sm"
                    onClick={() => {
                      setConfirmReupload(false)
                      fileInputRef.current?.click()
                    }}
                  >
                    Re-upload
                  </Button>
                  <Button size="sm" variant="secondary" onClick={() => setConfirmReupload(false)}>
                    Cancel
                  </Button>
                </div>
              </div>
            ) : stage === 'failed' && !retryable ? null : (
              <button
                type="button"
                onClick={handleReuploadClick}
                disabled={busy || hasDraft}
                className="flex min-h-11 items-center gap-1.5 self-start text-sm font-medium text-primary"
              >
                <Upload size={16} />
                Re-upload photo
              </button>
            )}
          </div>
        </div>
      )}

      {error && <p role="alert" className="text-sm text-danger">{error}</p>}

      <div className="flex flex-col divide-y divide-border rounded-lg border border-border bg-surface">
        {stage === 'parsing' && dishes.length === 0 && (
          <>
            <ShimmerRow />
            <ShimmerRow />
            <ShimmerRow />
          </>
        )}
        {dishes.map((d) => (
          <DishEditorRow key={d.id} dish={d} billRevision={billRevision} trackEdit={trackEdit} onUpdate={(patch, revision) => revision ? onUpdateDish(d.id, patch, revision) : onUpdateDish(d.id, patch)} deleteDisabled={deleteDisabled} onDelete={(saved) => onDeleteDish(d.id, saved)} />
        ))}
        <AddDishRow onAdd={onAddDish} initialDraft={initialDraft} onDraftUpdate={onDraftUpdate} disabled={busy} onDraftChange={setAdding} />
      </div>

      <div className="flex items-center justify-between border-t border-dashed border-border pt-2 text-sm">
        <span className="text-foreground-muted">Subtotal</span>
        <span className="font-receipt">{formatCents(subtotalCents)}</span>
      </div>
      <Button variant="secondary" disabled={dishes.length === 0 || hasDraft || busy} onClick={onDone}>
        Done adding items →
      </Button>
    </div>
  )
}

function ShimmerRow() {
  return (
    <div className="flex items-center gap-2 p-3">
      <div className="h-4 flex-1 animate-pulse rounded bg-skeleton-highlight" />
      <div className="h-4 w-20 animate-pulse rounded bg-skeleton-highlight" />
    </div>
  )
}

function DishEditorRow({
  billRevision,
  dish,
  trackEdit,
  onUpdate,
  onDelete,
  deleteDisabled,
}: {
  billRevision?: string
  dish: Dish
  trackEdit: () => () => void
  onUpdate: (patch: Partial<{ name: string; unitPriceCents: number }>, revision?: string) => Promise<void>
  onDelete: (saved: Promise<boolean>) => Promise<void>
  deleteDisabled?: boolean
}) {
  const [editedName, setName] = useState<string>()
  const [editedPrice, setPriceDollars] = useState<string>()
  const name = editedName ?? dish.name
  const priceDollars = editedPrice ?? (dish.unitPriceCents / 100).toFixed(2)
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const pending = useRef<Promise<boolean> | null>(null)
  // Keep failed edits pending until saved, discarded or removed with the row.
  const dirty = editedName != null || editedPrice != null
  const started = useRef(billRevision)
  useEffect(() => {
    if (dirty) return trackEdit()
  }, [dirty, trackEdit])

  // Moving from an input to the trash button fires blur before click. Share
  // that save with the delete handler so a failed edit never removes the row.
  function commit() {
    if (pending.current) return pending.current
    if (editedName == null && editedPrice == null) return Promise.resolve(true)
    const trimmedName = name.trim()
    const cents = parseMoney(priceDollars)
    if (!trimmedName || cents == null || Math.abs(cents) > 10_000_000) {
      setError('Enter a name and a valid price.')
      return Promise.resolve(false)
    }
    setError('')
    const patch: Partial<{ name: string; unitPriceCents: number }> = {}
    if (editedName != null && trimmedName !== dish.name) patch.name = trimmedName
    if (editedPrice != null && cents !== dish.unitPriceCents) patch.unitPriceCents = cents
    if (!Object.keys(patch).length) {
      setName(undefined)
      setPriceDollars(undefined)
      return Promise.resolve(true)
    }
    setSaving(true)
    pending.current = onUpdate(patch, started.current).then(() => {
      setName(undefined)
      setPriceDollars(undefined)
      return true
    }, () => {
      setError('Could not save this item. Check your changes and try again.')
      return false
    }).finally(() => {
      pending.current = null
      setSaving(false)
    })
    return pending.current
  }

  return (
    <div className="flex flex-wrap items-center gap-2 p-3">
      <input
        data-item-name
        value={name}
        onChange={(e) => { if (!dirty) started.current = billRevision; setError(''); setName(e.target.value) }}
        readOnly={saving}
        onBlur={() => { if (!error) void commit() }}
        placeholder="Item name"
        aria-label={`Name for ${dish.name}`}
        className="min-w-0 flex-1 border-none bg-transparent focus:outline-none"
      />
      <input
        value={priceDollars}
        onChange={(e) => { if (!dirty) started.current = billRevision; setError(''); setPriceDollars(e.target.value) }}
        readOnly={saving}
        onBlur={() => { if (!error) void commit() }}
        inputMode="decimal"
        aria-label={`Price for ${dish.name}`}
        placeholder="0.00"
        className="w-20 rounded border border-border bg-surface px-2 py-1 text-right font-receipt"
      />
      <button type="button" disabled={deleteDisabled || !!error} onClick={() => void onDelete(commit())} aria-label={`Remove ${dish.name}`} className="-mr-2 inline-flex min-h-11 w-10 items-center justify-center text-foreground-subtle disabled:opacity-40">
        <Trash2 size={16} />
      </button>
      {error && <div className="w-full text-xs">
        <p role="alert" className="text-danger">{error}</p>
        {started.current !== billRevision && <p>Saved item · {dish.name} · {formatCents(dish.unitPriceCents)}</p>}
        <Button size="sm" variant="ghost" onClick={() => { started.current = billRevision; void commit() }}>Retry</Button>
        <Button size="sm" variant="ghost" onClick={() => {
          setName(undefined)
          setPriceDollars(undefined)
          setError('')
        }}>Discard edit</Button>
      </div>}
    </div>
  )
}

function AddDishRow({ onAdd, onDraftChange, initialDraft, onDraftUpdate, disabled }: {
  onAdd: (dish: { name: string; unitPriceCents: number }) => Promise<void>
  onDraftChange: (pending: boolean) => void
  initialDraft: ItemDraft
  onDraftUpdate?: (draft: ItemDraft) => void
  disabled: boolean
}) {
  const [name, setName] = useState(initialDraft.name)
  const [priceDollars, setPriceDollars] = useState(initialDraft.priceDollars)
  function updateDraft(draft: ItemDraft) {
    setName(draft.name)
    setPriceDollars(draft.priceDollars)
    onDraftUpdate?.(draft)
  }
  const [error, setError] = useState<string | null>(null)
  const [submitting, setSubmitting] = useState(false)
  const submittingRef = useRef(false)
  const nameRef = useRef<HTMLInputElement>(null)
  const hasDraft = name !== '' || priceDollars !== '' || submitting
  const onDraftChangeRef = useRef(onDraftChange)
  onDraftChangeRef.current = onDraftChange
  useEffect(() => { onDraftChangeRef.current(hasDraft) }, [hasDraft])

  async function commit(event: React.SubmitEvent<HTMLFormElement>) {
    event.preventDefault()
    if (submittingRef.current || disabled) return
    const trimmedName = name.trim()
    const cents = parseMoney(priceDollars)
    if (!trimmedName || cents == null || Math.abs(cents) > 10_000_000) {
      setError('Enter an item name and a price (up to two decimal places). Use 0 for a free item.')
      return
    }
    submittingRef.current = true
    setSubmitting(true)
    setError(null)
    try {
      await onAdd({ name: trimmedName, unitPriceCents: cents })
      updateDraft(EMPTY_ITEM_DRAFT)
      nameRef.current?.focus()
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Could not add item. Check your connection and try again.')
    } finally {
      submittingRef.current = false
      setSubmitting(false)
    }
  }

  return (
    <form onSubmit={(event) => void commit(event)} className="flex flex-col gap-2 p-3" aria-label="Add item">
      <div className="flex gap-2">
        <label className="min-w-0 flex-1 text-xs text-foreground-muted">
          Item name
          <input data-item-name ref={nameRef} autoFocus={initialDraft.focus} value={name} readOnly={submitting || disabled} maxLength={200}
            onChange={(e) => updateDraft({ name: e.target.value, priceDollars })} placeholder="e.g. Dumplings"
            className="mt-1 min-h-11 w-full rounded border border-border bg-surface px-2 text-sm text-foreground" />
        </label>
        <label className="w-24 text-xs text-foreground-muted">
          Price ($)
          <input value={priceDollars} readOnly={submitting || disabled} onChange={(e) => updateDraft({ name, priceDollars: e.target.value })}
            inputMode="decimal" placeholder="0.00"
            className="mt-1 min-h-11 w-full rounded border border-border bg-surface px-2 text-right font-receipt text-sm text-foreground" />
        </label>
      </div>
      <Button type="submit" disabled={disabled || submitting || !hasDraft}>{submitting ? 'Adding…' : 'Add item'}</Button>
      {hasDraft && <Button variant="secondary" disabled={disabled || submitting} onClick={() => { updateDraft(EMPTY_ITEM_DRAFT); setError(null); nameRef.current?.focus() }}>Discard pending item</Button>}
      {error && <p role="alert" className="text-sm text-danger">{error}</p>}
    </form>
  )
}
