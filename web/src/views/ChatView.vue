<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue';
import {
  NAlert,
  NButton,
  NEmpty,
  NInput,
  NModal,
  NPopconfirm,
  NSpace,
  NTag,
  NTooltip,
  useMessage,
} from 'naive-ui';
import { api, subscribeSSE, type SSEEvent } from '../api/client';
import BotAvatar from '../components/BotAvatar.vue';
import AgentIcon from '../components/AgentIcon.vue';
import AgentRunCard from '../components/AgentRunCard.vue';
import MarkdownView from '../components/MarkdownView.vue';
import ToolCallCard from '../components/ToolCallCard.vue';
import WorkspaceDrawer from '../components/WorkspaceDrawer.vue';
import BotEditorModal from '../components/BotEditorModal.vue';
import GroupEditorModal from '../components/GroupEditorModal.vue';
import type { SettingsTab } from './SettingsCenterView.vue';
import type {
  AgentPermissionPrompt,
  AgentRun,
  AgentRunEvent,
  Attachment,
  Bot,
  Connector,
  Conversation,
  IMChannel,
  MCPServer,
  Message,
  ModelProfile,
  Skill,
  SystemStatus,
  ToolCall,
  WorkerAgent,
} from '../types';
import { formatBytes, formatChatDateDivider, formatTimeShort } from '../utils/markdown';

const props = defineProps<{
  bots: Bot[];
  groups: Conversation[];
  models: ModelProfile[];
  skills: Skill[];
  mcps: MCPServer[];
  connectors: Connector[];
  channels?: IMChannel[];
  agents: WorkerAgent[];
  systemStatus: SystemStatus | null;
  themeMode?: 'light' | 'dark';
}>();

const emit = defineEmits<{
  refreshAll: [];
  openSettings: [tab?: SettingsTab];
  toggleTheme: [];
}>();

const toast = useMessage();

// Sidebar & mobile drawer state
const sidebarCollapsed = ref(false);
const mobileSidebarOpen = ref(false);
const searchOpen = ref(false);
const searchQuery = ref('');
const searchInputEl = ref<HTMLInputElement | null>(null);
const sidebarScrollEl = ref<HTMLElement | null>(null);
const sidebarMoreBelow = ref(false);

// Editable local user profile display name (persisted in localStorage, exact Grok Bot bottom-left UX)
const savedUserName =
  typeof window !== 'undefined' ? window.localStorage.getItem('kikobot.userName') || '' : '';
const userName = ref(savedUserName);
const editingName = ref(false);
const nameDraft = ref(savedUserName);
const nameInputEl = ref<HTMLInputElement | null>(null);

const userInitial = computed(() => {
  const clean = userName.value.trim();
  if (!clean) return 'K';
  return Array.from(clean)[0]!.toUpperCase();
});

function startEditName() {
  nameDraft.value = userName.value;
  editingName.value = true;
  void nextTick(() => {
    nameInputEl.value?.focus();
    nameInputEl.value?.select();
  });
}

function commitUserName() {
  userName.value = nameDraft.value.trim();
  editingName.value = false;
  if (typeof window !== 'undefined') {
    window.localStorage.setItem('kikobot.userName', userName.value);
  }
}

function toggleSearch() {
  searchOpen.value = !searchOpen.value;
  if (searchOpen.value) {
    void nextTick(() => searchInputEl.value?.focus());
  } else {
    searchQuery.value = '';
  }
}

// Popovers
const botMenuOpen = ref(false);
const plusMenuOpen = ref(false);

// Active conversation state
const activeConvId = ref('');
const activeConv = ref<Conversation | null>(null);
const botTopics = ref<Conversation[]>([]);
const messages = ref<Message[]>([]);
const agentRuns = ref<AgentRun[]>([]);
const pendingPermissions = ref<Record<string, AgentPermissionPrompt>>({});
const convBusy = ref(false);
const loadingMessages = ref(false);
const steeredHint = ref('');
const copiedMsgId = ref('');
const unreadBotIds = ref<Record<string, boolean>>({});

// Scroll state
const timelineEl = ref<HTMLElement | null>(null);
const showScrollDown = ref(false);

// Composer state
const draftText = ref('');
const selectedAgent = ref<WorkerAgent | null>(null);
const pendingAttachments = ref<Attachment[]>([]);
const sending = ref(false);
const dragOver = ref(false);
const composerInput = ref<HTMLTextAreaElement | null>(null);
const fileInput = ref<HTMLInputElement | null>(null);
const wsDrawerRef = ref<InstanceType<typeof WorkspaceDrawer> | null>(null);

// Native browser voice dictation (SpeechRecognition / webkitSpeechRecognition)
const listening = ref(false);
let speechRec: any = null;

function toggleDictation() {
  if (listening.value && speechRec) {
    try {
      speechRec.stop();
    } catch {
      // ignore
    }
    listening.value = false;
    return;
  }
  const SR =
    (window as any).SpeechRecognition || (window as any).webkitSpeechRecognition;
  if (!SR) {
    toast.info('当前浏览器暂不支持原生语音听写，请直接输入文字');
    return;
  }
  try {
    const rec = new SR();
    rec.lang = 'zh-CN';
    rec.interimResults = false;
    rec.maxAlternatives = 1;
    rec.onresult = (event: any) => {
      const transcript = event?.results?.[0]?.[0]?.transcript || '';
      if (transcript.trim()) {
        draftText.value = draftText.value
          ? `${draftText.value.trimEnd()} ${transcript.trim()}`
          : transcript.trim();
        void nextTick(() => {
          resizeComposer();
          composerInput.value?.focus();
        });
      }
    };
    rec.onerror = () => {
      listening.value = false;
    };
    rec.onend = () => {
      listening.value = false;
    };
    speechRec = rec;
    listening.value = true;
    rec.start();
  } catch {
    listening.value = false;
    toast.info('无法启动语音听写，请检查麦克风权限');
  }
}

// Group @mention popup state
const mentionOpen = ref(false);
const mentionFilter = ref('');
const mentionStartIdx = ref(-1);

// Right inspector drawer (default closed, toggled via top-right floating pill)
const rightOpen = ref(false);
const rightTab = ref<'files' | 'info'>('files');

// Modals
const botModalShow = ref(false);
const editingBot = ref<Bot | null>(null);
const groupModalShow = ref(false);
const editingGroup = ref<Conversation | null>(null);
const renameModalShow = ref(false);
const renameTargetId = ref('');
const renameDraft = ref('');

// Thinking expansion map
const expandedThink = ref<Record<string, boolean>>({});

let unsubConvSSE: (() => void) | null = null;
let loadGen = 0;

const brandMarkSrc = computed(() =>
  props.themeMode === 'light' ? '/brand/mark-light.svg?v=2' : '/brand/mark.svg?v=2',
);

// Primary pinned Bot (hero rounded-square tile at top center of sidebar, like Bailey)
const primaryBot = computed<Bot | null>(
  () => props.bots.find((b) => b.is_default) || props.bots[0] || null,
);

const filteredBots = computed(() => {
  const q = searchQuery.value.trim().toLowerCase();
  if (!q) return props.bots;
  return props.bots.filter(
    (b) => b.name.toLowerCase().includes(q) || b.role.toLowerCase().includes(q),
  );
});

const otherBots = computed(() => {
  const pid = primaryBot.value?.id;
  return filteredBots.value.filter((b) => b.id !== pid);
});

const showPinnedHero = computed(() => {
  if (!primaryBot.value) return false;
  const q = searchQuery.value.trim().toLowerCase();
  if (!q) return true;
  return (
    primaryBot.value.name.toLowerCase().includes(q) ||
    primaryBot.value.role.toLowerCase().includes(q)
  );
});

const filteredGroups = computed(() => {
  const q = searchQuery.value.trim().toLowerCase();
  if (!q) return props.groups;
  return props.groups.filter((g) => g.title.toLowerCase().includes(q));
});

// Extra non-primary topics for the active bot (e.g. IM-synced chats or user-created threads)
const secondaryTopics = computed(() => {
  if (!activeBot.value || botTopics.value.length <= 1) return [];
  const primaryId = activeBot.value.primary_conversation_id;
  return botTopics.value.filter((t) => t.id !== primaryId);
});

const activeBot = computed(() => {
  if (!activeConv.value || activeConv.value.kind !== 'direct') return null;
  return props.bots.find((b) => b.id === activeConv.value!.bot_id) || null;
});

const effectiveModel = computed(() => {
  if (!activeBot.value) return props.models.find((m) => m.is_default) || props.models[0] || null;
  if (activeBot.value.model_id) {
    const found = props.models.find((m) => m.id === activeBot.value!.model_id);
    if (found) return found;
  }
  return props.models.find((m) => m.is_default) || props.models[0] || null;
});

const botAuthorizedAgents = computed<WorkerAgent[]>(() => {
  const bot = activeBot.value;
  const enabled = props.agents.filter((a) => a.enabled);
  if (!bot) return enabled;
  if (bot.dispatch_mode === 'self_only') return [];
  if (bot.agent_scope === 'selected') {
    const set = new Set(bot.agent_ids || []);
    return enabled.filter((a) => set.has(a.id));
  }
  return enabled;
});

const needsSetupDot = computed(() => {
  if (props.models.length === 0) return true;
  if (props.systemStatus && (!props.systemStatus.node_ok || !props.systemStatus.pi_ok)) return true;
  return false;
});

const connectedConnectorCount = computed(
  () => props.connectors.filter((c) => c.enabled && c.status === 'connected').length,
);

const isEmptyWelcome = computed(
  () => Boolean(activeConv.value) && messages.value.length === 0 && !loadingMessages.value,
);

const canSend = computed(
  () => Boolean(draftText.value.trim() || pendingAttachments.value.length > 0) && !sending.value,
);

const groupMembers = computed(() => {
  if (!activeConv.value || activeConv.value.kind !== 'group') return [];
  const ids = activeConv.value.member_bot_ids || [];
  return ids
    .map((id) => props.bots.find((b) => b.id === id))
    .filter((b): b is Bot => Boolean(b));
});

const mentionCandidates = computed(() => {
  if (!activeConv.value || activeConv.value.kind !== 'group') return [];
  const q = mentionFilter.value.trim().toLowerCase();
  const list: Array<{ id: string; name: string; role: string; avatar?: string; isAll?: boolean }> = [
    { id: '__all__', name: '所有人', role: `唤醒全部 ${groupMembers.value.length} 位 Bot`, isAll: true },
    ...groupMembers.value.map((b) => ({
      id: b.id,
      name: b.name,
      role: b.role || '独立 Pi Bot',
      avatar: b.avatar,
    })),
  ];
  if (!q) return list;
  return list.filter((item) => item.name.toLowerCase().includes(q));
});

const starterPrompts = computed(() => {
  if (activeConv.value?.kind === 'group') {
    const first = groupMembers.value[0]?.name || 'Kiko';
    return [
      `@${first} 看看共享工作目录里的文件`,
      '@所有人 介绍各自的分工',
      '制定一份可执行计划',
    ];
  }
  if (botAuthorizedAgents.value.length > 0) {
    const firstAgent = botAuthorizedAgents.value[0]!.name;
    return [
      '看看当前工作目录的文件',
      `让 ${firstAgent} 分析当前代码结构`,
      '写一个 Python 自动化脚本并运行',
    ];
  }
  return ['看看当前工作目录的文件', '写一个 Python 脚本并测试', '整理一份结构化工作计划'];
});

// Date divider + iMessage bubble grouping helpers
function parseTs(iso?: string): number {
  if (!iso) return 0;
  const t = new Date(iso).getTime();
  return Number.isNaN(t) ? 0 : t;
}

function shouldShowDateDivider(idx: number): boolean {
  const cur = messages.value[idx];
  if (!cur) return false;
  if (idx === 0) return true;
  const prev = messages.value[idx - 1];
  if (!prev) return true;
  return parseTs(cur.created_at) - parseTs(prev.created_at) >= 15 * 60 * 1000;
}

function isSameSenderAsPrev(idx: number): boolean {
  if (idx <= 0 || shouldShowDateDivider(idx)) return false;
  const cur = messages.value[idx]!;
  const prev = messages.value[idx - 1]!;
  if (cur.role !== prev.role) return false;
  if (cur.role === 'assistant' && cur.sender_bot_id !== prev.sender_bot_id) return false;
  return parseTs(cur.created_at) - parseTs(prev.created_at) < 10 * 60 * 1000;
}

function isSameSenderAsNext(idx: number): boolean {
  if (idx >= messages.value.length - 1 || shouldShowDateDivider(idx + 1)) return false;
  const cur = messages.value[idx]!;
  const next = messages.value[idx + 1]!;
  if (cur.role !== next.role) return false;
  if (cur.role === 'assistant' && cur.sender_bot_id !== next.sender_bot_id) return false;
  return parseTs(next.created_at) - parseTs(cur.created_at) < 10 * 60 * 1000;
}

function hasWideContent(msg: Message): boolean {
  if (runsForMessage(msg.id).length > 0) return true;
  const txt = msg.content || '';
  if (txt.includes('```') || txt.includes('\n|') || txt.startsWith('|')) return true;
  return false;
}

