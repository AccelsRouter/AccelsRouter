import assert from 'node:assert/strict'
import { test } from 'node:test'
import { matchesSource } from '../../lib/distributor-sources'
import { distributionPreviewRows } from './distribution-preview'
import {
  initialChannels,
  cheapestChannels,
  supplierCost,
  defaultChannels,
  applyModelRates,
  offerSources,
  selectedRouting,
  needsBoundChannel,
} from './reseller-model-routing'
import type { ResellerUpstreamOffer } from './types'

const live: ResellerUpstreamOffer = {
  channel_id: 1,
  channel_name: 'A',
  channel_type: 1,
  channel_status: 1,
  bound: true,
}
const removed = { ...live, channel_id: 2, exclusive: true, model_missing: true }
const disabled = { ...live, channel_id: 3, channel_status: 2, exclusive: true }

test('removed exclusive pin never switches to a different supplier implicitly', () => {
  assert.deepEqual(initialChannels([live, removed]), [])
  assert.deepEqual(initialChannels([live, disabled]), [3])
})

test('save drops removed and vanished routes and reports all uncovered selections', () => {
  const models = [
    { model_name: 'kept', upstreams: [removed, live] },
    { model_name: 'gone', upstreams: [] },
    { model_name: 'missing', upstreams: [removed, live] },
    { model_name: 'offline', upstreams: [disabled] },
    { model_name: 'unselected', upstreams: [live] },
  ]
  const channels = {
    kept: [2, 8, 1],
    gone: [8],
    missing: [2],
    offline: [3],
    unselected: [1],
  }
  const draft = selectedRouting(
    models,
    { kept: true, gone: true, missing: true, offline: true },
    channels
  )
  assert.deepEqual(draft.uncoveredModels, ['gone', 'missing', 'offline'])
  const cleaned = selectedRouting(models, { kept: true }, channels)
  assert.deepEqual(cleaned, {
    channelIds: [1],
    uncoveredModels: [],
    rules: [
      {
        model: 'kept',
        channel_id: 1,
        priority: 50,
        weight: 0,
        exclusive: true,
      },
    ],
  })
})

test('strict routing requires private coverage while fallback permits a server preview', () => {
  assert.equal(needsBoundChannel(false, ['chat'], 1, 1), true)
  assert.equal(needsBoundChannel(false, [], 1, 0), true)
  assert.equal(needsBoundChannel(false, [], 1, 1), false)
  assert.equal(needsBoundChannel(true, ['chat'], 1, 1), false)
  assert.equal(needsBoundChannel(true, ['chat'], 1, 0), false)
})

test('nature filter respects enabled channels, selected pins and unknown sources', () => {
  const offers = [
    { ...live, sources: ['official', 'official'] },
    { ...live, channel_id: 2, sources: ['cloud_resale'] },
    { ...live, channel_id: 3, channel_status: 2, sources: ['account_pool'] },
  ]
  const unbound = offers.map((o) => ({ ...o, bound: false }))
  assert.deepEqual(defaultChannels(unbound, 'cloud_resale'), [2])
  assert.deepEqual(defaultChannels(unbound, 'account_pool'), [])
  const sources = offerSources(offers)
  assert.deepEqual(sources, ['official', 'cloud_resale'])
  assert.ok(matchesSource('mixed', sources))
  assert.ok(matchesSource('official', sources))
  assert.equal(matchesSource('official', offerSources(offers, [2])), false)
  assert.ok(matchesSource('', offerSources([live])))
})
test('batch rate changes do not overwrite defaults, sibling prefixes or hidden overrides', () => {
  const rates = { '*': 0.8, chat: 0.85, '=chat-extra': 0.95 }
  assert.deepEqual(applyModelRates(rates, ['chat'], {}), {
    ...rates,
    '=chat': 0.8,
  })
  assert.deepEqual(applyModelRates(rates, ['Chat'], { Chat: 0.9 }), {
    ...rates,
    '=chat': 0.9,
  })
  assert.deepEqual(
    applyModelRates({ ...rates, '=chat': 0.9 }, ['chat'], {}),
    rates
  )
  assert.deepEqual(
    applyModelRates(
      {
        '*': 0.7,
        '=chat': 0.8,
        '=~source/official/chat': 0.9,
        '=~source/account_pool/chat': 0.75,
      },
      ['chat'],
      {
        chat: 0.8,
        '~source/official/chat': 0.85,
        '~source/account_pool/chat': 0,
      }
    ),
    { '*': 0.7, '=chat': 0.8, '=~source/official/chat': 0.85 }
  )
})

