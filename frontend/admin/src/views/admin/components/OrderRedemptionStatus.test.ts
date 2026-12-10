import { afterEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick, reactive, type App } from 'vue'
import OrderRedemptionStatus from './OrderRedemptionStatus.vue'
import { adminAPI } from '@/api/admin'

vi.mock('@/api/admin', () => ({ adminAPI: { getOrderRedemption: vi.fn() } }))
vi.mock('@/components/ui/button', () => ({ Button: { template: '<button><slot /></button>' } }))
const flush = async () => { await Promise.resolve(); await Promise.resolve(); await nextTick() }
let app: App | undefined
let root: HTMLDivElement
const mount = () => {
  const props = reactive({ orderId: 42 })
  root = document.createElement('div')
  document.body.append(root)
  app = createApp({ render: () => h(OrderRedemptionStatus, { orderId: props.orderId }) })
  app.mount(root)
  return props
}
afterEach(() => { app?.unmount(); root?.remove(); vi.resetAllMocks() })
describe('order redemption status', () => {
  it('queries on demand and distinguishes used, unused and upstream failures', async () => {
    vi.mocked(adminAPI.getOrderRedemption).mockResolvedValue({ data: { data: { orders: [
      { order_id: 43, order_no: 'CHILD-43', supported: true, cards: [
        { index: 1, card_hint: '****ABCD', status: 'used', used_at: '2026-12-10T07:58:04Z' },
        { index: 2, card_hint: '****EFGH', status: 'unused' },
      ] },
      { order_id: 44, order_no: 'CHILD-44', supported: false, reason: 'query_failed', cards: [] },
    ] } } } as any)
    mount()
    expect(adminAPI.getOrderRedemption).not.toHaveBeenCalled()
    root.querySelector('button')!.click()
    await flush()
    expect(adminAPI.getOrderRedemption).toHaveBeenCalledWith(42)
    expect(root.textContent).toContain('卡密 1 · ****ABCD')
    expect(root.textContent).toContain('已使用')
    expect(root.textContent).toContain('未使用')
    expect(root.textContent).toContain('使用时间')
    expect(root.textContent).toContain('上游查询失败或超时')
  })
  it('does not show another orders delayed result after switching', async () => {
    let resolve!: (value: any) => void
    vi.mocked(adminAPI.getOrderRedemption).mockImplementation(() => new Promise(r => { resolve = r }))
    const props = mount()
    root.querySelector('button')!.click()
    props.orderId = 99
    await nextTick()
    resolve({ data: { data: { orders: [{ order_id: 43, order_no: 'WRONG-ORDER', supported: true, cards: [] }] } } })
    await flush()
    expect(root.textContent).not.toContain('WRONG-ORDER')
    expect(root.textContent).toContain('查询卡密兑换情况')
  })
  it('shows a retryable error instead of claiming unused when request fails', async () => {
    vi.mocked(adminAPI.getOrderRedemption).mockRejectedValue(new Error('查询失败，请重试'))
    mount()
    root.querySelector('button')!.click()
    await flush()
    expect(root.querySelector('[role="alert"]')?.textContent).toContain('查询失败，请重试')
    expect(root.textContent).not.toContain('未使用')
  })
})
