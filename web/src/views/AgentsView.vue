<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue';
import {
  NAlert,
  NButton,
  NCard,
  NForm,
  NFormItem,
  NInput,
  NInputNumber,
  NModal,
  NPopconfirm,
  NRadioButton,
  NRadioGroup,
  NSpace,
  NSwitch,
  NTag,
  useMessage,
} from 'naive-ui';
import { api } from '../api/client';
import AgentIcon from '../components/AgentIcon.vue';
import type {
  AgentDetectionResult,
  AgentPermissionMode,
  AgentPresetMeta,
  AgentTestResult,
  WorkerAgent,
  WorkerAgentPreset,
} from '../types';

const props = defineProps<{
  agents: WorkerAgent[];
  presets: AgentPresetMeta[];
  detections: AgentDetectionResult[];
}>();

const emit = defineEmits<{ changed: []; rescan: [] }>();
const toast = useMessage();

const scanning = ref(false);
const quickAddingPreset = ref('');
const testingId = ref('');

// Create / Edit Modal
const modalOpen = ref(false);
const editingAgent = ref<WorkerAgent | null>(null);
const saving = ref(false);
const testingDraft = ref(false);
const draftTestResult = ref<AgentTestResult | null>(null);

const form = reactive({
  preset: 'custom' as WorkerAgentPreset,
  name: '',
  description: '',
  capabilitiesText: '',
  command: '',
  argsText: '',
  envRows: [] as Array<{ key: string; value: string; masked?: boolean }>,
  removedEnvKeys: [] as string[],
  permission_mode: 'auto_workspace' as AgentPermissionMode,
  timeout_sec: 600,
  enabled: true,
});

const builtInPresets = computed(() => props.presets.filter((p) => p.preset !== 'custom'));

function detectionFor(preset: string): AgentDetectionResult | undefined {
  return props.detections.find((d) => d.preset === preset);
}

function countByPreset(preset: string): number {
  return props.agents.filter((a) => a.preset === preset).length;
}

function permissionLabel(mode: AgentPermissionMode): string {
  if (mode === 'auto_all') return '完全托管';
  if (mode === 'ask_always') return '每次确认';
  return '工作区内自动放行';
}

function statusTag(status: WorkerAgent['status']) {
  if (status === 'ready') return { type: 'success' as const, label: 'ACP 就绪' };
  if (status === 'error') return { type: 'error' as const, label: '握手异常' };
  return { type: 'warning' as const, label: '待连通测试' };
}

function parseArgs(text: string): string[] {
  return text
    .split(/\s+/)
    .map((s) => s.trim())
    .filter(Boolean);
}

function parseCapabilities(text: string): string[] {
  return text
    .split(/[,，、\n]+/)
    .map((s) => s.trim())
    .filter(Boolean);
}

function buildEnvPayload(): Record<string, string> {
  const out: Record<string, string> = {};
  for (const row of form.envRows) {
    const k = row.key.trim();
    if (!k) continue;
    out[k] = row.value.trim();
  }
  return out;
}

function addEnvRow() {
  form.envRows.push({ key: '', value: '' });
}

function removeEnvRow(idx: number) {
  const row = form.envRows[idx];
  if (row && row.key.trim()) {
    form.removedEnvKeys.push(row.key.trim());
  }
  form.envRows.splice(idx, 1);
}

function openCreatePreset(meta?: AgentPresetMeta) {
  editingAgent.value = null;
  draftTestResult.value = null;
  const det = meta ? detectionFor(meta.preset) : undefined;
  form.preset = meta?.preset || 'custom';
  form.name = meta?.name || '';
  form.description = meta?.description || '';
  form.capabilitiesText = (meta?.default_capabilities || []).join('，');
  form.command = det?.recommended_command || meta?.default_command || '';
  form.argsText = (det?.recommended_args?.length ? det.recommended_args : meta?.default_args || []).join(' ');
  form.envRows = [];
  form.removedEnvKeys = [];
  form.permission_mode = 'auto_workspace';
  form.timeout_sec = 600;
  form.enabled = true;
  modalOpen.value = true;
}

function openEdit(agent: WorkerAgent) {
  editingAgent.value = agent;
  draftTestResult.value = null;
  form.preset = agent.preset;
  form.name = agent.name;
  form.description = agent.description;
  form.capabilitiesText = (agent.capabilities || []).join('，');
  form.command = agent.command;
  form.argsText = (agent.args || []).join(' ');
  form.envRows = Object.entries(agent.env_previews || {}).map(([k, v]) => ({
    key: k,
    value: v,
    masked: v.includes('••••'),
  }));
  form.removedEnvKeys = [];
  form.permission_mode = agent.permission_mode || 'auto_workspace';
  form.timeout_sec = agent.timeout_sec || 600;
  form.enabled = agent.enabled;
  modalOpen.value = true;
}

