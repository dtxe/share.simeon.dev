import type { TabDetail, TabGroup } from '../../lib/api'

export type EditingGroup = TabGroup & { origin: 'confirmed' | 'suggested' | 'pending' | 'separate' }

export function initialGroups(tab: TabDetail): EditingGroup[] {
  const groups: EditingGroup[] = tab.people.map(person => ({
    origin: 'confirmed',
    id: person.id,
    name: person.name,
    personIds: tab.billPeople.filter(source => source.tabPersonId === person.id).map(source => source.id),
  }))
  const used = new Set(groups.flatMap(group => group.personIds))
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
  return groups
}

export function movePerson(groups: EditingGroup[], personId: string, name: string, target: number | 'separate'): EditingGroup[] {
  const next = groups.map((group, index) => ({ ...group, origin: (group.origin === 'suggested' && (group.personIds.includes(personId) || target === index) ? 'pending' : group.origin) as EditingGroup['origin'], personIds: group.personIds.filter(id => id !== personId) }))
  if (target === 'separate') next.push({ origin: 'separate', name, personIds: [personId] })
  else next[target].personIds.push(personId)
  return next
}

export function rosterDisposition(snapshotRevision: string, liveRevision: string, touched: boolean, saving: boolean): 'current' | 'refresh' | 'warn' {
  if (snapshotRevision === liveRevision) return 'current'
  return touched || saving ? 'warn' : 'refresh'
}