function stripPreviewMarkdown(raw?: string): string {
  if (!raw) return '';
  return raw
    .replace(/^[^:：]{1,20}[:：]\s*/, '')
    .replace(/[`*_#>\[\]]/g, '')
    .replace(/\s+/g, ' ')
    .trim();
}

function runsForMessage(msgId: string): AgentRun[] {
  return agentRuns.value.filter((r) => r.message_id === msgId);
}

const orphanAgentRuns = computed(() => {
  const msgIds = new Set(messages.value.map((m) => m.id));
  return agentRuns.value.filter((r) => !r.message_id || !msgIds.has(r.message_id));
});

function visibleToolCalls(msg: Message): ToolCall[] {
  const tcs = msg.tool_calls || [];
  const hasRuns = runsForMessage(msg.id).length > 0;
  if (!hasRuns) return tcs;
  return tcs.filter(
    (tc) =>
      tc.tool_name !== 'dispatch_to_agent' && tc.tool_name !== 'dispatch_parallel_agents',
  );
}

function dispatchModeLabel(mode?: string): string {
  if (mode === 'prefer_agent') return '主力 Agent 优先';
  if (mode === 'self_only') return '仅 Bot 自身完成';
  return '智能自主分配';
}

function resizeComposer() {
  const el = composerInput.value;
  if (!el) return;
  el.style.height = 'auto';
  const next = Math.max(22, Math.min(el.scrollHeight, 160));
  el.style.height = `${next}px`;
}

watch(draftText, () => {
  void nextTick(resizeComposer);
});

function openCreateBot() {
  botMenuOpen.value = false;
  plusMenuOpen.value = false;
  editingBot.value = null;
  botModalShow.value = true;
}

function openEditBot(bot: Bot) {
  botMenuOpen.value = false;
  editingBot.value = bot;
  botModalShow.value = true;
}

function openCreateGroup() {
  botMenuOpen.value = false;
  editingGroup.value = null;
  groupModalShow.value = true;
}

function openEditGroup(group: Conversation) {
  botMenuOpen.value = false;
  editingGroup.value = group;
  groupModalShow.value = true;
}

async function selectBot(bot: Bot) {
  mobileSidebarOpen.value = false;
  botMenuOpen.value = false;
  delete unreadBotIds.value[bot.id];
  const topics = await api.listBotTopics(bot.id);
  botTopics.value = topics;
  const target = bot.primary_conversation_id || topics[0]?.id;
  if (target) {
    await openConversation(target);
  }
}

async function createTopicForActiveBot() {
  if (!activeBot.value) return;
  mobileSidebarOpen.value = false;
  botMenuOpen.value = false;
  const title = `话题 ${botTopics.value.length + 1}`;
  const created = await api.createBotTopic(activeBot.value.id, title);
  botTopics.value = [created, ...botTopics.value];
  await openConversation(created.id);
  void nextTick(() => composerInput.value?.focus());
}

function openRenameTopic(topic: Conversation) {
  botMenuOpen.value = false;
  renameTargetId.value = topic.id;
  renameDraft.value = topic.title;
  renameModalShow.value = true;
}

async function deleteTopic(topic: Conversation) {
  if (!activeBot.value) return;
  await api.deleteConversation(topic.id);
  toast.success('已删除话题');
  await selectBot(activeBot.value);
}

async function submitTopicRename() {
  if (!renameTargetId.value || !renameDraft.value.trim()) return;
  const updated = await api.updateConversation(renameTargetId.value, {
    title: renameDraft.value.trim(),
  });
  if (activeConv.value?.id === updated.id) {
    activeConv.value = updated;
  }
  if (activeBot.value) {
    botTopics.value = await api.listBotTopics(activeBot.value.id);
  }
  renameModalShow.value = false;
  toast.success('已重命名话题');
}

async function openConversation(convId: string) {
  if (!convId) return;
  mobileSidebarOpen.value = false;
  botMenuOpen.value = false;
  const gen = ++loadGen;
  activeConvId.value = convId;
  loadingMessages.value = true;
  steeredHint.value = '';
  mentionOpen.value = false;
  pendingPermissions.value = {};
  showScrollDown.value = false;

  if (unsubConvSSE) {
    unsubConvSSE();
    unsubConvSSE = null;
  }

  try {
    const [convRes, msgRes, runsRes] = await Promise.all([
      api.getConversation(convId),
      api.listMessages(convId, 200),
      api.listAgentRuns(convId, 200),
    ]);
    if (gen !== loadGen) return;
    activeConv.value = convRes.conversation;
    convBusy.value = convRes.busy || msgRes.busy;
    messages.value = msgRes.items;
    agentRuns.value = runsRes;

    if (convRes.conversation.kind === 'direct') {
      botTopics.value = await api.listBotTopics(convRes.conversation.bot_id);
      delete unreadBotIds.value[convRes.conversation.bot_id];
    } else {
      botTopics.value = [];
    }

    unsubConvSSE = subscribeSSE(
      `/api/conversations/${encodeURIComponent(convId)}/stream`,
      handleConvEvent,
    );
    loadingMessages.value = false;
    await nextTick();
    scrollToBottom(true);
    setTimeout(() => scrollToBottom(true), 60);
  } catch (e) {
    if (gen === loadGen) {
      toast.error(e instanceof Error ? e.message : '加载对话失败');
    }
  } finally {
    if (gen === loadGen) {
      loadingMessages.value = false;
    }
  }
}

function handleConvEvent(evt: SSEEvent) {
  switch (evt.type) {
    case 'ready':
      if (evt.payload && typeof evt.payload.busy === 'boolean') {
        convBusy.value = evt.payload.busy;
      }
      break;
    case 'run.status':
      if (evt.payload && typeof evt.payload.busy === 'boolean') {
        convBusy.value = evt.payload.busy;
        if (!evt.payload.busy) {
          steeredHint.value = '';
          wsDrawerRef.value?.refresh();
        }
      }
      break;
    case 'run.steered':
      steeredHint.value = '已实时插入引导';
      setTimeout(() => {
        steeredHint.value = '';
      }, 4000);
      break;
    case 'conversation.cleared':
      messages.value = [];
      agentRuns.value = [];
      pendingPermissions.value = {};
      convBusy.value = false;
      showScrollDown.value = false;
      break;
    case 'message.created': {
      const incoming = evt.payload as Message;
      if (!incoming?.id) return;
      if (!messages.value.some((m) => m.id === incoming.id)) {
        messages.value.push({
          ...incoming,
          attachments: incoming.attachments || [],
          mentions: incoming.mentions || [],
          tool_calls: incoming.tool_calls || [],
        });
        scrollToBottom(false);
      }
      break;
    }
    case 'message.delta': {
      const p = evt.payload as { message_id: string; content?: string; thinking?: string };
      const target = messages.value.find((m) => m.id === p.message_id);
      if (target) {
        if (typeof p.content === 'string') target.content = p.content;
        if (typeof p.thinking === 'string') target.thinking = p.thinking;
        scrollToBottom(false);
      }
      break;
    }
    case 'thinking.delta': {
      const p = evt.payload as { message_id: string; thinking?: string };
      const target = messages.value.find((m) => m.id === p.message_id);
      if (target && typeof p.thinking === 'string') {
        target.thinking = p.thinking;
        scrollToBottom(false);
      }
      break;
    }
    case 'tool.upsert': {
      const tc = evt.payload as ToolCall;
      const target = messages.value.find((m) => m.id === tc.message_id);
      if (target) {
        if (!target.tool_calls) target.tool_calls = [];
        const idx = target.tool_calls.findIndex((t) => t.id === tc.id);
        if (idx >= 0) {
          target.tool_calls[idx] = tc;
        } else {
          target.tool_calls.push(tc);
        }
        scrollToBottom(false);
      }
      break;
    }
    case 'message.updated': {
      const updated = evt.payload as Message;
      const idx = messages.value.findIndex((m) => m.id === updated.id);
      if (idx >= 0) {
        messages.value[idx] = {
          ...messages.value[idx]!,
          ...updated,
          tool_calls:
            updated.tool_calls && updated.tool_calls.length > 0
              ? updated.tool_calls
              : messages.value[idx]!.tool_calls || [],
        };
      }
      scrollToBottom(false);
      break;
    }
    case 'agent.run.started': {
      const incoming = evt.payload as AgentRun;
      if (!incoming?.id) return;
      const idx = agentRuns.value.findIndex((r) => r.id === incoming.id);
      if (idx >= 0) {
        agentRuns.value[idx] = { ...incoming, events: incoming.events || [] };
      } else {
        agentRuns.value.push({ ...incoming, events: incoming.events || [] });
      }
      scrollToBottom(false);
      break;
    }
    case 'agent.run.delta': {
      const p = evt.payload as { run_id: string; output?: string; thinking?: string };
      const target = agentRuns.value.find((r) => r.id === p.run_id);
      if (target) {
        if (typeof p.output === 'string') target.output_text = p.output;
        if (typeof p.thinking === 'string') target.thinking_text = p.thinking;
        scrollToBottom(false);
      }
      break;
    }
    case 'agent.run.tool': {
      const p = evt.payload as { run_id: string; events?: AgentRunEvent[] };
      const target = agentRuns.value.find((r) => r.id === p.run_id);
      if (target && Array.isArray(p.events)) {
        target.events = p.events;
        scrollToBottom(false);
      }
      break;
    }
    case 'agent.run.permission': {
      const perm = evt.payload as AgentPermissionPrompt;
      if (perm?.run_id) {
        pendingPermissions.value[perm.run_id] = perm;
        const target = agentRuns.value.find((r) => r.id === perm.run_id);
        if (target) target.status = 'waiting_permission';
        scrollToBottom(true);
      }
      break;
    }
    case 'agent.run.permission_resolved': {
      const p = evt.payload as { run_id: string; events?: AgentRunEvent[] };
      if (p?.run_id) {
        delete pendingPermissions.value[p.run_id];
        const target = agentRuns.value.find((r) => r.id === p.run_id);
        if (target) {
          if (target.status === 'waiting_permission') target.status = 'running';
          if (Array.isArray(p.events)) target.events = p.events;
        }
      }
      break;
    }
    case 'agent.run.completed': {
      const done = evt.payload as AgentRun;
      if (!done?.id) return;
      delete pendingPermissions.value[done.id];
      const idx = agentRuns.value.findIndex((r) => r.id === done.id);
      if (idx >= 0) {
        agentRuns.value[idx] = { ...agentRuns.value[idx]!, ...done };
      } else {
        agentRuns.value.push(done);
      }
      wsDrawerRef.value?.refresh();
      scrollToBottom(false);
      break;
    }
  }
}

async function handleCancelAgentRun(runId: string) {
  try {
    await api.cancelAgentRun(runId);
    toast.info('已发送取消指令');
  } catch (e) {
    toast.error(e instanceof Error ? e.message : '取消失败');
  }
}

async function handleResolvePermission(payload: {
  runId: string;
  requestId: string;
  optionId: string;
  cancelled: boolean;
}) {
  try {
    await api.resolveAgentPermission(payload.runId, {
      request_id: payload.requestId,
      option_id: payload.optionId,
      cancelled: payload.cancelled,
    });
    delete pendingPermissions.value[payload.runId];
  } catch (e) {
    toast.error(e instanceof Error ? e.message : '提交授权决定失败');
  }
}

async function clearCurrentConversation() {
  if (!activeConvId.value) return;
  botMenuOpen.value = false;
  try {
    await api.clearConversation(activeConvId.value);
    messages.value = [];
    agentRuns.value = [];
    pendingPermissions.value = {};
    showScrollDown.value = false;
    toast.success('已清空对话并重置上下文');
    emit('refreshAll');
  } catch (e) {
    toast.error(e instanceof Error ? e.message : '清空失败');
  }
}

async function sendCurrentMessage(overrideText?: string) {
  if (!activeConvId.value) return;
  let text = (overrideText ?? draftText.value).trim();
  if (!text && pendingAttachments.value.length === 0) return;

  if (overrideText === undefined && selectedAgent.value && text) {
    const agName = selectedAgent.value.name;
    if (!text.toLowerCase().includes(agName.toLowerCase())) {
      text = `请安排 ${agName} 完成以下任务：\n${text}`;
    }
  }

  sending.value = true;
  const atts = [...pendingAttachments.value];
  const prevDraft = draftText.value;
  if (overrideText === undefined) {
    draftText.value = '';
    pendingAttachments.value = [];
    void nextTick(resizeComposer);
  }
  mentionOpen.value = false;
  plusMenuOpen.value = false;

  try {
    const res = await api.sendMessage(activeConvId.value, {
      text,
      attachments: atts,
    });
    if (res.mode === 'steered') {
      steeredHint.value = '已实时插入引导';
    }
    scrollToBottom(true);
  } catch (e) {
    toast.error(e instanceof Error ? e.message : '发送失败');
    if (overrideText === undefined) {
      draftText.value = prevDraft;
      pendingAttachments.value = atts;
    }
  } finally {
    sending.value = false;
  }
}

async function stopActiveRun() {
  if (!activeConvId.value) return;
  try {
    await api.stopConversation(activeConvId.value);
    toast.info('已停止执行');
  } catch (e) {
    toast.error(e instanceof Error ? e.message : '停止失败');
  }
}

async function copyMessageContent(msg: Message) {
  const text = msg.content || msg.error_text || '';
  if (!text) return;
  try {
    await navigator.clipboard.writeText(text);
    copiedMsgId.value = msg.id;
    setTimeout(() => {
      if (copiedMsgId.value === msg.id) copiedMsgId.value = '';
    }, 1600);
  } catch {
    toast.info('复制失败，请手动选中');
  }
}

function retryFromMessage(msg: Message) {
  const idx = messages.value.findIndex((m) => m.id === msg.id);
  if (idx <= 0) return;
  for (let i = idx - 1; i >= 0; i--) {
    const prev = messages.value[i];
    if (prev && prev.role === 'user' && prev.content.trim()) {
      void sendCurrentMessage(prev.content);
      return;
    }
  }
}

function pickAgentForComposer(ag: WorkerAgent) {
  selectedAgent.value = selectedAgent.value?.id === ag.id ? null : ag;
  plusMenuOpen.value = false;
  botMenuOpen.value = false;
  void nextTick(() => composerInput.value?.focus());
}

function handleComposerKeydown(e: KeyboardEvent) {
  if (mentionOpen.value && e.key === 'Escape') {
    mentionOpen.value = false;
    e.preventDefault();
    return;
  }
  if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
    if (mentionOpen.value && mentionCandidates.value.length > 0) {
      e.preventDefault();
      insertMention(mentionCandidates.value[0]!.name);
      return;
    }
    e.preventDefault();
    void sendCurrentMessage();
  }
}

function handleComposerInput() {
  resizeComposer();
  if (activeConv.value?.kind !== 'group') {
    mentionOpen.value = false;
    return;
  }
  const el = composerInput.value;
  if (!el) return;
  const pos = el.selectionStart ?? draftText.value.length;
  const before = draftText.value.slice(0, pos);
  const atIdx = before.lastIndexOf('@');
  if (atIdx >= 0 && (atIdx === 0 || /\s/.test(before[atIdx - 1]!))) {
    const query = before.slice(atIdx + 1);
    if (!/\s/.test(query)) {
      mentionStartIdx.value = atIdx;
      mentionFilter.value = query;
      mentionOpen.value = true;
      return;
    }
  }
  mentionOpen.value = false;
}

function insertMention(name: string) {
  const el = composerInput.value;
  const pos = el?.selectionStart ?? draftText.value.length;
  if (mentionStartIdx.value >= 0 && mentionOpen.value) {
    draftText.value =
      draftText.value.slice(0, mentionStartIdx.value) + `@${name} ` + draftText.value.slice(pos);
  } else {
    const sep = draftText.value && !draftText.value.endsWith(' ') ? ' ' : '';
    draftText.value = `${draftText.value}${sep}@${name} `;
  }
  mentionOpen.value = false;
  plusMenuOpen.value = false;
  mentionStartIdx.value = -1;
  void nextTick(() => composerInput.value?.focus());
}

function insertWorkspacePath(relPath: string) {
  const sep = draftText.value && !draftText.value.endsWith(' ') ? ' ' : '';
  draftText.value = `${draftText.value}${sep}\`${relPath}\` `;
  composerInput.value?.focus();
}

async function uploadFiles(files: File[]) {
  if (!activeConvId.value || !files.length) return;
  for (const f of files) {
    try {
      const att = await api.uploadFile(activeConvId.value, f);
      pendingAttachments.value.push(att);
    } catch (e) {
      toast.error(`上传 ${f.name} 失败：${e instanceof Error ? e.message : '未知错误'}`);
    }
  }
  wsDrawerRef.value?.refresh();
}

function onFileChange(e: Event) {
  const input = e.target as HTMLInputElement;
  const files = input.files ? Array.from(input.files) : [];
  input.value = '';
  plusMenuOpen.value = false;
  void uploadFiles(files);
}

function onDropFiles(e: DragEvent) {
  dragOver.value = false;
  const files = e.dataTransfer?.files ? Array.from(e.dataTransfer.files) : [];
  if (files.length) {
    void uploadFiles(files);
  }
}

function onTimelineScroll() {
  const el = timelineEl.value;
  if (!el) return;
  showScrollDown.value = el.scrollHeight - el.scrollTop - el.clientHeight > 220;
}

function onSidebarScroll() {
  const el = sidebarScrollEl.value;
  if (!el) return;
  sidebarMoreBelow.value = el.scrollHeight - el.scrollTop - el.clientHeight > 28;
}

function scrollSidebarDown() {
  const el = sidebarScrollEl.value;
  if (!el) return;
  el.scrollTo({ top: el.scrollTop + 260, behavior: 'smooth' });
}

function scrollToBottom(force: boolean) {
  void nextTick(() => {
    const el = timelineEl.value;
    if (!el) return;
    const nearBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 180;
    if (force || nearBottom) {
      el.scrollTop = el.scrollHeight;
      showScrollDown.value = false;
    }
  });
}

function onMarkdownImgError(e: Event) {
  const target = e.target as HTMLElement | null;
  if (!target || target.tagName !== 'IMG') return;
  const img = target as HTMLImageElement;
  if (img.dataset.handledError) return;
  img.dataset.handledError = '1';
  const rawSrc = img.getAttribute('src') || '';
  const match = rawSrc.match(/[?&]path=([^&]+)/);
  const label = match ? decodeURIComponent(match[1]!) : img.alt || '图片';
  const chip = document.createElement('span');
  chip.className = 'gb-broken-img-chip';
  chip.textContent = label;
  const parent = img.parentElement;
  if (parent && parent.classList.contains('kb-md-img-link')) {
    parent.replaceWith(chip);
  } else {
    img.replaceWith(chip);
  }
}

function onDocClick(e: MouseEvent) {
  const target = e.target as HTMLElement | null;
  if (!target) return;
  if (botMenuOpen.value && !target.closest('.gb-center-pill-wrap')) {
    botMenuOpen.value = false;
  }
  if (plusMenuOpen.value && !target.closest('.gb-composer-plus-anchor')) {
    plusMenuOpen.value = false;
  }
}

function onDocKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    botMenuOpen.value = false;
    plusMenuOpen.value = false;
    if (searchOpen.value && document.activeElement === searchInputEl.value) {
      searchOpen.value = false;
      searchQuery.value = '';
    }
  }
}