async function quickConnectPreset(meta: AgentPresetMeta) {
  const det = detectionFor(meta.preset);
  if (!det || !det.can_quick_connect) {
    openCreatePreset(meta);
    return;
  }
  quickAddingPreset.value = meta.preset;
  try {
    const created = await api.createAgent({
      preset: meta.preset,
      name: meta.name,
      description: meta.description,
      capabilities: [...meta.default_capabilities],
      command: det.recommended_command || meta.default_command,
      args: det.recommended_args?.length ? det.recommended_args : meta.default_args,
      permission_mode: 'auto_workspace',
      timeout_sec: 600,
      enabled: true,
    });
    toast.info(`已添加 ${created.name}，正在执行 ACP initialize 握手验证…`);
    const res = await api.testAgent(created.id);
    if (res.ok) {
      toast.success(`${created.name} 接入成功：${res.message}`);
    } else {
      toast.warning(`${created.name} 已添加，但握手未通过：${res.message}`);
    }
    emit('changed');
  } catch (e) {
    toast.error(e instanceof Error ? e.message : '接入失败');
  } finally {
    quickAddingPreset.value = '';
  }
}

async function runDraftTest() {
  if (!form.command.trim()) {
    toast.warning('请先填写 ACP 启动命令');
    return;
  }
  testingDraft.value = true;
  draftTestResult.value = null;
  try {
    draftTestResult.value = await api.testDraftAgent({
      id: editingAgent.value?.id,
      preset: form.preset,
      name: form.name,
      command: form.command.trim(),
      args: parseArgs(form.argsText),
      env: buildEnvPayload(),
    });
  } catch (e) {
    draftTestResult.value = {
      ok: false,
      latency_ms: 0,
      message: e instanceof Error ? e.message : '测试失败',
    };
  } finally {
    testingDraft.value = false;
  }
}

async function saveAgent() {
  if (!form.name.trim() || !form.command.trim()) {
    toast.warning('名称和 ACP 启动命令不能为空');
    return;
  }
  saving.value = true;
  try {
    const payload = {
      preset: form.preset,
      name: form.name.trim(),
      description: form.description.trim(),
      capabilities: parseCapabilities(form.capabilitiesText),
      command: form.command.trim(),
      args: parseArgs(form.argsText),
      env: buildEnvPayload(),
      remove_env_keys: form.removedEnvKeys,
      permission_mode: form.permission_mode,
      timeout_sec: form.timeout_sec,
      enabled: form.enabled,
    };
    let saved: WorkerAgent;
    if (editingAgent.value) {
      saved = await api.updateAgent(editingAgent.value.id, payload);
      toast.success(`已更新 ${saved.name}`);
    } else {
      saved = await api.createAgent(payload);
      toast.success(`已接入干活的 Agent：${saved.name}`);
    }
    modalOpen.value = false;
    emit('changed');
  } catch (e) {
    toast.error(e instanceof Error ? e.message : '保存失败');
  } finally {
    saving.value = false;
  }
}

async function testExisting(agent: WorkerAgent) {
  testingId.value = agent.id;
  try {
    const res = await api.testAgent(agent.id);
    if (res.ok) {
      toast.success(`${agent.name}: ${res.message}`);
    } else {
      toast.error(`${agent.name}: ${res.message}`);
    }
    emit('changed');
  } catch (e) {
    toast.error(e instanceof Error ? e.message : 'ACP 握手失败');
  } finally {
    testingId.value = '';
  }
}

async function toggleEnabled(agent: WorkerAgent, val: boolean) {
  try {
    await api.updateAgent(agent.id, {
      preset: agent.preset,
      name: agent.name,
      description: agent.description,
      capabilities: agent.capabilities,
      command: agent.command,
      args: agent.args,
      permission_mode: agent.permission_mode,
      timeout_sec: agent.timeout_sec,
      enabled: val,
    });
    emit('changed');
  } catch (e) {
    toast.error(e instanceof Error ? e.message : '切换失败');
  }
}

async function removeAgent(agent: WorkerAgent) {
  try {
    await api.deleteAgent(agent.id);
    toast.success(`已移除 ${agent.name}`);
    emit('changed');
  } catch (e) {
    toast.error(e instanceof Error ? e.message : '删除失败');
  }
}

