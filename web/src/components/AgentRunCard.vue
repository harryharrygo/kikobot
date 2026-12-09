<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { NButton, NSpin, NTag } from 'naive-ui';
import AgentIcon from './AgentIcon.vue';
import type { AgentPermissionPrompt, AgentRun } from '../types';

const props = defineProps<{
  run: AgentRun;
  pendingPermission?: AgentPermissionPrompt | null;
}>();

const emit = defineEmits<{
  cancel: [runId: string];
  resolvePermission: [payload: { runId: string; requestId: string; optionId: string; cancelled: boolean }];
}>();

const expanded = ref(props.run.status === 'running' || props.run.status === 'waiting_permission');
const showThinking = ref(false);
const actingPerm = ref(false);

watch(
  () => props.run.status,
  (st, prev) => {
    if (st === 'waiting_permission') {
      expanded.value = true;
    } else if (prev === 'running' && st === 'completed') {
      // Collapse cleanly once finished so the Bot's final answer takes focus.
      expanded.value = false;
    }
  },
);

const statusMeta = computed(() => {
  switch (props.run.status) {
    case 'running':
      return { type: 'info' as const, label: '执行中' };
    case 'waiting_permission':
      return { type: 'warning' as const, label: '待你确认' };
    case 'completed':
      return { type: 'success' as const, label: '已完成' };
    case 'cancelled':
      return { type: 'warning' as const, label: '已取消' };
    default:
      return { type: 'error' as const, label: '执行失败' };
  }
});

const durationLabel = computed(() => {
  if (!props.run.duration_ms) return '';
  if (props.run.duration_ms < 1000) return `${props.run.duration_ms}ms`;
  return `${(props.run.duration_ms / 1000).toFixed(1)}s`;
});

const taskHeadline = computed(() => {
  const clean = (props.run.task_prompt || '').replace(/\s+/g, ' ').trim();
  if (clean.length <= 72) return clean;
  return clean.slice(0, 72) + '…';
});

function choosePermission(optionId: string, cancelled = false) {
  if (!props.pendingPermission || actingPerm.value) return;
  actingPerm.value = true;
  emit('resolvePermission', {
    runId: props.run.id,
    requestId: props.pendingPermission.request_id,
    optionId,
    cancelled,
  });
  setTimeout(() => {
    actingPerm.value = false;
  }, 500);
}
</script>

