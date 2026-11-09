import { useRoute } from 'wouter'
import { TabSummary } from './tabs/TabSummary'
import { TabPeople } from './tabs/TabPeople'
import { PublicTab } from './tabs/PublicTab'

export function TabScreen() {
  const [, params] = useRoute('/tab/:id')
  return params ? <TabSummary key={params.id} id={params.id} /> : null
}
export function TabPeopleScreen() {
  const [, params] = useRoute('/tab/:id/people')
  return params ? <TabPeople key={params.id} id={params.id} /> : null
}
export function PublicTabScreen() {
  const [, params] = useRoute('/t/:token')
  return params ? <PublicTab key={params.token} token={params.token} /> : null
}
