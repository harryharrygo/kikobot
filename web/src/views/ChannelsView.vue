<script setup lang="ts">
import { computed, reactive, ref } from 'vue';
import {
  NAlert,
  NButton,
  NCard,
  NForm,
  NFormItem,
  NInput,
  NModal,
  NPopconfirm,
  NRadioButton,
  NRadioGroup,
  NSelect,
  NSpace,
  NSwitch,
  NTag,
  useMessage,
} from 'naive-ui';
import { api } from '../api/client';
import BotAvatar from '../components/BotAvatar.vue';
import ChannelIcon from '../components/ChannelIcon.vue';
import type {
  Bot,
  IMChannel,
  IMChannelTestResult,
  IMPlatform,
  IMPlatformMeta,
  IMTriggerMode,
} from '../types';

const props = defineProps<{
  channels: IMChannel[];
  catalog: IMPlatformMeta[];
  bots: Bot[];
}>();

const emit = defineEmits<{ changed: [] }>();
const toast = useMessage();

const testingId = ref('');
const reconnectingId = ref('');
const togglingId = ref('');

// Create / Edit Modal
const modalOpen = ref(false);
const editingChannel = ref<IMChannel | null>(null);
const saving = ref(false);
const testingDraft = ref(false);
const draftTestResult = ref<IMChannelTestResult | null>(null);

const form = reactive({
  platform: 'feishu' as IMPlatform,
  name: '',
  bot_id: 'kiko',
  trigger_mode: 'mention_in_group' as IMTriggerMode,
  config: {} as Record<string, string>,
  secrets: {} as Record<string, string>,
  enabled: true,
});

const currentMeta = computed<IMPlatformMeta | undefined>(() =>
  props.catalog.find((m) => m.platform === form.platform),
);

const botOptions = computed(() =>
  props.bots.map((b) => ({
    label: b.role ? `${b.name} · ${b.role}` : b.name,
    value: b.id,
  })),
);

const defaultBotId = computed(() => {
  const def = props.bots.find((b) => b.is_default);
  return def?.id || props.bots[0]?.id || 'kiko';
});

const onlineCount = computed(
  () => props.channels.filter((c) => c.enabled && c.status === 'connected').length,
);

function metaFor(platform: string): IMPlatformMeta | undefined {
  return props.catalog.find((m) => m.platform === platform);
}

function botFor(botId: string): Bot | undefined {
  return props.bots.find((b) => b.id === botId);
}

function countByPlatform(platform: string): number {
  return props.channels.filter((c) => c.platform === platform).length;
}

function statusMeta(ch: IMChannel) {
  if (!ch.enabled) {
    return { type: 'default' as const, label: '已停用', dot: 'is-off' };
  }
  switch (ch.status) {
    case 'connected':
      return { type: 'success' as const, label: '已在线', dot: 'is-on' };
    case 'connecting':
      return { type: 'info' as const, label: '连接中', dot: 'is-wait' };
    case 'error':
      return { type: 'error' as const, label: '连接异常', dot: 'is-err' };
    default:
      return { type: 'warning' as const, label: '未连接', dot: 'is-off' };
  }
}

function triggerLabel(mode: IMTriggerMode): string {
  switch (mode) {
    case 'direct_only':
      return '仅私聊响应';
    case 'all_messages':
      return '私聊与群聊全响应';
    default:
      return '私聊直回 · 群聊 @触发';
  }
}

function formatEventTime(iso?: string): string {
  if (!iso) return '暂无消息';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '暂无消息';
  const mm = String(d.getMonth() + 1).padStart(2, '0');
  const dd = String(d.getDate()).padStart(2, '0');
  const hh = String(d.getHours()).padStart(2, '0');
  const mi = String(d.getMinutes()).padStart(2, '0');
  return `${mm}-${dd} ${hh}:${mi}`;
}

function defaultChannelName(meta: IMPlatformMeta): string {
  const existing = countByPlatform(meta.platform);
  const short = meta.name.split(' (')[0] || meta.name;
  return existing > 0 ? `${short} #${existing + 1}` : short;
}

