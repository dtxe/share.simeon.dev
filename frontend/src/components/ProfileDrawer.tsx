import { useEffect, useRef, useState } from 'react'
import { useLocation } from 'wouter'
import { Drawer } from 'vaul'
import { useQueryClient } from '@tanstack/react-query'
import { useMe, useInvalidateMe } from '../auth/useMe'
import { useAuthActions } from '../auth/useAuthActions'
import { api } from '../lib/api'
import { AgentAccess } from './AgentAccess'
import { Button } from './ui/Button'
import { useThemePreference, type ThemePreference } from '../lib/theme'
import { SegmentedControl } from './ui/SegmentedControl'

export function ProfileDrawer({
  open,
  onOpenChange,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { data: me } = useMe()
  const invalidateMe = useInvalidateMe()
  const qc = useQueryClient()
  const [, navigate] = useLocation()
  const auth = useAuthActions()
  const theme = useThemePreference()
  const [agentAccess, setAgentAccess] = useState(false)
  const linked = me?.hasEmail || me?.hasPasskey
  const [confirmLogout, setConfirmLogout] = useState(false)
  const [loggingOut, setLoggingOut] = useState(false)
  const [logoutError, setLogoutError] = useState<string | null>(null)
  const logoutPending = useRef(false)
  const hasRecovery = !!(me?.hasEmail || (me?.hasPasskey && me?.passkeysEnabled))

  // vaul's Drawer.Root doesn't remount on close/reopen — only the portal's
  // visibility toggles — so stage/email/code state must be reset explicitly
  // whenever the drawer opens, or it shows stale data from the last visit.
  useEffect(() => {
    if (!open) setAgentAccess(false)
    if (open) {
      auth.reset()
      setConfirmLogout(false)
      setLogoutError(null)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open])

  async function logout() {
    if (logoutPending.current) return
    logoutPending.current = true
    setLoggingOut(true)
    setLogoutError(null)
    try {
      await api.logout()
      await qc.cancelQueries()
      qc.clear()
      await invalidateMe()
      onOpenChange(false)
      navigate('/')
    } catch {
      setLogoutError('Could not confirm logout. Check your connection and try again.')
    } finally {
      logoutPending.current = false
      setLoggingOut(false)
    }
  }

  return (
    <Drawer.Root open={open} onOpenChange={onOpenChange}>
      <Drawer.Portal>
        <Drawer.Overlay className="fixed inset-0 bg-overlay" />
        {open && agentAccess && linked ? (
          <AgentAccess enabled={!!me.agentEnabled} onBack={() => setAgentAccess(false)} />
        ) : (
        <Drawer.Content className="fixed inset-x-0 bottom-0 max-h-[90dvh] overflow-y-auto rounded-t-2xl bg-surface p-6 pb-8">
          <Drawer.Title className="mb-2 text-base font-semibold">Your account</Drawer.Title>
          <Drawer.Description className="mb-4 flex flex-col gap-1 text-sm">
            <span>Email — {me?.email ?? 'not linked'}</span>
            {me?.passkeysEnabled && <span>Passkey — {me.hasPasskey ? 'added' : 'none'}</span>}
            {!hasRecovery && auth.stage === 'idle' && !confirmLogout && (
              <span className="text-foreground-muted">{me?.passkeysEnabled ? 'An email or passkey lets' : 'An email lets'} you recover your bills on another device.</span>
            )}
          </Drawer.Description>

          <div className="mb-5">
            <h3 className="mb-2 text-sm font-medium">Appearance</h3>
            <SegmentedControl<ThemePreference>
              aria-label="Appearance"
              value={theme.preference}
              onChange={theme.setPreference}
              options={[
                { value: 'system', label: 'System' },
                { value: 'light', label: 'Light' },
                { value: 'dark', label: 'Dark' },
              ]}
            />
          </div>

          {auth.stage === 'idle' && (
            <div className="flex flex-col gap-2">
              <Button variant="secondary" onClick={() => auth.setStage('email')}>
                Add email with a code
              </Button>
              {me?.emailLinksEnabled && (
                <Button variant="secondary" onClick={() => { onOpenChange(false); navigate('/email-link') }}>
                  Sign in with an email link
                </Button>
              )}
              {auth.passkeysSupported && (
                <>
                  <Button variant="secondary" disabled={auth.busy !== null} onClick={() => void auth.runPasskey('register')}>
                    Add passkey
                  </Button>
                  <Button variant="secondary" disabled={auth.busy !== null} onClick={() => void auth.runPasskey('login')}>
                    Use passkey
                  </Button>
                </>
              )}
              {linked && (
                <Button variant="secondary" disabled={loggingOut || !!auth.busy} onClick={() => setAgentAccess(true)}>
                  Agent access
                </Button>
              )}
              {confirmLogout ? (
                <div role="alert" className="rounded-lg border border-warning bg-warning-soft p-3 text-sm text-warning">
                  <p>{me?.hasPasskey
                    ? 'Passkey sign-in is currently disabled. Add an email before logging out so you can recover your bills while it is unavailable.'
                    : 'No email or passkey is linked. Logging out may permanently lose access to your saved bills. It does not delete the bills.'}</p>
                  <div className="mt-3 flex flex-col gap-2">
                    <Button onClick={() => { setConfirmLogout(false); auth.setStage('email') }}>Add email first</Button>
                    <Button variant="secondary" disabled={loggingOut} onClick={() => setConfirmLogout(false)}>Cancel</Button>
                    <Button variant="destructive" disabled={loggingOut} onClick={() => void logout()}>{loggingOut ? 'Logging out…' : 'Log out anyway'}</Button>
                  </div>
                </div>
              ) : <Button variant="destructive" disabled={!me || loggingOut} onClick={() => hasRecovery ? void logout() : setConfirmLogout(true)}>
                {loggingOut ? 'Logging out…' : 'Log out'}
              </Button>}
            </div>
          )}

          {auth.stage === 'email' && (
            <form onSubmit={(event) => { event.preventDefault(); void auth.requestCode() }} className="flex flex-col gap-2">
              <p className="text-sm text-foreground-muted">We'll email a verification code to link your bills for recovery and cross-device access.</p>
              <label htmlFor="recovery-email" className="text-sm">Email address</label>
              <input id="recovery-email" type="email" inputMode="email" autoComplete="email" required
                placeholder="you@example.com" value={auth.email} onChange={(e) => auth.setEmail(e.target.value)}
                className="min-h-11 min-w-0 rounded-md border border-border bg-surface px-3 py-2" />
              <Button type="submit" disabled={auth.busy !== null}>Send code</Button>
              <Button variant="secondary" disabled={auth.busy !== null} onClick={auth.reset}>Cancel</Button>
            </form>
          )}

          {auth.stage === 'code' && (
            <form onSubmit={(event) => { event.preventDefault(); void auth.verifyCode() }} className="flex flex-col gap-2">
              <label htmlFor="recovery-code" className="text-sm">Verification code sent to {auth.email}</label>
              <input id="recovery-code" type="text" inputMode="numeric" autoComplete="one-time-code" required
                placeholder="6-digit code" value={auth.code} onChange={(e) => auth.setCode(e.target.value)}
                className="min-h-11 min-w-0 rounded-md border border-border bg-surface px-3 py-2" />
              <Button type="submit" disabled={auth.busy !== null}>Verify</Button>
              <Button variant="secondary" disabled={auth.busy !== null} onClick={auth.reset}>Cancel</Button>
            </form>
          )}

          {auth.busy && auth.passkeysSupported && (
            <p className="mt-3 text-sm text-foreground-muted">
              Working on {auth.busy === 'register' ? 'creating' : 'using'} your passkey…
            </p>
          )}
          {auth.error && <p role="alert" className="mt-3 text-sm text-danger">{auth.error}</p>}
          {logoutError && <p role="alert" className="mt-3 text-sm text-danger">{logoutError}</p>}
        </Drawer.Content>
        )}
      </Drawer.Portal>
    </Drawer.Root>
  )
}
