import en from '@/i18n/locales/en.json'
import zhTW from '@/i18n/locales/zh-TW.json'
import zh from '@/i18n/locales/zh.json'
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { invitation } from '../lib/distributor-forms'

const nameKey = 'Secondary distributor organization name'
const nameHelpKey =
  'This new organization is created for the invitee when they join. It is not your organization name or their username.'
const priceHelpKey =
  'Set up the secondary distributor’s organization now. Price and enable each model after they join; no models are available until then.'

test('invitation form accepts email or existing user without a purchase rate', () => {
  const email = invitation.safeParse({
    user: '',
    email: 'new@example.org',
    name: 'Secondary',
  })
  assert.equal(email.success, true)
  const existing = invitation.safeParse({
    user: '123',
    email: '',
    name: 'Secondary',
  })
  assert.equal(existing.success, true)
  assert.equal(
    invitation.safeParse({ user: '', email: '', name: 'Secondary' }).success,
    false
  )
})

test('invitation describes a new secondary organization and later per-model activation', () => {
  assert.equal(en.translation[nameKey], nameKey)
  assert.match(zh.translation[nameKey], /二级分销商组织/)
  assert.match(zhTW.translation[nameKey], /二級分銷商組織/)
  assert.match(zh.translation[nameHelpKey], /受邀人.*创建.*不是.*一级组织/)
  assert.match(zhTW.translation[nameHelpKey], /受邀人.*建立.*不是.*一級組織/)
  for (const locale of [en, zh, zhTW]) {
    assert.ok(locale.translation[priceHelpKey])
  }
  assert.match(zh.translation[priceHelpKey], /未配置.*不可用/)
  assert.match(zhTW.translation[priceHelpKey], /未設定.*不可用/)
})
