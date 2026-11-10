import { useState } from 'react'
import { useLocation } from 'wouter'
import { useQuery } from '@tanstack/react-query'
import { Receipt } from 'lucide-react'
import { AppHeader } from '../components/AppHeader'
import { ProfileDrawer } from '../components/ProfileDrawer'
import { Button } from '../components/ui/Button'
import { useMe } from '../auth/useMe'
import { api, type SessionSummary } from '../lib/api'
import { formatCents } from '../lib/split'
import { formatDate } from '../lib/date'

export default function HistoryScreen() {
  const [, navigate] = useLocation()
  const { data: me } = useMe()
  const { data: bills } = useQuery({ queryKey: ['myBills'], queryFn: api.getMyBills })
  const [profileOpen, setProfileOpen] = useState(false)

  return (
    <div className="mx-auto flex max-w-md flex-col gap-4 px-4 pb-10">
      <AppHeader />
      <h1 className="text-lg font-semibold">Your bills</h1>

      {me && !me.hasEmail && (me.passkeysEnabled ? !me.hasPasskey : true) && (
        <button
          type="button"
          onClick={() => setProfileOpen(true)}
          className="rounded-lg border border-border bg-surface px-4 py-3 text-left text-sm"
        >
          {me.passkeysEnabled
            ? 'Add an email or passkey to keep your bills across devices.'
            : 'Add an email to keep your bills across devices.'}
        </button>
      )}

      {bills && bills.length === 0 && (
        <div className="flex flex-col items-center gap-3 py-12 text-center">
          <p className="text-sm text-foreground-muted">No bills yet.</p>
          <Button onClick={() => navigate('/')}>Start a bill</Button>
        </div>
      )}

      {bills && bills.length > 0 && (
        <ul className="flex flex-col gap-2">
          {bills.map((b) => (
            <BillRow key={b.id} bill={b} onOpen={() => navigate(`/bill/${b.id}/settle`)} />
          ))}
        </ul>
      )}

      <ProfileDrawer open={profileOpen} onOpenChange={setProfileOpen} />
    </div>
  )
}

function BillRow({ bill, onOpen }: { bill: SessionSummary; onOpen: () => void }) {
  const title = bill.title ?? bill.restaurantName ?? 'Untitled bill'
  return (
    <li>
      <button
        type="button"
        onClick={onOpen}
        className="flex w-full items-center justify-between rounded-lg border border-border bg-surface px-4 py-3 text-left"
      >
        <span className="flex items-center gap-2">
          {bill.hasReceipt && <Receipt size={16} className="text-foreground-muted" />}
          <span>
            <span className="block font-medium">{title}</span>
            <span className="block text-xs text-foreground-muted">{bill.billDate ? formatDate(bill.billDate, true) : `Updated ${formatDate(bill.updatedAt)}`}</span>
          </span>
        </span>
        <span className="shrink-0 text-right">
          <span className="block font-receipt text-sm font-medium">{formatCents(bill.totalPaidCents ?? bill.subtotalCents)}</span>
          <span className="block text-xs text-foreground-muted">{bill.totalPaidCents != null ? 'Total paid' : 'Subtotal'}</span>
        </span>
      </button>
    </li>
  )
}
