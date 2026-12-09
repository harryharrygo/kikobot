<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue';
import {
  NButton,
  NCheckbox,
  NCheckboxGroup,
  NForm,
  NFormItem,
  NInput,
  NModal,
  NPopconfirm,
  NRadioButton,
  NRadioGroup,
  NSelect,
  NSpace,
  useMessage,
} from 'naive-ui';
import { api } from '../api/client';
import BotAvatar from './BotAvatar.vue';
import {
  AVATAR_PRESETS,
  BOT_TEMPLATES,
  PI_BUILTIN_TOOLS,
  type Bot,
  type BotInput,
  type BotTemplate,
  type Connector,
  type MCPServer,
  type ModelProfile,
  type Skill,
  type WorkerAgent,
} from '../types';

const props = defineProps<{
  show: boolean;
  editingBot: Bot | null;
  models: ModelProfile[];
  skills: Skill[];
  mcps: MCPServer[];
  connectors: Connector[];
  agents: WorkerAgent[];
}>();

const emit = defineEmits<{
  'update:show': [val: boolean];
  saved: [bot: Bot, created: boolean];
  deleted: [botId: string];
}>();

const message = useMessage();
const saving = ref(false);

const form = reactive<BotInput>({
  name: '',
  role: '',
  avatar: 'cn-v2-01',
  system_prompt: '',
  model_id: '',
  thinking_level: 'off',
  work_dir: '',
  tools: ['read', 'bash', 'edit', 'write', 'grep', 'find', 'ls'],
  skill_ids: [],
  mcp_ids: [],
  connector_ids: [],
  dispatch_mode: 'auto',
  preferred_agent_id: '',
  agent_scope: 'all',
  agent_ids: [],
  routing_hints: '',
});

watch(
  () => [props.show, props.editingBot],
  () => {
    if (!props.show) return;
    if (props.editingBot) {
      form.name = props.editingBot.name;
      form.role = props.editingBot.role;
      form.avatar = props.editingBot.avatar || 'cn-v2-01';
      form.system_prompt = props.editingBot.system_prompt;
      form.model_id = props.editingBot.model_id;
      form.thinking_level = props.editingBot.thinking_level || 'off';
      form.work_dir = props.editingBot.work_dir;
      form.tools = [...(props.editingBot.tools || [])];
      form.skill_ids = [...(props.editingBot.skill_ids || [])];
      form.mcp_ids = [...(props.editingBot.mcp_ids || [])];
      form.connector_ids = [...(props.editingBot.connector_ids || [])];
      form.dispatch_mode = props.editingBot.dispatch_mode || 'auto';
      form.preferred_agent_id = props.editingBot.preferred_agent_id || '';
      form.agent_scope = props.editingBot.agent_scope || 'all';
      form.agent_ids = [...(props.editingBot.agent_ids || [])];
      form.routing_hints = props.editingBot.routing_hints || '';
    } else {
      form.name = '';
      form.role = '';
      form.avatar = 'cn-v2-01';
      form.system_prompt = '';
      form.model_id = '';
      form.thinking_level = 'off';
      form.work_dir = '';
      form.tools = ['read', 'bash', 'edit', 'write', 'grep', 'find', 'ls'];
      form.skill_ids = [];
      form.mcp_ids = [];
      form.connector_ids = [];
      form.dispatch_mode = 'auto';
      form.preferred_agent_id = '';
      form.agent_scope = 'all';
      form.agent_ids = [];
      form.routing_hints = '';
    }
  },
  { immediate: true },
);

const modelOptions = computed(() => [
  { label: '跟随全局默认模型', value: '' },
  ...props.models.map((m) => ({
    label: `${m.name} (${m.model_id})${m.is_default ? ' · 默认' : ''}`,
    value: m.id,
  })),
]);

const thinkingOptions = [
  { label: '关闭（更快响应）', value: 'off' },
  { label: '轻量思考 (low)', value: 'low' },
  { label: '中等思考 (medium)', value: 'medium' },
  { label: '深度思考 (high)', value: 'high' },
];

const skillOptions = computed(() =>
  props.skills.map((s) => ({
    label: `${s.name} (/skill:${s.slug})`,
    value: s.id,
  })),
);

const mcpOptions = computed(() =>
  props.mcps.map((m) => ({
    label: `${m.display_name} (${m.transport}${m.enabled ? '' : ' · 已停用'})`,
    value: m.id,
  })),
);

const connectorOptions = computed(() =>
  props.connectors.map((c) => ({
    label: `${c.name}${c.account_label ? ` · ${c.account_label}` : ''}${c.enabled ? '' : ' · 已停用'}`,
    value: c.id,
  })),
);

const workerAgentOptions = computed(() =>
  props.agents.map((a) => ({
    label: `${a.name} (${a.preset}${a.enabled ? '' : ' · 已停用'})`,
    value: a.id,
  })),
);

const preferredAgentOptions = computed(() => [
  { label: '不指定（按任务由 Bot 自主选择）', value: '' },
  ...workerAgentOptions.value,
]);

