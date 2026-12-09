<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { darkTheme, NConfigProvider, NDialogProvider, NMessageProvider } from 'naive-ui';
import { api, subscribeSSE, type SSEEvent } from './api/client';
import { kikoBotDarkThemeOverrides, kikoBotLightThemeOverrides } from './styles/theme';
import ChatView from './views/ChatView.vue';
import SettingsCenterView, { type SettingsTab } from './views/SettingsCenterView.vue';
import type {
  AgentDetectionResult,
  AgentPresetMeta,
  Bot,
  Connector,
  ConnectorProviderMeta,
  Conversation,
  IMChannel,
  IMPlatformMeta,
  MCPServer,
  ModelProfile,
  Skill,
  SystemStatus,
  WorkerAgent,
} from './types';

const viewMode = ref<'chat' | 'settings'>('chat');
const settingsTab = ref<SettingsTab>('agents');

// Default to authentic Grok Bot matte dark (#0E0E0E / #121212); light mode toggleable in Settings Center
const storedTheme =
  typeof window !== 'undefined' ? window.localStorage.getItem('kikobot.theme.v2') : null;
const themeMode = ref<'light' | 'dark'>(storedTheme === 'light' ? 'light' : 'dark');

const naiveTheme = computed(() => (themeMode.value === 'dark' ? darkTheme : null));
const naiveOverrides = computed(() =>
  themeMode.value === 'dark' ? kikoBotDarkThemeOverrides : kikoBotLightThemeOverrides,
);

function applyThemeAttr(mode: 'light' | 'dark') {
  if (typeof document !== 'undefined') {
    document.documentElement.dataset.theme = mode;
    const themeMeta = document.querySelector('meta[name="theme-color"]');
    if (themeMeta) {
      themeMeta.setAttribute('content', mode === 'light' ? '#FFFFFF' : '#0E0E0E');
    }
  }
  if (typeof window !== 'undefined') {
    window.localStorage.setItem('kikobot.theme.v2', mode);
  }
}

watch(themeMode, (m) => applyThemeAttr(m), { immediate: true });

function toggleThemeMode() {
  themeMode.value = themeMode.value === 'dark' ? 'light' : 'dark';
}

const bots = ref<Bot[]>([]);
const groups = ref<Conversation[]>([]);
const models = ref<ModelProfile[]>([]);
const skills = ref<Skill[]>([]);
const mcps = ref<MCPServer[]>([]);
const connectors = ref<Connector[]>([]);
const connectorCatalog = ref<ConnectorProviderMeta[]>([]);
const channels = ref<IMChannel[]>([]);
const channelCatalog = ref<IMPlatformMeta[]>([]);
const agents = ref<WorkerAgent[]>([]);
const agentPresets = ref<AgentPresetMeta[]>([]);
const agentDetections = ref<AgentDetectionResult[]>([]);
const systemStatus = ref<SystemStatus | null>(null);

let unsubGlobal: (() => void) | null = null;

async function refreshAll() {
  const [b, g, m, s, mcp, conns, cat, chs, chCat, ags, presets, st] = await Promise.all([
    api.listBots(),
    api.listConversations('group'),
    api.listModels(),
    api.listSkills(),
    api.listMCPServers(),
    api.listConnectors(),
    api.connectorCatalog(),
    api.listChannels(),
    api.channelCatalog(),
    api.listAgents(),
    api.agentPresets(),
    api.systemStatus(),
  ]);
  bots.value = b;
  groups.value = g;
  models.value = m;
  skills.value = s;
  mcps.value = mcp;
  connectors.value = conns;
  connectorCatalog.value = cat;
  channels.value = chs;
  channelCatalog.value = chCat;
  agents.value = ags;
  agentPresets.value = presets;
  systemStatus.value = st;
}

async function refreshSystemStatus() {
  systemStatus.value = await api.systemStatus();
}

async function rescanAgents() {
  try {
    agentDetections.value = await api.detectAgents();
  } catch {
    // Non-fatal
  }
}

