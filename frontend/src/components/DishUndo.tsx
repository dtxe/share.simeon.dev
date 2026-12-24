import { useEffect, useState } from 'react'
import { Undo2 } from 'lucide-react'
import type { DishChange } from '../lib/api'
import { formatCents } from '../lib/split'
import { Button } from './ui/Button'

interface UndoProps {
  disabled: boolean
  onUndo: (item: DishChange) => void
}

function UndoRow({ item, disabled, onUndo, quick }: UndoProps & { item: DishChange; quick?: boolean }) {
  if ('editId' in item) {
    const { name, previousName, previousUnitPriceCents, unitPriceCents } = item
    const priceChange = previousUnitPriceCents == null ? null
      : `${formatCents(previousUnitPriceCents)} → ${formatCents(unitPriceCents)}`
    const nameChange = previousName == null ? name : `${previousName} → ${name}`
    return (
      <div className="flex items-center justify-between gap-2 py-1 text-sm">
        <div className="min-w-0">
          <p className={quick ? 'truncate' : 'break-words'}>{nameChange}</p>
          {priceChange && <p className="font-receipt text-xs text-foreground-muted">{priceChange}</p>}
        </div>
        <Button variant="ghost" className="shrink-0 gap-1 px-2" disabled={disabled}
          aria-label={`Undo edit to ${nameChange}${priceChange ? ', ' + priceChange : ''}`} onClick={() => onUndo(item)}>
          <Undo2 size={16} aria-hidden="true" />Undo
        </Button>
      </div>
    )
  }
  const cents = Math.sign(item.unitPriceCents) * Math.round(Math.abs(item.unitPriceCents) * item.quantity)
  const price = formatCents(cents)
  return (
    <div className="flex items-center gap-2 text-sm">
      <span className={quick ? 'min-w-0 flex-1 truncate' : 'min-w-0 flex-1 break-words'}>
        {quick && 'Removed '}{item.name}
      </span>
      <span className="font-receipt text-xs">{price}</span>
      <Button variant="ghost" className="shrink-0 gap-1 px-2" disabled={disabled}
        aria-label={`Undo removal of ${item.name}, ${price}`} onClick={() => onUndo(item)}>
        <Undo2 size={16} aria-hidden="true" />Undo
      </Button>
    </div>
  )
}

export function DishHistory({ items, kind, ...props }: UndoProps & { items: DishChange[]; kind: 'edits' | 'removals' }) {
  if (!items.length) return null
  return (
    <details className="text-sm">
      <summary className="cursor-pointer py-3 text-foreground-muted">
        {kind === 'edits' ? 'Recent edits' : 'Recently removed'} · {items.length}
      </summary>
      <p className="mb-1 text-xs text-foreground-muted">
        {kind === 'edits'
          ? 'Undo up to 5 edits for 5 minutes each. Undo repeated changes to the same field newest first.'
          : 'You can undo the last 5 removals for 5 minutes each.'}
      </p>
      <ul className="divide-y divide-border">
        {items.map(item => <li key={'editId' in item ? item.editId : item.deletionId}><UndoRow item={item} {...props} /></li>)}
      </ul>
    </details>
  )
}

export function UndoNotice({ item, onDismiss, ...props }: UndoProps & { item: DishChange; onDismiss: () => void }) {
  const [hovered, setHovered] = useState(false)
  const [focused, setFocused] = useState(false)
  useEffect(() => {
    if (hovered || focused || props.disabled) return
    const timer = window.setTimeout(onDismiss, 10_000)
    return () => window.clearTimeout(timer)
  }, [hovered, focused, props.disabled, onDismiss])
  return (
    <div className="rounded-lg border border-primary/25 bg-primary-soft pl-3 pr-1"
      onMouseEnter={() => setHovered(true)} onMouseLeave={() => setHovered(false)}
      onFocus={() => setFocused(true)} onBlur={() => setFocused(false)}>
      <UndoRow quick item={item} {...props} />
    </div>
  )
}
