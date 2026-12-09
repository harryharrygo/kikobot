<script setup lang="ts">
import { computed, ref } from 'vue';
import type { ToolCall } from '../types';

const props = defineProps<{ tool: ToolCall }>();
const expanded = ref(false);
const activeTab = ref<'output' | 'input'>('output');

const summary = computed(() => {
  const args = props.tool.args as Record<string, unknown> | undefined;
  if (!args || typeof args !== 'object') return '';
  if (typeof args.command === 'string') return args.command;
  if (typeof args.path === 'string') return args.path;
  if (typeof args.file_path === 'string') return args.file_path;
  if (typeof args.pattern === 'string') return args.pattern;
  if (typeof args.query === 'string') return args.query;
  const firstVal = Object.values(args).find((v) => typeof v === 'string' && v.trim());
  return typeof firstVal === 'string' ? firstVal : '';
});

const prettyArgs = computed(() => {
  try {
    return JSON.stringify(props.tool.args ?? {}, null, 2);
  } catch {
    return String(props.tool.args ?? '');
  }
});

const statusLabel = computed(() => {
  if (props.tool.status === 'running') return '执行中';
  if (props.tool.status === 'failed' || props.tool.is_error) return '失败';
  return '完成';
});

const durationLabel = computed(() => {
  if (!props.tool.duration_ms) return '';
  if (props.tool.duration_ms < 1000) return `${props.tool.duration_ms}ms`;
  return `${(props.tool.duration_ms / 1000).toFixed(1)}s`;
});
</script>

<template>
  <div class="kb-tool-card" :class="`is-${tool.status}`">
    <button type="button" class="kb-tool-header" @click="expanded = !expanded">
      <span class="kb-tool-dot" :class="`is-${tool.status}`" />
      <span class="kb-tool-name">{{ tool.tool_name }}</span>
      <span v-if="tool.source_kind === 'mcp'" class="kb-tool-mcp">
        MCP{{ tool.source_name ? ` · ${tool.source_name}` : '' }}
      </span>
      <span v-if="summary" class="kb-tool-summary" :title="summary">{{ summary }}</span>
      <span class="kb-tool-meta">
        <span v-if="durationLabel" class="kb-tool-dur">{{ durationLabel }}</span>
        <span class="kb-tool-status">{{ statusLabel }}</span>
        <span class="kb-tool-chevron" :class="{ open: expanded }">▸</span>
      </span>
    </button>

    <div v-if="expanded" class="kb-tool-body">
      <div class="kb-tool-tabs">
        <button
          type="button"
          class="kb-tool-tab"
          :class="{ active: activeTab === 'output' }"
          @click="activeTab = 'output'"
        >
          输出结果
        </button>
        <button
          type="button"
          class="kb-tool-tab"
          :class="{ active: activeTab === 'input' }"
          @click="activeTab = 'input'"
        >
          调用参数
        </button>
      </div>
      <pre v-if="activeTab === 'output'" class="kb-tool-pre">{{ tool.result_text || (tool.status === 'running' ? '正在等待输出…' : '（无文本输出）') }}</pre>
      <pre v-else class="kb-tool-pre">{{ prettyArgs }}</pre>
    </div>
  </div>
</template>

<style scoped>
.kb-tool-card {
  margin: 2px 0;
  border: 1px solid var(--kb-border-hairline);
  border-radius: 11px;
  background: var(--kb-bg-code);
  overflow: hidden;
}
.kb-tool-card.is-failed {
  border-color: rgba(242, 104, 104, 0.3);
  background: var(--kb-danger-soft);
}
.kb-tool-header {
  width: 100%;
  display: flex;
  align-items: center;
  gap: 7px;
  padding: 6px 10px;
  border: 0;
  background: transparent;
  cursor: pointer;
  text-align: left;
  font-size: 12px;
  color: var(--kb-text-primary);
}
.kb-tool-header:hover {
  background: var(--kb-bg-hover);
}
.kb-tool-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex-shrink: 0;
  background: #10b981;
}
.kb-tool-dot.is-running {
  background: #2563eb;
  animation: tool-blink 1s ease-in-out infinite;
}
.kb-tool-dot.is-failed {
  background: #dc2626;
}
@keyframes tool-blink {
  0%,
  100% {
    opacity: 1;
  }
  50% {
    opacity: 0.3;
  }
}
.kb-tool-name {
  font-family: var(--kb-font-mono);
  font-weight: 600;
  font-size: 12px;
  flex-shrink: 0;
}
.kb-tool-mcp {
  font-size: 11px;
  padding: 1px 6px;
  border-radius: 999px;
  background: var(--kb-accent-soft);
  color: var(--kb-accent);
  flex-shrink: 0;
}
.kb-tool-summary {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-family: var(--kb-font-mono);
  font-size: 11.5px;
  color: var(--kb-text-muted);
}
.kb-tool-meta {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  margin-left: auto;
  flex-shrink: 0;
  color: var(--kb-text-muted);
  font-size: 11.5px;
}
.kb-tool-chevron {
  transition: transform 0.15s ease;
  display: inline-block;
}
.kb-tool-chevron.open {
  transform: rotate(90deg);
}
.kb-tool-body {
  border-top: 1px solid var(--kb-border-hairline);
  background: var(--kb-bg-surface);
}
.kb-tool-tabs {
  display: flex;
  gap: 4px;
  padding: 6px 10px 0;
  border-bottom: 1px solid var(--kb-border-hairline);
}
.kb-tool-tab {
  border: 0;
  background: transparent;
  padding: 4px 10px 6px;
  font-size: 12px;
  color: var(--kb-text-muted);
  cursor: pointer;
  border-bottom: 2px solid transparent;
}
.kb-tool-tab.active {
  color: var(--kb-text-primary);
  font-weight: 600;
  border-bottom-color: var(--kb-text-primary);
}
.kb-tool-pre {
  margin: 0;
  padding: 10px 12px;
  max-height: 280px;
  overflow: auto;
  font-family: var(--kb-font-mono);
  font-size: 12px;
  line-height: 1.55;
  white-space: pre-wrap;
  word-break: break-word;
  color: var(--kb-text-primary);
  background: var(--kb-bg-code);
}
</style>
