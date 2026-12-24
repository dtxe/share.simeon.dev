import { useEffect, useRef, useState } from 'react'
import { flushSync } from 'react-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronLeft, Copy } from 'lucide-react'
import { Drawer } from 'vaul'
import { useActiveOwner } from '../hooks/useActiveOwner'
import { ApiError } from '../lib/api'
import { agentGuideURL } from '../lib/agent'
import { agentTokens, type AgentToken, type IssuedToken, type TokenSettings } from '../lib/agentTokens'
import { Button } from './ui/Button'
import { SegmentedControl } from './ui/SegmentedControl'

const field = 'block mt-1 min-h-11 w-full rounded-lg border border-border bg-background px-3 py-2 text-base text-foreground'
const date = (stamp: string) => new Date(stamp).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })

function CopyValue({ value, kind }: { value: string; kind: 'instructions' | 'token' }) {
  const [status, setStatus] = useState<'copied' | 'manual' | null>(null)
  const secret = kind === 'token'
  async function copy() {
    try {
      await navigator.clipboard.writeText(value)
      setStatus('copied')
    } catch {
      setStatus('manual')
    }
  }
  return <div>
    {(secret || status === 'manual') && (
      <textarea aria-label={secret ? 'Personal token' : 'Agent instructions'} readOnly autoComplete="off"
        rows={secret ? 3 : 5} spellCheck={false} value={value} onFocus={e => e.target.select()}
        className={field + ' mb-2 resize-none break-all font-receipt text-sm'} />
    )}
    <Button className="w-full" variant={secret ? 'primary' : 'secondary'} onClick={() => void copy()}>
      <Copy size={16} aria-hidden="true" />Copy {kind}
    </Button>
    <p role="status" className="mt-1 text-xs text-foreground-muted">
      {status === 'copied' && (secret ? 'Token copied.' : 'Instructions copied.')}
      {status === 'manual' && 'Could not copy. Select the text and copy it manually.'}
    </p>
  </div>
}

function GenerateToken({ onIssue, onFailure }: { onIssue: (issued: IssuedToken) => void; onFailure: () => void }) {
  const active = useActiveOwner()
  const [label, setLabel] = useState('')
  const [access, setAccess] = useState<TokenSettings['access']>('manage')
  const [allowDelete, setAllowDelete] = useState(false)
  const [lifetime, setLifetime] = useState<TokenSettings['lifetime']>('1h')
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const instructions = `Read ${agentGuideURL()} and use Share’s HTTP API. You need HTTPS access to GET the guide and POST JSON with bearer headers. Uploading photos also requires reading attachment bytes and sending binary POSTs. If you can make JSON requests but cannot read the photo, give me the one-time file picker link. Use secure input for my personal token, send it only to open_account, then verify access with list_bills. Never print or save my token.`

  async function generate() {
    if (pending || !label.trim()) return
    setPending(true)
    setError('')
    try {
      const result = await agentTokens.create({ label: label.trim(), lifetime, access, allowDelete })
      if (active()) onIssue(result)
    } catch (err) {
      if (!active()) return
      setPending(false)
      if (err instanceof ApiError && err.status === 429) {
        setError('Too many requests. Wait before generating another token. The account limit is 10 tokens per hour.')
        return
      }
      setError('Could not confirm creation. Check your tokens below before trying again.')
      onFailure()
    }
  }

  return <form onSubmit={e => { e.preventDefault(); void generate() }}>
    <fieldset disabled={pending} className="flex min-w-0 flex-col gap-3">
      <p className="text-foreground-muted">Your agent needs HTTPS access to <a className="underline" href={agentGuideURL()} target="_blank" rel="noreferrer">the Share guide</a> and API. For photos, it can upload the file directly or send you a one-time file picker link.</p>
      <CopyValue kind="instructions" value={instructions} />
      <label>Token label
        <input className={field} placeholder="Trip planning" required maxLength={64} value={label} onChange={e => setLabel(e.target.value)} />
      </label>
      <label>Access
        <select className={field} value={access} onChange={e => { setAccess(e.target.value as TokenSettings['access']); setAllowDelete(false) }}>
          <option value="manage">Manage receipts and Tabs</option>
          <option value="read">Read only</option>
        </select>
      </label>
      <p className="text-foreground-muted">Includes all existing and future bills, photos, notes and Tabs. {access === 'manage' && 'Edits to shared bills update their live views.'}</p>
      {access === 'manage' && <label className="flex min-h-11 items-center gap-2">
        <input type="checkbox" className="size-5 accent-primary" checked={allowDelete} onChange={e => setAllowDelete(e.target.checked)} />
        Allow deleting bills and Tabs
      </label>}
      <SegmentedControl aria-label="Token lifetime" value={lifetime === '1h' ? 'chat' : 'private'}
        options={[{ value: 'chat', label: 'Chat · 1 hour' }, { value: 'private', label: 'Private automation' }]}
        onChange={v => setLifetime(v === 'chat' ? '1h' : '30d')} />
      {lifetime !== '1h' && <>
        <SegmentedControl<TokenSettings['lifetime']> aria-label="Automation lifetime" value={lifetime} onChange={setLifetime}
          options={[{ value: '30d', label: '30 days' }, { value: '90d', label: '90 days' }, { value: '365d', label: '365 days' }]} />
        <p className="text-warning">Keep long-lived tokens in private configuration. Never paste them into chat.</p>
      </>}
      {error && <p role="alert" className="text-danger">{error}</p>}
      <Button type="submit" disabled={pending || !label.trim()}>{pending ? 'Generating…' : 'Generate token'}</Button>
    </fieldset>
  </form>
}