async function copyInstallCmd(cmd: string) {
  try {
    await navigator.clipboard.writeText(cmd);
    toast.success('安装命令已复制到剪贴板');
  } catch {
    toast.info(cmd);
  }
}

async function handleRescan() {
  scanning.value = true;
  try {
    emit('rescan');
  } finally {
    setTimeout(() => {
      scanning.value = false;
    }, 350);
  }
}

onMounted(() => {
  if (props.detections.length === 0) {
    emit('rescan');
  }
});
</script>

<template>
  <div class="kb-page">
    <div class="kb-page-header">
      <div>
        <h1 class="kb-page-title">干活的 Agent（ACP 接入）</h1>
        <p class="kb-page-sub">
          通过标准 Agent Client Protocol（ACP）接入本机 Codex、Claude Code、AGY、WorkBuddy 等专业执行器；Bot 会按各自定位自主把活派给合适的 Agent
        </p>
      </div>
      <NSpace>
        <NButton size="small" secondary :loading="scanning" @click="handleRescan">
          重新扫描本机 CLI
        </NButton>
        <NButton size="small" type="primary" @click="openCreatePreset()">
          + 自定义 ACP Agent
        </NButton>
      </NSpace>
    </div>

    <!-- Connected Worker Agents -->
    <section v-if="agents.length > 0" class="kb-section">
      <div class="kb-sec-title">已接入的干活的 Agent ({{ agents.length }})</div>
      <div class="kb-card-grid">
        <NCard v-for="ag in agents" :key="ag.id" class="kb-ag-card">
          <div class="kb-ag-head">
            <AgentIcon :preset="ag.preset" size="md" />
            <div class="kb-ag-titles">
              <div class="kb-ag-name-row">
                <span class="kb-ag-name">{{ ag.name }}</span>
                <NTag size="tiny" :type="statusTag(ag.status).type" :bordered="false">
                  {{ statusTag(ag.status).label }}
                </NTag>
                <NTag size="tiny" :bordered="false">{{ permissionLabel(ag.permission_mode) }}</NTag>
              </div>
              <div class="kb-ag-cmd">
                <code>{{ ag.command }} {{ (ag.args || []).join(' ') }}</code>
              </div>
            </div>
            <NSwitch :value="ag.enabled" size="small" @update:value="(v) => toggleEnabled(ag, v)" />
          </div>

          <p v-if="ag.description" class="kb-ag-desc">{{ ag.description }}</p>

          <div v-if="ag.capabilities && ag.capabilities.length" class="kb-cap-tags">
            <NTag v-for="cap in ag.capabilities" :key="cap" size="tiny" type="info" :bordered="false">
              {{ cap }}
            </NTag>
          </div>

          <div v-if="ag.last_error && ag.status === 'error'" class="kb-ag-err">
            {{ ag.last_error }}
          </div>

          <template #footer>
            <div class="kb-ag-actions">
              <NButton
                size="small"
                secondary
                :loading="testingId === ag.id"
                @click="testExisting(ag)"
              >
                测试 ACP 握手
              </NButton>
              <NButton size="small" quaternary @click="openEdit(ag)">编辑</NButton>
              <NPopconfirm @positive-click="removeAgent(ag)">
                <template #trigger>
                  <NButton size="small" quaternary type="error">移除</NButton>
                </template>
                确定移除干活的 Agent「{{ ag.name }}」吗？
              </NPopconfirm>
            </div>
          </template>
        </NCard>
      </div>
    </section>

    <!-- Built-in 4 Presets + Local Environment Auto-Detection -->
    <section class="kb-section">
      <div class="kb-sec-title">本地预置 Agent（标准 ACP 接入）</div>
      <div class="kb-card-grid">
        <div v-for="meta in builtInPresets" :key="meta.preset" class="kb-preset-card">
          <div class="kb-pr-top">
            <AgentIcon :preset="meta.preset" size="lg" />
            <div class="kb-pr-meta">
              <div class="kb-pr-name-row">
                <span class="kb-pr-name">{{ meta.name }}</span>
                <NTag v-if="countByPreset(meta.preset) > 0" size="tiny" type="success" :bordered="false">
                  已接入 {{ countByPreset(meta.preset) }}
                </NTag>
                <NTag
                  v-else-if="detectionFor(meta.preset)?.can_quick_connect"
                  size="tiny"
                  type="success"
                  :bordered="false"
                >
                  本机已就绪
                </NTag>
                <NTag
                  v-else-if="detectionFor(meta.preset)?.app_found"
                  size="tiny"
                  type="warning"
                  :bordered="false"
                >
                  需 CLI / 自定义路径
                </NTag>
                <NTag v-else size="tiny" :bordered="false">待安装</NTag>
              </div>
              <div class="kb-pr-tagline">{{ meta.tagline }}</div>
            </div>
          </div>

          <p class="kb-pr-desc">{{ meta.description }}</p>

          <div v-if="detectionFor(meta.preset)" class="kb-detect-note">
            {{ detectionFor(meta.preset)?.status_note }}
          </div>

          <div class="kb-cap-tags">
            <span v-for="cap in meta.default_capabilities" :key="cap" class="kb-cap-pill">
              {{ cap }}
            </span>
          </div>

          <div class="kb-pr-foot">
            <div class="kb-pr-install">
              <button
                v-if="meta.install_hint && !detectionFor(meta.preset)?.cli_found"
                type="button"
                class="kb-copy-hint"
                :title="meta.install_hint"
                @click="copyInstallCmd(meta.install_hint)"
              >
                复制安装命令
              </button>
              <code v-else class="kb-pr-cmd">
                {{ detectionFor(meta.preset)?.recommended_command || meta.default_command }}
                {{ (detectionFor(meta.preset)?.recommended_args || meta.default_args).join(' ') }}
              </code>
            </div>
            <div class="kb-pr-btns">
              <NButton size="tiny" quaternary @click="openCreatePreset(meta)">自定义</NButton>
              <NButton
                size="tiny"
                type="primary"
                :secondary="!detectionFor(meta.preset)?.can_quick_connect"
                :loading="quickAddingPreset === meta.preset"
                @click="quickConnectPreset(meta)"
              >
                {{ detectionFor(meta.preset)?.can_quick_connect ? '一键接入' : '配置接入' }}
              </NButton>
            </div>
          </div>
        </div>
      </div>
    </section>

    <!-- Create / Edit ACP Worker Agent Modal -->
    <NModal
      v-model:show="modalOpen"
      preset="card"
      :title="editingAgent ? `编辑干活的 Agent · ${editingAgent.name}` : '接入干活的 Agent (ACP)'"
      style="width: min(620px, 95vw)"
    >
      <NForm label-placement="top" size="small">
        <div class="kb-grid-2">
          <NFormItem label="显示名称" required>
            <NInput v-model:value="form.name" placeholder="例如：Codex / Claude Code / AGY / WorkBuddy" />
          </NFormItem>
          <NFormItem label="超时时间（秒）">
            <NInputNumber v-model:value="form.timeout_sec" :min="30" :max="3600" style="width: 100%" />
          </NFormItem>
        </div>

        <NFormItem label="角色与能力说明（Bot 据此决定把什么活分给它）">
          <NInput
            v-model:value="form.description"
            type="textarea"
            :autosize="{ minRows: 2, maxRows: 4 }"
            placeholder="例如：擅长复杂代码库架构理解、多文件重构与 Code Review"
          />
        </NFormItem>

        <NFormItem label="擅长领域标签（逗号分隔）">
          <NInput v-model:value="form.capabilitiesText" placeholder="代码生成，大范围重构，单元测试，排错" />
        </NFormItem>

        <div class="kb-grid-2">
          <NFormItem label="ACP 启动命令 (command)" required>
            <NInput v-model:value="form.command" placeholder="例如：npx / agy / codebuddy / codex-acp" />
          </NFormItem>
          <NFormItem label="启动参数 (args，空格分隔)">
            <NInput
              v-model:value="form.argsText"
              placeholder="例如：-y @agentclientprotocol/codex-acp 或 acp / --acp"
            />
          </NFormItem>
        </div>

        <NFormItem label="权限治理策略（ACP session/request_permission）">
          <NRadioGroup v-model:value="form.permission_mode" size="small">
            <NRadioButton value="auto_workspace">工作区内自动放行（推荐）</NRadioButton>
            <NRadioButton value="auto_all">完全托管自动允许</NRadioButton>
            <NRadioButton value="ask_always">每次操作都弹窗确认</NRadioButton>
          </NRadioGroup>
        </NFormItem>

        <NFormItem label="附加环境变量（可选，如 API Key / 内部网络配置；留空复用本机登录态）">
          <div class="kb-env-list">
            <div v-for="(row, idx) in form.envRows" :key="idx" class="kb-env-row">
              <NInput v-model:value="row.key" size="small" placeholder="变量名，如 CODEBUDDY_API_KEY" />
              <NInput
                v-model:value="row.value"
                size="small"
                :type="row.key.toUpperCase().includes('KEY') || row.key.toUpperCase().includes('TOKEN') ? 'password' : 'text'"
                show-password-on="click"
                placeholder="变量值"
              />
              <NButton size="small" quaternary type="error" @click="removeEnvRow(idx)">删</NButton>
            </div>
            <NButton size="tiny" secondary @click="addEnvRow">+ 添加环境变量</NButton>
          </div>
        </NFormItem>
      </NForm>

      <NAlert v-if="draftTestResult" :type="draftTestResult.ok ? 'success' : 'error'" style="margin-top: 8px">
        {{ draftTestResult.message }}
      </NAlert>

      <template #footer>
        <div class="kb-modal-foot">
          <NButton secondary :loading="testingDraft" @click="runDraftTest">测试 ACP 握手</NButton>
          <NSpace>
            <NButton @click="modalOpen = false">取消</NButton>
            <NButton type="primary" :loading="saving" @click="saveAgent">保存</NButton>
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
  margin-bottom: 20px;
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
  grid-template-columns: repeat(auto-fill, minmax(330px, 1fr));
  gap: 14px;
}
.kb-ag-head {
  display: flex;
  align-items: center;
  gap: 11px;
}
.kb-ag-titles {
  flex: 1;
  min-width: 0;
}
.kb-ag-name-row {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
.kb-ag-name {
  font-size: 14.5px;
  font-weight: 700;
}
.kb-ag-cmd {
  margin-top: 3px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.kb-ag-cmd code {
  font-family: var(--kb-font-mono);
  font-size: 11px;
  color: var(--kb-text-muted);
}
.kb-ag-desc {
  margin: 10px 0 8px;
  font-size: 12.5px;
  color: var(--kb-text-secondary);
  line-height: 1.5;
}
.kb-cap-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 6px;
}
.kb-ag-err {
  margin-top: 10px;
  padding: 7px 10px;
  border-radius: 8px;
  background: var(--kb-danger-soft);
  color: var(--kb-danger);
  font-size: 12px;
  line-height: 1.45;
  word-break: break-word;
}
.kb-ag-actions {
  display: flex;
  align-items: center;
  gap: 6px;
}

.kb-preset-card {
  background: var(--kb-bg-surface);
  border: 1px solid var(--kb-border-subtle);
  border-radius: 13px;
  padding: 15px 16px;
  display: flex;
  flex-direction: column;
}
.kb-pr-top {
  display: flex;
  align-items: center;
  gap: 12px;
}
.kb-pr-meta {
  flex: 1;
  min-width: 0;
}
.kb-pr-name-row {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
}
.kb-pr-name {
  font-size: 15px;
  font-weight: 700;
}
.kb-pr-tagline {
  font-size: 12px;
  color: var(--kb-text-muted);
  margin-top: 2px;
}
.kb-pr-desc {
  margin: 10px 0 8px;
  font-size: 12.5px;
  color: var(--kb-text-secondary);
  line-height: 1.55;
  flex: 1;
}
.kb-detect-note {
  padding: 7px 10px;
  border-radius: 8px;
  background: var(--kb-bg-subtle);
  border: 1px solid var(--kb-border-hairline);
  font-size: 11.5px;
  color: var(--kb-text-secondary);
  line-height: 1.45;
  margin-bottom: 8px;
}
.kb-cap-pill {
  font-size: 11px;
  padding: 2px 7px;
  border-radius: 6px;
  background: var(--kb-bg-muted);
  color: var(--kb-text-secondary);
}
.kb-pr-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-top: 12px;
  padding-top: 10px;
  border-top: 1px solid var(--kb-border-hairline);
}
.kb-pr-install {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.kb-pr-cmd {
  font-family: var(--kb-font-mono);
  font-size: 10.5px;
  color: var(--kb-text-muted);
}
.kb-copy-hint {
  border: 0;
  background: transparent;
  padding: 0;
  color: var(--kb-accent);
  font-size: 12px;
  cursor: pointer;
}
.kb-copy-hint:hover {
  text-decoration: underline;
}
.kb-pr-btns {
  display: flex;
  align-items: center;
  gap: 5px;
  flex-shrink: 0;
}

.kb-grid-2 {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}
.kb-env-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  width: 100%;
}
.kb-env-row {
  display: grid;
  grid-template-columns: 1fr 1.2fr auto;
  gap: 8px;
  align-items: center;
}
.kb-modal-foot {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
</style>
