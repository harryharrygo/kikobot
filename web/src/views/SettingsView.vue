<script setup lang="ts">
import { computed } from 'vue';
import { NButton, NCard, NEmpty, NTag } from 'naive-ui';
import AgentIcon from '../components/AgentIcon.vue';
import type { Bot, SystemStatus } from '../types';

const props = defineProps<{
  status: SystemStatus | null;
  bots: Bot[];
  themeMode?: 'light' | 'dark';
}>();

const brandMarkSrc = computed(() =>
  props.themeMode === 'light' ? '/brand/mark-light.svg?v=2' : '/brand/mark.svg?v=2',
);

const emit = defineEmits<{ refresh: [] }>();
</script>

<template>
  <div class="kb-page">
    <div class="kb-page-header">
      <div class="kb-page-brand-head">
        <img :src="brandMarkSrc" alt="KikoBot" class="kb-page-brand-logo" />
        <div>
          <h1 class="kb-page-title">运行状态与进程监控</h1>
          <p class="kb-page-sub">
            检查 Node.js、Pi 1.5.2 原生运行时，以及后台活跃的 Bot Pi 进程与干活的 Agent（ACP）会话池
          </p>
        </div>
      </div>
      <NButton secondary @click="emit('refresh')">刷新状态</NButton>
    </div>

    <div v-if="status" class="kb-diag-grid">
      <NCard title="运行时环境">
        <div class="kb-kv">
          <span>Node.js 运行时</span>
          <div class="kb-kv-val">
            <NTag size="small" :type="status.node_ok ? 'success' : 'error'" :bordered="false">
              {{ status.node_ok ? `就绪 (${status.node_version})` : `需升级 (${status.node_version || '未安装'})` }}
            </NTag>
          </div>
        </div>
        <div class="kb-note">{{ status.node_note }}</div>
        <div class="kb-kv">
          <span>Node 路径</span>
          <code>{{ status.node_bin || '—' }}</code>
        </div>
        <div class="kb-kv">
          <span>Pi 1.5.2 入口</span>
          <NTag size="small" :type="status.pi_ok ? 'success' : 'error'" :bordered="false">
            {{ status.pi_ok ? '已就绪' : '未就绪' }}
          </NTag>
        </div>
        <div class="kb-note">{{ status.pi_note }}</div>
        <div class="kb-kv">
          <span>Pi CLI 路径</span>
          <code>{{ status.pi_entry || '—' }}</code>
        </div>
      </NCard>

      <NCard title="本地数据目录与资源">
        <div class="kb-kv">
          <span>服务地址</span>
          <code>http://{{ status.listen_addr }}</code>
        </div>
        <div class="kb-kv">
          <span>数据根目录</span>
          <code>{{ status.data_dir }}</code>
        </div>
        <div class="kb-kv">
          <span>SQLite 数据库</span>
          <code>{{ status.db_path }}</code>
        </div>
        <div class="kb-kv">
          <span>Bot / 模型 / 干活的 Agent</span>
          <strong>{{ status.bot_count }} Bot · {{ status.model_count }} 模型 · {{ status.worker_agent_count ?? 0 }} Agent</strong>
        </div>
        <div class="kb-kv">
          <span>IM 接入渠道</span>
          <strong>
            {{ status.im_channel_count ?? 0 }} 个渠道
            <template v-if="(status.online_im_channel_count ?? 0) > 0">
              （{{ status.online_im_channel_count }} 个在线）
            </template>
          </strong>
        </div>
      </NCard>
    </div>

    <NCard title="活跃 Pi 进程实例（每个活跃 Bot 会话独占一个原生 pi --mode rpc 进程）" style="margin-top: 16px">
      <div v-if="!status || status.live_pis.length === 0" class="kb-pi-empty">
        <NEmpty size="small" description="当前暂无常驻 Pi 进程；发送消息时将自动按需启动并复用，空闲 10 分钟后优雅释放" />
      </div>
      <div v-else class="kb-pi-table">
        <div v-for="p in status.live_pis" :key="p.key" class="kb-pi-row">
          <div>
            <div class="kb-pi-bot">
              {{ bots.find((b) => b.id === p.bot_id)?.name || p.bot_id }}
              <NTag size="tiny" :type="p.busy ? 'info' : 'success'" :bordered="false">
                {{ p.busy ? (p.active_tool ? `执行 ${p.active_tool}` : '运行中') : `空闲 ${p.idle_seconds}s` }}
              </NTag>
            </div>
            <div class="kb-pi-meta">工作目录：<code>{{ p.work_dir }}</code></div>
          </div>
          <div class="kb-pi-ids">
            <div>Session: <code>{{ p.conversation_id }}</code></div>
            <div>Pi Native ID: <code>{{ p.native_session_id }}</code></div>
          </div>
        </div>
      </div>
    </NCard>

    <NCard title="活跃 ACP 干活的 Agent 进程池（Codex / Claude Code / AGY / WorkBuddy）" style="margin-top: 16px">
      <div v-if="!status || !status.live_acp_sessions || status.live_acp_sessions.length === 0" class="kb-pi-empty">
        <NEmpty size="small" description="当前暂无常驻 ACP 进程；Bot 派活时按需拉起并在同话题内热复用，空闲超时自动回收" />
      </div>
      <div v-else class="kb-pi-table">
        <div v-for="s in status.live_acp_sessions" :key="s.key" class="kb-pi-row">
          <div class="kb-acp-left">
            <AgentIcon :preset="s.agent_preset" size="sm" />
            <div>
              <div class="kb-pi-bot">
                {{ s.agent_name }}
                <NTag size="tiny" :type="s.busy ? 'info' : 'success'" :bordered="false">
                  {{ s.busy ? '干活中' : `热复用待命 · 空闲 ${s.idle_seconds}s` }}
                </NTag>
              </div>
              <div class="kb-pi-meta">
                服务于 {{ bots.find((b) => b.id === s.bot_id)?.name || s.bot_id }} · 工作目录：<code>{{ s.work_dir }}</code>
              </div>
            </div>
          </div>
          <div class="kb-pi-ids">
            <div>ACP Session: <code>{{ s.acp_session_id }}</code></div>
          </div>
        </div>
      </div>
    </NCard>
  </div>