function TokenRow({ token, onRevoke }: { token: AgentToken; onRevoke: () => void }) {
  const active = useActiveOwner()
  const name = `${token.label} ending in ${token.lastFour}`
  const [confirming, setConfirming] = useState(false)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState(false)
  async function revoke() {
    setPending(true)
    setError(false)
    try {
      await agentTokens.revoke(token.id)
      if (!active()) return
      setPending(false)
      setConfirming(false)
      onRevoke()
    } catch {
      setError(true)
      setPending(false)
    }
  }
  return <li className="rounded-xl border border-border p-3">
    <div className="flex items-baseline justify-between gap-2">
      <strong className="break-all">{token.label} · …{token.lastFour}</strong>
      <span className="capitalize">{token.status}</span>
    </div>
    <p>{token.access === 'manage' ? 'Manage receipts and Tabs' : 'Read only'}{token.allowDelete && ', including deletion'}</p>
    <div className="mt-1 text-xs leading-5 text-foreground-muted">
      <p>Created {date(token.createdAt)}</p>
      <p>Expires {date(token.expiresAt)}</p>
      <p>Last used {token.lastUsedAt ? date(token.lastUsedAt) : 'never'}</p>
    </div>
    {token.status === 'active' && (confirming ? <div className="mt-2">
      <p>Revoke this token? Agents using it will lose access immediately.</p>
      {error && <p role="alert" className="text-danger">Could not confirm revocation. Please retry.</p>}
      <div className="mt-2 flex gap-2">
        <Button variant="secondary" disabled={pending} onClick={() => setConfirming(false)}>Cancel</Button>
        <Button variant="destructive" aria-label={`Confirm revoke ${name}`} disabled={pending} onClick={() => void revoke()}>Confirm revoke</Button>
      </div>
    </div> : <Button variant="destructive" aria-label={`Revoke ${name}`} className="mt-1" onClick={() => setConfirming(true)}>Revoke</Button>)}
  </li>
}

export function AgentAccess({ enabled, onBack }: { enabled: boolean; onBack: () => void }) {
  // Only GET metadata may enter the query cache. Keep the one-time response
  // local to this open subview, which unmounts on close or an identity change.
  const client = useQueryClient()
  const tokens = useQuery({ queryKey: ['agent-tokens'], queryFn: agentTokens.list })
  const [issued, setIssued] = useState<IssuedToken | null>(null)
  const [announcement, setAnnouncement] = useState('')
  const issuedHeading = useRef<HTMLHeadingElement>(null)
  useEffect(() => {
    if (issued) issuedHeading.current?.focus()
  }, [issued])
  useEffect(() => {
    // Remove the secret and unmount pending issuance before a bfcache snapshot.
    const hide = () => flushSync(onBack)
    window.addEventListener('pagehide', hide)
    return () => window.removeEventListener('pagehide', hide)
  }, [onBack])

  const refresh = () => { void tokens.refetch() }
  function revoked(token: AgentToken) {
    // A successful DELETE is authoritative even if the follow-up GET fails.
    client.setQueryData<AgentToken[]>(['agent-tokens'], list => list?.map(item =>
      item.id === token.id ? { ...item, status: 'revoked' } : item))
    setAnnouncement(`Revoked ${token.label} ending in ${token.lastFour}.`)
    refresh()
  }
  return <Drawer.Content className="fixed inset-x-0 bottom-0 mx-auto flex max-h-[90dvh] max-w-md flex-col rounded-t-2xl bg-surface px-5 text-sm">
    <div className="flex shrink-0 items-center gap-2 py-2">
      <Button variant="ghost" className="-ml-3 px-2" onClick={onBack} aria-label="Back to your account"><ChevronLeft aria-hidden="true" /></Button>
      <Drawer.Title className="text-lg font-semibold">Agent access</Drawer.Title>
    </div>
    <div key={issued ? "secret" : "settings"} className="min-h-0 overflow-y-auto pb-8">
      <Drawer.Description className="mb-4 text-foreground-muted">Tokens keep working after logout until they expire or you revoke them.</Drawer.Description>
      {issued ? <div className="space-y-3">
        <h3 ref={issuedHeading} tabIndex={-1} className="font-semibold">Copy your token now</h3>
        <p>Share shows this token only once. Anyone with it has the selected access until {date(issued.metadata.expiresAt)} or revocation.</p>
        <CopyValue kind="token" value={issued.token} />
        <p>{Date.parse(issued.metadata.expiresAt) - Date.parse(issued.metadata.createdAt) > 3600000
          ? 'Save it in private configuration. Keep it out of chat.'
          : 'Use your agent’s secure input. Chat history can retain tokens.'}</p>
        <p>If you lose it, revoke it and create a replacement.</p>
        <Button className="w-full" variant="secondary" onClick={() => setIssued(null)}>Done</Button>
      </div> : <>
        {enabled ? <GenerateToken onIssue={value => { setIssued(value); refresh() }} onFailure={refresh} />
          : <p>Agent access is disabled. You can still revoke existing tokens.</p>}
        <h3 className="mb-2 mt-5 font-semibold">Your tokens</h3>
        <p role="status" className="text-sm text-foreground-muted">{announcement}</p>
        {tokens.isPending && <p>Loading tokens…</p>}
        {tokens.isError && <p role="alert">Could not refresh tokens. <Button variant="ghost" onClick={refresh}>Retry</Button></p>}
        {tokens.data?.length === 0 && <p className="text-foreground-muted">No tokens yet.</p>}
        <ul className="space-y-2">{tokens.data?.map(token => <TokenRow key={token.id} token={token} onRevoke={() => revoked(token)} />)}</ul>
      </>}
    </div>
  </Drawer.Content>
}
