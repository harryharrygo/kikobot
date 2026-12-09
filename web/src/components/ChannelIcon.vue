<script setup lang="ts">
import { computed } from 'vue';

const props = withDefaults(
  defineProps<{
    platform: string;
    size?: 'sm' | 'md' | 'lg';
  }>(),
  { size: 'md' },
);

const px = computed(() => (props.size === 'sm' ? 28 : props.size === 'lg' ? 42 : 36));

const logoSrc = computed(() => {
  switch (props.platform) {
    case 'feishu':
      return '/channel-logos/feishu.png';
    case 'dingtalk':
      return '/channel-logos/dingtalk.png';
    case 'wecom':
      return '/channel-logos/wecom.png';
    default:
      return '';
  }
});
</script>

<template>
  <span
    class="kb-ch-icon"
    :class="`is-${platform}`"
    :style="{ width: `${px}px`, height: `${px}px` }"
  >
    <img v-if="logoSrc" :src="logoSrc" :alt="platform" class="kb-ch-img" />
    <!-- Telegram official-style paper plane -->
    <svg
      v-else-if="platform === 'telegram'"
      viewBox="0 0 24 24"
      fill="none"
      class="kb-ch-svg"
    >
      <path
        d="M20.665 3.717 2.935 10.554c-1.21.486-1.203 1.161-.222 1.462l4.552 1.42 10.532-6.645c.498-.303.953-.14.579.192l-8.533 7.701-.314 4.692c.46 0 .663-.211.921-.46l2.211-2.15 4.599 3.397c.848.467 1.457.227 1.668-.785l3.019-14.228c.309-1.239-.473-1.8-1.282-1.434Z"
        fill="#FFFFFF"
      />
    </svg>
    <!-- Fallback chat bubble -->
    <svg v-else viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" class="kb-ch-svg">
      <path d="M21 12a8.5 8.5 0 0 1-8.5 8.5H5l-2 2V12a8.5 8.5 0 1 1 18 0Z" />
    </svg>
  </span>
</template>

<style scoped>
.kb-ch-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 10px;
  flex-shrink: 0;
  overflow: hidden;
  background: #ffffff;
  border: 1px solid var(--kb-border-subtle);
  box-shadow: 0 1px 2px rgba(28, 25, 23, 0.04);
}
.kb-ch-icon.is-telegram {
  background: linear-gradient(135deg, #2aabee 0%, #229ed9 100%);
  border-color: rgba(34, 158, 217, 0.35);
}
.kb-ch-img {
  width: 72%;
  height: 72%;
  object-fit: contain;
  display: block;
}
.kb-ch-svg {
  width: 60%;
  height: 60%;
  display: block;
}
</style>