function onBotSaved(bot: Bot, created: boolean) {
  emit('refreshAll');
  if (created) {
    void selectBot(bot);
  } else if (activeConv.value?.kind === 'direct' && activeConv.value.bot_id === bot.id) {
    void openConversation(activeConv.value.id);
  }
}

function onBotDeleted(botId: string) {
  emit('refreshAll');
  if (activeConv.value?.bot_id === botId) {
    const kiko = props.bots.find((b) => b.is_default) || props.bots[0];
    if (kiko) void selectBot(kiko);
  }
}

function onGroupSaved(conv: Conversation, created: boolean) {
  emit('refreshAll');
  if (created || activeConvId.value === conv.id) {
    void openConversation(conv.id);
  }
}

function onGroupDeleted(convId: string) {
  emit('refreshAll');
  if (activeConvId.value === convId) {
    const kiko = props.bots.find((b) => b.is_default) || props.bots[0];
    if (kiko) void selectBot(kiko);
  }
}

// Track background bots that finish updating while user is viewing another bot
watch(
  () => props.bots.map((b) => `${b.id}:${b.last_active_at || ''}`),
  (next, prev) => {
    if (!prev || prev.length === 0) return;
    const prevMap = new Map(prev.map((s) => s.split(':') as [string, string]));
    for (const b of props.bots) {
      const oldTs = prevMap.get(b.id);
      if (
        oldTs !== undefined &&
        oldTs !== (b.last_active_at || '') &&
        activeBot.value?.id !== b.id
      ) {
        unreadBotIds.value[b.id] = true;
      }
    }
  },
);

watch(
  () => props.bots,
  (list) => {
    if (!activeConvId.value && list.length > 0) {
      const kiko = list.find((b) => b.is_default) || list[0]!;
      void selectBot(kiko);
    }
    void nextTick(onSidebarScroll);
  },
  { immediate: true },
);

onMounted(() => {
  if (!activeConvId.value && props.bots.length > 0) {
    const kiko = props.bots.find((b) => b.is_default) || props.bots[0]!;
    void selectBot(kiko);
  }
  document.addEventListener('click', onDocClick);
  document.addEventListener('keydown', onDocKeydown);
  void nextTick(onSidebarScroll);
});

onUnmounted(() => {
  if (unsubConvSSE) {
    unsubConvSSE();
    unsubConvSSE = null;
  }
  document.removeEventListener('click', onDocClick);
  document.removeEventListener('keydown', onDocKeydown);
});
</script>

