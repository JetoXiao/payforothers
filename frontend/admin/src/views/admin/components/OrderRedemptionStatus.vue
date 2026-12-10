<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'
import { adminAPI } from '@/api/admin'
import { Button } from '@/components/ui/button'
import { formatDate } from '@/utils/format'

const props = defineProps<{ orderId: number }>()
interface CardStatus {
  index: number
  card_hint: string
  status: string
  plan_label: string
  used_at: string
  expires_at: string
}
interface RedemptionOrder {
  order_id: number
  order_no: string
  supported: boolean
  reason?: string
  checked_at?: string
  cards: CardStatus[]
}
const loading = ref(false)
const error = ref('')
const orders = ref<RedemptionOrder[] | null>(null)
let revision = 0
onBeforeUnmount(() => { revision++ })
watch(() => props.orderId, () => {
  revision++
  loading.value = false
  error.value = ''
  orders.value = null
})
const labels: Record<string, string> = {
  unused: '未使用', used: '已使用', disabled: '已禁用', expired: '已过期', unknown: '状态未知',
}
const reasons: Record<string, string> = {
  no_procurement: '此订单没有可查询的上游采购记录。',
  not_delivered: '卡密尚未交付，暂不能查询兑换状态。',
  unsupported: '该商品渠道暂未提供卡密兑换查询接口。',
  query_failed: '上游查询失败或超时，请稍后重试。',
}
const query = async () => {
  if (loading.value) return
  const current = ++revision
  const orderId = props.orderId
  loading.value = true
  error.value = ''
  orders.value = null
  try {
    const result = await adminAPI.getOrderRedemption(orderId)
    if (current !== revision) return
    orders.value = result.data.data.orders
  } catch (err: any) {
    if (current === revision) error.value = err?.message || '兑换状态查询失败，请稍后重试。'
  } finally {
    if (current === revision) loading.value = false
  }
}
</script>

<template>
  <section class="rounded-xl border border-border bg-muted/20 p-4">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h3 class="text-sm font-semibold text-foreground">卡密兑换情况</h3>
        <p class="mt-1 text-xs text-muted-foreground">按订单及子订单查询上游卡密使用状态，此查询不会触发兑换。已交付不代表已兑换，已使用也不代表订阅当前仍有效。</p>
      </div>
      <Button variant="outline" size="sm" :disabled="loading" @click="query">
        {{ loading ? '正在查询…' : orders ? '刷新兑换状态' : '查询卡密兑换情况' }}
      </Button>
    </div>
    <p v-if="loading" role="status" class="mt-3 text-xs text-muted-foreground">正在向上游核对，请稍候…</p>
    <p v-if="error" role="alert" class="mt-3 text-sm text-destructive">{{ error }}</p>
    <div v-for="order in orders" :key="order.order_id" class="mt-4 border-t border-border pt-3">
      <div class="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
        <span class="font-mono">{{ order.order_no }}</span>
        <span v-if="order.checked_at">核对时间：{{ formatDate(order.checked_at) }}（30 秒内复用结果）</span>
      </div>
      <p v-if="!order.supported" class="mt-2 text-xs" :class="order.reason === 'query_failed' ? 'text-destructive' : 'text-muted-foreground'">
        {{ reasons[order.reason || 'unsupported'] || '暂未获得兑换状态，请稍后重试。' }}
      </p>
      <div v-else class="mt-2 space-y-2">
        <div v-for="card in order.cards" :key="card.index" class="flex flex-wrap items-center gap-x-4 gap-y-2 rounded-lg border border-border bg-background p-3 text-xs">
          <span class="font-mono">卡密 {{ card.index }} · {{ card.card_hint }}</span>
          <span v-if="card.plan_label">{{ card.plan_label }}</span>
          <span class="font-semibold" :class="card.status === 'used' ? 'text-emerald-600' : card.status === 'unused' ? 'text-amber-600' : 'text-muted-foreground'">
            {{ labels[card.status] || '状态未知' }}
          </span>
          <span v-if="card.used_at">使用时间：{{ formatDate(card.used_at) }}</span>
          <span v-if="card.expires_at">卡密有效期：{{ formatDate(card.expires_at) }}</span>
          <span v-if="card.status === 'unknown'" class="text-muted-foreground">上游未返回此卡密的可确认状态。</span>
        </div>
        <p v-if="!order.cards.length" class="text-xs text-muted-foreground">上游未返回卡密状态，请稍后重试。</p>
      </div>
    </div>
  </section>
</template>
