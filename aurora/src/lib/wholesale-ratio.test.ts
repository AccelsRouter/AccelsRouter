import assert from 'node:assert/strict'
import { test } from 'node:test'
import { ratioForModel, seriesFloor } from './wholesale-ratio'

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
test('individual quotes do not change related models or series pricing', () => {
  const rates = { '*': 0.7, chat: 0.8, '=chat': 0.65, '=chat-plus': 0.9 }
  assert.equal(ratioForModel('CHAT', rates), 0.65)
  assert.equal(ratioForModel('chat-v2', rates), 0.8)
  assert.equal(seriesFloor('chat', ['chat', 'chat-plus'], rates), 0.9)
})
