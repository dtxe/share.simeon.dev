export function AllocationExplanation({ publicView = false }: { publicView?: boolean }) {
  return <div className="text-xs leading-relaxed text-foreground-muted">
    <p>Tax, fees, tip and discounts follow each person's item share.</p>
    <details>
      <summary className="min-h-11 cursor-pointer py-3 text-sm text-primary">How is this calculated?</summary>
      <p>The allocated amounts are rounded together, so equal shares can differ by a cent.</p>
      <p className="mt-2">These are cost allocations, not payment confirmations. {publicView
        ? 'Ask the bill owner about payment details.'
        : 'Add payment instructions in Notes if needed.'}</p>
    </details>
  </div>
}
