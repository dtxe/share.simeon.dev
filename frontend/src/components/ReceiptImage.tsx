import { useState } from 'react'

export function ReceiptImage({ src, size = 64, label = 'View receipt photo' }: { src: string; size?: number; label?: string }) {
  const [expanded, setExpanded] = useState(false)
  return (
    <>
      <button type="button" aria-label={label} onClick={() => setExpanded(true)} className="shrink-0 overflow-hidden rounded-lg">
        <img src={src} loading="lazy" alt="Receipt" style={{ width: size, height: size }} className="object-cover" />
      </button>
      {expanded && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-overlay-strong p-4"
          onClick={() => setExpanded(false)}
        >
          <img src={src} alt="Receipt" className="max-h-full max-w-full rounded-lg object-contain" />
        </div>
      )}
    </>
  )
}
