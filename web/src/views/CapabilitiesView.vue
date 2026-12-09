<script setup lang="ts">
import { reactive, ref } from 'vue';
import {
  NButton,
  NCard,
  NEmpty,
  NForm,
  NFormItem,
  NInput,
  NInputNumber,
  NModal,
  NPopconfirm,
  NRadioButton,
  NRadioGroup,
  NSelect,
  NSpace,
  NSwitch,
  NTabPane,
  NTabs,
  NTag,
  useMessage,
} from 'naive-ui';
import { api } from '../api/client';
import type { MCPServer, Skill } from '../types';

defineProps<{
  skills: Skill[];
  mcps: MCPServer[];
}>();

const emit = defineEmits<{ changed: [] }>();
const toast = useMessage();

// ---------- Skills ----------
const skillModal = ref(false);
const editingSkill = ref<Skill | null>(null);
const savingSkill = ref(false);
const skillForm = reactive({
  slug: '',
  name: '',
  description: '',
  source_type: 'managed' as 'managed' | 'linked',
  path: '',
  content: '',
});

function openNewSkill() {
  editingSkill.value = null;
  skillForm.slug = '';
  skillForm.name = '';
  skillForm.description = '';
  skillForm.source_type = 'managed';
  skillForm.path = '';
  skillForm.content = '# 工作步骤\n\n1. 先了解当前工作区目录结构。\n2. 按规范完成任务并输出清晰总结。\n';
  skillModal.value = true;
}

async function openEditSkill(sk: Skill) {
  try {
    const full = await api.getSkill(sk.id);
    editingSkill.value = full;
    skillForm.slug = full.slug;
    skillForm.name = full.name;
    skillForm.description = full.description;
    skillForm.source_type = full.source_type;
    skillForm.path = full.path;
    skillForm.content = full.content || '';
    skillModal.value = true;
  } catch (e) {
    toast.error(e instanceof Error ? e.message : '读取 Skill 失败');
  }
}

async function saveSkill() {
  savingSkill.value = true;
  try {
    if (editingSkill.value) {
      await api.updateSkill(editingSkill.value.id, { ...skillForm });
      toast.success('已更新 Skill');
    } else {
      await api.createSkill({ ...skillForm });
      toast.success('已创建 Skill，可在机器人配置中挂载');
    }
    skillModal.value = false;
    emit('changed');
  } catch (e) {
    toast.error(e instanceof Error ? e.message : '保存 Skill 失败');
  } finally {
    savingSkill.value = false;
  }
}

async function deleteSkill(id: string) {
  try {
    await api.deleteSkill(id);
    toast.success('已删除 Skill');
    emit('changed');
  } catch (e) {
    toast.error(e instanceof Error ? e.message : '删除失败');
  }
}

// ---------- MCP Servers ----------
const mcpModal = ref(false);
const editingMcp = ref<MCPServer | null>(null);
const savingMcp = ref(false);
const mcpForm = reactive({
  name: '',
  display_name: '',
  description: '',
  transport: 'stdio' as 'stdio' | 'http',
  command: '',
  argsText: '',
  envText: '',
  url: '',
  headersText: '',
  exposure: 'direct' as 'direct' | 'codemode' | 'deferred',
  timeout_sec: 60,
  enabled: true,
});

const exposureOptions = [
  { label: 'direct（直接暴露给模型，推荐）', value: 'direct' },
  { label: 'codemode（在 Pi codemode 脚本中调用）', value: 'codemode' },
  { label: 'deferred（通过 tool_search 按需加载）', value: 'deferred' },
];

function openNewMcp() {
  editingMcp.value = null;
  mcpForm.name = '';
  mcpForm.display_name = '';
  mcpForm.description = '';
  mcpForm.transport = 'stdio';
  mcpForm.command = 'npx';
  mcpForm.argsText = '-y\n@modelcontextprotocol/server-filesystem\n.';
  mcpForm.envText = '';
  mcpForm.url = '';
  mcpForm.headersText = '';
  mcpForm.exposure = 'direct';
  mcpForm.timeout_sec = 60;
  mcpForm.enabled = true;
  mcpModal.value = true;
}

