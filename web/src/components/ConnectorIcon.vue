<script setup lang="ts">
import { computed } from 'vue';

const props = withDefaults(
  defineProps<{
    provider: string;
    size?: 'sm' | 'md' | 'lg';
  }>(),
  { size: 'md' },
);

const theme = computed(() => {
  switch (props.provider) {
    case 'gmail':
      return { bg: '#FEF2F2', border: '#FECACA', color: '#DC2626' };
    case 'github':
      return { bg: '#F4F4F5', border: '#D4D4D8', color: '#18181B' };
    case 'email':
      return { bg: '#EFF6FF', border: '#BFDBFE', color: '#2563EB' };
    case 'notion':
      return { bg: '#FAF9F7', border: '#D6D3CD', color: '#1C1917' };
    case 'linear':
      return { bg: '#EEF2FF', border: '#C7D2FE', color: '#4F46E5' };
    case 'sentry':
      return { bg: '#F5F3FF', border: '#DDD6FE', color: '#6D28D9' };
    case 'atlassian':
      return { bg: '#EFF6FF', border: '#93C5FD', color: '#1D4ED8' };
    case 'slack':
      return { bg: '#FDF2F8', border: '#FBCFE8', color: '#BE185D' };
    case 'tavily':
      return { bg: '#ECFDF5', border: '#A7F3D0', color: '#059669' };
    case 'exa':
      return { bg: '#EEF2FF', border: '#C7D2FE', color: '#4338CA' };
    case 'stock':
      return { bg: '#FFF7ED', border: '#FED7AA', color: '#C2410C' };
    case 'feishu':
      return { bg: '#ECFEFF', border: '#A5F3FC', color: '#0891B2' };
    case 'amap':
      return { bg: '#F0F9FF', border: '#BAE6FD', color: '#0284C7' };
    default:
      return { bg: '#F3F2EC', border: '#E5E2DA', color: '#57534E' };
  }
});
</script>

<template>
  <span
    class="kb-conn-icon"
    :class="`is-${size}`"
    :style="{ background: theme.bg, borderColor: theme.border, color: theme.color }"
  >
    <!-- Gmail -->
    <svg v-if="provider === 'gmail'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
      <rect x="3" y="5" width="18" height="14" rx="2" />
      <path d="m3 7 9 6 9-6" />
    </svg>
    <!-- GitHub -->
    <svg v-else-if="provider === 'github'" viewBox="0 0 24 24" fill="currentColor">
      <path
        d="M12 2C6.48 2 2 6.58 2 12.26c0 4.54 2.87 8.39 6.84 9.75.5.09.68-.22.68-.49 0-.24-.01-.88-.01-1.73-2.78.62-3.37-1.37-3.37-1.37-.45-1.18-1.11-1.5-1.11-1.5-.91-.64.07-.63.07-.63 1 .07 1.53 1.05 1.53 1.05.9 1.57 2.36 1.12 2.94.86.09-.67.35-1.12.64-1.38-2.22-.26-4.56-1.14-4.56-5.08 0-1.12.39-2.04 1.03-2.76-.1-.26-.45-1.3.1-2.71 0 0 .84-.28 2.75 1.05A9.3 9.3 0 0 1 12 6.84c.85 0 1.71.12 2.51.35 1.91-1.33 2.75-1.05 2.75-1.05.55 1.41.2 2.45.1 2.71.64.72 1.03 1.64 1.03 2.76 0 3.95-2.34 4.82-4.57 5.07.36.32.68.94.68 1.9 0 1.37-.01 2.48-.01 2.82 0 .27.18.59.69.49A10.27 10.27 0 0 0 22 12.26C22 6.58 17.52 2 12 2Z"
      />
    </svg>
    <!-- Generic Email -->
    <svg v-else-if="provider === 'email'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9">
      <path d="M4 6h16a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2Z" />
      <path d="m22 8-10 6L2 8" />
    </svg>
    <!-- Notion -->
    <svg v-else-if="provider === 'notion'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
      <rect x="4" y="3" width="16" height="18" rx="2.5" />
      <path d="M8.5 16V8l7 8V8" />
    </svg>
    <!-- Linear -->
    <svg v-else-if="provider === 'linear'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
      <circle cx="12" cy="12" r="9" />
      <path d="M5 14l5 5M4 10l10 10M7 6l11 11" />
    </svg>
    <!-- Sentry -->
    <svg v-else-if="provider === 'sentry'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
      <path d="M12 3 3 19h5a4 4 0 0 0 4-4v-3" />
      <path d="M12 3l9 16h-5" />
    </svg>
    <!-- Atlassian -->
    <svg v-else-if="provider === 'atlassian'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
      <path d="M4 19 10 8l3 5-3 6H4Z" />
      <path d="M12 4l8 15h-6l-4-8 2-7Z" />
    </svg>
    <!-- Slack -->
    <svg v-else-if="provider === 'slack'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
      <path d="M9 3v18M15 3v18M3 9h18M3 15h18" />
    </svg>
    <!-- Search (Tavily / Exa) -->
    <svg v-else-if="provider === 'tavily' || provider === 'exa'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
      <circle cx="11" cy="11" r="7" />
      <path d="m20 20-3.5-3.5" />
    </svg>
    <!-- Stock -->
    <svg v-else-if="provider === 'stock'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
      <path d="M3 17l6-6 4 4 8-8" />
      <path d="M16 7h5v5" />
    </svg>
    <!-- Feishu -->
    <svg v-else-if="provider === 'feishu'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
      <path d="M4 4h11l5 5v11a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V5a1 1 0 0 1 1-1Z" />
      <path d="M8 13h8M8 17h5" />
    </svg>
    <!-- Amap -->
    <svg v-else-if="provider === 'amap'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
      <path d="M12 21s-6-5.6-6-10a6 6 0 1 1 12 0c0 4.4-6 10-6 10Z" />
      <circle cx="12" cy="11" r="2" />
    </svg>
    <!-- Fallback Plug -->
    <svg v-else viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
      <path d="M12 22v-5M9 8V2M15 8V2M6 8h12v4a6 6 0 0 1-12 0V8Z" />
    </svg>
  </span>
</template>

<style scoped>
.kb-conn-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 1px solid;
  border-radius: 10px;
  flex-shrink: 0;
}
.kb-conn-icon.is-sm {
  width: 28px;
  height: 28px;
  border-radius: 8px;
}
.kb-conn-icon.is-sm svg {
  width: 15px;
  height: 15px;
}
.kb-conn-icon.is-md {
  width: 38px;
  height: 38px;
}
.kb-conn-icon.is-md svg {
  width: 20px;
  height: 20px;
}
.kb-conn-icon.is-lg {
  width: 44px;
  height: 44px;
  border-radius: 12px;
}
.kb-conn-icon.is-lg svg {
  width: 23px;
  height: 23px;
}
</style>
