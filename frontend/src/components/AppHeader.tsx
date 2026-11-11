import { useState } from 'react'
import { Link } from 'wouter'
import { ReceiptText, User } from 'lucide-react'
import { ProfileDrawer } from './ProfileDrawer'

export function AppHeader() {
  const [profileOpen, setProfileOpen] = useState(false)
  return (
    <header className="flex items-center justify-between py-3">
      <Link href="/" className="text-lg font-semibold">
        Share
      </Link>
      <div className="flex items-center gap-1">
        <Link
          href="/history"
          aria-label="Bills and Tabs"
          className="flex min-h-11 items-center justify-center gap-2 rounded-lg px-3 text-sm hover:bg-surface-hover"
        >
          <ReceiptText size={18} aria-hidden="true" /><span>Bills &amp; Tabs</span>
        </Link>
        <button
          type="button"
          aria-label="Profile"
          onClick={() => setProfileOpen(true)}
          className="flex min-h-11 min-w-11 items-center justify-center rounded-full hover:bg-surface-hover"
        >
          <User size={20} />
        </button>
      </div>
      <ProfileDrawer open={profileOpen} onOpenChange={setProfileOpen} />
    </header>
  )
}