function openEditMcp(srv: MCPServer) {
  editingMcp.value = srv;
  mcpForm.name = srv.name;
  mcpForm.display_name = srv.display_name;
  mcpForm.description = srv.description;
  mcpForm.transport = srv.transport;
  mcpForm.command = srv.command;
  mcpForm.argsText = (srv.args || []).join('\n');
  mcpForm.envText = Object.entries(srv.env || {})
    .map(([k, v]) => `${k}=${v}`)
    .join('\n');
  mcpForm.url = srv.url;
  mcpForm.headersText = Object.entries(srv.headers || {})
    .map(([k, v]) => `${k}: ${v}`)
    .join('\n');
  mcpForm.exposure = srv.exposure || 'direct';
  mcpForm.timeout_sec = srv.timeout_sec || 60;
  mcpForm.enabled = srv.enabled;
  mcpModal.value = true;
}

function parseKVLines(text: string, sep: '=' | ':'): Record<string, string> {
  const out: Record<string, string> = {};
  for (const raw of text.split('\n')) {
    const line = raw.trim();
    if (!line || line.startsWith('#')) continue;
    const idx = line.indexOf(sep);
    if (idx <= 0) continue;
    const k = line.slice(0, idx).trim();
    const v = line.slice(idx + 1).trim();
    if (k) out[k] = v;
  }
  return out;
}

async function saveMcp() {
  savingMcp.value = true;
  try {
    const payload = {
      name: mcpForm.name,
      display_name: mcpForm.display_name,
      description: mcpForm.description,
      transport: mcpForm.transport,
      command: mcpForm.command,
      args: mcpForm.argsText
        .split('\n')
        .map((s) => s.trim())
        .filter(Boolean),
      env: parseKVLines(mcpForm.envText, '='),
      url: mcpForm.url,
      headers: parseKVLines(mcpForm.headersText, ':'),
      exposure: mcpForm.exposure,
      timeout_sec: mcpForm.timeout_sec,
      enabled: mcpForm.enabled,
    };
    if (editingMcp.value) {
      await api.updateMCPServer(editingMcp.value.id, payload);
      toast.success('已更新 MCP Server');
    } else {
      await api.createMCPServer(payload);
      toast.success('已添加 MCP Server，可在机器人配置中挂载');
    }
    mcpModal.value = false;
    emit('changed');
  } catch (e) {
    toast.error(e instanceof Error ? e.message : '保存 MCP 失败');
  } finally {
    savingMcp.value = false;
  }
}