<template>
  <div
    class="kb-arun-card"
    :class="{
      'is-running': run.status === 'running',
      'is-perm': run.status === 'waiting_permission' || Boolean(pendingPermission),
      'is-error': run.status === 'failed',
    }"
  >
    <div class="kb-arun-head" @click="expanded = !expanded">
      <AgentIcon :preset="run.agent_preset" size="xs" />
      <span class="kb-arun-badge">{{ run.agent_name || run.agent_preset }}</span>
      <span class="kb-arun-task" :title="run.task_prompt">{{ taskHeadline }}</span>
      <div class="kb-arun-right">
        <NSpin v-if="run.status === 'running'" :size="12" />
        <NTag size="tiny" :type="statusMeta.type" :bordered="false">
          {{ statusMeta.label }}
        </NTag>
        <span v-if="durationLabel" class="kb-arun-dur">{{ durationLabel }}</span>
        <NButton
          v-if="run.status === 'running' || run.status === 'waiting_permission'"
          size="tiny"
          type="error"
          quaternary
          @click.stop="emit('cancel', run.id)"
        >
          停止
        </NButton>
        <span class="kb-arun-chev">{{ expanded ? '▾' : '▸' }}</span>
      </div>
    </div>

    <!-- Embedded Interactive Permission Approval Card -->
    <div v-if="pendingPermission" class="kb-perm-box">
      <div class="kb-perm-title">
        <span>⚠ 需要你的授权确认：{{ pendingPermission.title }}</span>
        <NTag v-if="pendingPermission.kind" size="tiny" type="warning" :bordered="false">
          {{ pendingPermission.kind }}
        </NTag>
      </div>
      <div v-if="pendingPermission.locations?.length" class="kb-perm-locs">
        涉及路径：<code v-for="loc in pendingPermission.locations" :key="loc">{{ loc }}</code>
      </div>
      <pre v-if="pendingPermission.detail" class="kb-perm-detail">{{ pendingPermission.detail }}</pre>
      <div class="kb-perm-actions">
        <NButton
          v-for="opt in pendingPermission.options"
          :key="opt.optionId"
          size="tiny"
          :type="opt.kind.startsWith('allow') ? 'primary' : 'default'"
          :secondary="!opt.kind.startsWith('allow')"
          :loading="actingPerm"
          @click="choosePermission(opt.optionId, opt.kind.startsWith('reject'))"
        >
          {{ opt.name }}
        </NButton>
        <NButton
          v-if="!pendingPermission.options?.length"
          size="tiny"
          type="error"
          secondary
          :loading="actingPerm"
          @click="choosePermission('', true)"
        >
          拒绝
        </NButton>
      </div>
    </div>

    <!-- Expandable Live Execution Body -->
    <div v-if="expanded" class="kb-arun-body">
      <div class="kb-arun-meta">
        <span>工作目录：<code>{{ run.cwd }}</code></span>
        <span v-if="run.acp_session_id">ACP Session：<code>{{ run.acp_session_id }}</code></span>
      </div>

      <!-- Tool / Plan Timeline -->
      <div v-if="run.events && run.events.length" class="kb-arun-events">
        <div v-for="(ev, idx) in run.events" :key="ev.id || idx" class="kb-arun-ev">
          <span
            class="kb-ev-dot"
            :class="{
              'is-ok': ev.status === 'completed',
              'is-err': ev.status === 'failed',
              'is-run': ev.status === 'running' || ev.status === 'pending',
            }"
          />
          <span class="kb-ev-title">{{ ev.title }}</span>
          <span v-if="ev.detail" class="kb-ev-detail">{{ ev.detail }}</span>
        </div>
      </div>

      <!-- Agent Thinking (optional collapsible) -->
      <div v-if="run.thinking_text" class="kb-arun-think">
        <button type="button" class="kb-arun-think-btn" @click="showThinking = !showThinking">
          <span>Agent 思考过程</span>
          <span>{{ showThinking ? '收起' : '展开' }}</span>
        </button>
        <pre v-if="showThinking" class="kb-arun-pre">{{ run.thinking_text }}</pre>
      </div>

      <!-- Streaming / Final Output -->
      <div v-if="run.output_text" class="kb-arun-out">
        <div class="kb-arun-out-label">执行输出</div>
        <pre class="kb-arun-pre">{{ run.output_text }}</pre>
      </div>
      <div v-else-if="run.status === 'running'" class="kb-arun-wait">
        正在通过 ACP 与 {{ run.agent_name }} 协同执行中…
      </div>

      <div v-if="run.error_text" class="kb-arun-err">
        {{ run.error_text }}
      </div>
    </div>
  </div>
</template>

