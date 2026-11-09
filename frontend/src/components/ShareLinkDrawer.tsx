import { useState } from 'react'
import { Drawer } from 'vaul'
import { Check, Copy, RefreshCw } from 'lucide-react'

export function ShareLinkDrawer({
  open,
  onOpenChange,
  shareUrl,
  shareLinkExists,
  shareLinkAvailable,
  rotateConfirm,
  onRotateConfirmChange,
  onRotate,
  rotating,
  title = 'Share this split',
  disclosure,
  onRevoke,
  onCreate,
  error,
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
  onRevoke?: () => void
  onCreate?: () => void
  error?: string
}) {
  const [copied, setCopied] = useState(false)
  const [feedback, setFeedback] = useState('')
  const [revokeConfirm, setRevokeConfirm] = useState(false)
  async function copy() {
    if (!shareUrl) return
    try {
      await navigator.clipboard.writeText(shareUrl)
      setCopied(true)
      setFeedback('Link copied.')
      setTimeout(() => setCopied(false), 1500)
    } catch { setFeedback('Could not copy. Select the link and copy it manually.') }
  }
  const confirmation = rotateConfirm && (
    <div className="mt-4 rounded-lg border border-warning bg-warning-soft p-3 text-sm text-warning">
      <p>This invalidates <strong>all previously shared URLs</strong>. Continue?</p>
      <div className="mt-3 flex gap-2">
        <button type="button" className="flex-1 rounded-lg border border-border px-3 py-2" onClick={() => onRotateConfirmChange(false)}>
          Cancel
        </button>
        <button type="button" className="flex-1 rounded-lg bg-warning px-3 py-2 font-medium text-white" disabled={rotating} onClick={onRotate}>
          Generate new link
        </button>
      </div>
    </div>
  )

  return (
    <Drawer.Root open={open} onOpenChange={onOpenChange}>
      <Drawer.Portal>
        <Drawer.Overlay className="fixed inset-0 bg-overlay" />
        <Drawer.Content className="fixed inset-x-0 bottom-0 rounded-t-2xl bg-surface p-6 pb-8">
          <Drawer.Title className="mb-4 text-base font-semibold">{title}</Drawer.Title>
          {disclosure && <p className="mb-4 text-sm text-foreground-muted">{disclosure}</p>}
          {error && <p role="alert" className="mb-3 text-warning">{error}</p>}
          {feedback && <p role="status" className="mb-3 text-sm">{feedback}</p>}
          {shareUrl && shareLinkAvailable ? (
            <>
              <div className="flex items-center gap-2 rounded-lg border border-border bg-surface px-4 py-3">
                <span className="min-w-0 flex-1 truncate font-receipt text-sm">{shareUrl}</span>
                <button type="button" onClick={copy} aria-label="Copy link" className="flex min-h-11 min-w-11 items-center justify-center">
                  {copied ? <Check size={18} className="text-primary" /> : <Copy size={18} />}
                </button>
              </div>
              {typeof navigator.share === 'function' && (
                <button type="button" onClick={() => { void navigator.share({ url: shareUrl }).then(() => setFeedback('Shared.')).catch(() => setFeedback('Share cancelled or unavailable.')) }} className="mt-4 w-full rounded-lg bg-primary py-3 font-medium text-primary-foreground">
                  Share…
                </button>
              )}
              {confirmation || (
                <button type="button" className="mt-4 flex min-h-11 items-center gap-1 text-sm text-foreground-muted" disabled={rotating} onClick={() => onRotateConfirmChange(true)}>
                  <RefreshCw size={13} /> Revoke and regenerate link
                </button>
              )}
            </>
          ) : shareLinkExists ? (
            <>
              <p className="text-sm text-foreground-muted">{error ? 'Could not retrieve the existing link.' : rotating ? 'Retrieving link…' : 'A share link exists, but it cannot be displayed.'}</p>
              {error && onCreate && <button type="button" className="min-h-11 text-primary" disabled={rotating} onClick={onCreate}>Retry retrieval</button>}
              {confirmation || <button type="button" className="min-h-11 text-primary" disabled={rotating} onClick={() => onRotateConfirmChange(true)}>Generate a new link</button>}
            </>
          ) : (
            <div><p className="text-sm text-foreground-muted">{rotating ? 'Generating link…' : 'No active link.'}</p>{onCreate && !rotating && <button className="min-h-11 text-primary" onClick={onCreate}>Try creating a link</button>}</div>
          )}
          {shareLinkExists && onRevoke && (revokeConfirm ? <div className="mt-3 rounded-lg border border-warning p-3"><p>Revoke this link? All existing viewers will lose access.</p><div className="flex gap-2"><button type="button" className="min-h-11" onClick={() => setRevokeConfirm(false)}>Cancel</button><button type="button" className="min-h-11" disabled={rotating} onClick={() => { onRevoke(); setRevokeConfirm(false) }}>Confirm revoke</button></div></div> : <button type="button" className="min-h-11 text-sm text-warning" disabled={rotating} onClick={() => setRevokeConfirm(true)}>Revoke link</button>)}
        </Drawer.Content>
      </Drawer.Portal>
    </Drawer.Root>
  )
}
