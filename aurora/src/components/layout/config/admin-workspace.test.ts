import type { TFunction } from 'i18next'
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { ROLE } from '@/lib/roles'
import { checkIsActive } from '../lib/url-utils'
import { adminWorkspace } from './admin-workspace'

const t = ((key: string) => key) as unknown as TFunction

test('platform navigation is scoped to administrators and top-ups require super admin', () => {
  assert.deepEqual(adminWorkspace(t, ROLE.GUEST), [])
  assert.deepEqual(adminWorkspace(t, ROLE.USER), [])
  const groups = adminWorkspace(t, ROLE.ADMIN)
  assert.deepEqual(
    groups.map((g) => g.id),
    ['customers', 'finance']
  )
  const topups = groups
    .flatMap((g) => g.items)
    .find((i) => checkIsActive('/reconciliation?section=topups', i))
  assert.equal(topups?.requiredRole, ROLE.SUPER_ADMIN)
})

test('only the selected business page is active even on shared paths and deep links', () => {
  const items = adminWorkspace(t, ROLE.SUPER_ADMIN).flatMap((g) => g.items)
  for (const [href, title] of Object.entries({
    '/users': 'User management',
    '/organizations/?orgId=37&section=direct': 'Enterprise customers',
    '/organizations?section=distributors': 'Distributor management',
    '/organizations?section=customer&orgId=5': 'Distributor management',
    '/organizations?section=approvals': 'Applications & approvals',
    '/reconciliation': 'Channel reconciliation',
    '/reconciliation?section=channels': 'Channel reconciliation',
    '/reconciliation?section=settlements': 'Distributor settlements',
    '/reconciliation?section=reports': 'Financial reports',
    '/reconciliation?section=topups': 'Top-up management',
  })) {
    assert.deepEqual(
      items
        .filter((item) => checkIsActive(href, item))
        .map((item) => item.title),
      [title],
      href
    )
  }
})

test('distributor and customer links share one parent and select distinct children', () => {
  const parent = adminWorkspace(t, ROLE.ADMIN)[0].items.find(
    (item) => item.title === 'Distributor management'
  )
  assert.ok(parent?.items)
  assert.deepEqual(
    parent.items.map((item) => item.title),
    ['All distributors', 'Distributor customers']
  )
  for (const [href, title] of Object.entries({
    '/organizations?section=distributors': 'All distributors',
    '/organizations/?orgId=5&section=customer': 'Distributor customers',
  })) {
    assert.equal(checkIsActive(href, parent), true)
    assert.deepEqual(
      parent.items
        .filter((item) => checkIsActive(href, item))
        .map((item) => item.title),
      [title]
    )
  }
  assert.equal(checkIsActive('/organizations', parent), false)
})
