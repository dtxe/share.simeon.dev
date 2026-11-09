import { ApiError } from '../../lib/api'

export const card = 'rounded-xl border border-border bg-surface p-4'
export const field = 'min-h-11 w-full rounded-lg border border-border bg-surface px-3 py-2'
export function errorText(error: unknown) {
  return error instanceof ApiError && error.status === 409
    ? 'This Tab or its bill roster changed. Reload and review your edits before saving.'
    : error instanceof Error ? error.message : 'Something went wrong.'
}