<template>
  <div class="gb-app">
    <!-- Mobile backdrop -->
    <div
      v-if="mobileSidebarOpen"
      class="gb-mobile-backdrop"
      @click="mobileSidebarOpen = false"
    />

    <!-- ==================== LEFT SIDEBAR (#0E0E0E, exact Grok Bot roster) ==================== -->
    <aside
      class="gb-sidebar"
      :class="{ collapsed: sidebarCollapsed, 'mobile-open': mobileSidebarOpen }"
    >
      <!-- Top Bar: Collapse + KikoBot Brand Lockup on left, Search + Plus circles on right -->
      <div class="gb-sb-top">
        <div class="gb-sb-top-left">
          <NTooltip placement="right">
            <template #trigger>
              <button
                type="button"
                class="gb-sb-collapse"
                aria-label="收起侧栏"
                @click="sidebarCollapsed = !sidebarCollapsed"
              >
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
                  <rect x="3" y="4" width="18" height="16" rx="2.5" />
                  <line x1="9" y1="4" x2="9" y2="20" />
                </svg>
              </button>
            </template>
            收起侧栏
          </NTooltip>

          <button
            type="button"
            class="gb-sb-brand"
            title="回到 Kiko 主对话"
            @click="primaryBot && selectBot(primaryBot)"
          >
            <img :src="brandMarkSrc" alt="KikoBot" class="gb-sb-brand-logo" />
            <span class="gb-sb-brand-name">KikoBot</span>
          </button>
        </div>

        <div class="gb-sb-top-btns">
          <NTooltip placement="bottom">
            <template #trigger>
              <button
                type="button"
                class="gb-sb-circle"
                :class="{ active: searchOpen }"
                aria-label="搜索 Bot"
                @click="toggleSearch"
              >
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9">
                  <circle cx="11" cy="11" r="6.5" />
                  <path d="m19.5 19.5-3.6-3.6" stroke-linecap="round" />
                </svg>
              </button>
            </template>
            搜索 Bot
          </NTooltip>

          <NTooltip placement="bottom">
            <template #trigger>
              <button
                type="button"
                class="gb-sb-circle"
                aria-label="新建 Bot"
                @click="openCreateBot"
              >
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                  <path d="M12 5.5v13M5.5 12h13" stroke-linecap="round" />
                </svg>
              </button>
            </template>
            新建 Bot
          </NTooltip>
        </div>
      </div>

      <!-- Expandable inline Search Input (hidden by default like Grok Bot) -->
      <div v-if="searchOpen" class="gb-sb-search-wrap">
        <div class="gb-sb-search-box">
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9">
            <circle cx="11" cy="11" r="6.5" />
            <path d="m19.5 19.5-3.6-3.6" stroke-linecap="round" />
          </svg>
          <input
            ref="searchInputEl"
            v-model="searchQuery"
            type="text"
            placeholder="搜索 Bot 或群聊…"
          />
          <button
            v-if="searchQuery"
            type="button"
            class="gb-sb-search-x"
            @click="searchQuery = ''"
          >
            ×
          </button>
        </div>
      </div>

      <!-- Scrollable Bot Roster -->
      <div class="gb-sb-scroll-wrap">
        <div ref="sidebarScrollEl" class="gb-sb-scroll" @scroll="onSidebarScroll">
          <!-- Centered Pinned Primary Bot Hero Tile (exact match to Bailey tile) -->
          <div
            v-if="showPinnedHero && primaryBot"
            class="gb-pinned-tile"
            :class="{
              active:
                activeConv?.kind === 'direct' &&
                activeConv.bot_id === primaryBot.id &&
                activeConv.id === (primaryBot.primary_conversation_id || activeConv.id),
            }"
            @click="selectBot(primaryBot)"
            @contextmenu.prevent="openEditBot(primaryBot)"
          >
            <button
              type="button"
              class="gb-tile-more"
              title="编辑 Bot"
              @click.stop="openEditBot(primaryBot)"
            >
              ⋯
            </button>
            <BotAvatar
              :name="primaryBot.name"
              :avatar="primaryBot.avatar"
              :is-default="primaryBot.is_default"
              :busy="primaryBot.busy"
              :show-star="true"
              size="xl"
            />
            <span class="gb-pinned-name">{{ primaryBot.name }}</span>
          </div>

          <!-- Other Bots Vertical Roster -->
          <div class="gb-roster">
            <div
              v-for="b in otherBots"
              :key="b.id"
              class="gb-roster-row"
              :class="{ active: activeConv?.kind === 'direct' && activeConv.bot_id === b.id }"
              @click="selectBot(b)"
              @contextmenu.prevent="openEditBot(b)"
            >
              <BotAvatar
                :name="b.name"
                :avatar="b.avatar"
                :is-default="b.is_default"
                :busy="b.busy"
                size="sm"
              />
              <div class="gb-roster-copy">
                <div class="gb-roster-name">{{ b.name }}</div>
                <div class="gb-roster-preview">
                  <span v-if="b.busy" class="gb-roster-live">
                    {{ b.active_tool ? `${b.active_tool}…` : '正在处理…' }}
                  </span>
                  <span v-else>{{ stripPreviewMarkdown(b.last_preview) || b.role || '开始对话' }}</span>
                </div>
              </div>
              <span
                v-if="b.busy || unreadBotIds[b.id]"
                class="gb-unread-dot"
                :class="{ pulsing: b.busy }"
              />
              <button
                type="button"
                class="gb-roster-more"
                title="编辑 Bot"
                @click.stop="openEditBot(b)"
              >
                ⋯
              </button>
            </div>

            <!-- Extra non-primary topics (e.g. synced IM chats or user-created threads) -->
            <div
              v-for="t in secondaryTopics"
              :key="t.id"
              class="gb-roster-row is-topic"
              :class="{ active: activeConvId === t.id }"
              @click="openConversation(t.id)"
            >
              <BotAvatar
                :name="t.title"
                avatar=""
                size="sm"
              />
              <div class="gb-roster-copy">
                <div class="gb-roster-name">{{ t.title }}</div>
                <div class="gb-roster-preview">
                  {{ stripPreviewMarkdown(t.last_message_preview) || `${activeBot?.name || 'Bot'} 的子话题` }}
                </div>
              </div>
              <button
                type="button"
                class="gb-roster-more"
                title="重命名话题"
                @click.stop="openRenameTopic(t)"
              >
                ✎
              </button>
            </div>

            <!-- Multi-bot Group Chats -->
            <div
              v-for="g in filteredGroups"
              :key="g.id"
              class="gb-roster-row"
              :class="{ active: activeConv?.kind === 'group' && activeConv.id === g.id }"
              @click="openConversation(g.id)"
              @contextmenu.prevent="openEditGroup(g)"
            >
              <span class="gb-grp-blob" aria-hidden="true">群</span>
              <div class="gb-roster-copy">
                <div class="gb-roster-name">{{ g.title }}</div>
                <div class="gb-roster-preview">
                  {{ stripPreviewMarkdown(g.last_message_preview) || `${g.member_bot_ids?.length || 0} 位 Bot 协作` }}
                </div>
              </div>
              <button
                type="button"
                class="gb-roster-more"
                title="群设置"
                @click.stop="openEditGroup(g)"
              >
                ⋯
              </button>
            </div>
          </div>
        </div>

        <!-- Bottom subtle fade & floating blue pill when list overflows -->
        <div class="gb-sb-fade" />
        <button
          v-if="sidebarMoreBelow"
          type="button"
          class="gb-sb-more-pill"
          @click="scrollSidebarDown"
        >
          ↓ 更多未读消息
        </button>
      </div>

      <!-- Pinned Bottom Footer (exact Grok Bot 2-row layout) -->
      <div class="gb-sb-foot">
        <div class="gb-name-row">
          <input
            v-if="editingName"
            ref="nameInputEl"
            v-model="nameDraft"
            type="text"
            class="gb-name-input"
            placeholder="输入你的名字"
            maxlength="24"
            @blur="commitUserName"
            @keyup.enter="commitUserName"
            @keyup.esc="editingName = false"
          />
          <button v-else type="button" class="gb-name-btn" @click="startEditName">
            <span>{{ userName || '输入你的名字' }}</span>
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
              <path d="M11 4H5a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2h13a2 2 0 0 0 2-2v-6" stroke-linecap="round" />
              <path d="M18.5 2.5a2.12 2.12 0 0 1 3 3L12 15l-4 1 1-4 9.5-9.5Z" stroke-linejoin="round" />
            </svg>
          </button>
        </div>

        <div class="gb-foot-bar">
          <NTooltip placement="top">
            <template #trigger>
              <button
                type="button"
                class="gb-user-circle"
                aria-label="打开配置中心"
                @click="emit('openSettings')"
              >
                {{ userInitial }}
              </button>
            </template>
            配置中心（⌘,）
          </NTooltip>

          <button
            type="button"
            class="gb-connect-pill"
            @click="emit('openSettings', 'connectors')"
          >
            连接应用
            <span v-if="connectedConnectorCount > 0" class="gb-connect-count">
              {{ connectedConnectorCount }}
            </span>
          </button>

          <NTooltip placement="top">
            <template #trigger>
              <button
                type="button"
                class="gb-blue-circle"
                aria-label="全部配置（Agent / 模型 / IM 渠道）"
                @click="emit('openSettings')"
              >
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.1">
                  <path d="M12 16V7M7.5 11.5 12 7l4.5 4.5" stroke-linecap="round" stroke-linejoin="round" />
                  <circle cx="12" cy="12" r="9" stroke-opacity="0.35" stroke-width="1.4" />
                </svg>
                <span v-if="needsSetupDot" class="gb-warn-dot" />
              </button>
            </template>
            配置中心 · Agent / 模型 / IM 渠道（⌘,）
          </NTooltip>
        </div>
      </div>
    </aside>

    <!-- ==================== MAIN CHAT CANVAS (#121212) ==================== -->
    <section
      class="gb-main"
      :class="{ 'is-drag-over': dragOver }"
      @dragover.prevent="dragOver = true"
      @dragleave.self="dragOver = false"
      @drop.prevent="onDropFiles"
    >
      <!-- Floating Overlay Top Bar (Messages scroll seamlessly beneath soft fade!) -->
      <header v-if="activeConv" class="gb-float-top">
        <!-- Left re-open sidebar circle (only when sidebar collapsed or on mobile) -->
        <div class="gb-ft-left">
          <button
            type="button"
            class="gb-glass-circle"
            :class="{ 'desktop-only-when-collapsed': !sidebarCollapsed }"
            aria-label="展开侧栏"
            @click="sidebarCollapsed ? (sidebarCollapsed = false) : (mobileSidebarOpen = true)"
          >
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
              <rect x="3" y="4" width="18" height="16" rx="2.5" />
              <line x1="9" y1="4" x2="9" y2="20" />
            </svg>
          </button>
        </div>

        <!-- Dead-Center Floating Bot Identity Pill (exact match to Bailey pill) -->
        <div class="gb-center-pill-wrap">
          <button
            type="button"
            class="gb-center-pill"
            :class="{ open: botMenuOpen }"
            @click.stop="botMenuOpen = !botMenuOpen"
          >
            <template v-if="activeConv.kind === 'direct' && activeBot">
              <BotAvatar
                :name="activeBot.name"
                :avatar="activeBot.avatar"
                :is-default="activeBot.is_default"
                :busy="activeBot.busy || convBusy"
                size="xs"
              />
              <span class="gb-cp-name">{{ activeBot.name }}</span>
              <span
                v-if="activeConv.title && activeConv.title !== '主对话'"
                class="gb-cp-topic"
              >
                · {{ activeConv.title }}
              </span>
            </template>
            <template v-else>
              <span class="gb-grp-blob gb-grp-blob--xs">群</span>
              <span class="gb-cp-name">{{ activeConv.title }}</span>
            </template>
          </button>

          <!-- Floating Popover Menu for Topics / Agents / Bot Settings / Clear -->
          <div v-if="botMenuOpen" class="gb-pop-menu gb-bot-pop" @click.stop>
            <div class="gb-pop-head">
              <div class="gb-pop-title">
                {{ activeConv.kind === 'direct' ? activeBot?.name : activeConv.title }}
              </div>
              <div class="gb-pop-sub">
                {{
                  effectiveModel
                    ? `模型：${effectiveModel.name}`
                    : '尚未配置模型'
                }}
                <template v-if="activeBot?.role"> · {{ activeBot.role }}</template>
              </div>
            </div>

            <!-- Topics list for Direct Bot -->
            <template v-if="activeConv.kind === 'direct' && activeBot">
              <div class="gb-pop-sec">
                <span>对话话题</span>
                <button type="button" class="gb-pop-link" @click="createTopicForActiveBot">
                  + 新话题
                </button>
              </div>
              <div class="gb-pop-topics">
                <div
                  v-for="t in botTopics"
                  :key="t.id"
                  class="gb-pop-topic"
                  :class="{ active: t.id === activeConvId }"
                  @click="openConversation(t.id)"
                >
                  <span class="gb-pt-name">{{ t.title }}</span>
                  <div class="gb-pt-acts" @click.stop>
                    <button type="button" title="重命名" @click="openRenameTopic(t)">✎</button>
                    <NPopconfirm v-if="botTopics.length > 1" @positive-click="deleteTopic(t)">
                      <template #trigger>
                        <button type="button" class="is-del" title="删除">×</button>
                      </template>
                      确定删除话题「{{ t.title }}」？
                    </NPopconfirm>
                  </div>
                </div>
              </div>

              <!-- Quick pick authorized Worker Agent -->
              <div v-if="botAuthorizedAgents.length > 0" class="gb-pop-sec">
                <span>干活的 Agent（点击指定）</span>
                <button
                  type="button"
                  class="gb-pop-link"
                  @click="
                    botMenuOpen = false;
                    emit('openSettings', 'agents');
                  "
                >
                  管理
                </button>
              </div>
              <div v-if="botAuthorizedAgents.length > 0" class="gb-pop-agents">
                <button
                  v-for="ag in botAuthorizedAgents"
                  :key="ag.id"
                  type="button"
                  class="gb-pop-ag-chip"
                  :class="{ active: selectedAgent?.id === ag.id }"
                  @click="pickAgentForComposer(ag)"
                >
                  <AgentIcon :preset="ag.preset" size="xs" />
                  <span>{{ ag.name }}</span>
                </button>
              </div>
            </template>

            <div class="gb-pop-divider" />

            <button
              type="button"
              class="gb-pop-item"
              @click="
                activeConv.kind === 'direct' && activeBot
                  ? openEditBot(activeBot)
                  : openEditGroup(activeConv)
              "
            >
              <span>{{ activeConv.kind === 'direct' ? '编辑 Bot 设定与工作目录' : '管理群成员与设置' }}</span>
            </button>
            <button type="button" class="gb-pop-item" @click="openCreateGroup">
              <span>新建多 Bot 协作群聊</span>
            </button>
            <button
              type="button"
              class="gb-pop-item"
              @click="
                botMenuOpen = false;
                emit('openSettings', 'channels');
              "
            >
              <span>IM 接入渠道（飞书 / 钉钉 / 企微 / TG）</span>
            </button>
            <NPopconfirm v-if="messages.length > 0" @positive-click="clearCurrentConversation">
              <template #trigger>
                <button type="button" class="gb-pop-item is-danger">
                  <span>清空当前对话记录</span>
                </button>
              </template>
              清空当前对话并重置 Pi 上下文？工作区文件不会被删除。
            </NPopconfirm>
          </div>
        </div>

        <!-- Top-Right Floating Pill (exact match to 分享 pill) -->
        <div class="gb-ft-right">
          <button
            type="button"
            class="gb-right-pill"
            :class="{ active: rightOpen }"
            @click="rightOpen = !rightOpen"
          >
            工作区
          </button>
        </div>
      </header>

      <!-- Hidden File Input -->
      <input ref="fileInput" type="file" multiple hidden @change="onFileChange" />

      <!-- Blocking Setup Notice (only when model or runtime is missing) -->
      <div
        v-if="models.length === 0 || (systemStatus && (!systemStatus.node_ok || !systemStatus.pi_ok))"
        class="gb-setup-alerts"
      >
        <NAlert v-if="models.length === 0" type="warning" :bordered="false">
          <div class="gb-alert-row">
            <span>尚未配置模型：点击左下角蓝色按钮进入「模型配置」添加模型即可开始对话。</span>
            <NButton size="tiny" type="primary" @click="emit('openSettings', 'models')">去配置</NButton>
          </div>
        </NAlert>
        <NAlert
          v-if="systemStatus && (!systemStatus.node_ok || !systemStatus.pi_ok)"
          type="error"
          :bordered="false"
        >
          <div class="gb-alert-row">
            <span>{{ !systemStatus.node_ok ? systemStatus.node_note : systemStatus.pi_note }}</span>
            <NButton size="tiny" quaternary @click="emit('openSettings', 'system')">查看状态</NButton>
          </div>
        </NAlert>
      </div>

      <!-- Empty Welcome State (calm iMessage / Grok Bot style, composer stays at bottom) -->
      <div v-if="isEmptyWelcome && activeConv" class="gb-empty-stage">
        <div class="gb-empty-inner">
          <BotAvatar
            v-if="activeConv.kind === 'direct' && activeBot"
            :name="activeBot.name"
            :avatar="activeBot.avatar"
            :is-default="activeBot.is_default"
            :show-star="activeBot.is_default"
            size="xl"
          />
          <div v-else class="gb-grp-blob gb-grp-blob--lg">群</div>
          <h1 class="gb-empty-title">
            {{ activeConv.kind === 'direct' ? activeBot?.name || 'Kiko' : activeConv.title }}
          </h1>
          <p class="gb-empty-sub">
            {{
              activeConv.kind === 'direct'
                ? activeBot?.role || '你的本地 AI 伙伴，随时发消息或安排 Agent 干活'
                : '输入 @ 呼叫群内 Bot 分工协作'
            }}
          </p>
          <div class="gb-starter-row">
            <button
              v-for="prompt in starterPrompts"
              :key="prompt"
              type="button"
              class="gb-starter-pill"
              @click="sendCurrentMessage(prompt)"
            >
              {{ prompt }}
            </button>
          </div>
        </div>
      </div>

      <!-- Active Conversation iMessage-Style Dark Bubble Stream -->
      <div v-else ref="timelineEl" class="gb-timeline" @scroll="onTimelineScroll" @error.capture="onMarkdownImgError">
        <div v-if="!activeConv" class="gb-empty-stage">
          <NEmpty description="选择一个 Bot 开始对话" />
        </div>

        <div v-else class="gb-column">
          <template v-for="(msg, idx) in messages" :key="msg.id">
            <!-- Centered Date / Time Stamp (exact `12月6日周六 21:23` format) -->
            <div v-if="shouldShowDateDivider(idx)" class="gb-date-divider">
              {{ formatChatDateDivider(msg.created_at) }}
            </div>

            <div
              class="gb-msg-row"
              :class="[
                `is-${msg.role}`,
                {
                  'same-prev': isSameSenderAsPrev(idx),
                  'same-next': isSameSenderAsNext(idx),
                },
              ]"
            >
              <!-- USER BUBBLE (#3C3C3C, right-aligned capsule) -->
              <template v-if="msg.role === 'user'">
                <div class="gb-user-col">
                  <div v-if="msg.sender_name === 'IM 消息'" class="gb-origin-tag">
                    IM · {{ formatTimeShort(msg.created_at) }}
                  </div>
                  <div
                    class="gb-user-bubble"
                    :class="{
                      'group-top': !isSameSenderAsPrev(idx) && isSameSenderAsNext(idx),
                      'group-mid': isSameSenderAsPrev(idx) && isSameSenderAsNext(idx),
                      'group-bot': isSameSenderAsPrev(idx) && !isSameSenderAsNext(idx),
                    }"
                  >
                    <div v-if="msg.content" class="gb-user-text">{{ msg.content }}</div>
                    <div v-if="msg.attachments && msg.attachments.length" class="gb-att-list">
                      <a
                        v-for="att in msg.attachments"
                        :key="att.path"
                        class="gb-att-chip is-user"
                        :href="api.rawFileUrl(activeConvId, att.path)"
                        target="_blank"
                      >
                        <span>{{ att.name }}</span>
                        <span class="gb-att-size">{{ formatBytes(att.size) }}</span>
                      </a>
                    </div>
                  </div>
                </div>
              </template>

              <!-- BOT BUBBLE (#232323, left-aligned dark matte rounded bubble) -->
              <template v-else>
                <div class="gb-bot-col" :class="{ 'is-wide': hasWideContent(msg) }">
                  <!-- Only show inline avatar + name in multi-bot group chats -->
                  <div
                    v-if="activeConv.kind === 'group' && !isSameSenderAsPrev(idx)"
                    class="gb-group-sender"
                  >
                    <BotAvatar
                      :name="msg.sender_name || 'Bot'"
                      :avatar="msg.sender_avatar || 'kiko'"
                      :is-default="msg.sender_bot_id === 'kiko'"
                      size="xs"
                    />
                    <span>{{ msg.sender_name || 'Bot' }}</span>
                  </div>

                  <div
                    class="gb-bot-bubble"
                    :class="{
                      'group-top': !isSameSenderAsPrev(idx) && isSameSenderAsNext(idx),
                      'group-mid': isSameSenderAsPrev(idx) && isSameSenderAsNext(idx),
                      'group-bot': isSameSenderAsPrev(idx) && !isSameSenderAsNext(idx),
                    }"
                  >
                    <!-- Collapsible Thinking -->
                    <div v-if="msg.thinking" class="gb-think">
                      <button
                        type="button"
                        class="gb-think-btn"
                        @click="expandedThink[msg.id] = !expandedThink[msg.id]"
                      >
                        <span class="gb-think-chev" :class="{ open: expandedThink[msg.id] }">▸</span>
                        <span>思考过程</span>
                      </button>
                      <pre v-if="expandedThink[msg.id]" class="gb-think-body">{{ msg.thinking }}</pre>
                    </div>

                    <!-- Delegated ACP Worker Agent Run Cards -->
                    <div v-if="runsForMessage(msg.id).length > 0" class="gb-inline-stack">
                      <AgentRunCard
                        v-for="run in runsForMessage(msg.id)"
                        :key="run.id"
                        :run="run"
                        :pending-permission="pendingPermissions[run.id] || null"
                        @cancel="handleCancelAgentRun"
                        @resolve-permission="handleResolvePermission"
                      />
                    </div>

                    <!-- Native Pi / Connector Tool Calls -->
                    <div v-if="visibleToolCalls(msg).length" class="gb-inline-stack">
                      <ToolCallCard v-for="tc in visibleToolCalls(msg)" :key="tc.id" :tool="tc" />
                    </div>

                    <!-- Markdown Content (supports inline workspace images) -->
                    <MarkdownView
                      v-if="msg.content"
                      :text="msg.content"
                      :conversation-id="activeConvId"
                    />
                    <div
                      v-else-if="
                        msg.status === 'streaming' &&
                        visibleToolCalls(msg).length === 0 &&
                        runsForMessage(msg.id).length === 0
                      "
                      class="gb-dots"
                    >
                      <span /><span /><span />
                    </div>

                    <!-- Interrupted / Error note -->
                    <div v-if="msg.status === 'interrupted'" class="gb-status-note is-warn">
                      已停止生成
                    </div>
                    <div v-if="msg.error_text" class="gb-err-box">
                      {{ msg.error_text }}
                    </div>
                  </div>

                  <!-- Quiet hover-only action strip (invisible at rest like Grok Bot) -->
                  <div v-if="msg.status !== 'streaming'" class="gb-hover-acts">
                    <button
                      v-if="msg.content || msg.error_text"
                      type="button"
                      class="gb-ha-btn"
                      :title="copiedMsgId === msg.id ? '已复制' : '复制'"
                      @click="copyMessageContent(msg)"
                    >
                      <svg
                        v-if="copiedMsgId === msg.id"
                        viewBox="0 0 24 24"
                        fill="none"
                        stroke="currentColor"
                        stroke-width="2.1"
                      >
                        <path d="m5 13 4 4L19 7" stroke-linecap="round" stroke-linejoin="round" />
                      </svg>
                      <svg v-else viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
                        <rect x="9" y="9" width="13" height="13" rx="2.5" />
                        <path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1" />
                      </svg>
                    </button>
                    <button
                      type="button"
                      class="gb-ha-btn"
                      title="重试"
                      @click="retryFromMessage(msg)"
                    >
                      <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
                        <path d="M21 12a9 9 0 1 1-2.64-6.36L21 8" stroke-linecap="round" stroke-linejoin="round" />
                        <path d="M21 3v5h-5" stroke-linecap="round" stroke-linejoin="round" />
                      </svg>
                    </button>
                    <span class="gb-ha-meta">
                      {{ formatTimeShort(msg.created_at) }}
                      <template v-if="msg.usage?.totalTokens">
                        · {{ msg.usage.totalTokens }} tokens
                      </template>
                    </span>
                  </div>
                </div>
              </template>
            </div>
          </template>

          <!-- In-flight unlinked ACP runs -->
          <div v-if="orphanAgentRuns.length > 0" class="gb-bot-col is-wide" style="margin-top: 12px">
            <AgentRunCard
              v-for="run in orphanAgentRuns"
              :key="run.id"
              :run="run"
              :pending-permission="pendingPermissions[run.id] || null"
              @cancel="handleCancelAgentRun"
              @resolve-permission="handleResolvePermission"
            />
          </div>
        </div>
      </div>

      <!-- ==================== FLOATING SINGLE-LINE STADIUM PILL COMPOSER ==================== -->
      <div v-if="activeConv" class="gb-composer-dock">
        <div class="gb-composer-col">
          <!-- Floating Jump-to-Bottom circle -->
          <button
            v-if="showScrollDown && !isEmptyWelcome"
            type="button"
            class="gb-jump-down"
            title="回到底部"
            @click="scrollToBottom(true)"
          >
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
              <path d="M12 5v14M6 13l6 6 6-6" stroke-linecap="round" stroke-linejoin="round" />
            </svg>
          </button>

          <div v-if="steeredHint" class="gb-steer-toast">{{ steeredHint }}</div>

          <!-- Active delegate Agent / Pending attachments strip (only appears when non-empty) -->
          <div v-if="selectedAgent || pendingAttachments.length" class="gb-draft-strip">
            <span v-if="selectedAgent" class="gb-selected-agent-chip">
              <AgentIcon :preset="selectedAgent.preset" size="xs" />
              <span>指定 {{ selectedAgent.name }}</span>
              <button type="button" @click="selectedAgent = null">×</button>
            </span>
            <span v-for="(att, idx) in pendingAttachments" :key="att.path" class="gb-att-chip">
              <span>{{ att.name }}</span>
              <span class="gb-att-size">{{ formatBytes(att.size) }}</span>
              <button type="button" class="gb-att-rm" @click="pendingAttachments.splice(idx, 1)">×</button>
            </span>
          </div>

          <!-- Group @ Mention Popup -->
          <div v-if="mentionOpen && mentionCandidates.length > 0" class="gb-pop-menu gb-mention-pop">
            <div class="gb-pop-sec"><span>选择要呼叫的群内 Bot</span></div>
            <button
              v-for="cand in mentionCandidates"
              :key="cand.id"
              type="button"
              class="gb-pop-item"
              @click="insertMention(cand.name)"
            >
              <span v-if="cand.isAll" class="gb-mention-all">@</span>
              <BotAvatar
                v-else
                :name="cand.name"
                :avatar="cand.avatar"
                :is-default="cand.id === 'kiko'"
                size="xs"
              />
              <span class="gb-mention-name">{{ cand.name }}</span>
              <span class="gb-mention-role">{{ cand.role }}</span>
            </button>
          </div>

          <!-- Single-Line Stadium Pill (#1F1F1F, exact match to Grok Bot input bar) -->
          <div class="gb-composer-pill gb-composer-plus-anchor">
            <!-- Floating `+` Attach & Worker Agent Menu -->
            <div v-if="plusMenuOpen" class="gb-pop-menu gb-plus-pop" @click.stop>
              <button type="button" class="gb-pop-item" @click="fileInput?.click()">
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" class="gb-pi-ico">
                  <path d="M21.44 11.05 12.25 20.24a6 6 0 0 1-8.49-8.49l9.19-9.19a4 4 0 0 1 5.66 5.66l-9.2 9.19a2 2 0 0 1-2.83-2.83l8.49-8.48" stroke-linecap="round" stroke-linejoin="round" />
                </svg>
                <span>上传文件或图片到工作区</span>
              </button>

              <button
                v-if="activeConv.kind === 'group'"
                type="button"
                class="gb-pop-item"
                @click="
                  plusMenuOpen = false;
                  mentionOpen = true;
                  mentionFilter = '';
                  mentionStartIdx = -1;
                "
              >
                <span class="gb-pi-at">@</span>
                <span>呼叫群内 Bot 成员</span>
              </button>

              <template v-if="activeConv.kind === 'direct' && botAuthorizedAgents.length > 0">
                <div class="gb-pop-divider" />
                <div class="gb-pop-sec"><span>指定干活的 Agent</span></div>
                <button
                  v-for="ag in botAuthorizedAgents"
                  :key="ag.id"
                  type="button"
                  class="gb-pop-item"
                  :class="{ active: selectedAgent?.id === ag.id }"
                  @click="pickAgentForComposer(ag)"
                >
                  <AgentIcon :preset="ag.preset" size="xs" />
                  <span>{{ ag.name }}</span>
                  <span v-if="selectedAgent?.id === ag.id" class="gb-pi-check">✓</span>
                </button>
              </template>

              <div class="gb-pop-divider" />
              <button
                type="button"
                class="gb-pop-item"
                @click="
                  plusMenuOpen = false;
                  emit('openSettings', 'agents');
                "
              >
                <span>管理干活的 Agent（Codex / Claude Code…）</span>
              </button>
            </div>

            <!-- Left Circular `+` Button -->
            <button
              type="button"
              class="gb-cp-circle"
              :class="{ active: plusMenuOpen }"
              title="上传文件 / 指定 Codex 等 Agent"
              aria-label="添加附件或指定 Agent"
              @click.stop="plusMenuOpen = !plusMenuOpen"
            >
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                <path d="M12 5.5v13M5.5 12h13" stroke-linecap="round" />
              </svg>
            </button>

            <!-- Center Auto-Growing Single-Line Textarea -->
            <textarea
              ref="composerInput"
              v-model="draftText"
              class="gb-input"
              rows="1"
              :placeholder="
                convBusy
                  ? '输入可实时插话引导…'
                  : activeConv.kind === 'group'
                    ? `给 ${activeConv.title} 发消息`
                    : `给 ${activeBot?.name || 'Kiko'} 发消息`
              "
              @keydown="handleComposerKeydown"
              @input="handleComposerInput"
            />

            <!-- Right Mic Circle Button (Real Web Speech API dictation) -->
            <button
              type="button"
              class="gb-cp-circle gb-mic-btn"
              :class="{ listening }"
              :title="listening ? '停止语音听写' : '语音听写'"
              aria-label="语音听写"
              @click="toggleDictation"
            >
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9">
                <rect x="9" y="3.5" width="6" height="11" rx="3" />
                <path d="M5.5 11.5a6.5 6.5 0 0 0 13 0M12 18v3" stroke-linecap="round" />
              </svg>
            </button>

            <!-- Rightmost Solid White Circle Button (Waveform -> Agent quick menu when empty; ↑ Send when typing; ■ Stop when busy) -->
            <button
              v-if="convBusy && !canSend"
              type="button"
              class="gb-white-circle"
              title="停止当前执行"
              aria-label="停止"
              @click="stopActiveRun"
            >
              <span class="gb-stop-sq" />
            </button>
            <button
              v-else-if="canSend"
              type="button"
              class="gb-white-circle"
              :title="convBusy ? '实时插话发送' : '发送消息'"
              aria-label="发送"
              @click="sendCurrentMessage()"
            >
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4">
                <path d="M12 18.5v-13M6.5 11 12 5.5 17.5 11" stroke-linecap="round" stroke-linejoin="round" />
              </svg>
            </button>
            <button
              v-else
              type="button"
              class="gb-white-circle"
              title="快捷选择干活的 Agent（输入文字后点击发送）"
              aria-label="快捷工具"
              @click.stop="plusMenuOpen = !plusMenuOpen"
            >
              <!-- Crisp 5-bar waveform motif matching Grok Bot's iconic white circle button -->
              <svg viewBox="0 0 24 24" fill="currentColor">
                <rect x="4.5" y="10" width="2" height="4" rx="1" />
                <rect x="8" y="7" width="2" height="10" rx="1" />
                <rect x="11.5" y="4.5" width="2" height="15" rx="1" />
                <rect x="15" y="7.5" width="2" height="9" rx="1" />
                <rect x="18.5" y="10" width="2" height="4" rx="1" />
              </svg>
            </button>
          </div>
        </div>
      </div>

      <!-- Drag-and-Drop Overlay -->
      <div v-if="dragOver" class="gb-drag-overlay">
        <div class="gb-drag-card">松开文件即可上传到当前 Bot 工作区</div>
      </div>
    </section>

    <!-- ==================== RIGHT COLLAPSIBLE WORKSPACE DRAWER ==================== -->
    <aside v-if="rightOpen && activeConv" class="gb-drawer">
      <div class="gb-drawer-head">
        <div class="gb-drawer-tabs">
          <button
            type="button"
            class="gb-dtab"
            :class="{ active: rightTab === 'files' }"
            @click="rightTab = 'files'"
          >
            工作区文件
          </button>
          <button
            type="button"
            class="gb-dtab"
            :class="{ active: rightTab === 'info' }"
            @click="rightTab = 'info'"
          >
            {{ activeConv.kind === 'group' ? '群成员' : 'Bot 详情' }}
          </button>
        </div>
        <button type="button" class="gb-drawer-close" aria-label="关闭工作区" @click="rightOpen = false">
          ×
        </button>
      </div>

      <div class="gb-drawer-body">
        <WorkspaceDrawer
          v-show="rightTab === 'files'"
          ref="wsDrawerRef"
          :conversation-id="activeConv.id"
          :work-dir="activeConv.effective_work_dir || ''"
          @insert-path="insertWorkspacePath"
          @uploaded="(att) => pendingAttachments.push(att)"
        />

        <div v-if="rightTab === 'info'" class="gb-info-panel">
          <template v-if="activeConv.kind === 'direct' && activeBot">
            <div class="gb-info-hero">
              <BotAvatar
                :name="activeBot.name"
                :avatar="activeBot.avatar"
                :is-default="activeBot.is_default"
                :busy="activeBot.busy"
                :show-star="activeBot.is_default"
                size="lg"
              />
              <div>
                <div class="gb-info-name">{{ activeBot.name }}</div>
                <div class="gb-info-role">{{ activeBot.role || '独立 Pi Bot' }}</div>
              </div>
            </div>

            <div class="gb-info-row">
              <span class="gb-info-k">Pi 状态</span>
              <NTag
                size="small"
                :type="activeBot.busy ? 'info' : activeBot.pi_running ? 'success' : 'default'"
                :bordered="false"
              >
                {{ activeBot.busy ? (activeBot.active_tool || '运行中') : activeBot.pi_running ? '常驻就绪' : '按需启动' }}
              </NTag>
            </div>
            <div class="gb-info-row">
              <span class="gb-info-k">大脑模型</span>
              <span class="gb-info-v">{{ effectiveModel ? effectiveModel.name : '未配置' }}</span>
            </div>
            <div class="gb-info-row">
              <span class="gb-info-k">派活策略</span>
              <span class="gb-info-v">{{ dispatchModeLabel(activeBot.dispatch_mode) }}</span>
            </div>

            <div class="gb-info-block">
              <div class="gb-info-k">可调度的干活的 Agent ({{ botAuthorizedAgents.length }})</div>
              <div v-if="botAuthorizedAgents.length === 0" class="gb-info-muted">
                暂无 ·
                <a class="gb-link" @click="emit('openSettings', 'agents')">去配置中心接入</a>
              </div>
              <div v-else class="gb-tag-wrap">
                <NTag
                  v-for="ag in botAuthorizedAgents"
                  :key="ag.id"
                  size="tiny"
                  type="info"
                  :bordered="false"
                >
                  {{ ag.name }}
                </NTag>
              </div>
            </div>

            <div class="gb-info-block">
              <div class="gb-info-k">已授权连接器 ({{ activeBot.connector_ids?.length || 0 }})</div>
              <div v-if="!activeBot.connector_ids || activeBot.connector_ids.length === 0" class="gb-info-muted">
                未授权 ·
                <a class="gb-link" @click="emit('openSettings', 'connectors')">去连接应用</a>
              </div>
              <div v-else class="gb-tag-wrap">
                <NTag
                  v-for="cid in activeBot.connector_ids"
                  :key="cid"
                  size="tiny"
                  type="warning"
                  :bordered="false"
                >
                  {{ connectors.find((c) => c.id === cid)?.name || cid }}
                </NTag>
              </div>
            </div>

            <NButton block secondary style="margin-top: 16px" @click="openEditBot(activeBot)">
              编辑 Bot 与派活偏好
            </NButton>
          </template>

          <template v-else-if="activeConv.kind === 'group'">
            <div class="gb-info-k" style="margin-bottom: 10px">群内 Bot（点击 @ 快速呼叫）</div>
            <div v-for="mem in groupMembers" :key="mem.id" class="gb-group-mem-row">
              <BotAvatar
                :name="mem.name"
                :avatar="mem.avatar"
                :is-default="mem.is_default"
                :busy="mem.busy"
                size="sm"
              />
              <div class="gb-group-mem-info">
                <div class="gb-group-mem-name">{{ mem.name }}</div>
                <div class="gb-group-mem-sub">{{ mem.busy ? '工作中…' : mem.role || '独立 Pi' }}</div>
              </div>
              <NButton size="tiny" secondary @click="insertMention(mem.name)">@TA</NButton>
            </div>
            <NButton block secondary style="margin-top: 14px" @click="openEditGroup(activeConv)">
              管理群成员与设置
            </NButton>
          </template>
        </div>
      </div>
    </aside>

    <!-- Modals -->
    <BotEditorModal
      v-model:show="botModalShow"
      :editing-bot="editingBot"
      :models="models"
      :skills="skills"
      :mcps="mcps"
      :connectors="connectors"
      :agents="agents"
      @saved="onBotSaved"
      @deleted="onBotDeleted"
    />
    <GroupEditorModal
      v-model:show="groupModalShow"
      :editing-group="editingGroup"
      :bots="bots"
      @saved="onGroupSaved"
      @deleted="onGroupDeleted"
    />
    <NModal v-model:show="renameModalShow" preset="card" title="重命名话题" style="width: 400px">
      <NInput
        v-model:value="renameDraft"
        placeholder="输入新的话题名称"
        @keyup.enter="submitTopicRename"
      />
      <template #footer>
        <NSpace justify="end">
          <NButton @click="renameModalShow = false">取消</NButton>
          <NButton type="primary" @click="submitTopicRename">保存</NButton>
        </NSpace>
      </template>
    </NModal>
  </div>
</template>

<style scoped>
.gb-app {
  position: relative;
  display: flex;
  width: 100%;
  height: 100%;
  min-width: 0;
  min-height: 0;
  overflow: hidden;
  background: var(--kb-bg-canvas);
  color: var(--kb-text-primary);
}

.gb-mobile-backdrop {
  display: none;
}

/* ==================== LEFT SIDEBAR (#0E0E0E) ==================== */
.gb-sidebar {
  width: 248px;
  height: 100%;
  min-height: 0;
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  background: var(--kb-bg-sidebar);
  border-right: 1px solid var(--kb-border-divider);
  overflow: hidden;
  transition: width 0.2s cubic-bezier(0.22, 1, 0.36, 1), border-color 0.2s ease;
}
.gb-sidebar.collapsed {
  width: 0;
  border-right-color: transparent;
}

.gb-sb-top {
  height: 54px;
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 12px;
}
.gb-sb-collapse {
  width: 28px;
  height: 28px;
  border-radius: 50%;
  border: 0;
  background: transparent;
  color: var(--kb-text-placeholder);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  transition: color 0.14s ease, background-color 0.14s ease;
}
.gb-sb-collapse:hover {
  background: var(--kb-bg-hover);
  color: var(--kb-text-primary);
}
.gb-sb-collapse svg {
  width: 15px;
  height: 15px;
}
.gb-sb-top-left {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}
.gb-sb-brand {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  border: 0;
  background: transparent;
  padding: 3px 6px 3px 3px;
  border-radius: 9px;
  cursor: pointer;
  color: var(--kb-text-primary);
  transition: background-color 0.14s ease, opacity 0.14s ease;
}
.gb-sb-brand:hover {
  background: var(--kb-bg-hover);
}
.gb-sb-brand-logo {
  width: 24px;
  height: 24px;
  border-radius: 6px;
  display: block;
  flex-shrink: 0;
}
.gb-sb-brand-name {
  font-size: 13.5px;
  font-weight: 600;
  letter-spacing: -0.015em;
  color: var(--kb-text-primary);
  line-height: 1;
}
.gb-sb-top-btns {
  display: flex;
  align-items: center;
  gap: 8px;
}
.gb-sb-circle {
  width: 32px;
  height: 32px;
  border-radius: 50%;
  border: 1px solid var(--kb-border-pill);
  background: var(--kb-bg-pill);
  color: var(--kb-text-primary);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  transition: background-color 0.14s ease, border-color 0.14s ease;
}
.gb-sb-circle:hover,
.gb-sb-circle.active {
  background: var(--kb-bg-pill-hover);
  border-color: var(--kb-border-strong);
}
.gb-sb-circle svg {
  width: 15px;
  height: 15px;
}

.gb-sb-search-wrap {
  padding: 0 12px 10px;
  flex-shrink: 0;
}
.gb-sb-search-box {
  height: 32px;
  padding: 0 10px;
  border-radius: 999px;
  background: var(--kb-bg-pill);
  border: 1px solid var(--kb-border-pill);
  display: flex;
  align-items: center;
  gap: 6px;
}
.gb-sb-search-box svg {
  width: 13.5px;
  height: 13.5px;
  color: var(--kb-text-muted);
  flex-shrink: 0;
}
.gb-sb-search-box input {
  flex: 1;
  min-width: 0;
  border: 0;
  outline: none;
  background: transparent;
  font-family: var(--kb-font-sans);
  font-size: 12.5px;
  color: var(--kb-text-primary);
}
.gb-sb-search-box input::placeholder {
  color: var(--kb-text-placeholder);
}
.gb-sb-search-x {
  border: 0;
  background: transparent;
  color: var(--kb-text-muted);
  font-size: 15px;
  cursor: pointer;
  padding: 0 2px;
}

.gb-sb-scroll-wrap {
  position: relative;
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}
.gb-sb-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 2px 8px 34px;
}

