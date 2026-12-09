<script setup lang="ts">
import { reactive, ref } from 'vue';
import {
  NAlert,
  NButton,
  NCard,
  NEmpty,
  NForm,
  NFormItem,
  NInput,
  NInputNumber,
  NModal,
  NPopconfirm,
  NSelect,
  NSpace,
  NSwitch,
  NTag,
  useMessage,
} from 'naive-ui';
import { api } from '../api/client';
import type { ModelInput, ModelProfile, ModelProtocol, ModelTestResult } from '../types';

const props = defineProps<{ models: ModelProfile[] }>();
const emit = defineEmits<{ changed: [] }>();
const toast = useMessage();

const modalOpen = ref(false);
const editing = ref<ModelProfile | null>(null);
const saving = ref(false);
const testing = ref(false);
const testingCardId = ref('');
const testResult = ref<ModelTestResult | null>(null);

const form = reactive<ModelInput>({
  name: '',
  protocol: 'chat_completions',
  base_url: '',
  model_id: '',
  api_key: '',
  clear_api_key: false,
  supports_images: false,
  context_window: 128000,
  max_tokens: 16384,
  is_default: false,
});

const protocolOptions = [
  { label: 'OpenAI Chat Completions (/chat/completions)', value: 'chat_completions' },
  { label: 'OpenAI Responses (/responses)', value: 'openai_responses' },
  { label: 'Anthropic Messages (/v1/messages)', value: 'anthropic_messages' },
];

const presets: Array<{
  label: string;
  name: string;
  protocol: ModelProtocol;
  base_url: string;
  model_id: string;
  supports_images: boolean;
}> = [
  {
    label: 'DeepSeek',
    name: 'DeepSeek Chat',
    protocol: 'chat_completions',
    base_url: 'https://api.deepseek.com/v1',
    model_id: 'deepseek-chat',
    supports_images: false,
  },
  {
    label: 'OpenAI',
    name: 'GPT-4o',
    protocol: 'chat_completions',
    base_url: 'https://api.openai.com/v1',
    model_id: 'gpt-4o',
    supports_images: true,
  },
  {
    label: 'Anthropic Claude',
    name: 'Claude Sonnet',
    protocol: 'anthropic_messages',
    base_url: 'https://api.anthropic.com',
    model_id: 'claude-sonnet-4-5',
    supports_images: true,
  },
  {
    label: '通义千问 (DashScope)',
    name: 'Qwen Max',
    protocol: 'chat_completions',
    base_url: 'https://dashscope.aliyuncs.com/compatible-mode/v1',
    model_id: 'qwen-max',
    supports_images: false,
  },
  {
    label: '本地 Ollama',
    name: 'Ollama Qwen',
    protocol: 'chat_completions',
    base_url: 'http://127.0.0.1:11434/v1',
    model_id: 'qwen2.5-coder:14b',
    supports_images: false,
  },
];

function openNew(preset?: (typeof presets)[number]) {
  editing.value = null;
  testResult.value = null;
  form.name = preset?.name || '';
  form.protocol = preset?.protocol || 'chat_completions';
  form.base_url = preset?.base_url || '';
  form.model_id = preset?.model_id || '';
  form.api_key = '';
  form.clear_api_key = false;
  form.supports_images = preset?.supports_images ?? false;
  form.context_window = 128000;
  form.max_tokens = 16384;
  form.is_default = props.models.length === 0;
  modalOpen.value = true;
}

function openEdit(m: ModelProfile) {
  editing.value = m;
  testResult.value = null;
  form.name = m.name;
  form.protocol = m.protocol;
  form.base_url = m.base_url;
  form.model_id = m.model_id;
  form.api_key = '';
  form.clear_api_key = false;
  form.supports_images = m.supports_images;
  form.context_window = m.context_window;
  form.max_tokens = m.max_tokens;
  form.is_default = m.is_default;
  modalOpen.value = true;
}

async function runDraftTest() {
  testing.value = true;
  testResult.value = null;
  try {
    testResult.value = await api.testModel({
      id: editing.value?.id,
      protocol: form.protocol,
      base_url: form.base_url,
      model_id: form.model_id,
      api_key: form.api_key,
    });
  } catch (e) {
    testResult.value = { ok: false, latency_ms: 0, message: e instanceof Error ? e.message : '测试失败' };
  } finally {
    testing.value = false;
  }
}

