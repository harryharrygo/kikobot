<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { NButton, NEmpty, NModal, NSpin, useMessage } from 'naive-ui';
import { api } from '../api/client';
import type { Attachment, FilePreview, WorkspaceEntry } from '../types';
import { formatBytes } from '../utils/markdown';

const props = defineProps<{
  conversationId: string;
  workDir: string;
}>();

const emit = defineEmits<{
  insertPath: [relPath: string];
  uploaded: [att: Attachment];
}>();

const message = useMessage();
const currentPath = ref('');
const entries = ref<WorkspaceEntry[]>([]);
const loading = ref(false);
const uploading = ref(false);
const fileInput = ref<HTMLInputElement | null>(null);

const previewOpen = ref(false);
const previewLoading = ref(false);
const preview = ref<FilePreview | null>(null);

const breadcrumbs = computed(() => {
  if (!currentPath.value) return [];
  const parts = currentPath.value.split('/').filter(Boolean);
  return parts.map((name, idx) => ({
    name,
    path: parts.slice(0, idx + 1).join('/'),
  }));
});

async function refresh(path = currentPath.value) {
  if (!props.conversationId) return;
  loading.value = true;
  try {
    const res = await api.listFiles(props.conversationId, path);
    currentPath.value = res.path;
    entries.value = res.items;
  } catch (e) {
    message.error(e instanceof Error ? e.message : '读取工作区失败');
  } finally {
    loading.value = false;
  }
}

watch(
  () => [props.conversationId, props.workDir],
  () => {
    currentPath.value = '';
    void refresh('');
  },
  { immediate: true },
);

async function openEntry(entry: WorkspaceEntry) {
  if (entry.is_dir) {
    await refresh(entry.path);
    return;
  }
  previewOpen.value = true;
  previewLoading.value = true;
  preview.value = null;
  try {
    preview.value = await api.readFile(props.conversationId, entry.path);
  } catch (e) {
    message.error(e instanceof Error ? e.message : '读取文件失败');
    previewOpen.value = false;
  } finally {
    previewLoading.value = false;
  }
}

async function onFilePicked(e: Event) {
  const input = e.target as HTMLInputElement;
  const files = input.files ? Array.from(input.files) : [];
  input.value = '';
  if (!files.length) return;
  uploading.value = true;
  try {
    for (const f of files) {
      const att = await api.uploadFile(props.conversationId, f);
      emit('uploaded', att);
    }
    message.success(`已上传 ${files.length} 个文件到工作区`);
    await refresh(currentPath.value);
  } catch (err) {
    message.error(err instanceof Error ? err.message : '上传失败');
  } finally {
    uploading.value = false;
  }
}

async function copyText(text: string, label: string) {
  try {
    await navigator.clipboard.writeText(text);
    message.success(`已复制${label}`);
  } catch {
    message.info(text);
  }
}

defineExpose({ refresh });
</script>

<template>
  <div class="kb-ws">
    <div class="kb-ws-path-box">
      <div class="kb-ws-path-label">本地绑定目录</div>
      <div class="kb-ws-path-row">
        <code class="kb-ws-path" :title="workDir">{{ workDir || '未设置' }}</code>
        <NButton size="tiny" quaternary @click="copyText(workDir, '目录路径')">复制</NButton>
      </div>
    </div>

    <div class="kb-ws-toolbar">
      <div class="kb-ws-crumbs">
        <button type="button" class="kb-crumb" @click="refresh('')">根目录</button>
        <template v-for="c in breadcrumbs" :key="c.path">
          <span class="kb-crumb-sep">/</span>
          <button type="button" class="kb-crumb" @click="refresh(c.path)">{{ c.name }}</button>
        </template>
      </div>
      <div class="kb-ws-actions">
        <NButton size="tiny" quaternary @click="refresh(currentPath)">刷新</NButton>
        <NButton size="tiny" type="primary" secondary :loading="uploading" @click="fileInput?.click()">
          上传
        </NButton>
        <input ref="fileInput" type="file" multiple hidden @change="onFilePicked" />
      </div>
    </div>

    <div class="kb-ws-list">
      <NSpin :show="loading">
        <div v-if="entries.length === 0 && !loading" class="kb-ws-empty">
          <NEmpty size="small" description="目录为空，可上传或让机器人生成文件" />
        </div>
        <div v-for="item in entries" :key="item.path" class="kb-ws-item" @click="openEntry(item)">
          <span class="kb-ws-icon">{{ item.is_dir ? '📁' : item.is_image ? '🖼️' : '📄' }}</span>
          <div class="kb-ws-info">
            <div class="kb-ws-name" :title="item.name">{{ item.name }}</div>
            <div class="kb-ws-sub">
              {{ item.is_dir ? '文件夹' : formatBytes(item.size) }}
            </div>
          </div>
          <NButton
            v-if="!item.is_dir"
            size="tiny"
            quaternary
            class="kb-ws-cite"
            @click.stop="emit('insertPath', item.path)"
          >
            引用
          </NButton>
        </div>
      </NSpin>
    </div>

    <NModal v-model:show="previewOpen" preset="card" :title="preview?.path || '文件预览'" style="width: min(820px, 92vw)">
      <NSpin :show="previewLoading">
        <div v-if="preview" class="kb-preview-wrap">
          <div class="kb-preview-bar">
            <span>{{ formatBytes(preview.size) }} · {{ preview.mime }}</span>
            <div class="kb-preview-btns">
              <NButton
                size="small"
                secondary
                @click="
                  emit('insertPath', preview.path);
                  previewOpen = false;
                "
              >
                引用到对话
              </NButton>
              <NButton
                size="small"
                tag="a"
                :href="api.rawFileUrl(conversationId, preview.path)"
                target="_blank"
              >
                下载原文件
              </NButton>
            </div>
          </div>
          <div v-if="preview.is_image" class="kb-preview-img-wrap">
            <img :src="api.rawFileUrl(conversationId, preview.path)" :alt="preview.name" />
          </div>
          <pre v-else-if="preview.is_text" class="kb-preview-code">{{ preview.content }}</pre>
          <div v-else class="kb-preview-binary">
            此文件为二进制格式，暂不支持纯文本预览，可点击上方「下载原文件」或让机器人用脚本处理。
          </div>
          <div v-if="preview.truncated" class="kb-preview-trunc">
            文件较大，仅展示前 512 KB 内容。
          </div>
        </div>
      </NSpin>
    </NModal>
  </div>
