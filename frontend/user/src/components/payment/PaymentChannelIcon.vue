<script setup lang="ts">
import { isAlipayChannel } from '../../utils/paymentChannelSelection'
import { getImageUrl } from '../../utils/image'
defineProps<{ channel: { icon?: string; channel_type?: string; provider_type?: string; name?: string } }>()
</script>

<template>
  <img v-if="channel.icon" :src="getImageUrl(channel.icon)" alt="" loading="lazy" class="h-7 w-7 shrink-0 rounded-md object-contain" />
  <span v-else-if="isAlipayChannel(channel)" aria-hidden="true" class="inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-md bg-[#1677ff] text-lg font-bold leading-none text-white">支</span>
</template>