async function deleteMcp(id: string) {
  try {
    await api.deleteMCPServer(id);
    toast.success('已删除 MCP Server');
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
        <h1 class="kb-page-title">技能 (Skills) 与 MCP 工具库</h1>
        <p class="kb-page-sub">遵循 Pi 原生 Agent Skills 规范与原生 mcp.json 协议，创建后按需挂载给任意机器人</p>
      </div>
    </div>

    <NTabs type="line" animated>
      <NTabPane name="skills" :tab="`Skills 技能库 (${skills.length})`">
        <div class="kb-tab-bar">
          <span class="kb-tab-hint">在对话中输入 <code>/skill:技能标识</code> 可显式触发对应工作方法</span>
          <NButton type="primary" size="small" @click="openNewSkill">+ 新建 / 关联 Skill</NButton>
        </div>

        <div class="kb-card-grid">
          <NCard v-for="sk in skills" :key="sk.id">
            <div class="kb-item-head">
              <span class="kb-item-title">{{ sk.name }}</span>
              <NTag size="tiny" type="success" :bordered="false">/skill:{{ sk.slug }}</NTag>
              <NTag v-if="sk.is_builtin" size="tiny" :bordered="false">内置</NTag>
            </div>
            <p class="kb-item-desc">{{ sk.description }}</p>
            <code class="kb-item-path">{{ sk.path }}</code>
            <template #footer>
              <NSpace>
                <NButton size="small" secondary @click="openEditSkill(sk)">查看 / 编辑</NButton>
                <NPopconfirm @positive-click="deleteSkill(sk.id)">
                  <template #trigger>
                    <NButton size="small" quaternary type="error">删除</NButton>
                  </template>
                  确定删除 Skill「{{ sk.name }}」？
                </NPopconfirm>
              </NSpace>
            </template>
          </NCard>
        </div>
      </NTabPane>

      <NTabPane name="mcp" :tab="`MCP 工具服务 (${mcps.length})`">
        <div class="kb-tab-bar">
          <span class="kb-tab-hint">支持本地 stdio 命令行与远程 Streamable HTTP MCP Server</span>
          <NButton type="primary" size="small" @click="openNewMcp">+ 添加 MCP Server</NButton>
        </div>

        <div v-if="mcps.length === 0" class="kb-empty-wrap">
          <NEmpty description="尚未配置 MCP Server，点击右上角添加 stdio 或 HTTP 工具服务" />
        </div>

        <div v-else class="kb-card-grid">
          <NCard v-for="srv in mcps" :key="srv.id">
            <div class="kb-item-head">
              <span class="kb-item-title">{{ srv.display_name }}</span>
              <NTag size="tiny" type="info" :bordered="false">{{ srv.transport }}</NTag>
              <NTag size="tiny" :type="srv.enabled ? 'success' : 'default'" :bordered="false">
                {{ srv.enabled ? '启用' : '停用' }}
              </NTag>
            </div>
            <p class="kb-item-desc">{{ srv.description || `标识：${srv.name} · 暴露模式：${srv.exposure}` }}</p>
            <code class="kb-item-path">
              {{ srv.transport === 'stdio' ? `${srv.command} ${(srv.args || []).join(' ')}` : srv.url }}
            </code>
            <template #footer>
              <NSpace>
                <NButton size="small" secondary @click="openEditMcp(srv)">编辑</NButton>
                <NPopconfirm @positive-click="deleteMcp(srv.id)">
                  <template #trigger>
                    <NButton size="small" quaternary type="error">删除</NButton>
                  </template>
                  确定删除 MCP「{{ srv.display_name }}」？
                </NPopconfirm>
              </NSpace>
            </template>
          </NCard>
        </div>
      </NTabPane>
    </NTabs>

    <!-- Skill Modal -->
    <NModal v-model:show="skillModal" preset="card" :title="editingSkill ? `编辑 Skill · ${editingSkill.slug}` : '新建 / 关联本地 Skill'" style="width: min(640px, 94vw)">
      <NForm label-placement="top" size="small">
        <div class="kb-grid-2">
          <NFormItem label="标识 (slug，小写字母与连字符)" required>
            <NInput v-model:value="skillForm.slug" :disabled="Boolean(editingSkill)" placeholder="例如：git-release" />
          </NFormItem>
          <NFormItem label="展示名称" required>
            <NInput v-model:value="skillForm.name" placeholder="例如：版本发布助手" />
          </NFormItem>
        </div>
        <NFormItem label="触发描述（告诉 Pi 什么时候应该自动使用该 Skill）" required>
          <NInput v-model:value="skillForm.description" placeholder="说明该技能解决什么任务、在什么场景触发" />
        </NFormItem>
        <NFormItem v-if="!editingSkill" label="来源方式">
          <NRadioGroup v-model:value="skillForm.source_type" size="small">
            <NRadioButton value="managed">在线编写 SKILL.md（托管在 ~/.kikobot/skills）</NRadioButton>
            <NRadioButton value="linked">关联本机已有 Skill 目录</NRadioButton>
          </NRadioGroup>
        </NFormItem>
        <NFormItem v-if="skillForm.source_type === 'linked'" label="本地目录路径（目录内需包含 SKILL.md）" required>
          <NInput v-model:value="skillForm.path" :disabled="Boolean(editingSkill)" placeholder="/Users/you/my-skills/pdf-tools" />
        </NFormItem>
        <NFormItem v-else label="SKILL.md 正文">
          <NInput
            v-model:value="skillForm.content"
            type="textarea"
            :autosize="{ minRows: 8, maxRows: 16 }"
            style="font-family: var(--kb-font-mono)"
          />
        </NFormItem>
      </NForm>
      <template #footer>
        <NSpace justify="end">
          <NButton @click="skillModal = false">取消</NButton>
          <NButton type="primary" :loading="savingSkill" @click="saveSkill">保存</NButton>
        </NSpace>
      </template>
    </NModal>

    <!-- MCP Modal -->
    <NModal v-model:show="mcpModal" preset="card" :title="editingMcp ? `编辑 MCP · ${editingMcp.name}` : '添加 MCP Server'" style="width: min(600px, 94vw)">
      <NForm label-placement="top" size="small">
        <div class="kb-grid-2">
          <NFormItem label="Server 标识（字母/数字/_/-）" required>
            <NInput v-model:value="mcpForm.name" placeholder="例如：github / fetch / docs" />
          </NFormItem>
          <NFormItem label="展示名称">
            <NInput v-model:value="mcpForm.display_name" placeholder="例如：GitHub MCP" />
          </NFormItem>
        </div>
        <NFormItem label="简介">
          <NInput v-model:value="mcpForm.description" placeholder="简述该 MCP 提供的工具能力" />
        </NFormItem>
        <div class="kb-grid-2">
          <NFormItem label="传输协议" required>
            <NRadioGroup v-model:value="mcpForm.transport" size="small">
              <NRadioButton value="stdio">本地 stdio</NRadioButton>
              <NRadioButton value="http">远程 Streamable HTTP</NRadioButton>
            </NRadioGroup>
          </NFormItem>
          <NFormItem label="工具暴露模式">
            <NSelect v-model:value="mcpForm.exposure" :options="exposureOptions" />
          </NFormItem>
        </div>

        <template v-if="mcpForm.transport === 'stdio'">
          <NFormItem label="启动命令 (command)" required>
            <NInput v-model:value="mcpForm.command" placeholder="例如：npx / uvx / node / python3" />
          </NFormItem>
          <NFormItem label="参数列表 (args，每行一个参数)">
            <NInput v-model:value="mcpForm.argsText" type="textarea" :autosize="{ minRows: 3, maxRows: 6 }" />
          </NFormItem>
          <NFormItem label="环境变量 (KEY=VALUE，每行一个，可选)">
            <NInput v-model:value="mcpForm.envText" type="textarea" :autosize="{ minRows: 2, maxRows: 5 }" placeholder="GITHUB_TOKEN=ghp_..." />
          </NFormItem>
        </template>

        <template v-else>
          <NFormItem label="MCP HTTP URL" required>
            <NInput v-model:value="mcpForm.url" placeholder="https://example.com/mcp" />
          </NFormItem>
          <NFormItem label="HTTP 请求头 (Header: Value，每行一个，可选)">
            <NInput v-model:value="mcpForm.headersText" type="textarea" :autosize="{ minRows: 2, maxRows: 5 }" placeholder="Authorization: Bearer ..." />
          </NFormItem>
        </template>

        <div class="kb-grid-2">
          <NFormItem label="单次调用超时（秒）">
            <NInputNumber v-model:value="mcpForm.timeout_sec" :min="5" :max="600" style="width: 100%" />
          </NFormItem>
          <NFormItem label="启用状态">
            <NSwitch v-model:value="mcpForm.enabled" />
          </NFormItem>
        </div>
      </NForm>
      <template #footer>
        <NSpace justify="end">
          <NButton @click="mcpModal = false">取消</NButton>
          <NButton type="primary" :loading="savingMcp" @click="saveMcp">保存</NButton>
        </NSpace>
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
  margin-bottom: 14px;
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
.kb-tab-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin: 12px 0 16px;
}
.kb-tab-hint {
  font-size: 12.5px;
  color: var(--kb-text-muted);
}
.kb-tab-hint code {
  font-family: var(--kb-font-mono);
  background: var(--kb-bg-muted);
  padding: 2px 5px;
  border-radius: 4px;
}
.kb-card-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(330px, 1fr));
  gap: 14px;
}
.kb-item-head {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
}
.kb-item-title {
  font-size: 15px;
  font-weight: 700;
}
.kb-item-desc {
  margin: 8px 0 10px;
  font-size: 13px;
  color: var(--kb-text-secondary);
  line-height: 1.55;
}
.kb-item-path {
  display: block;
  font-family: var(--kb-font-mono);
  font-size: 11.5px;
  color: var(--kb-text-muted);
  background: var(--kb-bg-subtle);
  padding: 6px 8px;
  border-radius: 6px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.kb-empty-wrap {
  padding: 56px 0;
}
.kb-grid-2 {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}
</style>
