import { useEffect, useState } from 'react'
import { useLocation } from 'wouter'
import { useQueryClient } from '@tanstack/react-query'
import { api, ApiError } from '../lib/api'
import { captureEmailLinkToken, forgetEmailLinkToken } from '../auth/emailLinkToken'
import { Button } from '../components/ui/Button'

export default function EmailLink() {
  const [token, setToken] = useState(() => captureEmailLinkToken(window.location, window.history))
  const [email, setEmail] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [switchRequired, setSwitchRequired] = useState(false)
  const [expired, setExpired] = useState(false)
  const [sent, setSent] = useState(false)
  const qc = useQueryClient()
  const [, navigate] = useLocation()

  useEffect(() => {
    const capture = () => setToken(captureEmailLinkToken(window.location, window.history))
    // Native fragment/back navigation and wouter's history events can replace
    // an expired link while this screen stays mounted.
    const events = ['hashchange', 'popstate', 'pushState', 'replaceState']
    events.forEach((event) => window.addEventListener(event, capture))
    return () => events.forEach((event) => window.removeEventListener(event, capture))
  }, [])

  useEffect(() => {
    setError('')
    setSwitchRequired(false)
    setExpired(false)
    setSent(false)
  }, [token])

  async function signIn(confirmSwitch = false) {
    setBusy(true)
    setError('')
    try {
      const result = await api.verifyEmailLink(token, confirmSwitch)
      forgetEmailLinkToken()
      await qc.cancelQueries()
      // Account switching must not briefly display the previous account's bills.
      qc.clear()
      await qc.invalidateQueries()
      navigate(result.billId ? `/bill/${encodeURIComponent(result.billId)}` : '/history')
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        setSwitchRequired(true)
      } else {
        setError(err instanceof Error ? err.message : 'Could not sign in. Please try again.')
        if (err instanceof ApiError && err.status === 400) setExpired(true)
      }
    } finally {
      setBusy(false)
    }
  }

  async function requestLink(replaceExpired: boolean) {
    setBusy(true)
    setError('')
    try {
      await api.requestEmailLink(replaceExpired ? { priorToken: token } : { email })
      setSent(true)
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Could not request a link. Please try again.')
    } finally {
      setBusy(false)
    }
  }

  return (
    <main className="mx-auto flex max-w-md flex-col gap-4 px-6 py-12">
      <h1 className="text-xl font-semibold">Sign in to Share</h1>
      <p className="text-sm text-foreground-muted">
        This signs you into your whole account, including your bill history. Opening this page does not sign you in until you choose to continue.
      </p>
      {token && !expired && !switchRequired && (
        <Button disabled={busy} onClick={() => void signIn()}>Sign in and edit your split</Button>
      )}
      {switchRequired && !expired && (
        <div className="flex flex-col gap-3 rounded-md border border-border p-4">
          <p className="text-sm">You are signed into a different account. Switch to the account in this email? Your current account and its bills will stay separate.</p>
          <Button disabled={busy} onClick={() => void signIn(true)}>Switch account and sign in</Button>
          <Button variant="secondary" disabled={busy} onClick={() => { forgetEmailLinkToken(); navigate('/history') }}>Keep current account</Button>
        </div>
      )}
      {expired && (
        <>
          <p className="text-sm">This link has expired or was already used. Request a replacement at the original email address to keep access to your split.</p>
          <Button disabled={busy || sent} onClick={() => void requestLink(true)}>Email a replacement link</Button>
        </>
      )}
      {(!token || expired) && (
        <form className="flex flex-col gap-3" onSubmit={(event) => { event.preventDefault(); void requestLink(false) }}>
          <label className="text-sm" htmlFor="sign-in-email">Or sign in with your email address</label>
          <input id="sign-in-email" type="email" autoComplete="email" required maxLength={254} value={email} onChange={(event) => setEmail(event.target.value)} className="rounded-md border border-border bg-surface px-3 py-2" />
          <Button disabled={busy}>Email a sign-in link</Button>
          <p className="text-xs text-foreground-muted">A new sign-in email opens your account history; it does not claim a split from another account. You can also use an email code from Your account.</p>
        </form>
      )}
      {sent && <p role="status" className="text-sm">If a link can be sent, check your inbox. Please wait a minute before requesting another.</p>}
      {error && <p role="alert" className="text-sm text-danger">{error}</p>}
      <a href="/" className="text-sm underline">Back to Share</a>
    </main>
  )
}
