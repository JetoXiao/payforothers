import test from 'node:test'
import assert from 'node:assert/strict'
import { isAlipayChannel, resolveCheckoutChannel } from '../src/utils/paymentChannelSelection.ts'

const wechat = { id: 1, channel_type: 'wxpay', name: '微信支付' }
const alipay = { id: 2, channel_type: 'alipay', name: '支付宝' }
test('checkout defaults to Alipay regardless of channel order', () => {
  assert.equal(resolveCheckoutChannel([wechat, alipay], null, () => false), 2)
  assert.equal(resolveCheckoutChannel([{ ...alipay, id: '2' }], null, () => false), 2)
})
test('amount restrictions and removed channels prevent invalid default selection', () => {
  assert.equal(resolveCheckoutChannel([wechat, alipay], null, ch => ch.id === 2), 1)
  assert.equal(resolveCheckoutChannel([alipay], 2, () => true), null)
  assert.equal(resolveCheckoutChannel([], 2, () => false), null)
})
test('a valid user choice survives asynchronous channel refreshes', () => {
  assert.equal(resolveCheckoutChannel([wechat, alipay], 1, () => false), 1)
  assert.equal(resolveCheckoutChannel([alipay], 1, () => false), 2)
})
test('fallback only auto selects a single eligible channel and identifies Alipay precisely', () => {
  assert.equal(resolveCheckoutChannel([wechat, { id: 3, channel_type: 'qqpay' }], null, () => false), null)
  assert.equal(resolveCheckoutChannel([{ ...alipay, id: 0 }], null, () => false), null)
  assert.equal(isAlipayChannel({ provider_type: 'alipay' }), true)
  assert.equal(isAlipayChannel({ name: '支付宝' }), true)
  assert.equal(isAlipayChannel({ channel_type: 'wxpay', name: '支付宝代号' }), false)
})
