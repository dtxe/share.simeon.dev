let generation = 0

export function identityGeneration() { return generation }
export function advanceIdentity() { generation++ }

export function isOwnerActive(startGeneration: number, mounted: boolean) {
  return mounted && startGeneration === generation
}