async function testExisting(m: ModelProfile) {
  testingCardId.value = m.id;
  try {
    const res = await api.testModel({
      id: m.id,
      protocol: m.protocol,
      base_url: m.base_url,
      model_id: m.model_id,
    });
    if (res.ok) {
      toast.success(`${m.name}: ${res.message}`);
    } else {
      toast.error(`${m.name}: ${res.message}`);
    }
    emit('changed');
  } catch (e) {
    toast.error(e instanceof Error ? e.message : '测试失败');
  } finally {
    testingCardId.value = '';
  }
}

async function save() {
  saving.value = true;
  try {
    if (editing.value) {
      await api.updateModel(editing.value.id, { ...form });
      toast.success('已更新模型配置');
    } else {
      await api.createModel({ ...form });
      toast.success('已添加模型配置');
    }
    modalOpen.value = false;
    emit('changed');
  } catch (e) {
    toast.error(e instanceof Error ? e.message : '保存失败');
  } finally {
    saving.value = false;
  }
}

async function setDefault(id: string) {
  try {
    await api.setDefaultModel(id);
    toast.success('已设为全局默认模型');
    emit('changed');
  } catch (e) {
    toast.error(e instanceof Error ? e.message : '操作失败');
  }
}

async function removeModel(id: string) {
  try {
    await api.deleteModel(id);
    toast.success('已删除模型');
    emit('changed');
  } catch (e) {
    toast.error(e instanceof Error ? e.message : '删除失败');
  }
}

function protocolBadge(p: ModelProtocol): string {
  if (p === 'anthropic_messages') return 'Anthropic Messages';
  if (p === 'openai_responses') return 'OpenAI Responses';
  return 'Chat Completions';
}
</script>

