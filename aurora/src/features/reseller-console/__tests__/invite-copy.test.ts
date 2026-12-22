import { createElement } from 'react'
import en from '@/i18n/locales/en.json'
import zhTW from '@/i18n/locales/zh-TW.json'
import zh from '@/i18n/locales/zh.json'
import { createInstance } from 'i18next'
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import { I18nextProvider } from 'react-i18next'
import { InvitePriceComparison } from '../network-dialogs'

const nameKey = 'Secondary distributor organization name'
const nameHelpKey =
  'This new organization is created for the invitee when they join. It is not your organization name or their username.'
const rateKey = 'Secondary distributor default purchase rate (%)'
const rateHelpKey =
  'Based on each model’s list price: 100% is full price, 80% is 80% of list price. This is what the secondary distributor pays you, not the price they charge customers. Models below your cost are unavailable.'

test('invitation identifies whose organization name is entered', () => {
  assert.equal(en.translation[nameKey], nameKey)
  assert.match(zh.translation[nameKey], /二级分销商组织/)
  assert.match(zhTW.translation[nameKey], /二級分銷商組織/)
  assert.match(zh.translation[nameHelpKey], /受邀人.*创建.*不是.*一级组织/)
  assert.match(zhTW.translation[nameHelpKey], /受邀人.*建立.*不是.*一級組織/)
})

test('invitation explains the purchase rate without claiming to set customer prices', () => {
  assert.equal(en.translation[rateKey], rateKey)
  assert.match(zh.translation[rateKey], /二级分销商.*进价/)
  assert.match(zhTW.translation[rateKey], /二級分銷商.*進價/)
  for (const locale of [zh, zhTW]) {
    const explanation = locale.translation[rateHelpKey]
    assert.match(explanation, /100%/)
    assert.match(explanation, /80%/)
    assert.match(explanation, /客户|客戶/)
  }
})

test('invitation compares active source cost 80–90% with a separate 100% secondary quote', async () => {
  const i18n = createInstance()
  await i18n.init({
    lng: 'en',
    resources: { en: { translation: en.translation } },
  })
  const markup = renderToStaticMarkup(
    createElement(
      I18nextProvider,
      { i18n },
      createElement(InvitePriceComparison, {
        costRanges: { chat: { min: 0.8, max: 0.9 } },
        quote: 100,
      })
    )
  )
  assert.match(markup, /Your purchase cost.*80%–90%/s)
  assert.match(markup, /Secondary distributor’s default purchase rate.*100%/s)
})

test('invitation does not invent a cost range when no active models are available', async () => {
  const i18n = createInstance()
  await i18n.init({
    lng: 'en',
    resources: { en: { translation: en.translation } },
  })
  const markup = renderToStaticMarkup(
    createElement(
      I18nextProvider,
      { i18n },
      createElement(InvitePriceComparison, { costRanges: {}, quote: 80 })
    )
  )
  assert.match(markup, /Your purchase cost.*—/s)
  assert.match(markup, /Secondary distributor’s default purchase rate.*80%/s)
})