</template>

<style scoped>
.kb-ws {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}
.kb-ws-path-box {
  padding: 10px 12px;
  border-bottom: 1px solid var(--kb-border-hairline);
  background: var(--kb-bg-subtle);
}
.kb-ws-path-label {
  font-size: 11px;
  color: var(--kb-text-muted);
  margin-bottom: 4px;
}
.kb-ws-path-row {
  display: flex;
  align-items: center;
  gap: 6px;
}
.kb-ws-path {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-family: var(--kb-font-mono);
  font-size: 11.5px;
  color: var(--kb-text-secondary);
}
.kb-ws-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 8px 12px;
  border-bottom: 1px solid var(--kb-border-hairline);
}
.kb-ws-crumbs {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 2px;
  min-width: 0;
  font-size: 12px;
}
.kb-crumb {
  border: 0;
  background: transparent;
  padding: 2px 4px;
  border-radius: 4px;
  cursor: pointer;
  color: var(--kb-text-secondary);
}
.kb-crumb:hover {
  background: var(--kb-bg-hover);
  color: var(--kb-text-primary);
}
.kb-crumb-sep {
  color: var(--kb-text-placeholder);
}
.kb-ws-actions {
  display: flex;
  gap: 4px;
  flex-shrink: 0;
}
.kb-ws-list {
  flex: 1;
  overflow-y: auto;
  padding: 6px;
}
.kb-ws-empty {
  padding: 36px 12px;
}
.kb-ws-item {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 7px 9px;
  border-radius: 8px;
  cursor: pointer;
}
.kb-ws-item:hover {
  background: var(--kb-bg-hover);
}
.kb-ws-icon {
  font-size: 15px;
  flex-shrink: 0;
}
.kb-ws-info {
  flex: 1;
  min-width: 0;
}
.kb-ws-name {
  font-size: 13px;
  color: var(--kb-text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.kb-ws-sub {
  font-size: 11px;
  color: var(--kb-text-muted);
}
.kb-ws-cite {
  opacity: 0;
  transition: opacity 0.15s;
}
.kb-ws-item:hover .kb-ws-cite {
  opacity: 1;
}
.kb-preview-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 10px;
  font-size: 12px;
  color: var(--kb-text-muted);
}
.kb-preview-btns {
  display: flex;
  gap: 8px;
}
.kb-preview-code {
  margin: 0;
  padding: 14px;
  max-height: 62vh;
  overflow: auto;
  background: var(--kb-bg-code);
  border: 1px solid var(--kb-border-subtle);
  border-radius: 10px;
  font-family: var(--kb-font-mono);
  font-size: 12.5px;
  line-height: 1.6;
  white-space: pre-wrap;
  word-break: break-word;
  color: var(--kb-text-primary);
}
.kb-preview-img-wrap {
  text-align: center;
  max-height: 64vh;
  overflow: auto;
}
.kb-preview-img-wrap img {
  max-width: 100%;
  border-radius: 8px;
  border: 1px solid var(--kb-border-subtle);
}
.kb-preview-binary {
  padding: 28px;
  text-align: center;
  color: var(--kb-text-secondary);
  background: var(--kb-bg-subtle);
  border-radius: 10px;
}
.kb-preview-trunc {
  margin-top: 8px;
  font-size: 12px;
  color: var(--kb-warn);
}
</style>
