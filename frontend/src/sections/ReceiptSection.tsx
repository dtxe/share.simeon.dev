import { useEffect, useRef, useState } from 'react'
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
  onDraftChange,
  initialDraft = EMPTY_ITEM_DRAFT,
  onDraftUpdate,
  onDone,
}: {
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
  onUpdateDish: (dishId: string, patch: Partial<{ name: string; unitPriceCents: number }>) => Promise<void>
  onDeleteDish: (dishId: string) => Promise<void>
  onDraftChange: (pending: boolean) => void
  initialDraft?: ItemDraft
  onDraftUpdate?: (draft: ItemDraft) => void
  onDone: () => void
}) {
  const fileInputRef = useRef<HTMLInputElement>(null)
  const [confirmReupload, setConfirmReupload] = useState(false)
  const [pendingUpload, setPendingUpload] = useState(false)
  const [isDragOver, setIsDragOver] = useState(false)
  const [hasDraft, setHasDraft] = useState(!!(initialDraft.name || initialDraft.priceDollars))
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
      {hasDraft && <p className="text-xs text-foreground-muted">Add or discard the pending item before scanning a receipt.</p>}

      <div className="flex flex-col divide-y divide-border rounded-lg border border-border bg-surface">
        {stage === 'parsing' && dishes.length === 0 && (
          <>
            <ShimmerRow />
            <ShimmerRow />
            <ShimmerRow />
          </>
        )}
        {dishes.map((d) => (
          <DishEditorRow key={d.id} dish={d} onUpdate={(patch) => onUpdateDish(d.id, patch)} onDelete={() => onDeleteDish(d.id)} />
        ))}
        <AddDishRow onAdd={onAddDish} initialDraft={initialDraft} onDraftUpdate={onDraftUpdate} disabled={busy} onDraftChange={(pending) => {
          setHasDraft(pending)
          onDraftChange(pending)
        }} />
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
  dish,
  onUpdate,
  onDelete,
}: {
  dish: Dish
  onUpdate: (patch: Partial<{ name: string; unitPriceCents: number }>) => Promise<void>
  onDelete: () => Promise<void>
}) {
  const [name, setName] = useState(dish.name)
  const [priceDollars, setPriceDollars] = useState((dish.unitPriceCents / 100).toFixed(2))

  function commit() {
    const patch: Partial<{ name: string; unitPriceCents: number }> = {}
    const trimmedName = name.trim()
    if (trimmedName && trimmedName !== dish.name) patch.name = trimmedName
    const cents = Math.round(parseFloat(priceDollars || '0') * 100) || 0
    if (cents !== dish.unitPriceCents) patch.unitPriceCents = cents
    if (Object.keys(patch).length > 0) void onUpdate(patch)
  }

  return (
    <div className="flex items-center gap-2 p-3">
      <input
        value={name}
        onChange={(e) => setName(e.target.value)}
        onBlur={commit}
        placeholder="Item name"
        aria-label={`Name for ${dish.name}`}
        className="min-w-0 flex-1 border-none bg-transparent focus:outline-none"
      />
      <input
        value={priceDollars}
        onChange={(e) => setPriceDollars(e.target.value)}
        onBlur={commit}
        inputMode="decimal"
        aria-label={`Price for ${dish.name}`}
        placeholder="0.00"
        className="w-20 rounded border border-border bg-surface px-2 py-1 text-right font-receipt"
      />
      <button type="button" onClick={() => void onDelete()} aria-label={`Remove ${dish.name}`} className="text-foreground-subtle">
        <Trash2 size={16} />
      </button>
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
          <input ref={nameRef} autoFocus={initialDraft.focus} value={name} readOnly={submitting || disabled} maxLength={200}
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
      {hasDraft && <p className="text-xs text-foreground-muted">Not added to the subtotal until you press Add item or Enter.</p>}
      {error && <p role="alert" className="text-sm text-danger">{error}</p>}
    </form>
  )
}