function applyTemplate(tpl: BotTemplate) {
  form.name = tpl.name;
  form.role = tpl.role;
  form.avatar = tpl.avatar;
  form.system_prompt = tpl.system_prompt;
  form.tools = [...tpl.tools];
  form.thinking_level = tpl.thinking_level;
}

async function submit() {
  if (!form.name.trim()) {
    message.warning('请填写机器人名称');
    return;
  }
  saving.value = true;
  try {
    if (props.editingBot) {
      const updated = await api.updateBot(props.editingBot.id, { ...form });
      message.success(`已更新机器人 ${updated.name}（新配置将在下一轮自动生效）`);
      emit('saved', updated, false);
    } else {
      const created = await api.createBot({ ...form });
      message.success(`已创建机器人 ${created.name}`);
      emit('saved', created, true);
    }
    emit('update:show', false);
  } catch (e) {
    message.error(e instanceof Error ? e.message : '保存失败');
  } finally {
    saving.value = false;
  }
}

async function removeBot() {
  if (!props.editingBot) return;
  try {
    await api.deleteBot(props.editingBot.id);
    message.success(`已删除机器人 ${props.editingBot.name}`);
    emit('deleted', props.editingBot.id);
    emit('update:show', false);
  } catch (e) {
    message.error(e instanceof Error ? e.message : '删除失败');
  }
}
</script>

<template>
  <NModal
    :show="show"
    preset="card"
    :title="editingBot ? `配置机器人 · ${editingBot.name}` : '新建本地机器人（独立 Pi）'"
    style="width: min(680px, 94vw)"
    content-style="max-height: calc(100dvh - 180px); overflow-y: auto;"
    @update:show="emit('update:show', $event)"
  >
    <div v-if="!editingBot" class="kb-tpl-strip">
      <div class="kb-tpl-label">快速预设：</div>
      <div class="kb-tpl-chips">
        <button
          v-for="tpl in BOT_TEMPLATES"
          :key="tpl.name"
          type="button"
          class="kb-tpl-chip"
          @click="applyTemplate(tpl)"
        >
          {{ tpl.name }}
        </button>
      </div>
    </div>

    <NForm label-placement="top" size="small">
      <div class="kb-grid-2">
        <NFormItem label="机器人名称" required>
          <NInput v-model:value="form.name" placeholder="例如：代码工程师、数据分析师" />
        </NFormItem>
        <NFormItem label="角色定位">
          <NInput v-model:value="form.role" placeholder="显示在 IM 列表中的简短定位" />
        </NFormItem>
      </div>

      <NFormItem label="头像">
        <div class="kb-avatar-picker">
          <button
            v-for="av in AVATAR_PRESETS"
            :key="av"
            type="button"
            class="kb-av-opt"
            :class="{ selected: form.avatar === av }"
            @click="form.avatar = av"
          >
            <BotAvatar :name="form.name || 'Bot'" :avatar="av" size="sm" />
          </button>
        </div>
      </NFormItem>

      <div class="kb-grid-2">
        <NFormItem label="绑定模型">
          <NSelect v-model:value="form.model_id" :options="modelOptions" />
        </NFormItem>
        <NFormItem label="思考深度">
          <NSelect v-model:value="form.thinking_level" :options="thinkingOptions" />
        </NFormItem>
      </div>

      <NFormItem label="本地工作目录（留空则自动分配到 ~/.kikobot/workspaces/）">
        <NInput
          v-model:value="form.work_dir"
          placeholder="例如：/Users/you/projects/demo 或留空使用专属目录"
        />
      </NFormItem>

      <NFormItem label="人设与系统提示词 (System Prompt)">
        <NInput
          v-model:value="form.system_prompt"
          type="textarea"
          :autosize="{ minRows: 3, maxRows: 7 }"
          placeholder="描述这个机器人的职责、工作方法、输出风格与边界…"
        />
      </NFormItem>

      <NFormItem label="Pi 原生本地工具权限">
        <NCheckboxGroup v-model:value="form.tools">
          <div class="kb-tools-grid">
            <NCheckbox v-for="t in PI_BUILTIN_TOOLS" :key="t.key" :value="t.key">
              <span class="kb-tool-opt-name">{{ t.label }}</span>
              <span class="kb-tool-opt-desc">{{ t.desc }}</span>
            </NCheckbox>
          </div>
        </NCheckboxGroup>
      </NFormItem>

      <NFormItem label="干活的 Agent 协作与派活策略（Codex / Claude Code / AGY / WorkBuddy）">
        <div class="kb-agent-delegation-box">
          <NRadioGroup v-model:value="form.dispatch_mode" size="small">
            <NRadioButton value="auto">智能自主分配（推荐）</NRadioButton>
            <NRadioButton value="prefer_agent">指定主力 Agent</NRadioButton>
            <NRadioButton value="self_only">仅 Bot 自己处理</NRadioButton>
          </NRadioGroup>

          <template v-if="form.dispatch_mode !== 'self_only'">
            <div class="kb-grid-2" style="margin-top: 10px">
              <div>
                <div class="kb-sub-label">可调度的 Agent 范围</div>
                <NRadioGroup v-model:value="form.agent_scope" size="small">
                  <NRadioButton value="all">全部已启用</NRadioButton>
                  <NRadioButton value="selected">仅勾选指定</NRadioButton>
                </NRadioGroup>
              </div>
              <div>
                <div class="kb-sub-label">主力首选 Agent（可选）</div>
                <NSelect
                  v-model:value="form.preferred_agent_id"
                  size="small"
                  :options="preferredAgentOptions"
                />
              </div>
            </div>

            <div v-if="form.agent_scope === 'selected'" style="margin-top: 10px">
              <NSelect
                v-model:value="form.agent_ids"
                multiple
                clearable
                size="small"
                :options="workerAgentOptions"
                placeholder="勾选该 Bot 可调度的干活的 Agent"
              />
            </div>

            <div style="margin-top: 10px">
              <div class="kb-sub-label">自定义分配偏好（告诉 Bot 什么活派给谁）</div>
              <NInput
                v-model:value="form.routing_hints"
                type="textarea"
                size="small"
                :autosize="{ minRows: 2, maxRows: 4 }"
                placeholder="例如：架构设计与 Code Review 优先 Claude Code，代码生成与单测优先 Codex，办公文档整理交给 WorkBuddy"
              />
            </div>
          </template>
        </div>
      </NFormItem>

      <NFormItem label="授权连接器（Gmail / GitHub / Notion / Slack 等）">
        <NSelect
          v-model:value="form.connector_ids"
          multiple
          clearable
          :options="connectorOptions"
          placeholder="选择该机器人可调用的外部服务连接器"
        />
      </NFormItem>

      <div class="kb-grid-2">
        <NFormItem label="挂载 Skills（可用 /skill:name 调用）">
          <NSelect
            v-model:value="form.skill_ids"
            multiple
            clearable
            :options="skillOptions"
            placeholder="选择本地工作方法包"
          />
        </NFormItem>
        <NFormItem label="挂载自定义 MCP 服务">
          <NSelect
            v-model:value="form.mcp_ids"
            multiple
            clearable
            :options="mcpOptions"
            placeholder="选择 MCP Server"
          />
        </NFormItem>
      </div>
    </NForm>

    <template #footer>
      <div class="kb-modal-footer">
        <div>
          <NPopconfirm
            v-if="editingBot && !editingBot.is_default"
            @positive-click="removeBot"
          >
            <template #trigger>
              <NButton type="error" quaternary>删除机器人</NButton>
            </template>
            确定删除机器人「{{ editingBot.name }}」及其私聊历史吗？
          </NPopconfirm>
        </div>
        <NSpace>
          <NButton @click="emit('update:show', false)">取消</NButton>
          <NButton type="primary" :loading="saving" @click="submit">
            {{ editingBot ? '保存配置' : '创建机器人' }}
          </NButton>
        </NSpace>
      </div>
    </template>
  </NModal>
