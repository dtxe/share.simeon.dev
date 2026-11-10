// Parse decimal dollars without accepting partial input ("6oops") or silently
// treating an empty/invalid field as a free item. Negative receipt adjustments
// are supported by the API; total paid must separately be nonnegative.
export function parseMoney(value: string): number | null {
  const trimmed = value.trim()
  if (!/^-?(?:\d+(?:\.\d{0,2})?|\.\d{1,2})$/.test(trimmed)) return null
  const cents = Math.round(Number(trimmed) * 100)
  return Number.isSafeInteger(cents) ? cents : null
}
