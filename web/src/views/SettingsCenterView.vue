<script setup lang="ts">
import { computed, onMounted, onUnmounted } from 'vue';
import { NButton, NTag } from 'naive-ui';
import AgentsView from './AgentsView.vue';
import ModelsView from './ModelsView.vue';
import ConnectorsView from './ConnectorsView.vue';
import ChannelsView from './ChannelsView.vue';
import CapabilitiesView from './CapabilitiesView.vue';
import SettingsView from './SettingsView.vue';
import type {
  AgentDetectionResult,
  AgentPresetMeta,
  Bot,
  Connector,
  ConnectorProviderMeta,
  IMChannel,
  IMPlatformMeta,
  MCPServer,
  ModelProfile,
  Skill,
  SystemStatus,
  WorkerAgent,
} from '../types';

export type SettingsTab = 'agents' | 'models' | 'connectors' | 'channels' | 'capabilities' | 'system';

const props = defineProps<{
  activeTab: SettingsTab;
  bots: Bot[];
  models: ModelProfile[];
  skills: Skill[];
  mcps: MCPServer[];
  connectors: Connector[];
  connectorCatalog: ConnectorProviderMeta[];
  channels: IMChannel[];
  channelCatalog: IMPlatformMeta[];
  agents: WorkerAgent[];
  agentPresets: AgentPresetMeta[];
  agentDetections: AgentDetectionResult[];
  systemStatus: SystemStatus | null;
  themeMode?: 'light' | 'dark';
}>();

const emit = defineEmits<{
  back: [];
  'update:activeTab': [tab: SettingsTab];
  changed: [];
  refreshStatus: [];
  rescanAgents: [];
  toggleTheme: [];
}>();

const brandMarkSrc = computed(() =>
  props.themeMode === 'light' ? '/brand/mark-light.svg?v=2' : '/brand/mark.svg?v=2',
);

const enabledAgentCount = computed(() => props.agents.filter((a) => a.enabled).length);
const connectedConnectorCount = computed(
  () => props.connectors.filter((c) => c.enabled && c.status === 'connected').length,
);
const onlineChannelCount = computed(
  () => props.channels.filter((c) => c.enabled && c.status === 'connected').length,
);
const liveProcCount = computed(
  () =>
    (props.systemStatus?.live_pis?.length || 0) +
    (props.systemStatus?.live_acp_sessions?.length || 0),
);

const navItems = computed(() => [
  {
    key: 'agents' as SettingsTab,
    label: '干活的 Agent',
    sub: 'Codex / Claude Code / AGY / WorkBuddy',
    badge: enabledAgentCount.value > 0 ? String(enabledAgentCount.value) : '',
    badgeType: 'success' as const,
  },
  {
    key: 'models' as SettingsTab,
    label: '模型配置',
    sub: 'Bot 大脑 LLM 与连通测试',
    badge: props.models.length === 0 ? '未配置' : String(props.models.length),
    badgeType: (props.models.length === 0 ? 'warning' : 'default') as 'warning' | 'default',
  },
  {
    key: 'connectors' as SettingsTab,
    label: '连接器',
    sub: 'Gmail / GitHub / Notion 等一键登录',
    badge: connectedConnectorCount.value > 0 ? String(connectedConnectorCount.value) : '',
    badgeType: 'success' as const,
  },
  {
    key: 'channels' as SettingsTab,
    label: 'IM 接入渠道',
    sub: '飞书 / 钉钉 / 企业微信 / Telegram',
    badge:
      onlineChannelCount.value > 0
        ? `${onlineChannelCount.value} 在线`
        : props.channels.length > 0
          ? String(props.channels.length)
          : '',
    badgeType: (onlineChannelCount.value > 0 ? 'success' : 'default') as 'success' | 'default',
  },
  {
    key: 'capabilities' as SettingsTab,
    label: 'Skills 与 MCP',
    sub: '本地技能与扩展工具库',
    badge: '',
    badgeType: 'default' as const,
  },
  {
    key: 'system' as SettingsTab,
    label: '运行状态与监控',
    sub: 'Pi 与 ACP 进程池状态',
    badge: liveProcCount.value > 0 ? `${liveProcCount.value} 活跃` : '',
    badgeType: 'info' as const,
  },
]);

function onKeydown(e: KeyboardEvent) {
  // Let user return to chat with Esc when not typing in an input or modal.
  if (e.key === 'Escape') {
    const tag = (e.target as HTMLElement | null)?.tagName;
    if (tag === 'INPUT' || tag === 'TEXTAREA') return;
    if (document.querySelector('.n-modal-container')) return;
    emit('back');
  }
}

onMounted(() => window.addEventListener('keydown', onKeydown));
onUnmounted(() => window.removeEventListener('keydown', onKeydown));
</script>