/* Centered Pinned Primary Bot Hero Tile (exact Bailey match) */
.gb-pinned-tile {
  position: relative;
  width: 102px;
  margin: 4px auto 14px;
  padding: 13px 10px 9px;
  border-radius: 18px;
  border: 1px solid transparent;
  background: transparent;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 7px;
  cursor: pointer;
  transition: background-color 0.14s ease, border-color 0.14s ease;
}
.gb-pinned-tile:hover {
  background: var(--kb-bg-hover);
}
.gb-pinned-tile.active {
  background: var(--kb-bg-active);
  border-color: var(--kb-border-hairline);
}
.gb-pinned-name {
  font-size: 12.5px;
  font-weight: 500;
  color: var(--kb-text-primary);
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.gb-tile-more {
  position: absolute;
  top: 5px;
  right: 6px;
  opacity: 0;
  border: 0;
  background: transparent;
  color: var(--kb-text-muted);
  font-size: 13px;
  line-height: 1;
  padding: 2px 4px;
  border-radius: 5px;
  cursor: pointer;
  transition: opacity 0.14s ease;
}
.gb-pinned-tile:hover .gb-tile-more {
  opacity: 1;
}
.gb-tile-more:hover {
  color: var(--kb-text-primary);
  background: var(--kb-bg-hover);
}

/* Vertical Bot Roster */
.gb-roster {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.gb-roster-row {
  position: relative;
  display: flex;
  align-items: center;
  gap: 11px;
  height: 52px;
  padding: 0 10px;
  border-radius: 12px;
  cursor: pointer;
  transition: background-color 0.13s ease;
}
.gb-roster-row:hover {
  background: var(--kb-bg-hover);
}
.gb-roster-row.active {
  background: var(--kb-bg-active);
}
.gb-roster-copy {
  flex: 1;
  min-width: 0;
}
.gb-roster-name {
  font-size: 13px;
  font-weight: 600;
  color: var(--kb-text-primary);
  line-height: 1.3;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.gb-roster-preview {
  margin-top: 2px;
  font-size: 11.5px;
  color: var(--kb-text-muted);
  line-height: 1.3;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.gb-roster-live {
  color: var(--kb-blue-bright);
}
.gb-unread-dot {
  width: 6.5px;
  height: 6.5px;
  border-radius: 50%;
  background: var(--kb-blue-bright);
  flex-shrink: 0;
}
.gb-unread-dot.pulsing {
  animation: gb-dot-glow 1.3s ease-in-out infinite;
}
@keyframes gb-dot-glow {
  0%,
  100% {
    opacity: 1;
    transform: scale(1);
  }
  50% {
    opacity: 0.45;
    transform: scale(0.85);
  }
}
.gb-roster-more {
  display: none;
  border: 0;
  background: transparent;
  color: var(--kb-text-muted);
  font-size: 14px;
  padding: 2px 5px;
  border-radius: 6px;
  cursor: pointer;
  flex-shrink: 0;
}
.gb-roster-row:hover .gb-roster-more {
  display: inline-flex;
}
.gb-roster-row:hover .gb-unread-dot {
  display: none;
}
.gb-roster-more:hover {
  background: var(--kb-bg-pill-hover);
  color: var(--kb-text-primary);
}

.gb-grp-blob {
  width: 32px;
  height: 32px;
  border-radius: 12px;
  background: #2e93ff;
  color: #ffffff;
  font-size: 12.5px;
  font-weight: 700;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}
.gb-grp-blob--xs {
  width: 24px;
  height: 24px;
  border-radius: 50%;
  font-size: 11px;
}
.gb-grp-blob--lg {
  width: 60px;
  height: 60px;
  border-radius: 20px;
  font-size: 22px;
}

.gb-sb-fade {
  position: absolute;
  left: 0;
  right: 0;
  bottom: 0;
  height: 28px;
  background: var(--kb-sb-bottom-fade);
  pointer-events: none;
}
.gb-sb-more-pill {
  position: absolute;
  left: 50%;
  bottom: 6px;
  transform: translateX(-50%);
  height: 26px;
  padding: 0 12px;
  border-radius: 999px;
  border: 0;
  background: var(--kb-blue-bright);
  color: #ffffff;
  font-family: var(--kb-font-sans);
  font-size: 11.5px;
  font-weight: 500;
  white-space: nowrap;
  cursor: pointer;
  box-shadow: 0 4px 14px rgba(59, 137, 246, 0.42);
  transition: background-color 0.14s ease;
}
.gb-sb-more-pill:hover {
  background: var(--kb-blue-hover);
}

/* Bottom-Left Pinned 2-Row Footer (exact Grok Bot match) */
.gb-sb-foot {
  flex-shrink: 0;
  padding: 6px 10px 12px;
  background: var(--kb-bg-sidebar);
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.gb-name-row {
  padding: 0 2px;
  min-height: 20px;
  display: flex;
  align-items: center;
}
.gb-name-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  border: 0;
  background: transparent;
  padding: 1px 2px;
  color: var(--kb-text-muted);
  font-family: var(--kb-font-sans);
  font-size: 11.5px;
  cursor: pointer;
  transition: color 0.14s ease;
}
.gb-name-btn:hover {
  color: var(--kb-text-secondary);
}
.gb-name-btn svg {
  width: 11.5px;
  height: 11.5px;
  opacity: 0.78;
}
.gb-name-input {
  width: 100%;
  border: 0;
  border-bottom: 1px solid var(--kb-border-strong);
  outline: none;
  background: transparent;
  font-family: var(--kb-font-sans);
  font-size: 12px;
  color: var(--kb-text-primary);
  padding: 1px 2px;
}

.gb-foot-bar {
  display: flex;
  align-items: center;
  gap: 8px;
}
.gb-user-circle {
  width: 34px;
  height: 34px;
  border-radius: 50%;
  border: 1px solid var(--kb-border-pill);
  background: var(--kb-bg-pill);
  color: var(--kb-text-secondary);
  font-family: var(--kb-font-sans);
  font-size: 13px;
  font-weight: 500;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  flex-shrink: 0;
  transition: background-color 0.14s ease, color 0.14s ease;
}
.gb-user-circle:hover {
  background: var(--kb-bg-pill-hover);
  color: var(--kb-text-primary);
}
.gb-connect-pill {
  flex: 1;
  min-width: 0;
  height: 34px;
  border-radius: 999px;
  border: 1px solid var(--kb-border-pill);
  background: var(--kb-bg-pill);
  color: var(--kb-text-primary);
  font-family: var(--kb-font-sans);
  font-size: 12.5px;
  font-weight: 500;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  cursor: pointer;
  transition: background-color 0.14s ease, border-color 0.14s ease;
}
.gb-connect-pill:hover {
  background: var(--kb-bg-pill-hover);
  border-color: var(--kb-border-strong);
}
.gb-connect-count {
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  padding: 0 5px;
  border-radius: 999px;
  background: var(--kb-blue-soft);
  color: var(--kb-blue-bright);
}
.gb-blue-circle {
  position: relative;
  width: 34px;
  height: 34px;
  border-radius: 50%;
  border: 0;
  background: linear-gradient(180deg, #4b96fa 0%, #2776e3 100%);
  color: #ffffff;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  flex-shrink: 0;
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.25), 0 2px 10px rgba(39, 118, 227, 0.36);
  transition: filter 0.14s ease, transform 0.12s ease;
}
.gb-blue-circle:hover {
  filter: brightness(1.08);
  transform: scale(1.02);
}
.gb-blue-circle svg {
  width: 17px;
  height: 17px;
}
.gb-warn-dot {
  position: absolute;
  top: 0;
  right: 0;
  width: 9px;
  height: 9px;
  border-radius: 50%;
  background: var(--kb-warn);
  border: 2px solid var(--kb-bg-sidebar);
}

/* ==================== MAIN CHAT CANVAS (#121212) ==================== */
.gb-main {
  position: relative;
  flex: 1;
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
  background: var(--kb-bg-canvas);
  overflow: hidden;
}

/* Floating Overlay Top Bar (no hard border line!) */
.gb-float-top {
  position: absolute;
  top: 0;
  left: 0;
  right: 0;
  height: 68px;
  padding: 13px 18px 0;
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  background: var(--kb-top-fade);
  pointer-events: none;
  z-index: 12;
}
.gb-ft-left,
.gb-ft-right {
  width: 96px;
  display: flex;
  align-items: center;
}
.gb-ft-right {
  justify-content: flex-end;
}
.gb-glass-circle {
  pointer-events: auto;
  width: 34px;
  height: 34px;
  border-radius: 50%;
  border: 1px solid var(--kb-border-pill);
  background: var(--kb-glass-pill);
  backdrop-filter: blur(18px);
  color: var(--kb-text-primary);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  box-shadow: var(--kb-shadow-pill);
  transition: background-color 0.14s ease;
}
.gb-glass-circle:hover {
  background: var(--kb-bg-pill-hover);
}
.gb-glass-circle svg {
  width: 16px;
  height: 16px;
}
.desktop-only-when-collapsed {
  display: none;
}

/* Dead-Center Floating Bot Identity Pill */
.gb-center-pill-wrap {
  position: relative;
  pointer-events: auto;
  display: flex;
  flex-direction: column;
  align-items: center;
}
.gb-center-pill {
  height: 36px;
  padding: 4px 15px 4px 6px;
  border-radius: 999px;
  border: 1px solid var(--kb-border-pill);
  background: var(--kb-glass-pill);
  backdrop-filter: blur(18px);
  color: var(--kb-text-primary);
  display: inline-flex;
  align-items: center;
  gap: 8px;
  cursor: pointer;
  box-shadow: var(--kb-shadow-pill);
  transition: background-color 0.14s ease, border-color 0.14s ease;
}
.gb-center-pill:hover,
.gb-center-pill.open {
  background: var(--kb-bg-pill-hover);
  border-color: var(--kb-border-strong);
}
.gb-cp-name {
  font-size: 13.5px;
  font-weight: 600;
  letter-spacing: -0.01em;
  white-space: nowrap;
}
.gb-cp-topic {
  font-size: 12px;
  color: var(--kb-text-muted);
  max-width: 160px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

/* Top-Right Floating Pill (matches 分享 pill) */
.gb-right-pill {
  pointer-events: auto;
  height: 34px;
  padding: 0 15px;
  border-radius: 999px;
  border: 1px solid var(--kb-border-pill);
  background: var(--kb-glass-pill);
  backdrop-filter: blur(18px);
  color: var(--kb-text-primary);
  font-family: var(--kb-font-sans);
  font-size: 12.5px;
  font-weight: 500;
  white-space: nowrap;
  flex-shrink: 0;
  cursor: pointer;
  box-shadow: var(--kb-shadow-pill);
  transition: background-color 0.14s ease, border-color 0.14s ease;
}
.gb-right-pill:hover {
  background: var(--kb-bg-pill-hover);
}
.gb-right-pill.active {
  background: var(--kb-bg-pill-active);
  border-color: var(--kb-border-strong);
}

/* Shared Dark Glass Popover Menu */
.gb-pop-menu {
  background: var(--kb-bg-surface);
  border: 1px solid var(--kb-border-subtle);
  border-radius: 16px;
  padding: 6px;
  box-shadow: var(--kb-shadow-md);
  z-index: 30;
}
.gb-bot-pop {
  position: absolute;
  top: calc(100% + 8px);
  width: 286px;
}
.gb-pop-head {
  padding: 8px 10px 6px;
}
.gb-pop-title {
  font-size: 14px;
  font-weight: 600;
  color: var(--kb-text-primary);
}
.gb-pop-sub {
  margin-top: 2px;
  font-size: 11.5px;
  color: var(--kb-text-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.gb-pop-sec {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 6px 10px 4px;
  font-size: 11px;
  color: var(--kb-text-muted);
}
.gb-pop-link {
  border: 0;
  background: transparent;
  color: var(--kb-blue-bright);
  font-size: 11.5px;
  font-weight: 500;
  cursor: pointer;
  padding: 0;
}
.gb-pop-link:hover {
  text-decoration: underline;
}
.gb-pop-topics {
  max-height: 150px;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 1px;
}
.gb-pop-topic {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  padding: 6px 10px;
  border-radius: 9px;
  font-size: 12.5px;
  color: var(--kb-text-secondary);
  cursor: pointer;
}
.gb-pop-topic:hover {
  background: var(--kb-bg-hover);
  color: var(--kb-text-primary);
}
.gb-pop-topic.active {
  background: var(--kb-bg-active);
  color: var(--kb-text-primary);
  font-weight: 600;
}
.gb-pt-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.gb-pt-acts {
  opacity: 0;
  display: flex;
  gap: 2px;
}
.gb-pop-topic:hover .gb-pt-acts {
  opacity: 1;
}
.gb-pt-acts button {
  border: 0;
  background: transparent;
  color: var(--kb-text-muted);
  font-size: 11.5px;
  padding: 1px 4px;
  border-radius: 4px;
  cursor: pointer;
}
.gb-pt-acts button:hover {
  background: var(--kb-bg-pill-hover);
  color: var(--kb-text-primary);
}
.gb-pt-acts button.is-del:hover {
  color: var(--kb-danger);
}
.gb-pop-agents {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  padding: 2px 10px 6px;
}
.gb-pop-ag-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 27px;
  padding: 0 9px 0 4px;
  border-radius: 999px;
  border: 1px solid var(--kb-border-pill);
  background: var(--kb-bg-pill);
  color: var(--kb-text-secondary);
  font-family: var(--kb-font-sans);
  font-size: 12px;
  cursor: pointer;
}
.gb-pop-ag-chip:hover {
  background: var(--kb-bg-pill-hover);
  color: var(--kb-text-primary);
}
.gb-pop-ag-chip.active {
  border-color: var(--kb-blue-bright);
  background: var(--kb-blue-soft);
  color: var(--kb-text-primary);
}
.gb-pop-divider {
  height: 1px;
  background: var(--kb-border-hairline);
  margin: 5px 6px;
}
.gb-pop-item {
  width: 100%;
  border: 0;
  background: transparent;
  color: var(--kb-text-primary);
  font-family: var(--kb-font-sans);
  font-size: 12.5px;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 7px 10px;
  border-radius: 9px;
  cursor: pointer;
  text-align: left;
  transition: background-color 0.12s ease;
}
.gb-pop-item:hover {
  background: var(--kb-bg-hover);
}
.gb-pop-item.active {
  background: var(--kb-blue-soft);
}
.gb-pop-item.is-danger {
  color: var(--kb-danger);
}
.gb-pi-ico {
  width: 15px;
  height: 15px;
  color: var(--kb-text-secondary);
  flex-shrink: 0;
}
.gb-pi-at {
  width: 18px;
  text-align: center;
  font-weight: 700;
  color: var(--kb-blue-bright);
}
.gb-pi-check {
  margin-left: auto;
  color: var(--kb-blue-bright);
  font-weight: 700;
}

.gb-setup-alerts {
  position: relative;
  z-index: 8;
  max-width: 780px;
  width: 100%;
  margin: 62px auto 0;
  padding: 0 24px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.gb-alert-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  font-size: 12.5px;
}

/* Empty Welcome Stage */
.gb-empty-stage {
  flex: 1;
  min-height: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 64px 24px 96px;
}
.gb-empty-inner {
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
  max-width: 520px;
}
.gb-empty-title {
  margin: 14px 0 4px;
  font-size: 20px;
  font-weight: 600;
  color: var(--kb-text-primary);
  letter-spacing: -0.02em;
}
.gb-empty-sub {
  margin: 0;
  font-size: 13px;
  color: var(--kb-text-muted);
}
.gb-starter-row {
  margin-top: 20px;
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: 8px;
}
.gb-starter-pill {
  border: 1px solid var(--kb-border-pill);
  background: var(--kb-bg-pill);
  color: var(--kb-text-secondary);
  padding: 7px 14px;
  border-radius: 999px;
  font-family: var(--kb-font-sans);
  font-size: 12.5px;
  cursor: pointer;
  transition: background-color 0.14s ease, color 0.14s ease, border-color 0.14s ease;
}
.gb-starter-pill:hover {
  background: var(--kb-bg-pill-hover);
  border-color: var(--kb-border-strong);
  color: var(--kb-text-primary);
}

/* ==================== iMESSAGE-STYLE DARK BUBBLE STREAM ==================== */
.gb-timeline {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 68px 24px 86px;
}
.gb-column {
  max-width: 780px;
  margin: 0 auto;
  display: flex;
  flex-direction: column;
}

.gb-date-divider {
  text-align: center;
  font-size: 11.5px;
  font-variant-numeric: tabular-nums;
  color: var(--kb-text-muted);
  margin: 14px 0 18px;
  user-select: none;
}

.gb-msg-row {
  display: flex;
  width: 100%;
  margin-top: 18px;
}
.gb-date-divider + .gb-msg-row {
  margin-top: 0;
}
.gb-msg-row.same-prev {
  margin-top: 6px;
}
.gb-msg-row.is-user {
  justify-content: flex-end;
}
.gb-msg-row.is-assistant {
  justify-content: flex-start;
}

/* User Bubble (#3C3C3C, right-aligned capsule) */
.gb-user-col {
  max-width: 68%;
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 4px;
}
.gb-origin-tag {
  font-size: 11px;
  color: var(--kb-text-muted);
  padding-right: 6px;
}
.gb-user-bubble {
  background: var(--kb-bg-user-bubble);
  color: var(--kb-text-user-bubble);
  padding: 8px 15px;
  border-radius: var(--kb-radius-user-bubble);
  font-size: 13.5px;
  line-height: 1.56;
  white-space: pre-wrap;
  word-break: break-word;
}
.gb-user-bubble.group-top {
  border-bottom-right-radius: 7px;
}
.gb-user-bubble.group-mid {
  border-top-right-radius: 7px;
  border-bottom-right-radius: 7px;
}
.gb-user-bubble.group-bot {
  border-top-right-radius: 7px;
}

/* Bot Bubble (#232323, left-aligned dark matte rounded bubble) */
.gb-bot-col {
  max-width: 63%;
  min-width: 0;
  display: flex;
  flex-direction: column;
  align-items: flex-start;
}
.gb-bot-col.is-wide {
  max-width: 82%;
}
.gb-group-sender {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  margin: 0 0 5px 4px;
  font-size: 11.5px;
  font-weight: 500;
  color: var(--kb-text-muted);
}
.gb-bot-bubble {
  max-width: 100%;
  background: var(--kb-bg-bot-bubble);
  color: var(--kb-text-bubble);
  padding: 11px 15px;
  border-radius: var(--kb-radius-bubble);
  border: 1px solid rgba(255, 255, 255, 0.025);
  min-width: 0;
}
.gb-bot-bubble.group-top {
  border-bottom-left-radius: 6px;
}
.gb-bot-bubble.group-mid {
  border-top-left-radius: 6px;
  border-bottom-left-radius: 6px;
}
.gb-bot-bubble.group-bot {
  border-top-left-radius: 6px;
}

.gb-think {
  margin-bottom: 8px;
}
.gb-think-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  border: 0;
  background: transparent;
  padding: 2px 0;
  font-family: var(--kb-font-sans);
  font-size: 12px;
  color: var(--kb-text-muted);
  cursor: pointer;
}
.gb-think-btn:hover {
  color: var(--kb-text-secondary);
}
.gb-think-chev {
  display: inline-block;
  font-size: 10.5px;
  transition: transform 0.15s ease;
}
.gb-think-chev.open {
  transform: rotate(90deg);
}
.gb-think-body {
  margin: 5px 0 2px;
  padding: 8px 11px;
  border-left: 2px solid var(--kb-border-subtle);
  font-family: var(--kb-font-sans);
  font-size: 12px;
  line-height: 1.58;
  color: var(--kb-text-muted);
  white-space: pre-wrap;
  word-break: break-word;
  max-height: 220px;
  overflow-y: auto;
}
.gb-inline-stack {
  display: flex;
  flex-direction: column;
  gap: 5px;
  margin-bottom: 8px;
}
.gb-inline-stack:last-child {
  margin-bottom: 0;
}

.gb-dots {
  display: inline-flex;
  gap: 5px;
  padding: 5px 2px;
}
.gb-dots span {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--kb-text-muted);
  animation: gb-bounce 1.2s infinite ease-in-out;
}
.gb-dots span:nth-child(2) {
  animation-delay: 0.16s;
}
.gb-dots span:nth-child(3) {
  animation-delay: 0.32s;
}
@keyframes gb-bounce {
  0%,
  80%,
  100% {
    opacity: 0.25;
    transform: translateY(0);
  }
  40% {
    opacity: 1;
    transform: translateY(-2px);
  }
}

.gb-status-note {
  margin-top: 6px;
  font-size: 11.5px;
  color: var(--kb-text-muted);
}
.gb-status-note.is-warn {
  color: var(--kb-warn);
}
.gb-err-box {
  margin-top: 8px;
  padding: 8px 11px;
  border-radius: 10px;
  background: var(--kb-danger-soft);
  color: var(--kb-danger);
  font-size: 12.5px;
  line-height: 1.5;
}

/* Quiet hover-only action icons (invisible at rest for pure Grok Bot calm) */
.gb-hover-acts {
  height: 22px;
  margin-top: 3px;
  padding-left: 4px;
  display: inline-flex;
  align-items: center;
  gap: 3px;
  opacity: 0;
  pointer-events: none;
  transition: opacity 0.14s ease;
}
.gb-msg-row:hover .gb-hover-acts {
  opacity: 1;
  pointer-events: auto;
}
.gb-msg-row.same-next .gb-hover-acts {
  display: none;
}
.gb-ha-btn {
  width: 22px;
  height: 22px;
  border-radius: 6px;
  border: 0;
  background: transparent;
  color: var(--kb-text-muted);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
}
.gb-ha-btn:hover {
  background: var(--kb-bg-hover);
  color: var(--kb-text-primary);
}
.gb-ha-btn svg {
  width: 13px;
  height: 13px;
}
.gb-ha-meta {
  margin-left: 4px;
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  color: var(--kb-text-placeholder);
}

:deep(.gb-broken-img-chip) {
  display: inline-flex;
  align-items: center;
  padding: 2px 8px;
  border-radius: 7px;
  background: rgba(255, 255, 255, 0.06);
  color: var(--kb-text-muted);
  font-family: var(--kb-font-mono);
  font-size: 11.5px;
}

/* ==================== BOTTOM FLOATING SINGLE-LINE PILL COMPOSER ==================== */
.gb-composer-dock {
  position: absolute;
  left: 0;
  right: 0;
  bottom: 0;
  padding: 18px 24px 14px;
  background: var(--kb-bottom-fade);
  pointer-events: none;
  z-index: 12;
}
.gb-composer-col {
  position: relative;
  max-width: 780px;
  margin: 0 auto;
  pointer-events: auto;
}
.gb-jump-down {
  position: absolute;
  top: -44px;
  left: 50%;
  transform: translateX(-50%);
  width: 32px;
  height: 32px;
  border-radius: 50%;
  border: 1px solid var(--kb-border-pill);
  background: var(--kb-glass-pill);
  backdrop-filter: blur(16px);
  color: var(--kb-text-primary);
  box-shadow: var(--kb-shadow-pill);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  transition: transform 0.14s ease, background-color 0.14s ease;
}
.gb-jump-down:hover {
  background: var(--kb-bg-pill-hover);
  transform: translateX(-50%) translateY(-1px);
}
.gb-jump-down svg {
  width: 15px;
  height: 15px;
}
.gb-steer-toast {
  margin-bottom: 8px;
  text-align: center;
  font-size: 11.5px;
  color: var(--kb-blue-bright);
}
.gb-draft-strip {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-bottom: 8px;
  padding-left: 6px;
}
.gb-selected-agent-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 26px;
  padding: 0 8px 0 4px;
  border-radius: 999px;
  background: var(--kb-bg-pill);
  border: 1px solid var(--kb-border-pill);
  font-size: 12px;
  color: var(--kb-text-primary);
}
.gb-selected-agent-chip button {
  border: 0;
  background: transparent;
  color: var(--kb-text-muted);
  font-size: 14px;
  cursor: pointer;
  padding: 0 2px;
}

.gb-composer-pill {
  position: relative;
  display: flex;
  align-items: flex-end;
  gap: 8px;
  min-height: 46px;
  padding: 6px 7px;
  border-radius: 24px;
  background: var(--kb-bg-composer);
  border: 1px solid var(--kb-border-composer);
  box-shadow: var(--kb-shadow-pill);
  transition: border-color 0.16s ease;
}
.gb-composer-pill:focus-within {
  border-color: var(--kb-border-composer-focus);
}

.gb-plus-pop {
  position: absolute;
  bottom: calc(100% + 10px);
  left: 0;
  width: 268px;
}
.gb-mention-pop {
  position: absolute;
  bottom: calc(100% + 10px);
  left: 0;
  width: 270px;
}
.gb-mention-all {
  width: 22px;
  height: 22px;
  border-radius: 50%;
  background: var(--kb-bg-muted);
  color: var(--kb-text-primary);
  font-weight: 700;
  font-size: 12px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
}
.gb-mention-name {
  font-weight: 600;
}
.gb-mention-role {
  margin-left: auto;
  font-size: 11px;
  color: var(--kb-text-muted);
}

.gb-cp-circle {
  width: 32px;
  height: 32px;
  border-radius: 50%;
  border: 0;
  background: var(--kb-bg-composer-btn);
  color: var(--kb-text-secondary);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  flex-shrink: 0;
  transition: background-color 0.14s ease, color 0.14s ease;
}
.gb-cp-circle:hover,
.gb-cp-circle.active {
  background: var(--kb-bg-composer-btn-hover);
  color: var(--kb-text-primary);
}
.gb-cp-circle svg {
  width: 16px;
  height: 16px;
}
.gb-mic-btn.listening {
  background: var(--kb-blue-bright);
  color: #ffffff;
  animation: gb-dot-glow 1.2s ease-in-out infinite;
}

.gb-input {
  flex: 1;
  min-width: 0;
  border: 0;
  outline: none;
  resize: none;
  background: transparent;
  font-family: var(--kb-font-sans);
  font-size: 13.5px;
  line-height: 22px;
  height: 22px;
  max-height: 160px;
  padding: 0 4px;
  margin: 5px 0;
  color: var(--kb-text-primary);
}
.gb-input::placeholder {
  color: var(--kb-text-placeholder);
}

.gb-white-circle {
  width: 32px;
  height: 32px;
  border-radius: 50%;
  border: 0;
  background: var(--kb-cta-bg);
  color: var(--kb-cta-text);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  flex-shrink: 0;
  transition: background-color 0.14s ease, transform 0.12s ease;
}
.gb-white-circle:hover {
  background: var(--kb-cta-hover);
  transform: scale(1.04);
}
.gb-white-circle svg {
  width: 16px;
  height: 16px;
}
.gb-stop-sq {
  width: 10px;
  height: 10px;
  border-radius: 2.5px;
  background: currentColor;
}

/* Attachments */
.gb-att-list {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 7px;
}
.gb-att-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 3px 10px;
  border-radius: 999px;
  background: var(--kb-bg-pill);
  border: 1px solid var(--kb-border-pill);
  color: var(--kb-text-primary);
  font-size: 11.5px;
  text-decoration: none;
}
.gb-att-chip.is-user {
  background: rgba(255, 255, 255, 0.12);
  border-color: transparent;
  color: var(--kb-text-user-bubble);
}
.gb-att-size {
  font-size: 10.5px;
  opacity: 0.68;
}
.gb-att-rm {
  border: 0;
  background: transparent;
  color: var(--kb-text-muted);
  cursor: pointer;
  font-size: 14px;
  padding: 0 2px;
}

.gb-drag-overlay {
  position: absolute;
  inset: 0;
  background: rgba(0, 0, 0, 0.45);
  backdrop-filter: blur(4px);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 30;
  pointer-events: none;
}
.gb-drag-card {
  background: var(--kb-bg-surface);
  border: 1.5px dashed var(--kb-blue-bright);
  padding: 20px 30px;
  border-radius: 18px;
  font-size: 14.5px;
  font-weight: 500;
  color: var(--kb-text-primary);
  box-shadow: var(--kb-shadow-md);
}

/* ==================== RIGHT WORKSPACE DRAWER ==================== */
.gb-drawer {
  width: 312px;
  height: 100%;
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  background: var(--kb-bg-sidebar);
  border-left: 1px solid var(--kb-border-divider);
}
.gb-drawer-head {
  height: 54px;
  padding: 0 12px 0 14px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  border-bottom: 1px solid var(--kb-border-divider);
}
.gb-drawer-tabs {
  display: flex;
  gap: 4px;
}
.gb-dtab {
  border: 0;
  background: transparent;
  padding: 6px 11px;
  border-radius: 999px;
  font-family: var(--kb-font-sans);
  font-size: 12.5px;
  font-weight: 500;
  color: var(--kb-text-muted);
  cursor: pointer;
  transition: background-color 0.14s ease, color 0.14s ease;
}
.gb-dtab:hover {
  color: var(--kb-text-primary);
}
.gb-dtab.active {
  background: var(--kb-bg-pill);
  color: var(--kb-text-primary);
}
.gb-drawer-close {
  width: 28px;
  height: 28px;
  border-radius: 50%;
  border: 0;
  background: transparent;
  color: var(--kb-text-muted);
  font-size: 18px;
  line-height: 1;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
}
.gb-drawer-close:hover {
  background: var(--kb-bg-hover);
  color: var(--kb-text-primary);
}
.gb-drawer-body {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
}
.gb-info-panel {
  padding: 16px;
}
.gb-info-hero {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-bottom: 16px;
}
.gb-info-name {
  font-size: 15px;
  font-weight: 600;
}
.gb-info-role {
  font-size: 12px;
  color: var(--kb-text-muted);
  margin-top: 2px;
}
.gb-info-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 9px 0;
  border-bottom: 1px solid var(--kb-border-hairline);
  font-size: 12.5px;
}
.gb-info-k {
  color: var(--kb-text-muted);
  font-size: 12px;
}
.gb-info-v {
  font-weight: 500;
  color: var(--kb-text-primary);
}
.gb-info-block {
  margin-top: 14px;
}
.gb-tag-wrap {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 6px;
}
.gb-info-muted {
  margin-top: 5px;
  font-size: 12px;
  color: var(--kb-text-muted);
}
.gb-link {
  color: var(--kb-link);
  cursor: pointer;
}
.gb-link:hover {
  text-decoration: underline;
}
.gb-group-mem-row {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 0;
  border-bottom: 1px solid var(--kb-border-hairline);
}
.gb-group-mem-info {
  flex: 1;
  min-width: 0;
}
.gb-group-mem-name {
  font-size: 13px;
  font-weight: 600;
}
.gb-group-mem-sub {
  font-size: 11.5px;
  color: var(--kb-text-muted);
}

/* ==================== MOBILE RESPONSIVE ==================== */
@media (max-width: 768px) {
  .gb-mobile-backdrop {
    display: block;
    position: fixed;
    inset: 0;
    background: rgba(0, 0, 0, 0.52);
    z-index: 35;
  }
  .gb-sidebar {
    position: fixed;
    left: 0;
    top: 0;
    bottom: 0;
    width: 264px;
    transform: translateX(-100%);
    visibility: hidden;
    pointer-events: none;
    transition: transform 0.2s cubic-bezier(0.22, 1, 0.36, 1), visibility 0.2s ease;
    z-index: 40;
    box-shadow: var(--kb-shadow-md);
  }
  .gb-sidebar.collapsed {
    width: 264px;
  }
  .gb-sidebar.mobile-open {
    transform: translateX(0);
    visibility: visible;
    pointer-events: auto;
  }
  .desktop-only-when-collapsed {
    display: inline-flex;
  }
  .gb-ft-left,
  .gb-ft-right {
    width: auto;
    min-width: 44px;
  }
  .gb-right-pill {
    padding: 0 12px;
  }
  .gb-timeline {
    padding: 66px 14px 82px;
  }
  .gb-bot-col,
  .gb-bot-col.is-wide {
    max-width: 88%;
  }
  .gb-user-col {
    max-width: 82%;
  }
  .gb-composer-dock {
    padding: 14px 12px 12px;
  }
  .gb-drawer {
    position: fixed;
    right: 0;
    top: 0;
    bottom: 0;
    width: min(312px, 88vw);
    z-index: 40;
    box-shadow: var(--kb-shadow-md);
  }
}
</style>
