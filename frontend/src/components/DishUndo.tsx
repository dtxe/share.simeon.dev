import { useEffect, useState } from 'react'
import { Undo2 } from 'lucide-react'
import type { RemovedDish } from '../lib/api'
import { formatCents } from '../lib/split'
import { Button } from './ui/Button'

interface UndoProps {
  disabled: boolean
  onRestore: (item: RemovedDish) => void
}

function UndoRow({ item, disabled, onRestore, quick }: UndoProps & { item: RemovedDish; quick?: boolean }) {
  const cents = Math.sign(item.unitPriceCents) * Math.round(Math.abs(item.unitPriceCents) * item.quantity)
  const price = formatCents(cents)
  return (
    <div className="flex items-center gap-2 text-sm">
      <span className={quick ? 'min-w-0 flex-1 truncate' : 'min-w-0 flex-1 break-words'}>
        {quick && 'Removed '}{item.name}
      </span>
      <span className="font-receipt text-xs">{price}</span>
      <Button variant="ghost" className="shrink-0 gap-1 px-2" disabled={disabled}
        aria-label={`Undo removal of ${item.name}, ${price}`} onClick={() => onRestore(item)}>
        <Undo2 size={16} aria-hidden="true" />Undo
      </Button>
    </div>
  )
}

export function RecentlyRemoved({ items, ...props }: UndoProps & { items: RemovedDish[] }) {
  if (!items.length) return null
  return (
    <details className="text-sm">
      <summary className="cursor-pointer py-3 text-foreground-muted">Recently removed · {items.length}</summary>
      <p className="mb-1 text-xs text-foreground-muted">You can undo the last 5 removals for 5 minutes each.</p>
      <ul className="divide-y divide-border">
        {items.map(item => <li key={item.deletionId}><UndoRow item={item} {...props} /></li>)}
      </ul>
    </details>
  )
}

export function UndoNotice({ item, onDismiss, ...props }: UndoProps & { item: RemovedDish; onDismiss: () => void }) {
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
