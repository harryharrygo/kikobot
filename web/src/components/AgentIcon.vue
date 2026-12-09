<script setup lang="ts">
withDefaults(
  defineProps<{
    preset: string;
    size?: 'xs' | 'sm' | 'md' | 'lg';
  }>(),
  { size: 'md' },
);
</script>

<template>
  <span class="kb-agent-icon" :class="[`is-${size}`, `preset-${preset || 'custom'}`]">
    <!-- Codex: Terminal / Spark -->
    <svg v-if="preset === 'codex'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
      <polyline points="4 17 10 11 4 5" />
      <line x1="12" y1="19" x2="20" y2="19" />
    </svg>
    <!-- Claude Code: Asterisk Burst -->
    <svg v-else-if="preset === 'claude-code'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
      <path d="M12 3v18M4.2 7.5l15.6 9M19.8 7.5l-15.6 9" stroke-linecap="round" />
    </svg>
    <!-- AGY (Antigravity): Orbit / Delta -->
    <svg v-else-if="preset === 'agy'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
      <path d="M12 3 4 20h4.5l3.5-8 3.5 8H20L12 3Z" stroke-linejoin="round" />
      <path d="M8.5 15h7" stroke-linecap="round" />
    </svg>
    <!-- WorkBuddy: Briefcase / Companion -->
    <svg v-else-if="preset === 'workbuddy'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
      <rect x="3" y="7" width="18" height="13" rx="2.5" />
      <path d="M8 7V5a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2" />
      <path d="M3 12h18" />
    </svg>
    <!-- Custom ACP -->
    <svg v-else viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
      <rect x="4" y="4" width="16" height="16" rx="3" />
      <path d="M9 9h6v6H9z" />
    </svg>
  </span>
</template>

<style scoped>
.kb-agent-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 1px solid var(--kb-border-subtle);
  background: var(--kb-bg-muted);
  color: var(--kb-text-secondary);
  border-radius: 9px;
  flex-shrink: 0;
}
.kb-agent-icon.preset-codex {
  background: rgba(16, 185, 129, 0.13);
  border-color: rgba(16, 185, 129, 0.28);
  color: #10b981;
}
.kb-agent-icon.preset-claude-code {
  background: rgba(249, 115, 22, 0.13);
  border-color: rgba(249, 115, 22, 0.28);
  color: #f97316;
}
.kb-agent-icon.preset-agy {
  background: rgba(99, 102, 241, 0.14);
  border-color: rgba(99, 102, 241, 0.3);
  color: #6366f1;
}
.kb-agent-icon.preset-workbuddy {
  background: rgba(6, 182, 212, 0.13);
  border-color: rgba(6, 182, 212, 0.28);
  color: #06b6d4;
}
.kb-agent-icon.is-xs {
  width: 20px;
  height: 20px;
  border-radius: 999px;
}
.kb-agent-icon.is-xs svg {
  width: 11.5px;
  height: 11.5px;
}
.kb-agent-icon.is-sm {
  width: 28px;
  height: 28px;
  border-radius: 8px;
}
.kb-agent-icon.is-sm svg {
  width: 15px;
  height: 15px;
}
.kb-agent-icon.is-md {
  width: 36px;
  height: 36px;
  border-radius: 10px;
}
.kb-agent-icon.is-md svg {
  width: 19px;
  height: 19px;
}
.kb-agent-icon.is-lg {
  width: 42px;
  height: 42px;
  border-radius: 12px;
}
.kb-agent-icon.is-lg svg {
  width: 22px;
  height: 22px;
}
</style>