</template>

<style scoped>
.kb-page {
  height: 100%;
  overflow-y: auto;
  padding: 24px 32px 40px;
}
.kb-page-header {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 16px;
  margin-bottom: 18px;
}
.kb-page-brand-head {
  display: flex;
  align-items: center;
  gap: 14px;
}
.kb-page-brand-logo {
  width: 42px;
  height: 42px;
  border-radius: 10px;
  flex-shrink: 0;
  display: block;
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
.kb-diag-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(360px, 1fr));
  gap: 16px;
}
.kb-kv {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  padding: 8px 0;
  border-bottom: 1px solid var(--kb-border-hairline);
  font-size: 13px;
}
.kb-kv code {
  font-family: var(--kb-font-mono);
  font-size: 11.5px;
  color: var(--kb-text-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 280px;
}
.kb-note {
  font-size: 12px;
  color: var(--kb-text-muted);
  padding: 4px 0 8px;
}
.kb-pi-empty {
  padding: 20px 0;
}
.kb-pi-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  padding: 10px 12px;
  border-radius: 10px;
  border: 1px solid var(--kb-border-hairline);
  background: var(--kb-bg-subtle);
  margin-bottom: 8px;
}
.kb-acp-left {
  display: flex;
  align-items: center;
  gap: 10px;
}
.kb-pi-bot {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 14px;
  font-weight: 600;
}
.kb-pi-meta,
.kb-pi-ids {
  font-size: 12px;
  color: var(--kb-text-muted);
  margin-top: 3px;
}
.kb-pi-ids {
  text-align: right;
}
.kb-pi-meta code,
.kb-pi-ids code {
  font-family: var(--kb-font-mono);
  font-size: 11.5px;
}
</style>