<style scoped>
.kb-arun-card {
  margin: 3px 0;
  border: 1px solid var(--kb-border-hairline);
  border-radius: 12px;
  background: var(--kb-bg-code);
  overflow: hidden;
  transition: border-color 0.15s ease;
}
.kb-arun-card.is-running {
  border-color: var(--kb-accent-border);
  background: var(--kb-bg-code);
}
.kb-arun-card.is-perm {
  border-color: var(--kb-warn);
  background: var(--kb-warn-soft);
}
.kb-arun-card.is-error {
  border-color: rgba(220, 38, 38, 0.35);
}
.kb-arun-head {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 9px 12px;
  cursor: pointer;
  user-select: none;
}
.kb-arun-head:hover {
  background: var(--kb-bg-hover);
}
.kb-arun-badge {
  font-size: 12px;
  font-weight: 700;
  color: var(--kb-text-primary);
  flex-shrink: 0;
}
.kb-arun-task {
  flex: 1;
  min-width: 0;
  font-size: 12.5px;
  color: var(--kb-text-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.kb-arun-right {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}
.kb-arun-dur {
  font-family: var(--kb-font-mono);
  font-size: 11px;
  color: var(--kb-text-muted);
}
.kb-arun-chev {
  font-size: 11px;
  color: var(--kb-text-muted);
}

.kb-perm-box {
  border-top: 1px solid rgba(245, 158, 11, 0.3);
  background: rgba(245, 158, 11, 0.08);
  padding: 10px 12px;
}
.kb-perm-title {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 12.5px;
  font-weight: 600;
  color: var(--kb-warn);
}
.kb-perm-locs {
  margin-top: 6px;
  font-size: 11.5px;
  color: var(--kb-text-secondary);
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  align-items: center;
}
.kb-perm-locs code {
  font-family: var(--kb-font-mono);
  background: var(--kb-bg-surface);
  padding: 1px 5px;
  border-radius: 4px;
  border: 1px solid var(--kb-border-subtle);
}
.kb-perm-detail {
  margin: 6px 0 0;
  padding: 6px 8px;
  border-radius: 7px;
  background: var(--kb-bg-code);
  border: 1px solid rgba(245, 158, 11, 0.25);
  font-family: var(--kb-font-mono);
  font-size: 11.5px;
  white-space: pre-wrap;
  word-break: break-word;
  max-height: 110px;
  overflow-y: auto;
}
.kb-perm-actions {
  margin-top: 9px;
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}

.kb-arun-body {
  border-top: 1px solid var(--kb-border-hairline);
  padding: 10px 12px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.kb-arun-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  font-size: 11px;
  color: var(--kb-text-muted);
}
.kb-arun-meta code {
  font-family: var(--kb-font-mono);
  color: var(--kb-text-secondary);
}
.kb-arun-events {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.kb-arun-ev {
  display: flex;
  align-items: baseline;
  gap: 7px;
  font-size: 12px;
}
.kb-ev-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex-shrink: 0;
  transform: translateY(-1px);
}
.kb-ev-dot.is-ok {
  background: var(--kb-mint);
}
.kb-ev-dot.is-err {
  background: var(--kb-danger);
}
.kb-ev-dot.is-run {
  background: var(--kb-accent);
}
.kb-ev-title {
  font-weight: 600;
  color: var(--kb-text-primary);
  flex-shrink: 0;
}
.kb-ev-detail {
  color: var(--kb-text-muted);
  font-family: var(--kb-font-mono);
  font-size: 11px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.kb-arun-think-btn {
  display: flex;
  justify-content: space-between;
  width: 100%;
  border: 0;
  background: transparent;
  padding: 2px 0;
  font-size: 11.5px;
  color: var(--kb-text-muted);
  cursor: pointer;
}
.kb-arun-out-label {
  font-size: 11px;
  font-weight: 600;
  color: var(--kb-text-muted);
  margin-bottom: 4px;
}
.kb-arun-pre {
  margin: 0;
  padding: 9px 11px;
  border-radius: 8px;
  background: var(--kb-bg-code);
  border: 1px solid var(--kb-border-hairline);
  font-family: var(--kb-font-mono);
  font-size: 12px;
  line-height: 1.55;
  white-space: pre-wrap;
  word-break: break-word;
  max-height: 240px;
  overflow-y: auto;
  color: var(--kb-text-primary);
}
.kb-arun-wait {
  font-size: 12px;
  color: var(--kb-text-muted);
}
.kb-arun-err {
  padding: 7px 10px;
  border-radius: 8px;
  background: var(--kb-danger-soft);
  color: var(--kb-danger);
  font-size: 12px;
}
</style>