</template>

<style scoped>
.kb-tpl-strip {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  margin-bottom: 14px;
  padding: 9px 12px;
  background: var(--kb-bg-subtle);
  border: 1px solid var(--kb-border-hairline);
  border-radius: 10px;
}
.kb-tpl-label {
  font-size: 12px;
  color: var(--kb-text-muted);
}
.kb-tpl-chips {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
}
.kb-tpl-chip {
  border: 1px solid var(--kb-border-subtle);
  background: var(--kb-bg-pill);
  border-radius: 999px;
  padding: 3px 10px;
  font-size: 12px;
  color: var(--kb-text-primary);
  cursor: pointer;
}
.kb-tpl-chip:hover {
  border-color: var(--kb-accent);
  color: var(--kb-accent);
  background: var(--kb-accent-soft);
}
.kb-grid-2 {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}
.kb-avatar-picker {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.kb-av-opt {
  padding: 3px;
  border: 2px solid transparent;
  border-radius: 11px;
  background: transparent;
  cursor: pointer;
}
.kb-av-opt.selected {
  border-color: var(--kb-accent);
  background: var(--kb-accent-soft);
}
.kb-tools-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 6px 14px;
  width: 100%;
}
.kb-tool-opt-name {
  font-family: var(--kb-font-mono);
  font-weight: 600;
  margin-right: 6px;
}
.kb-tool-opt-desc {
  font-size: 12px;
  color: var(--kb-text-muted);
}
.kb-agent-delegation-box {
  width: 100%;
  padding: 11px 12px;
  border-radius: 10px;
  background: var(--kb-bg-subtle);
  border: 1px solid var(--kb-border-hairline);
}
.kb-sub-label {
  font-size: 11.5px;
  color: var(--kb-text-muted);
  margin-bottom: 5px;
}
.kb-modal-footer {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
</style>
