/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { modelQuote } from './model-quote'

test('opening and withdrawing compare against the original rate, clearing is not a withdrawal', () => {
  const name = 'vendor/chat'
  const current = { '*': 1, '=vendor/chat': 0.85 }
  const quote = (value: string | null) =>
    modelQuote(name, [], { '*': 0.8 }, current, true, true, { [name]: value })
  assert.equal(quote('').invalid, true)
  assert.equal(quote('79').below, true)
  assert.equal(quote('80').margin, 0)
  assert.equal(quote('85').dirty, false)
  assert.ok(Math.abs(quote('100').margin - 20) < 1e-8)
  assert.equal(quote(null).enabled, false)
  assert.equal(quote(null).approvals, 1)
  assert.equal(quote(null).patch[name], 0)
  assert.equal(
    modelQuote(name, [], {}, current, true, false, { [name]: '' }).enabled,
    true
  )
  const unopened = modelQuote(name, [], {}, {}, false, true, {})
  assert.equal(unopened.enabled, false)
  assert.equal(unopened.dirty, false)
  const first = modelQuote(name, [], {}, {}, false, true, { [name]: '105' })
  assert.equal(first.approvals, 1)
  assert.equal(first.patch[name], 105)
})
test('shared prices cover all unpriced sources and preserve overrides', () => {
  const costs = { '*': 0.7, '=~source/official/chat': 0.95 }
  const sources = ['official', 'cloud_resale']
  const shared = modelQuote('chat', sources, costs, {}, false, true, {
    chat: '80',
  })
  assert.equal(shared.floor, 95)
  assert.equal(shared.below, true)
  const rates = { '=chat': 0.85, '=~source/official/chat': 1 }
  const custom = modelQuote('chat', sources, costs, rates, true, true, {
    chat: '80',
  })
  assert.equal(custom.floor, 70)
  assert.equal(custom.below, false)
  assert.equal(Math.round(custom.margin), 5)
  assert.deepEqual({ ...custom.patch }, { chat: 80 })
  assert.equal(
    modelQuote('chat', sources, costs, rates, true, true, {
      '~source/official/chat': '',
    }).below,
    true
  )
})

test('saving another model never rounds or withdraws untouched historical prices', () => {
  const row = modelQuote(
    'chat',
    ['official'],
    {},
    { '=chat': 0.854, '=~source/official/chat': 0.857 },
    true,
    true,
    { other: '80' }
  )
  assert.equal(row.dirty, false)
  assert.equal(row.next, 0.854)
  assert.equal(row.parts[0].price, 0.857)
})

test('a source reset waits for the new base rate', () => {
  const row = modelQuote(
    'vendor/chat',
    ['official'],
    {},
    { '=vendor/chat': 0.6, '=~source/official/vendor/chat': 0.9 },
    true,
    true,
    { 'vendor/chat': '85', '~source/official/vendor/chat': '' }
  )
  assert.equal(row.approvals, 2)
  assert.equal(row.immediate, 0)
})