function openSettings(tab?: SettingsTab) {
  if (tab) {
    settingsTab.value = tab;
  } else if (models.value.length === 0) {
    settingsTab.value = 'models';
  } else {
    settingsTab.value = 'agents';
  }
  viewMode.value = 'settings';
  if (agentDetections.value.length === 0) {
    void rescanAgents();
  }
}

function onGlobalEvent(evt: SSEEvent) {
  if (evt.type === 'bot.status' && evt.payload?.bot_id) {
    const target = bots.value.find((b) => b.id === evt.payload.bot_id);
    if (target) {
      target.busy = Boolean(evt.payload.busy);
      target.pi_running = Boolean(evt.payload.pi_running);
      target.active_tool = evt.payload.active_tool || '';
    }
    void refreshSystemStatus();
  } else if (evt.type === 'channels.changed') {
    void Promise.all([api.listChannels(), api.systemStatus()]).then(([chs, st]) => {
      channels.value = chs;
      systemStatus.value = st;
    });
  } else if (
    evt.type === 'bots.changed' ||
    evt.type === 'agents.changed' ||
    evt.type === 'conversation.updated'
  ) {
    void Promise.all([
      api.listBots(),
      api.listConversations('group'),
      api.listConnectors(),
      api.listChannels(),
      api.listAgents(),
    ]).then(([b, g, c, chs, a]) => {
      bots.value = b;
      groups.value = g;
      connectors.value = c;
      channels.value = chs;
      agents.value = a;
    });
  }
}

function onGlobalKeydown(e: KeyboardEvent) {
  if ((e.metaKey || e.ctrlKey) && e.key === ',') {
    e.preventDefault();
    if (viewMode.value === 'settings') {
      viewMode.value = 'chat';
    } else {
      openSettings();
    }
  }
}

onMounted(() => {
  void refreshAll();
  void rescanAgents();
  unsubGlobal = subscribeSSE('/api/events/stream', onGlobalEvent);
  window.addEventListener('keydown', onGlobalKeydown);
});

onUnmounted(() => {
  if (unsubGlobal) {
    unsubGlobal();
    unsubGlobal = null;
  }
  window.removeEventListener('keydown', onGlobalKeydown);
});
</script>

<template>
  <NConfigProvider :theme="naiveTheme" :theme-overrides="naiveOverrides">
    <NMessageProvider>
      <NDialogProvider>
        <div class="kb-shell">
          <!-- Home: Authentic Grok Bot Conversation Workspace (NO config nav exposed on home) -->
          <ChatView
            v-show="viewMode === 'chat'"
            :bots="bots"
            :groups="groups"
            :models="models"
            :skills="skills"
            :mcps="mcps"
            :connectors="connectors"
            :channels="channels"
            :agents="agents"
            :system-status="systemStatus"
            :theme-mode="themeMode"
            @refresh-all="refreshAll"
            @open-settings="openSettings"
            @toggle-theme="toggleThemeMode"
          />

          <!-- Dedicated Settings Center (entered ONLY via bottom-left Settings button / Cmd+,) -->
          <SettingsCenterView
            v-if="viewMode === 'settings'"
            v-model:active-tab="settingsTab"
            :bots="bots"
            :models="models"
            :skills="skills"
            :mcps="mcps"
            :connectors="connectors"
            :connector-catalog="connectorCatalog"
            :channels="channels"
            :channel-catalog="channelCatalog"
            :agents="agents"
            :agent-presets="agentPresets"
            :agent-detections="agentDetections"
            :system-status="systemStatus"
            :theme-mode="themeMode"
            @back="viewMode = 'chat'"
            @changed="refreshAll"
            @refresh-status="refreshSystemStatus"
            @rescan-agents="rescanAgents"
            @toggle-theme="toggleThemeMode"
          />
        </div>
      </NDialogProvider>
    </NMessageProvider>
  </NConfigProvider>
</template>

<style scoped>
.kb-shell {
  width: 100vw;
  height: 100vh;
  height: 100dvh;
  overflow: hidden;
  background: var(--kb-bg-canvas);
  display: flex;
  flex-direction: column;
}
</style>