test('mixed selection stays visible and auto-pick respects both filters and pins outside the result', () => {
  const offers = [
    { ...live, bound: false, sources: ['official'], discount_pct: 90 },
    {
      ...live,
      bound: false,
      channel_id: 2,
      sources: ['account_pool'],
      discount_pct: 70,
    },
  ]
  const ids = defaultChannels(offers, 'mixed')
  assert.ok(matchesSource('mixed', offerSources(offers, ids)))
  const previous = { chat: ids, hidden: [5] }
  const selected = { chat: true, hidden: true }
  const visible = [{ model_name: 'chat', upstreams: offers }]
  assert.deepEqual(
    cheapestChannels(visible, selected, previous, 'mixed'),
    previous
  )
  assert.deepEqual(cheapestChannels(visible, selected, previous, 'official'), {
    chat: [1],
    hidden: [5],
  })
  assert.equal(supplierCost(offers, ids).base, 90)
})
test('markup covers expensive variants and flags incomplete supplier terms', () => {
  const offer = {
    ...live,
    terms: [
      { source: 'official', discount_pct: 90 },
      { source: 'account_pool', discount_pct: 70 },
    ],
  }
  assert.deepEqual(supplierCost([offer], [1]), {
    highest: 90,
    base: 90,
    missing: false,
  })
  assert.deepEqual(supplierCost([offer], [1], 'official'), {
    highest: 90,
    base: 90,
    missing: false,
  })
  assert.deepEqual(supplierCost([offer], [1], 'account_pool'), {
    highest: 70,
    base: 70,
    missing: false,
  })
  assert.deepEqual(supplierCost([offer, { ...live, channel_id: 2 }], [1, 2]), {
    highest: 90,
    base: 100,
    missing: true,
  })
})

test('distribution review prioritizes edits and only flags problems on selected models', () => {
  const data = {
    models: [
      'inactive',
      'unchanged',
      'unavailable',
      'removed',
      'new',
      'repriced',
    ],
    allowed: ['unchanged', 'new', 'repriced'],
    selected: ['unchanged', 'unavailable', 'new', 'repriced'],
    routed: ['unchanged', 'new', 'repriced'],
    below: ['inactive', 'unavailable'],
    added: ['new'],
    removed: ['removed'],
    repriced: ['repriced'],
    costs: { inactive: { min: null, max: null, missing: true } },
  }
  const rows = distributionPreviewRows(data, true)
  assert.deepEqual(
    rows.map((r) => r.name),
    ['new', 'removed', 'repriced', 'unavailable']
  )
  assert.ok(rows[3].blocked && rows[3].unavailable && rows[3].belowCost)
  const all = distributionPreviewRows(data, false)
  assert.deepEqual(
    all.map((r) => r.name),
    data.models
  )
  for (const row of all.filter((r) => !r.chosen)) {
    assert.equal(
      row.blocked ||
        row.unavailable ||
        row.belowCost ||
        row.missing ||
        row.lowRate,
      false
    )
  }
})
test('a catalog without selections has no exceptions and genuine cost warnings stay visible', () => {
  const data = {
    models: ['m'],
    allowed: ['m'],
    routed: ['m'],
    selected: null,
    below: null,
    added: null,
    removed: null,
    repriced: null,
  }
  assert.deepEqual(distributionPreviewRows(data, true), [])
  assert.deepEqual(
    distributionPreviewRows({ ...data, models: null }, false),
    []
  )
  const active = {
    ...data,
    selected: ['m'],
    rates: { m: 0.75 },
    costs: { m: { min: 70, max: 90, missing: true } },
  }
  const [row] = distributionPreviewRows(active, true)
  assert.ok(row.missing && row.lowRate)

  const mixed = {
    ...active,
    rates: { m: 1 },
    costs: {
      m: {
        min: 70,
        max: 90,
        missing: false,
        by_source: { official: 90, account_pool: 70 },
      },
    },
    source_prices: {
      m: {
        official: [1, 0.65] as [number, number],
        account_pool: [1, 0.75] as [number, number],
      },
    },
  }
  assert.ok(distributionPreviewRows(mixed, true)[0].lowRate)
  mixed.source_prices.m.official[1] = 0.9
  assert.deepEqual(distributionPreviewRows(mixed, true), [])
})

test('source edits preserve namespace and only affect selected models', () => {
  const key = '~source/official/openai/gpt-4o'
  const selected = ['openai/gpt-4o']
  const saved = applyModelRates({}, selected, { [key]: 0.8 })
  assert.deepEqual(saved, { ['=' + key]: 0.8 })
  assert.deepEqual(applyModelRates(saved, ['gpt-4o'], { [key]: 0 }), saved)
  assert.deepEqual(applyModelRates(saved, selected, { [key]: 0 }), {})
})
