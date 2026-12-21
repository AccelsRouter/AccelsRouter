import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  initialChannels,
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