function openCreate(meta: IMPlatformMeta) {
  editingChannel.value = null;
  draftTestResult.value = null;
  form.platform = meta.platform;
  form.name = defaultChannelName(meta);
  form.bot_id = defaultBotId.value;
  form.trigger_mode = 'mention_in_group';
  form.config = {};
  form.secrets = {};
  for (const f of meta.fields) {
    if (f.secret) {
      form.secrets[f.key] = '';
    } else {
      form.config[f.key] = f.default || '';
    }
  }
  form.enabled = true;
  modalOpen.value = true;
}

function openEdit(ch: IMChannel) {
  editingChannel.value = ch;
  draftTestResult.value = null;
  form.platform = ch.platform;
  form.name = ch.name;
  form.bot_id = ch.bot_id || defaultBotId.value;
  form.trigger_mode = ch.trigger_mode || 'mention_in_group';
  form.config = {};
  form.secrets = {};
  const meta = metaFor(ch.platform);
  if (meta) {
    for (const f of meta.fields) {
      if (f.secret) {
        form.secrets[f.key] = '';
      } else {
        form.config[f.key] = ch.config?.[f.key] ?? f.default ?? '';
      }
    }
  } else {
    form.config = { ...(ch.config || {}) };
  }
  form.enabled = ch.enabled;
  modalOpen.value = true;
}

function secretPlaceholder(key: string, fallback: string): string {
  const preview = editingChannel.value?.secret_previews?.[key];
  if (preview) {
    return `留空保持已保存密钥（${preview}）`;
  }
  return fallback;
}

function buildCleanedMap(raw: Record<string, string>): Record<string, string> {
  const out: Record<string, string> = {};
  for (const [k, v] of Object.entries(raw)) {
    const trimmed = (v || '').trim();
    if (trimmed) {
      out[k] = trimmed;
    }
  }
  return out;
}

async function runDraftTest() {
  testingDraft.value = true;
  draftTestResult.value = null;
  try {
    draftTestResult.value = await api.testDraftChannel({
      id: editingChannel.value?.id,
      platform: form.platform,
      name: form.name.trim(),
      config: buildCleanedMap(form.config),
      secrets: buildCleanedMap(form.secrets),
    });
  } catch (e) {
    draftTestResult.value = {
      ok: false,
      latency_ms: 0,
      message: e instanceof Error ? e.message : '凭证测试失败',
    };
  } finally {
    testingDraft.value = false;
  }
}

async function saveChannel() {
  if (!form.name.trim()) {
    toast.warning('请填写渠道名称');
    return;
  }
  const meta = currentMeta.value;
  if (meta) {
    for (const f of meta.fields) {
      if (!f.required) continue;
      if (f.secret) {
        const typed = (form.secrets[f.key] || '').trim();
        const hasSaved = Boolean(editingChannel.value?.secret_previews?.[f.key]);
        if (!typed && !hasSaved) {
          toast.warning(`请填写 ${f.label}`);
          return;
        }
      } else if (!(form.config[f.key] || '').trim()) {
        toast.warning(`请填写 ${f.label}`);
        return;
      }
    }
  }

  saving.value = true;
  try {
    const payload = {
      platform: form.platform,
      name: form.name.trim(),
      bot_id: form.bot_id || defaultBotId.value,
      trigger_mode: form.trigger_mode,
      config: buildCleanedMap(form.config),
      secrets: buildCleanedMap(form.secrets),
      enabled: form.enabled,
    };
    if (editingChannel.value) {
      const updated = await api.updateChannel(editingChannel.value.id, payload);
      toast.success(`已更新 IM 渠道「${updated.name}」`);
    } else {
      const created = await api.createChannel(payload);
      toast.success(
        created.enabled
          ? `已接入「${created.name}」，正在后台建立长连接…`
          : `已保存「${created.name}」（未启用）`,
      );
    }
    modalOpen.value = false;
    emit('changed');
  } catch (e) {
    toast.error(e instanceof Error ? e.message : '保存渠道失败');
  } finally {
    saving.value = false;
  }
}

async function testExisting(ch: IMChannel) {
  testingId.value = ch.id;
  try {
    const res = await api.testChannel(ch.id);
    if (res.ok) {
      toast.success(`${ch.name}：${res.message}`);
    } else {
      toast.error(`${ch.name}：${res.message}`);
    }
    emit('changed');
  } catch (e) {
    toast.error(e instanceof Error ? e.message : '凭证测试失败');
  } finally {
    testingId.value = '';
  }
}

