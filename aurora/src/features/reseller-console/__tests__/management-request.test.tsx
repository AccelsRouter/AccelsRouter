import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createInstance } from 'i18next'
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import { I18nextProvider } from 'react-i18next'
import type { DistributorNetworkData } from '@/features/organization-console/api'
import { ManagementRequest } from '../management-request'

async function renderRequest(
  request: DistributorNetworkData['management_request']
) {
  const i18n = createInstance()
  await i18n.init({ lng: 'en', resources: { en: { translation: {} } } })
  return renderToStaticMarkup(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={new QueryClient()}>
        <ManagementRequest orgId={1} request={request} />
      </QueryClientProvider>
    </I18nextProvider>
  )
}

test('ungranted organizations can request management, but not invite', async () => {
  const html = await renderRequest(null)
  assert.match(html, />Request secondary distributor management</)
  assert.doesNotMatch(html, /Invite distributor/)
})

test('pending applicants see the review status and cannot submit a duplicate', async () => {
  const html = await renderRequest({ status: 'pending', review_note: '' })
  assert.match(html, /Pending platform review/)
  assert.match(html, />Refresh</)
  assert.doesNotMatch(html, /Request secondary distributor management/)
})

test('rejected applicants see the reviewer note and can reapply', async () => {
  const html = await renderRequest({
    status: 'rejected',
    review_note: 'Add your sales plan',
  })
  assert.match(html, /Add your sales plan/)
  assert.match(html, />Request secondary distributor management</)
})
