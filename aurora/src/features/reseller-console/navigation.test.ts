import type { TFunction } from 'i18next'
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { checkIsActive } from '@/components/layout/lib/url-utils'
import type { NavLink } from '@/components/layout/types'
import type { OrgSelf } from '@/features/organization-console/types'
import { distributorNavigation } from './navigation'

const t = ((key: string) => key) as unknown as TFunction
const self: OrgSelf = {
  id: 1,
  name: 'Shop',
  type: 'reseller',
  status: 'active',
  wallet_quota: 10,
  price_group: 'default',
  is_owner: true,
}
function links(org: OrgSelf, member = false) {
  return distributorNavigation(t, org, member)
    .flatMap((group) => group.items)
    .filter((item): item is NavLink => 'orgSearch' in item)
}
test('distributors share neutral titles and only authorized pages are offered', () => {
  const groups = distributorNavigation(t, self, false)
  assert.ok(
    groups
      .find((g) => g.id === 'account')
      ?.items.some((item) => item.url === '/wallet')
  )
  assert.ok(
    !groups
      .find((g) => g.id === 'finance')
      ?.items.some((item) => item.url === '/wallet')
  )
  const primary = links(self)
  const secondary = links({ ...self, parent_reseller_id: 7 })
  assert.ok(primary.some((i) => i.orgSearch?.tab === 'network'))
  assert.equal(
    secondary.some((i) => i.orgSearch?.tab === 'network'),
    false
  )
  for (const item of primary)
    assert.doesNotMatch(item.title, /tier|primary|secondary/i)
  for (const tab of [
    'wallet',
    'pricing',
    'customers',
    'earnings',
    'audit',
    'team',
    'records',
  ])
    assert.ok(secondary.some((i) => i.orgSearch?.tab === tab))
  assert.ok(!secondary.some((i) => i.orgSearch?.tab === 'settlements'))
  assert.ok(
    links({ ...self, parent_reseller_id: 7, can_view_earnings: true }).some(
      (i) => i.orgSearch?.tab === 'settlements'
    )
  )
})
test('read-only state keeps financial history and hides operational pages', () => {
  const suspended = links({ ...self, status: 'suspended' }).map(
    (i) => i.orgSearch?.tab
  )
  assert.deepEqual(suspended, [
    'wallet',
    'earnings',
    'ledger',
    'settlements',
    'audit',
  ])
  assert.ok(
    links({
      ...self,
      parent_paused: true,
      direct_wallet: true,
      parent_reseller_id: 7,
    }).some((i) => i.orgSearch?.tab === 'keys')
  )
})
test('one active link per organization view, including reordered parameters and old links', () => {
  const items = links(self, true)
  for (const [href, title] of [
    ['/organization?view=reseller', 'Customer management'],
    ['/organization/?tab=network&view=reseller', 'Distributor management'],
    ['/organization?view=org&tab=keys', 'My Organization'],
    ['/organization?view=reseller&tab=keys', 'API Keys'],
    ['/organization?tab=pricing&view=reseller', 'Models & pricing'],
  ]) {
    assert.deepEqual(
      items.filter((i) => checkIsActive(href, i)).map((i) => i.title),
      [title]
    )
  }
})
