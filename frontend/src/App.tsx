import { GuestTab } from './screens/tabs/GuestTab'
import { Redirect, Route, Switch } from 'wouter'
import BillWorkspace from './screens/BillWorkspace'
import SettleScreen from './screens/Settle'
import HistoryScreen from './screens/History'
import SharedView from './screens/SharedView'
import { lazy, Suspense } from 'react'
import EmailLink from './screens/EmailLink'
import { TabScreen, TabPeopleScreen, PublicTabScreen } from './screens/Tab'

const ReceiptUpload = lazy(() => import('./screens/ReceiptUpload'))

export default function App() {
  return (
    <Switch>
      <Route path="/">{() => <BillWorkspace key="new" />}</Route>
      <Route path="/bill/:id">{(p) => <BillWorkspace key={p.id} />}</Route>
      <Route path="/bill/:id/settle" component={SettleScreen} />
      <Route path="/tab/:tabId/new">{p => <BillWorkspace key={p.tabId} newTabId={p.tabId} />}</Route>
      <Route path="/tab/:id/people" component={TabPeopleScreen} />
      <Route path="/tab/:id" component={TabScreen} />
      <Route path="/t/:token" component={PublicTabScreen} />
      <Route path="/edit/:token" nest>{p => <GuestTab key={p.token} token={p.token} />}</Route>
      <Route path="/history" component={HistoryScreen} />
      <Route path="/receipt-upload"><Suspense fallback={<p role="status">Opening upload…</p>}><ReceiptUpload /></Suspense></Route>
      <Route path="/email-link" component={EmailLink} />
      <Route path="/s/:token" component={SharedView} />

      <Route path="/bill/:id/people">{(p) => <Redirect to={`/bill/${p.id}`} />}</Route>
      <Route path="/bill/:id/items">{(p) => <Redirect to={`/bill/${p.id}`} />}</Route>
      <Route path="/bill/:id/assign">{(p) => <Redirect to={`/bill/${p.id}`} />}</Route>
      <Route path="/bill/:id/results">{(p) => <Redirect to={`/bill/${p.id}/settle`} />}</Route>

      <Route>
        <div className="p-6 text-center text-sm text-foreground-muted">Page not found.</div>
      </Route>
    </Switch>
  )
}