async function reconnectExisting(ch: IMChannel) {
  reconnectingId.value = ch.id;
  try {
    await api.reconnectChannel(ch.id);
    toast.info(`正在重新连接「${ch.name}」…`);
    emit('changed');
  } catch (e) {
    toast.error(e instanceof Error ? e.message : '重连失败');
  } finally {
    reconnectingId.value = '';
  }
}

async function toggleEnabled(ch: IMChannel, val: boolean) {
  togglingId.value = ch.id;
  try {
    await api.updateChannel(ch.id, { enabled: val });
    toast.info(val ? `已启用「${ch.name}」，正在建立长连接…` : `已断开并停用「${ch.name}」`);
    emit('changed');
  } catch (e) {
    toast.error(e instanceof Error ? e.message : '切换失败');
  } finally {
    togglingId.value = '';
  }
}

async function removeChannel(ch: IMChannel) {
  try {
    await api.deleteChannel(ch.id);
    toast.success(`已移除 IM 渠道「${ch.name}」`);
    emit('changed');
  } catch (e) {
    toast.error(e instanceof Error ? e.message : '删除失败');
  }
}
</script>

<template>
  <div class="kb-page">
    <div class="kb-page-header">
      <div>
        <h1 class="kb-page-title">IM 接入渠道</h1>
        <p class="kb-page-sub">
          通过平台官方长连接 / 长轮询把飞书、钉钉、企业微信智能机器人、Telegram 直接接到本机 KikoBot，无需公网 IP 或内网穿透
        </p>
      </div>
      <div class="kb-header-stat">
        <NTag :type="onlineCount > 0 ? 'success' : 'default'" :bordered="false" round>
          {{ onlineCount > 0 ? `${onlineCount} 个渠道在线` : '暂无在线渠道' }}
        </NTag>
      </div>
    </div>

    <div class="kb-tip-banner">
      <div class="kb-tip-dot" />
      <div class="kb-tip-text">
        <strong>工作方式：</strong>每个 IM 渠道绑定一位 KikoBot Bot。来自 IM 的单聊或群聊会自动在该 Bot 下创建独立同步话题，Bot 完整复用它的模型、工作区、连接器与干活的 Agent（ACP）能力，回复后实时回传到原 IM 会话。
      </div>
    </div>

    <!-- Configured IM Channels -->
    <section v-if="channels.length > 0" class="kb-section">
      <div class="kb-sec-title">已接入的 IM 渠道 ({{ channels.length }})</div>
      <div class="kb-card-grid">
        <NCard v-for="ch in channels" :key="ch.id" size="small" class="kb-ch-card">
          <div class="kb-ch-head">
            <ChannelIcon :platform="ch.platform" size="md" />
            <div class="kb-ch-titles">
              <div class="kb-ch-name-row">
                <span class="kb-ch-name">{{ ch.name }}</span>
                <NTag size="tiny" :type="statusMeta(ch).type" :bordered="false">
                  <span class="kb-status-inline">
                    <span class="kb-status-dot" :class="statusMeta(ch).dot" />
                    {{ statusMeta(ch).label }}
                  </span>
                </NTag>
              </div>
              <div class="kb-ch-sub">
                <span>{{ metaFor(ch.platform)?.name || ch.platform }}</span>
                <span v-if="ch.bot_identity" class="kb-ch-ident">· {{ ch.bot_identity }}</span>
              </div>
            </div>
            <NSwitch
              size="small"
              :value="ch.enabled"
              :loading="togglingId === ch.id"
              @update:value="(v) => toggleEnabled(ch, v)"
            />
          </div>

          <!-- Bound Bot + Trigger Mode -->
          <div class="kb-route-box">
            <div class="kb-route-bot">
              <span class="kb-route-label">路由至</span>
              <BotAvatar
                v-if="botFor(ch.bot_id)"
                :name="botFor(ch.bot_id)!.name"
                :avatar="botFor(ch.bot_id)!.avatar"
                :is-default="botFor(ch.bot_id)!.is_default"
                size="xs"
              />
              <span class="kb-route-bot-name">{{ botFor(ch.bot_id)?.name || ch.bot_id }}</span>
            </div>
            <NTag size="tiny" :bordered="false" type="info">{{ triggerLabel(ch.trigger_mode) }}</NTag>
          </div>

          <div class="kb-ch-metrics">
            <span>累计收信 <strong>{{ ch.message_count || 0 }}</strong> 条</span>
            <span>最近活跃：{{ formatEventTime(ch.last_event_at) }}</span>
          </div>

          <div v-if="ch.last_error && ch.enabled" class="kb-ch-err">
            {{ ch.last_error }}
          </div>

          <template #action>
            <div class="kb-ch-actions">
              <NButton
                size="tiny"
                secondary
                :loading="testingId === ch.id"
                @click="testExisting(ch)"
              >
                测试凭证
              </NButton>
              <NButton
                v-if="ch.enabled"
                size="tiny"
                quaternary
                :loading="reconnectingId === ch.id"
                @click="reconnectExisting(ch)"
              >
                重连
              </NButton>
              <NButton size="tiny" quaternary @click="openEdit(ch)">编辑</NButton>
              <NPopconfirm @positive-click="removeChannel(ch)">
                <template #trigger>
                  <NButton size="tiny" quaternary type="error">删除</NButton>
                </template>
                确定断开并移除 IM 渠道「{{ ch.name }}」？已有对话记录将保留在对应 Bot 话题中。
              </NPopconfirm>
            </div>
          </template>
        </NCard>
      </div>
    </section>

    <!-- Supported Platforms Catalog -->
    <section class="kb-section">
      <div class="kb-sec-title">支持的 IM 平台</div>
      <div class="kb-card-grid">
        <div v-for="meta in catalog" :key="meta.platform" class="kb-plat-card">
          <div class="kb-plat-top">
            <ChannelIcon :platform="meta.platform" size="lg" />
            <div class="kb-plat-meta">
              <div class="kb-plat-name-row">
                <span class="kb-plat-name">{{ meta.name }}</span>
                <NTag
                  v-if="countByPlatform(meta.platform) > 0"
                  size="tiny"
                  type="success"
                  :bordered="false"
                >
                  已接入 {{ countByPlatform(meta.platform) }} 个
                </NTag>
              </div>
              <div class="kb-plat-transport">{{ meta.transport_tag }}</div>
            </div>
          </div>

          <p class="kb-plat-desc">{{ meta.description }}</p>

          <div class="kb-plat-fields">
            <span class="kb-pf-label">凭证项：</span>
            <span v-for="f in meta.fields" :key="f.key" class="kb-pf-pill">
              {{ f.label }}
            </span>
          </div>

          <div class="kb-plat-foot">
            <a
              :href="meta.console_url"
              target="_blank"
              rel="noopener noreferrer"
              class="kb-console-link"
            >
              {{ meta.console_label }}
            </a>
            <NButton size="small" type="primary" secondary @click="openCreate(meta)">
              + 接入渠道
            </NButton>
          </div>
        </div>
      </div>
    </section>

    <!-- Create / Edit Guided Modal -->
    <NModal
      v-model:show="modalOpen"
      preset="card"
      :title="
        editingChannel
          ? `编辑 ${currentMeta?.name || editingChannel.platform}`
          : `接入 ${currentMeta?.name || form.platform}`
      "
      style="width: 620px; max-width: 94vw"
    >
      <!-- Guided Setup Steps -->
      <div v-if="currentMeta" class="kb-guide-box">
        <div class="kb-guide-head">
          <div class="kb-guide-title">
            <ChannelIcon :platform="currentMeta.platform" size="sm" />
            <div>
              <div class="kb-guide-name">{{ currentMeta.name }} 配置指引</div>
              <div class="kb-guide-tag">{{ currentMeta.transport_tag }}</div>
            </div>
          </div>
          <a
            :href="currentMeta.console_url"
            target="_blank"
            rel="noopener noreferrer"
            class="kb-guide-link"
          >
            {{ currentMeta.console_label }}
          </a>
        </div>
        <ol class="kb-guide-steps">
          <li v-for="(step, idx) in currentMeta.setup_steps" :key="idx">{{ step }}</li>
        </ol>
      </div>

      <NForm label-placement="top" size="medium" style="margin-top: 14px">
        <div class="kb-grid-2">
          <NFormItem label="渠道名称" required>
            <NInput v-model:value="form.name" placeholder="例如：团队飞书机器人" />
          </NFormItem>
          <NFormItem label="路由至哪位 Bot" required>
            <NSelect
              v-model:value="form.bot_id"
              :options="botOptions"
              placeholder="选择负责回复的 Bot"
            />
          </NFormItem>
        </div>

        <NFormItem label="消息触发规则">
          <NRadioGroup v-model:value="form.trigger_mode">
            <NRadioButton value="mention_in_group">私聊直回 · 群聊仅 @触发</NRadioButton>
            <NRadioButton value="direct_only">仅限私聊</NRadioButton>
            <NRadioButton value="all_messages">私聊与群聊全部响应</NRadioButton>
          </NRadioGroup>
        </NFormItem>

        <template v-if="currentMeta">
          <NFormItem
            v-for="field in currentMeta.fields"
            :key="field.key"
            :label="field.label"
            :required="field.required"
          >
            <NInput
              v-if="field.secret"
              v-model:value="form.secrets[field.key]"
              type="password"
              show-password-on="click"
              :placeholder="secretPlaceholder(field.key, field.placeholder)"
              autocomplete="off"
            />
            <NInput
              v-else
              v-model:value="form.config[field.key]"
              :placeholder="field.placeholder"
              autocomplete="off"
            />
            <template v-if="field.help" #feedback>{{ field.help }}</template>
          </NFormItem>
        </template>

        <NFormItem label="保存后立即上线">
          <div class="kb-enable-row">
            <NSwitch v-model:value="form.enabled" />
            <span class="kb-enable-hint">
              {{ form.enabled ? '开启后 KikoBot 立即建立后台长连接并自动断线重连' : '仅保存凭证，暂不建立连接' }}
            </span>
          </div>
        </NFormItem>
      </NForm>

      <NAlert
        v-if="draftTestResult"
        :type="draftTestResult.ok ? 'success' : 'error'"
        style="margin-top: 6px"
      >
        {{ draftTestResult.message }}
      </NAlert>

      <template #footer>
        <div class="kb-modal-foot">
          <NButton secondary :loading="testingDraft" @click="runDraftTest">测试凭证连通性</NButton>
          <NSpace>
            <NButton @click="modalOpen = false">取消</NButton>
            <NButton type="primary" :loading="saving" @click="saveChannel">
              {{ editingChannel ? '保存修改' : form.enabled ? '保存并上线' : '保存' }}
            </NButton>
          </NSpace>
        </div>
      </template>
    </NModal>
  </div>
