import type { TabDetail, TabGroup } from '../../lib/api'

export type EditingGroup = TabGroup & { origin: 'confirmed' | 'suggested' | 'pending' | 'separate' }

export function initialGroups(tab: Pick<TabDetail, 'people' | 'billPeople' | 'suggestedPeople'>): EditingGroup[] {
  const confirmed: EditingGroup[] = tab.people.map(person => ({
    origin: 'confirmed',
    id: person.id,
    name: person.name,
    personIds: tab.billPeople.filter(source => source.tabPersonId === person.id).map(source => source.id),
  }))
  const used = new Set(confirmed.flatMap(group => group.personIds))
  const groups: EditingGroup[] = []
  for (const suggestion of tab.suggestedPeople) {
    const personIds = suggestion.personIds.filter(id => !used.has(id))
    if (personIds.length) {
      groups.push({ origin: 'suggested', name: suggestion.name, personIds })
      personIds.forEach(id => used.add(id))
    }
  }
  for (const person of tab.billPeople) {
    if (!used.has(person.id)) groups.push({ origin: 'pending', name: person.name, personIds: [person.id] })
  }
  return [...groups, ...confirmed]
}

export function movePerson(groups: EditingGroup[], personId: string, name: string, target: number | 'separate'): EditingGroup[] {
  const next = groups.map((group, index) => ({ ...group, origin: (group.origin === 'suggested' && (group.personIds.includes(personId) || target === index) ? 'pending' : group.origin) as EditingGroup['origin'], personIds: group.personIds.filter(id => id !== personId) }))
  if (target === 'separate') {
    const source = groups.findIndex(group => group.personIds.includes(personId))
    next.splice(source + 1, 0, { origin: 'separate', name, personIds: [personId] })
  }
  else next[target].personIds.push(personId)
  return next
}

export function rosterDisposition(snapshotRevision: string, liveRevision: string, touched: boolean, saving: boolean): 'current' | 'refresh' | 'warn' {
  if (snapshotRevision === liveRevision) return 'current'
  return touched || saving ? 'warn' : 'refresh'
}

export function sameNameConfirmedGroups(groups: EditingGroup[], name: string): number[] {
  const key = (value: string) => value.normalize('NFC').trim().replace(/\s+/gu, ' ').toLowerCase()
  const normalized = key(name)
  return groups.flatMap((group, index) => group.origin === 'confirmed' && key(group.name) === normalized ? [index] : [])
}
