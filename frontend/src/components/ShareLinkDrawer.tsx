import { useEffect, useState, type ReactNode } from 'react'
import { Drawer } from 'vaul'
import { Check, ChevronDown, Copy, Link2, Link2Off, Share2, X } from 'lucide-react'
import { Badge } from './ui/Badge'
import { Button } from './ui/Button'

export function ShareLinkDrawer({
  open, onOpenChange, shareUrl, shareLinkExists, shareLinkAvailable,
  rotateConfirm, onRotateConfirmChange, onRotate, rotating,
  title = 'Share this split', disclosure, warning, onRevoke, onCreate, onReview, error,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  shareUrl: string | null
  shareLinkExists: boolean
  shareLinkAvailable: boolean
  rotateConfirm: boolean
  onRotateConfirmChange: (confirm: boolean) => void
  onRotate: () => void
  rotating: boolean
  title?: string
  disclosure?: string
  warning?: ReactNode
  onRevoke?: () => void
  onCreate?: () => void
  onReview?: () => void
  error?: string
}) {
  const [copied, setCopied] = useState(false)
  const [feedback, setFeedback] = useState('')
  const [revokeConfirm, setRevokeConfirm] = useState(false)
  useEffect(() => {
    if (!open) return
    setCopied(false)
    setFeedback('')
    setRevokeConfirm(false)
    onRotateConfirmChange(false)
  }, [open, onRotateConfirmChange])

  async function copy() {
    if (!shareUrl) return
    try {
      await navigator.clipboard.writeText(shareUrl)
      setCopied(true)
      setFeedback('Link copied.')
    } catch { setFeedback('Could not copy. Select the link below and copy it manually.') }
  }
  async function send() {
    if (!shareUrl) return
    try {
      await navigator.share({ url: shareUrl, title, text: 'Here are the bill shares.' })
      setFeedback('Share sheet completed.')
    } catch (cause) {
      setFeedback(cause instanceof Error && cause.name === 'AbortError' ? 'Sharing cancelled.' : 'Could not open sharing. Use Copy link instead.')
    }
  }

  return <Drawer.Root open={open} onOpenChange={onOpenChange}>
    <Drawer.Portal>
      <Drawer.Overlay className="fixed inset-0 z-40 bg-overlay" />
      <Drawer.Content className="fixed inset-x-0 bottom-0 z-50 mx-auto max-h-[90dvh] max-w-md overflow-y-auto rounded-t-2xl bg-surface p-5 pb-8">
        <div className="mb-3 flex items-center justify-between gap-3">
          <Drawer.Title className="text-lg font-semibold">{title}</Drawer.Title>
          <Button variant="ghost" aria-label="Close sharing" onClick={() => onOpenChange(false)}><X size={18} aria-hidden="true" /></Button>
        </div>
        <Drawer.Description className="mb-4 text-sm text-foreground-muted">{disclosure ?? 'Anyone with this link can view the split. Editing access stays private.'}</Drawer.Description>
        {warning && <div className="mb-4 space-y-2 rounded-lg border border-warning/30 bg-warning-soft p-3 text-sm"><Badge tone="attention">Check before sharing</Badge>{warning}{onReview && <Button variant="secondary" onClick={onReview}>Review Tab first</Button>}</div>}
        {error && <p role="alert" className="mb-3 text-sm text-warning">{error}</p>}
        {feedback && <p role="status" className="mb-3 text-sm">{feedback}</p>}
        {shareUrl && shareLinkAvailable ? <div className="space-y-3">
          <Button className="w-full" disabled={rotating} onClick={() => void copy()}>{copied ? <Check size={17} aria-hidden="true" /> : <Copy size={17} aria-hidden="true" />}{copied ? 'Copied' : 'Copy link'}</Button>
          {typeof navigator.share === 'function' && <Button variant="secondary" className="w-full" disabled={rotating} onClick={() => void send()}><Share2 size={17} aria-hidden="true" />Send…</Button>}
          <label className="block text-xs text-foreground-muted">Share link<input aria-label="Share link" readOnly value={shareUrl} onFocus={event => event.target.select()} className="mt-1 min-h-11 w-full rounded-lg border border-border bg-background px-3 font-receipt text-xs text-foreground" /></label>
        </div> : <div className="space-y-3 text-sm">
          <p>{rotating ? 'Retrieving link…' : shareLinkExists ? 'A link exists, but it cannot be retrieved here.' : 'No link has been created yet.'}</p>
          {onCreate && <Button className="w-full" disabled={rotating} onClick={onCreate}><Link2 size={17} aria-hidden="true" />{rotating ? 'Preparing link…' : shareLinkExists ? 'Retrieve existing link' : 'Create link'}</Button>}
        </div>}
        {shareLinkExists && <details className="group mt-4 border-t border-border pt-2">
          <summary className="flex min-h-11 cursor-pointer list-none items-center justify-between text-sm text-foreground-muted [&::-webkit-details-marker]:hidden">Manage link access<ChevronDown size={16} className="transition-transform group-open:rotate-180" aria-hidden="true" /></summary>
          <div className="space-y-3 pt-2">
            {rotateConfirm ? <div className="space-y-3 rounded-lg border border-warning/30 bg-warning-soft p-3 text-sm">
              <p>Replace this link? The old link will stop working for everyone.</p>
              <div className="flex gap-2"><Button variant="secondary" disabled={rotating} onClick={() => onRotateConfirmChange(false)}>Cancel</Button><Button disabled={rotating} onClick={onRotate}>Replace link</Button></div>
            </div> : <Button variant="secondary" className="w-full" disabled={rotating} onClick={() => { setRevokeConfirm(false); onRotateConfirmChange(true) }}><Link2 size={16} aria-hidden="true" />Replace link</Button>}
            {onRevoke && (revokeConfirm ? <div className="space-y-3 rounded-lg border border-warning/30 bg-warning-soft p-3 text-sm">
              <p>Turn off this link? It will stop working. You can create a different link later.</p>
              <div className="flex gap-2"><Button variant="secondary" disabled={rotating} onClick={() => setRevokeConfirm(false)}>Cancel</Button><Button variant="destructive" disabled={rotating} onClick={() => { onRevoke(); setRevokeConfirm(false) }}>Turn off link</Button></div>
            </div> : <Button variant="destructive" className="w-full" disabled={rotating} onClick={() => { onRotateConfirmChange(false); setRevokeConfirm(true) }}><Link2Off size={16} aria-hidden="true" />Turn off link</Button>)}
          </div>
        </details>}
      </Drawer.Content>
    </Drawer.Portal>
  </Drawer.Root>
}
