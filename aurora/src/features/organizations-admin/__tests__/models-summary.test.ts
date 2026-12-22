import { createElement } from 'react'
import { createInstance } from 'i18next'
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import { I18nextProvider } from 'react-i18next'
import { ResellerModelsSummaryCell } from '../models-summary'
import type { Organization } from '../types'

const model = 'dreamina-seedance-2-5-260628'

async function summaryMarkup(org: Organization): Promise<string> {
  const i18n = createInstance()
  await i18n.init({
    lng: 'en',
    resources: {
      en: { translation: { '{{count}} models': '{{count}} models' } },
    },
  })
  return renderToStaticMarkup(
    createElement(
      I18nextProvider,
      { i18n },
      createElement(ResellerModelsSummaryCell, {
        org,
        onOpenDetail: () => {},
      })
    )
  )
}

function reseller(
  ratios: Record<string, number>,
  allowed: string[] = []
): Organization {
  return {
    id: 6,
    name: 'wanaha',
    type: 'reseller',
    status: 'active',
    wallet_quota: 0,
    price_group: 'default',
    wholesale_ratios: ratios,
    allowed_models: JSON.stringify(allowed),
    owner_user_id: 1,
    remark: '',
    created_time: 0,
    updated_time: 0,
  }
}

test('a model with base and source-specific prices appears as one model in the list', async () => {
  const markup = await summaryMarkup(
    reseller({
      ['=' + model]: 0.8,
      ['=~source/official/' + model]: 0.9,
    })
  )

  assert.match(markup, />1 models</)
  assert.doesNotMatch(markup, />2 models</)
  assert.match(markup, /0\.80–0\.90/)
})

test('a quoted child with no prices is not described as inherited and unrestricted', async () => {
  const org = reseller({ '*': 1 })
  org.parent_reseller_id = 1
  org.model_scope = 'quoted'
  const markup = await summaryMarkup(org)
  assert.match(markup, /Priced individually by primary distributor/)
  assert.doesNotMatch(markup, />Inherited</)
})
test('distinct model prices still count as distinct models', async () => {
  const markup = await summaryMarkup(
    reseller(
      {
        ['=' + model]: 0.8,
        ['=~source/official/' + model]: 0.9,
        '=gpt-4o': 0.75,
      },
      [model, 'gpt-4o']
    )
  )

  assert.match(markup, />2 models</)
})