<template>
  <div class="kb-page">
    <div class="kb-page-header">
      <div>
        <h1 class="kb-page-title">模型配置中心</h1>
        <p class="kb-page-sub">支持 OpenAI / Anthropic 兼容接口与本地 Ollama，凭据仅保存在本机 SQLite 中</p>
      </div>
      <NButton type="primary" @click="openNew()">+ 添加模型</NButton>
    </div>

    <div class="kb-preset-bar">
      <span class="kb-preset-label">快捷模板：</span>
      <NButton v-for="p in presets" :key="p.label" size="small" secondary @click="openNew(p)">
        + {{ p.label }}
      </NButton>
    </div>

    <div v-if="models.length === 0" class="kb-empty-wrap">
      <NEmpty description="暂无模型配置，点击上方快捷模板或「添加模型」即可开始" />
    </div>

    <div v-else class="kb-card-grid">
      <NCard v-for="m in models" :key="m.id" class="kb-model-card">
        <div class="kb-mc-top">
          <div class="kb-mc-name-row">
            <span class="kb-mc-name">{{ m.name }}</span>
            <NTag v-if="m.is_default" size="small" type="success" :bordered="false">默认</NTag>
            <NTag size="small" :bordered="false">{{ protocolBadge(m.protocol) }}</NTag>
          </div>
          <div class="kb-mc-model">{{ m.model_id }}</div>
        </div>

        <div class="kb-mc-meta">
          <div class="kb-mc-row"><span>API 地址</span><code>{{ m.base_url }}</code></div>
          <div class="kb-mc-row"><span>API Key</span><code>{{ m.has_api_key ? m.api_key_preview : '无密钥（本地服务）' }}</code></div>
          <div class="kb-mc-row">
            <span>上下文 / 输出</span>
            <span>{{ Math.round(m.context_window / 1000) }}K / {{ Math.round(m.max_tokens / 1000) }}K</span>
          </div>
        </div>

        <div v-if="m.last_test_status" class="kb-mc-test" :class="`is-${m.last_test_status}`">
          {{ m.last_test_status === 'ok' ? '✓' : '✕' }} {{ m.last_test_message }}
        </div>

        <template #footer>
          <div class="kb-mc-actions">
            <NButton size="small" secondary :loading="testingCardId === m.id" @click="testExisting(m)">
              测试连接
            </NButton>
            <NButton v-if="!m.is_default" size="small" quaternary @click="setDefault(m.id)">
              设为默认
            </NButton>
            <NButton size="small" quaternary @click="openEdit(m)">编辑</NButton>
            <NPopconfirm @positive-click="removeModel(m.id)">
              <template #trigger>
                <NButton size="small" quaternary type="error">删除</NButton>
              </template>
              确定删除模型「{{ m.name }}」？
            </NPopconfirm>
          </div>
        </template>
      </NCard>
    </div>

    <NModal v-model:show="modalOpen" preset="card" :title="editing ? '编辑模型配置' : '添加模型配置'" style="width: min(560px, 94vw)">
      <NForm label-placement="top" size="small">
        <div class="kb-grid-2">
          <NFormItem label="显示名称" required>
            <NInput v-model:value="form.name" placeholder="例如：DeepSeek V3" />
          </NFormItem>
          <NFormItem label="协议类型" required>
            <NSelect v-model:value="form.protocol" :options="protocolOptions" />
          </NFormItem>
        </div>
        <NFormItem label="Base URL" required>
          <NInput v-model:value="form.base_url" placeholder="例如：https://api.deepseek.com/v1" />
        </NFormItem>
        <div class="kb-grid-2">
          <NFormItem label="Model ID" required>
            <NInput v-model:value="form.model_id" placeholder="例如：deepseek-chat / gpt-4o" />
          </NFormItem>
          <NFormItem :label="editing ? 'API Key（留空保留原密钥）' : 'API Key（本地 Ollama 可留空）'">
            <NInput v-model:value="form.api_key" type="password" show-password-on="click" placeholder="sk-..." />
          </NFormItem>
        </div>
        <div class="kb-grid-2">
          <NFormItem label="上下文窗口 (Tokens)">
            <NInputNumber v-model:value="form.context_window" :min="4096" :step="8192" style="width: 100%" />
          </NFormItem>
          <NFormItem label="最大输出 (Tokens)">
            <NInputNumber v-model:value="form.max_tokens" :min="1024" :step="1024" style="width: 100%" />
          </NFormItem>
        </div>
        <div class="kb-switches">
          <label class="kb-sw-item"><NSwitch v-model:value="form.supports_images" size="small" /> 支持图片理解 (Vision)</label>
          <label class="kb-sw-item"><NSwitch v-model:value="form.is_default" size="small" /> 设为默认模型</label>
        </div>
      </NForm>

      <NAlert
        v-if="testResult"
        :type="testResult.ok ? 'success' : 'error'"
        style="margin-top: 12px"
      >
        {{ testResult.message }}
      </NAlert>

      <template #footer>
        <div class="kb-modal-foot">
          <NButton secondary :loading="testing" @click="runDraftTest">测试连接</NButton>
          <NSpace>
            <NButton @click="modalOpen = false">取消</NButton>
            <NButton type="primary" :loading="saving" @click="save">保存</NButton>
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
  padding: 24px 32px;
}
.kb-page-header {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  margin-bottom: 16px;
}
.kb-page-title {
  margin: 0;
  font-size: 20px;
  font-weight: 700;
}
.kb-page-sub {
  margin: 4px 0 0;
  font-size: 13px;
  color: var(--kb-text-muted);
}
.kb-preset-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 20px;
  padding: 10px 14px;
  background: var(--kb-bg-surface);
  border: 1px solid var(--kb-border-subtle);
  border-radius: 12px;
}
.kb-preset-label {
  font-size: 12.5px;
  color: var(--kb-text-muted);
}
.kb-empty-wrap {
  padding: 64px 0;
}
.kb-card-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(340px, 1fr));
  gap: 14px;
}
.kb-mc-name-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.kb-mc-name {
  font-size: 15px;
  font-weight: 700;
}
.kb-mc-model {
  margin-top: 4px;
  font-family: var(--kb-font-mono);
  font-size: 12px;
  color: var(--kb-accent);
}
.kb-mc-meta {
  margin-top: 12px;
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: 12.5px;
}
.kb-mc-row {
  display: flex;
  justify-content: space-between;
  gap: 10px;
  color: var(--kb-text-secondary);
}
.kb-mc-row code {
  font-family: var(--kb-font-mono);
  font-size: 11.5px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 220px;
}
.kb-mc-test {
  margin-top: 10px;
  padding: 6px 9px;
  border-radius: 8px;
  font-size: 12px;
  background: var(--kb-bg-subtle);
}
.kb-mc-test.is-ok {
  background: var(--kb-mint-soft);
  color: #047857;
}
.kb-mc-test.is-error {
  background: var(--kb-danger-soft);
  color: var(--kb-danger);
}
.kb-mc-actions {
  display: flex;
  align-items: center;
  gap: 6px;
}
.kb-grid-2 {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}
.kb-switches {
  display: flex;
  gap: 20px;
  margin-top: 6px;
}
.kb-sw-item {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
}
.kb-modal-foot {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
</style>
