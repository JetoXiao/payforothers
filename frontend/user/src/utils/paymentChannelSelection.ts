export interface PaymentChannelOption {
  id: number | string
  channel_type?: string
  provider_type?: string
  name?: string
}

export function isAlipayChannel(channel: Partial<PaymentChannelOption> | undefined): boolean {
  const type = String(channel?.channel_type || '').trim().toLowerCase()
  const provider = String(channel?.provider_type || '').trim().toLowerCase()
  return type === 'alipay' || provider === 'alipay' || (!type && /支付宝|alipay/i.test(channel?.name || ''))
}

// Preserve a valid explicit choice. Defaults must still satisfy product and
// amount restrictions; this only selects a method and never starts a payment.
export function resolveCheckoutChannel(
  channels: PaymentChannelOption[],
  selected: number | null,
  isDisabled: (channel: PaymentChannelOption) => boolean,
): number | null {
  const available = channels.filter(channel => Number.isFinite(Number(channel.id)) && Number(channel.id) > 0 && !isDisabled(channel))
  const current = available.find(channel => Number(channel.id) === selected)
  if (current) return Number(current.id)
  const alipay = available.find(isAlipayChannel)
  if (alipay) return Number(alipay.id)
  return available.length === 1 ? Number(available[0]!.id) : null
}
