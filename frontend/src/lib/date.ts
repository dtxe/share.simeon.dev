export function formatDate(value: string, calendarDate = false): string {
  // Receipt dates are calendar days, not UTC instants. Keep Nov 10 as Nov 10
  // even in a browser west of UTC; timestamps still use the viewer's timezone.
  const date = new Date(calendarDate ? `${value.slice(0, 10)}T12:00:00` : value)
  return date.toLocaleDateString(undefined, { month: 'short', day: 'numeric', year: 'numeric' })
}
