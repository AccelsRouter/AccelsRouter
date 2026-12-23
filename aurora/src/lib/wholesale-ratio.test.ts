import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  parseRatePercent,
  percentInput,
  applyWholesalePatch,
  ratioForModel,
  ratioForSource,
  seriesFloor,
  sourceRateKey,
} from './wholesale-ratio'

test('normalizes pricing keys and uses the most specific valid rate', () => {
  const map = {
    ' * ': 0.6,
    ' Claude ': 0.75,
    'claude-opus': 0.8,
    'CLAUDE-OPUS-4': 0.95,
  }
  assert.equal(ratioForModel(' Claude-opus-4 ', map), 0.95)
  assert.equal(ratioForModel('claude-opus-3', map), 0.8)
  assert.equal(ratioForModel('other', map), 0.6)
  assert.equal(ratioForModel('other', { '*': 0 }), 1)
})
test('series floor covers only the callable models', () => {
  const rates = { '*': 0.6, 'claude-opus-4': 0.95 }
  assert.equal(
    seriesFloor('Claude', ['claude-opus-4', 'claude-haiku'], rates),
    0.95
  )
  assert.equal(seriesFloor('Claude', ['claude-haiku'], rates), 0.6)
  assert.equal(seriesFloor('claude-opus-4', [], rates), 0.95)
})
test('source rates override only the matching upstream without changing the client model', () => {
  const rates = {
    '*': 0.7,
    '=chat': 0.8,
    ['=' + sourceRateKey('CHAT', 'official')]: 0.9,
    ['=' + sourceRateKey('chat', 'account_pool')]: 0.75,
  }
  assert.equal(ratioForSource('chat', 'official', rates), 0.9)
  assert.equal(ratioForSource('chat', 'account_pool', rates), 0.75)
  assert.equal(ratioForSource('chat', 'cloud_resale', rates), 0.8)
  assert.equal(ratioForModel('chat', rates), 0.8)
})

test('resetting a source uses the exact model rate from the complete draft', () => {
  const key = sourceRateKey('chat', 'official')
  const rates = { '*': 1, '=chat': 1.2, ['=' + key]: 0.7 }
  const reset = applyWholesalePatch(rates, { [key]: 0 })
  assert.equal(ratioForSource('chat', 'official', reset), 1.2)
  const changed = applyWholesalePatch(rates, { [key]: 0, chat: 115 })
  assert.equal(ratioForSource('chat', 'official', changed), 1.15)
  const cleared = applyWholesalePatch(rates, { chat: 0, [key]: 0 })
  assert.equal(ratioForSource('chat', 'official', cleared), 1)
  assert.equal(ratioForSource('chat', 'official', rates), 0.7)
})

test('individual quotes do not change related models or series pricing', () => {
  const rates = { '*': 0.7, chat: 0.8, '=chat': 0.65, '=chat-plus': 0.9 }
  assert.equal(ratioForModel('CHAT', rates), 0.65)
  assert.equal(ratioForModel('chat-v2', rates), 0.8)
  assert.equal(seriesFloor('chat', ['chat', 'chat-plus'], rates), 0.9)
})

test('rate forms accept whole percentages and round trip API ratios', () => {
  for (const pct of [1, 29, 85, 100, 120, 200]) {
    assert.equal(percentInput(pct / 100), String(pct))
    assert.equal(parseRatePercent(String(pct)), pct / 100)
  }
  assert.equal(percentInput(0.8125), '81.25')
  for (const value of ['', '0', '0.85', '85.5', '1e2', '-1', '201']) {
    assert.ok(Number.isNaN(parseRatePercent(value)))
  }
})
