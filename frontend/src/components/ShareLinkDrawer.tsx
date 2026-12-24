import { useEffect, useState, type ReactNode } from 'react'
import { Drawer } from 'vaul'
import { Check, ChevronDown, Copy, Link2, Link2Off, Share2, X } from 'lucide-react'
import { agentGuideURL } from '../lib/agent'
import { Button } from './ui/Button'

export function ShareLinkDrawer({
  open, onOpenChange, shareUrl, shareLinkExists, shareLinkAvailable,
  rotateConfirm, onRotateConfirmChange, onRotate, rotating, revoking = false,
  title = 'Share this split', accessOptions, editing = false, agentEnabled = false, disclosure, onRevoke, onCreate, error,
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
  revoking?: boolean
  title?: string
  accessOptions?: ReactNode
  editing?: boolean
  agentEnabled?: boolean
  disclosure?: string
  onRevoke?: () => void
  onCreate?: () => void
  error?: string | null
}) {
  const busy = rotating || revoking
  const [manualPrompt, setManualPrompt] = useState(false)
  const agentPrompt = editing && agentEnabled && shareUrl
    ? `Read ${agentGuideURL()} and use Share’s HTTP API for this Tab. Keep the edit link private. Before adding photos, name the Tab and say who can see them once for the batch, then proceed.
Edit link ${shareUrl}
My instructions: `
    : ''
  const [copied, setCopied] = useState(false)
  const [feedback, setFeedback] = useState('')
  const [revokeConfirm, setRevokeConfirm] = useState(false)
  useEffect(() => {
    if (!open) return
    setManualPrompt(false)
    setCopied(false)
    setFeedback('')
    setRevokeConfirm(false)
    onRotateConfirmChange(false)
  }, [open, editing, shareUrl, onRotateConfirmChange])

  async function copy() {
    if (!shareUrl) return
    try {
      await navigator.clipboard.writeText(shareUrl)
      setCopied(true)
      setFeedback('Link copied.')
    } catch { setFeedback('Could not copy. Select the link below and copy it manually.') }
  }
  async function copyPrompt() {
    try {
      await navigator.clipboard.writeText(agentPrompt)
      setManualPrompt(false)
      setFeedback('Instructions and edit link copied. Paste into chat and add your request.')
    } catch {
      setManualPrompt(true)
      setFeedback('Select and copy the instructions below.')
    }
  }
  async function send() {
    if (!shareUrl) return
    try {
      await navigator.share({ url: shareUrl, title, text: editing ? 'Use this link to edit the Tab and add receipts.' : 'Here are the bill shares.' })
      setFeedback('Share sheet completed.')
    } catch (cause) {
      setFeedback(cause instanceof Error && cause.name === 'AbortError' ? 'Sharing cancelled.' : 'Could not open sharing. Use Copy link instead.')
    }
  }

  return <Drawer.Root open={open} onOpenChange={next => { if (!busy) onOpenChange(next) }}>
    <Drawer.Portal>
      <Drawer.Overlay className="fixed inset-0 z-40 bg-overlay" />
      <Drawer.Content className="fixed inset-x-0 bottom-0 z-50 mx-auto max-h-[90dvh] max-w-md overflow-y-auto rounded-t-2xl bg-surface p-5 pb-8">
        <div className="mb-3 flex items-center justify-between gap-3">
          <Drawer.Title className="text-lg font-semibold">{title}</Drawer.Title>
          <Button variant="ghost" disabled={busy} aria-label="Close sharing" onClick={() => onOpenChange(false)}><X size={18} aria-hidden="true" /></Button>
        </div>
        {accessOptions && <fieldset className="mb-3" disabled={busy}>{accessOptions}</fieldset>}
        <Drawer.Description className="mb-4 text-sm text-foreground-muted">{disclosure ?? "Anyone with this link can view everyone's names, amounts, item breakdowns, notes and any receipt photo. They cannot edit the bill."}</Drawer.Description>
        {error && <p role="alert" className="mb-3 text-sm text-warning">{error}</p>}
        {feedback && <p role="status" className="mb-3 text-sm">{feedback}</p>}
        {shareUrl && shareLinkAvailable ? <div className="space-y-3">
          <Button className="w-full" disabled={busy} onClick={() => void copy()}>{copied ? <Check size={17} aria-hidden="true" /> : <Copy size={17} aria-hidden="true" />}{copied ? 'Copied' : 'Copy link'}</Button>
          {agentPrompt && <>
            <Button variant="secondary" className="w-full" disabled={busy} onClick={() => void copyPrompt()}><Copy size={17} aria-hidden="true" />Copy for an agent</Button>
            <p className="text-xs text-foreground-muted">Copies the edit link and <a className="underline" href={agentGuideURL()} target="_blank" rel="noreferrer">instructions</a>. Your chat may keep the link. Turn it off under Manage link access.</p>
            {manualPrompt && <textarea className="w-full rounded-lg border border-border bg-background p-2 text-sm" rows={5} aria-label="Instructions and edit link" readOnly value={agentPrompt} onFocus={event => event.target.select()} />}
          </>}
          {typeof navigator.share === 'function' && <Button variant="secondary" className="w-full" disabled={busy} onClick={() => void send()}><Share2 size={17} aria-hidden="true" />Send…</Button>}
          <label className="block text-xs text-foreground-muted">{editing ? 'Guest edit link' : 'Share link'}<input aria-label={editing ? 'Guest edit link' : 'Share link'} readOnly value={shareUrl} onFocus={event => event.target.select()} className="mt-1 min-h-11 w-full rounded-lg border border-border bg-background px-3 font-receipt text-xs text-foreground" /></label>
        </div> : <div className="space-y-3 text-sm">
          <p>{rotating ? 'Retrieving link…' : shareLinkExists ? 'A link exists, but it cannot be retrieved here.' : 'No link has been created yet.'}</p>
          {onCreate && <Button className="w-full" disabled={busy} onClick={onCreate}><Link2 size={17} aria-hidden="true" />{rotating ? 'Preparing link…' : shareLinkExists ? 'Retrieve existing link' : editing ? 'Create edit link' : 'Create link'}</Button>}
        </div>}
        {shareLinkExists && <details key={String(editing)} className="group mt-4 border-t border-border pt-2">
          <summary className="flex min-h-11 cursor-pointer list-none items-center justify-between text-sm text-foreground-muted [&::-webkit-details-marker]:hidden">Manage link access<ChevronDown size={16} className="transition-transform group-open:rotate-180" aria-hidden="true" /></summary>
          <div className="space-y-3 pt-2">
            {rotateConfirm ? <div className="space-y-3 rounded-lg border border-warning/30 bg-warning-soft p-3 text-sm">
              <p>Replace this link? The old link will stop working for everyone.</p>
              <div className="flex gap-2"><Button variant="secondary" disabled={busy} onClick={() => onRotateConfirmChange(false)}>Cancel</Button><Button disabled={busy} onClick={onRotate}>Replace link</Button></div>
            </div> : <Button variant="secondary" className="w-full" disabled={busy} onClick={() => { setRevokeConfirm(false); onRotateConfirmChange(true) }}><Link2 size={16} aria-hidden="true" />Replace link</Button>}
            {onRevoke && (revokeConfirm ? <div className="space-y-3 rounded-lg border border-warning/30 bg-warning-soft p-3 text-sm">
              <p>Turn off this link? It will stop working. You can create a different link later.</p>
              <div className="flex gap-2"><Button variant="secondary" disabled={busy} onClick={() => setRevokeConfirm(false)}>Cancel</Button><Button variant="destructive" disabled={busy} onClick={() => { onRevoke(); setRevokeConfirm(false) }}>{revoking ? 'Turning off…' : 'Turn off link'}</Button></div>
            </div> : <Button variant="destructive" className="w-full" disabled={busy} onClick={() => { onRotateConfirmChange(false); setRevokeConfirm(true) }}><Link2Off size={16} aria-hidden="true" />Turn off link</Button>)}
          </div>
        </details>}
      </Drawer.Content>
    </Drawer.Portal>
  </Drawer.Root>
}