<template>
  <div class="kb-settings-shell">
    <!-- Left Settings Navigation Sidebar -->
    <aside class="kb-settings-nav">
      <div class="kb-sn-top">
        <NButton size="small" quaternary class="kb-back-btn" @click="emit('back')">
          ← 返回对话
        </NButton>
        <div class="kb-sn-brand">
          <img :src="brandMarkSrc" alt="KikoBot" class="kb-sn-logo" />
          <div class="kb-sn-brand-text">
            <div class="kb-sn-title">KikoBot 配置中心</div>
            <div class="kb-sn-badge">本地 AI 伙伴客户端</div>
          </div>
        </div>
        <div class="kb-sn-sub">管理干活的 Agent、模型、连接器、IM 渠道与本地运行时</div>
      </div>

      <nav class="kb-sn-list">
        <button
          v-for="item in navItems"
          :key="item.key"
          type="button"
          class="kb-sn-item"
          :class="{ active: activeTab === item.key }"
          @click="emit('update:activeTab', item.key)"
        >
          <div class="kb-sn-row">
            <span class="kb-sn-label">{{ item.label }}</span>
            <NTag v-if="item.badge" size="tiny" :type="item.badgeType" :bordered="false">
              {{ item.badge }}
            </NTag>
          </div>
          <div class="kb-sn-desc">{{ item.sub }}</div>
        </button>
      </nav>

      <div class="kb-sn-foot">
        <button type="button" class="kb-theme-pill" @click="emit('toggleTheme')">
          <span>{{ themeMode === 'light' ? '浅色外观' : '深色外观' }}</span>
        </button>
        <kbd class="kb-kbd">Esc 返回</kbd>
      </div>
    </aside>

    <!-- Right Content Area -->
    <section class="kb-settings-stage">
      <AgentsView
        v-if="activeTab === 'agents'"
        :agents="agents"
        :presets="agentPresets"
        :detections="agentDetections"
        @changed="emit('changed')"
        @rescan="emit('rescanAgents')"
      />
      <ModelsView
        v-else-if="activeTab === 'models'"
        :models="models"
        @changed="emit('changed')"
      />
      <ConnectorsView
        v-else-if="activeTab === 'connectors'"
        :connectors="connectors"
        :catalog="connectorCatalog"
        :bots="bots"
        @changed="emit('changed')"
      />
      <ChannelsView
        v-else-if="activeTab === 'channels'"
        :channels="channels"
        :catalog="channelCatalog"
        :bots="bots"
        @changed="emit('changed')"
      />
      <CapabilitiesView
        v-else-if="activeTab === 'capabilities'"
        :skills="skills"
        :mcps="mcps"
        @changed="emit('changed')"
      />
      <SettingsView
        v-else
        :status="systemStatus"
        :bots="bots"
        :theme-mode="themeMode"
        @refresh="emit('refreshStatus')"
      />
    </section>
  </div>
</template>

<style scoped>
.kb-settings-shell {
  display: flex;
  width: 100%;
  height: 100%;
  overflow: hidden;
  background: var(--kb-bg-canvas);
}
.kb-settings-nav {
  width: 252px;
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  background: var(--kb-bg-sidebar);
  border-right: 1px solid var(--kb-border-divider);
  padding: 14px 12px;
}
.kb-sn-top {
  padding: 2px 4px 14px;
  border-bottom: 1px solid var(--kb-border-hairline);
  margin-bottom: 12px;
}
.kb-back-btn {
  margin-left: -6px;
  font-weight: 600;
}
.kb-sn-brand {
  margin-top: 10px;
  display: flex;
  align-items: center;
  gap: 10px;
}
.kb-sn-logo {
  width: 34px;
  height: 34px;
  border-radius: 9px;
  flex-shrink: 0;
  display: block;
}
.kb-sn-brand-text {
  min-width: 0;
}
.kb-sn-title {
  font-size: 16px;
  font-weight: 700;
  line-height: 1.25;
  color: var(--kb-text-primary);
}
.kb-sn-badge {
  font-size: 11px;
  color: var(--kb-text-muted);
  margin-top: 1px;
}
.kb-sn-sub {
  margin-top: 3px;
  font-size: 12px;
  color: var(--kb-text-muted);
  line-height: 1.45;
}
.kb-sn-list {
  display: flex;
  flex-direction: column;
  gap: 5px;
  flex: 1;
  overflow-y: auto;
}
.kb-sn-item {
  width: 100%;
  text-align: left;
  border: 1px solid transparent;
  background: transparent;
  border-radius: 10px;
  padding: 10px 11px;
  cursor: pointer;
  transition: background 0.14s, border-color 0.14s;
}
.kb-sn-item:hover {
  background: var(--kb-bg-hover);
}
.kb-sn-item.active {
  background: var(--kb-bg-surface);
  border-color: var(--kb-border-subtle);
  box-shadow: var(--kb-shadow-xs);
}
.kb-sn-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.kb-sn-label {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--kb-text-primary);
}
.kb-sn-item.active .kb-sn-label {
  color: var(--kb-accent);
}
.kb-sn-desc {
  margin-top: 2px;
  font-size: 11.5px;
  color: var(--kb-text-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.kb-sn-foot {
  margin-top: auto;
  padding: 10px 6px 2px;
  border-top: 1px solid var(--kb-border-hairline);
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 11.5px;
  color: var(--kb-text-muted);
}
.kb-theme-pill {
  border: 1px solid var(--kb-border-pill);
  background: var(--kb-bg-pill);
  color: var(--kb-text-secondary);
  font-family: var(--kb-font-sans);
  font-size: 11.5px;
  padding: 3px 10px;
  border-radius: 999px;
  cursor: pointer;
  transition: background-color 0.14s ease, color 0.14s ease;
}
.kb-theme-pill:hover {
  background: var(--kb-bg-pill-hover);
  color: var(--kb-text-primary);
}
.kb-kbd {
  font-family: var(--kb-font-mono);
  font-size: 10.5px;
  padding: 2px 6px;
  border-radius: 5px;
  background: var(--kb-bg-surface);
  border: 1px solid var(--kb-border-subtle);
  color: var(--kb-text-secondary);
}
.kb-settings-stage {
  flex: 1;
  min-width: 0;
  min-height: 0;
  overflow: hidden;
}
</style>