</template>

<style scoped>
.kb-page {
  height: 100%;
  overflow-y: auto;
  padding: 24px 32px 44px;
}
.kb-page-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  flex-wrap: wrap;
  margin-bottom: 16px;
}
.kb-page-title {
  margin: 0;
  font-size: 20px;
  font-weight: 700;
}
.kb-page-sub {
  margin: 5px 0 0;
  font-size: 13px;
  color: var(--kb-text-muted);
  max-width: 720px;
  line-height: 1.5;
}
.kb-header-stat {
  flex-shrink: 0;
  padding-top: 2px;
}
.kb-tip-banner {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 11px 14px;
  border-radius: 11px;
  background: var(--kb-bg-subtle);
  border: 1px solid var(--kb-border-subtle);
  margin-bottom: 22px;
}
.kb-tip-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--kb-accent);
  margin-top: 6px;
  flex-shrink: 0;
}
.kb-tip-text {
  font-size: 12.5px;
  color: var(--kb-text-secondary);
  line-height: 1.55;
}
.kb-section {
  margin-bottom: 26px;
}
.kb-sec-title {
  font-size: 14px;
  font-weight: 700;
  margin-bottom: 12px;
  color: var(--kb-text-primary);
}
.kb-card-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(340px, 1fr));
  gap: 14px;
}
.kb-ch-head {
  display: flex;
  align-items: center;
  gap: 11px;
}
.kb-ch-titles {
  flex: 1;
  min-width: 0;
}
.kb-ch-name-row {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
}
.kb-ch-name {
  font-size: 14.5px;
  font-weight: 700;
  color: var(--kb-text-primary);
}
.kb-status-inline {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}
.kb-status-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  display: inline-block;
}
.kb-status-dot.is-on {
  background: #10b981;
}
.kb-status-dot.is-wait {
  background: #2563eb;
}
.kb-status-dot.is-err {
  background: #dc2626;
}
.kb-status-dot.is-off {
  background: #a8a29e;
}
.kb-ch-sub {
  margin-top: 2px;
  font-size: 12px;
  color: var(--kb-text-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.kb-ch-ident {
  font-family: var(--kb-font-mono);
  font-size: 11px;
}
.kb-route-box {
  margin-top: 12px;
  padding: 8px 10px;
  border-radius: 9px;
  background: var(--kb-bg-subtle);
  border: 1px solid var(--kb-border-hairline);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.kb-route-bot {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
}
.kb-route-label {
  font-size: 11.5px;
  color: var(--kb-text-muted);
}
.kb-route-bot-name {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--kb-text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.kb-ch-metrics {
  margin-top: 10px;
  display: flex;
  justify-content: space-between;
  font-size: 12px;
  color: var(--kb-text-muted);
}
.kb-ch-err {
  margin-top: 10px;
  padding: 7px 10px;
  border-radius: 8px;
  background: var(--kb-danger-soft);
  color: var(--kb-danger);
  font-size: 12px;
  line-height: 1.45;
  word-break: break-word;
}
.kb-ch-actions {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.kb-plat-card {
  background: var(--kb-bg-surface);
  border: 1px solid var(--kb-border-subtle);
  border-radius: 13px;
  padding: 15px 16px;
  display: flex;
  flex-direction: column;
}
.kb-plat-top {
  display: flex;
  align-items: center;
  gap: 12px;
}
.kb-plat-meta {
  flex: 1;
  min-width: 0;
}
.kb-plat-name-row {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
}
.kb-plat-name {
  font-size: 15px;
  font-weight: 700;
  color: var(--kb-text-primary);
}
.kb-plat-transport {
  margin-top: 2px;
  font-size: 11.5px;
  color: var(--kb-accent);
  font-weight: 500;
}
.kb-plat-desc {
  margin: 10px 0 10px;
  font-size: 12.5px;
  color: var(--kb-text-secondary);
  line-height: 1.55;
  flex: 1;
}
.kb-plat-fields {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  margin-bottom: 12px;
}
.kb-pf-label {
  font-size: 11.5px;
  color: var(--kb-text-muted);
}
.kb-pf-pill {
  font-size: 11px;
  padding: 2px 7px;
  border-radius: 6px;
  background: var(--kb-bg-muted);
  color: var(--kb-text-secondary);
}
.kb-plat-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding-top: 10px;
  border-top: 1px solid var(--kb-border-hairline);
}
.kb-console-link {
  font-size: 12px;
  color: var(--kb-text-secondary);
  text-decoration: none;
}
.kb-console-link:hover {
  color: var(--kb-accent);
  text-decoration: underline;
}

.kb-guide-box {
  background: var(--kb-bg-subtle);
  border: 1px solid var(--kb-border-subtle);
  border-radius: 10px;
  padding: 12px 14px;
}
.kb-guide-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 8px;
}
.kb-guide-title {
  display: flex;
  align-items: center;
  gap: 9px;
}
.kb-guide-name {
  font-size: 13px;
  font-weight: 700;
  color: var(--kb-text-primary);
}
.kb-guide-tag {
  font-size: 11px;
  color: var(--kb-text-muted);
}
.kb-guide-link {
  font-size: 12px;
  font-weight: 600;
  color: var(--kb-accent);
  text-decoration: none;
  flex-shrink: 0;
}
.kb-guide-link:hover {
  text-decoration: underline;
}
.kb-guide-steps {
  margin: 0;
  padding-left: 18px;
  font-size: 12px;
  color: var(--kb-text-secondary);
  line-height: 1.6;
}
.kb-guide-steps li + li {
  margin-top: 3px;
}
.kb-grid-2 {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}
.kb-enable-row {
  display: flex;
  align-items: center;
  gap: 10px;
}
.kb-enable-hint {
  font-size: 12px;
  color: var(--kb-text-muted);
}
.kb-modal-foot {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
}
</style>
