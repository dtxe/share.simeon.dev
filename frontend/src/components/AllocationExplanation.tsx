export function AllocationExplanation() {
  return <details className="text-xs leading-relaxed text-foreground-muted">
    <summary className="min-h-11 cursor-pointer py-3 text-sm text-primary">How is this calculated?</summary>
    <p>Tax, fees, tip and discounts follow each person's item share.</p>
    <p>Rounding can make equal shares differ by a cent.</p>
  </details>
}
