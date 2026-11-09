import { useRoute } from 'wouter'
import { TabSummary } from './tabs/TabSummary'
import { TabPeople } from './tabs/TabPeople'
import { PublicTab } from './tabs/PublicTab'

export function TabScreen() {
  const [, params] = useRoute('/tab/:id')
  return <TabSummary key={params!.id} id={params!.id} />
}
export function TabPeopleScreen() {
  const [, params] = useRoute('/tab/:id/people')
  return <TabPeople key={params!.id} id={params!.id} />
}
export function PublicTabScreen() {
  const [, params] = useRoute('/t/:token')
  return <PublicTab key={params!.token} token={params!.token} />
}
