import { useEffect, useState } from 'react'
import { Drawer } from 'vaul'
import { Check, Copy, RefreshCw } from 'lucide-react'
import { Button } from './ui/Button'

export function ShareLinkDrawer({
  open, onOpenChange, shareUrl, shareLinkExists, shareLinkAvailable,
  rotateConfirm, onRotateConfirmChange, onRotate, rotating, onRevoke, revoking, error,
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
  onRevoke: () => void
  revoking: boolean
  error: string | null
}) {
  const [copied, setCopied] = useState(false)
  const [actionError, setActionError] = useState<string | null>(null)
  useEffect(() => { if (open) { setCopied(false); setActionError(null) } }, [open])

  async function copy() {
    if (!shareUrl) return
    try {
      await navigator.clipboard.writeText(shareUrl)
      setActionError(null)
      setCopied(true)
    } catch { setActionError('Could not copy the link. Try using Share instead.') }
  }
  async function nativeShare() {
    if (!shareUrl) return
    try { await navigator.share({ url: shareUrl }) } catch (err) {
      if (!(err instanceof DOMException && err.name === 'AbortError')) setActionError('Could not share the link. Try copying it instead.')
    }
  }

  return (
    <Drawer.Root open={open} onOpenChange={onOpenChange}>
      <Drawer.Portal>
        <Drawer.Overlay className="fixed inset-0 bg-overlay" />
        <Drawer.Content className="fixed inset-x-0 bottom-0 rounded-t-2xl bg-surface p-6 pb-8">
          <Drawer.Title className="mb-2 text-base font-semibold">Share this split</Drawer.Title>
          <Drawer.Description className="mb-4 text-sm text-foreground-muted">
            Anyone with this link can view everyone's names, amounts, item breakdowns, notes and any receipt photo. They cannot edit the bill.
          </Drawer.Description>
          {shareUrl && shareLinkAvailable ? (
            <>
              <div className="flex items-center gap-2 rounded-lg border border-border bg-surface px-3 py-2">
                <span className="min-w-0 flex-1 truncate font-receipt text-sm">{shareUrl}</span>
                <button type="button" onClick={() => void copy()} aria-label={copied ? 'Link copied' : 'Copy link'} className="flex h-11 w-11 shrink-0 items-center justify-center">
                  {copied ? <Check size={18} className="text-primary" /> : <Copy size={18} />}
                </button>
              </div>
              {typeof navigator.share === 'function' && (
                <Button onClick={() => void nativeShare()} className="mt-3 w-full">Share…</Button>
              )}
            </>
          ) : shareLinkExists ? (
            <p className="text-sm text-foreground-muted">An older link exists but cannot be displayed. Generating a new link invalidates the old one.</p>
          ) : <p className="text-sm text-foreground-muted">Generating link…</p>}

          {shareLinkExists && (rotateConfirm ? (
            <div className="mt-4 rounded-lg border border-warning bg-warning-soft p-3 text-sm text-warning">
              <p>This invalidates <strong>all previously shared URLs</strong>. Continue?</p>
              <div className="mt-3 flex gap-2">
                <Button variant="secondary" disabled={rotating} onClick={() => onRotateConfirmChange(false)}>Cancel</Button>
                <Button disabled={rotating} onClick={onRotate}>{rotating ? 'Generating…' : 'Generate new link'}</Button>
              </div>
            </div>
          ) : (
            <div className="mt-4 flex flex-col gap-2">
              <Button variant="secondary" disabled={revoking} onClick={() => onRotateConfirmChange(true)}><RefreshCw size={16} /> Revoke and regenerate link</Button>
              <Button variant="destructive" disabled={revoking || rotating} onClick={onRevoke}>{revoking ? 'Revoking…' : 'Revoke link without replacing'}</Button>
              <p className="text-xs text-foreground-muted">Revoking stops all existing URLs from working. Your bill stays saved.</p>
            </div>
          ))}
          {(error || actionError) && <p role="alert" className="mt-3 text-sm text-danger">{error || actionError}</p>}
        </Drawer.Content>
      </Drawer.Portal>
    </Drawer.Root>
  )
}
