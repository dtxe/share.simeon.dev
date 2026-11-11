import type { HTMLAttributes } from 'react'
import { twMerge } from 'tailwind-merge'

type BadgeTone = 'neutral' | 'attention' | 'positive' | 'inverse'

const tones: Record<BadgeTone, string> = {
  neutral: 'border-border bg-background text-foreground-muted',
  attention: 'border-warning/30 bg-warning-soft text-warning',
  positive: 'border-primary/25 bg-primary-soft text-primary',
  inverse: 'border-transparent bg-primary-foreground/15 text-primary-foreground',
}

// A status is readable text, not an implicit action. Put a separately labelled
// button or link next to it when the viewer can resolve the condition.
export function Badge({ tone = 'neutral', className, ...props }: HTMLAttributes<HTMLSpanElement> & { tone?: BadgeTone }) {
  return <span {...props} className={twMerge('inline-flex shrink-0 items-center gap-1 rounded-full border px-2 py-0.5 text-xs font-medium leading-5', tones[tone], className)} />
}
