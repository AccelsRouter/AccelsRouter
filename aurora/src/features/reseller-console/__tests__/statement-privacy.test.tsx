import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18n from 'i18next'
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import { I18nextProvider } from 'react-i18next'
import { fmtTime } from '@/features/organization-console/shared'
import { day } from '@/features/reconciliation/settlement-fields'
import { CustomerPayments } from '../customer-payments'

test('statement dates follow language changes and fall back for an invalid locale', async () => {
  const timestamp = 1735689600
  const date = new Date(timestamp * 1000)
  const previous = i18n.language
  if (!i18n.isInitialized)
    await i18n.init({ lng: 'en', fallbackLng: false, resources: {} })
  try {
    for (const [code, locale] of [
      ['zhCN', 'zh-CN'],
      ['zhTW', 'zh-TW'],
      ['en', 'en'],
      ['fr', 'fr'],
      ['ru', 'ru'],
      ['ja', 'ja'],
      ['vi', 'vi'],
      ['bad_locale', undefined],
    ] as const) {
      await i18n.changeLanguage(code)
      assert.equal(day(timestamp), date.toLocaleDateString(locale))
      assert.equal(fmtTime(timestamp), date.toLocaleString(locale))
    }
  } finally {
    await i18n.changeLanguage(previous ?? 'en')
  }
})

test('customer payments do not display a cached statement belonging to a different user or organization', async () => {
  const local = i18n.createInstance()
  await local.init({ lng: 'en', resources: { en: { translation: {} } } })
  const client = new QueryClient()
  const statement = {
    items: [
      {
        customer_name: 'Private customer',
        trade_no: 'Trade-1',
        quota: 10,
        created_time: 1735689600,
      },
    ],
    total: 1,
    page_size: 20,
    page: 1,
  }
  client.setQueryData(
    ['reseller-customer-payments', 1, 10, 'reseller', 1],
    statement
  )
  client.setQueryData(['reseller-customer-payments', 1], statement)
  const render = (userId: number, orgId: number) =>
    renderToStaticMarkup(
      <I18nextProvider i18n={local}>
        <QueryClientProvider client={client}>
          <CustomerPayments userId={userId} orgId={orgId} />
        </QueryClientProvider>
      </I18nextProvider>
    )
  assert.match(render(1, 10), /Private customer/)
  assert.doesNotMatch(render(1, 11), /Private customer/)
  assert.doesNotMatch(render(2, 10), /Private customer/)
  client.clear()
})
