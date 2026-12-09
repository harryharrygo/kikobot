<script setup lang="ts">
import { reactive, ref, watch } from 'vue';
import {
  NButton,
  NForm,
  NFormItem,
  NInput,
  NInputNumber,
  NModal,
  NPopconfirm,
  NSpace,
  useMessage,
} from 'naive-ui';
import { api } from '../api/client';
import BotAvatar from './BotAvatar.vue';
import type { Bot, Conversation } from '../types';

const props = defineProps<{
  show: boolean;
  editingGroup: Conversation | null;
  bots: Bot[];
}>();

const emit = defineEmits<{
  'update:show': [val: boolean];
  saved: [conv: Conversation, created: boolean];
  deleted: [convId: string];
}>();

const message = useMessage();
const saving = ref(false);

const form = reactive({
  title: '',
  description: '',
  work_dir: '',
  member_bot_ids: [] as string[],
  max_relay_hops: 3,
});

watch(
  () => [props.show, props.editingGroup],
  () => {
    if (!props.show) return;
    if (props.editingGroup) {
      form.title = props.editingGroup.title;
      form.description = props.editingGroup.description;
      form.work_dir = props.editingGroup.work_dir || props.editingGroup.effective_work_dir || '';
      form.member_bot_ids = [...(props.editingGroup.member_bot_ids || [])];
      form.max_relay_hops = props.editingGroup.max_relay_hops || 3;
    } else {
      form.title = '';
      form.description = '';
      form.work_dir = '';
      form.member_bot_ids = props.bots.slice(0, Math.min(2, props.bots.length)).map((b) => b.id);
      form.max_relay_hops = 3;
    }
  },
  { immediate: true },
);

function toggleMember(botId: string) {
  const idx = form.member_bot_ids.indexOf(botId);
  if (idx >= 0) {
    form.member_bot_ids.splice(idx, 1);
  } else {
    form.member_bot_ids.push(botId);
  }
}

async function submit() {
  if (!form.title.trim()) {
    message.warning('请输入群聊名称');
    return;
  }
  if (form.member_bot_ids.length === 0) {
    message.warning('请至少选择 1 位机器人加入群聊');
    return;
  }
  saving.value = true;
  try {
    if (props.editingGroup) {
      const updated = await api.updateConversation(props.editingGroup.id, {
        title: form.title,
        description: form.description,
        work_dir: form.work_dir,
        member_bot_ids: form.member_bot_ids,
        max_relay_hops: form.max_relay_hops,
      });
      message.success('已更新群聊配置');
      emit('saved', updated, false);
    } else {
      const created = await api.createGroup({
        title: form.title,
        description: form.description,
        work_dir: form.work_dir,
        member_bot_ids: form.member_bot_ids,
        max_relay_hops: form.max_relay_hops,
      });
      message.success(`已创建群聊「${created.title}」`);
      emit('saved', created, true);
    }
    emit('update:show', false);
  } catch (e) {
    message.error(e instanceof Error ? e.message : '保存群聊失败');
  } finally {
    saving.value = false;
  }
}

async function deleteGroup() {
  if (!props.editingGroup) return;
  try {
    await api.deleteConversation(props.editingGroup.id);
    message.success('已解散群聊');
    emit('deleted', props.editingGroup.id);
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
    :title="editingGroup ? `群聊设置 · ${editingGroup.title}` : '发起多机器人协作群聊'"
    style="width: min(560px, 94vw)"
    @update:show="emit('update:show', $event)"
  >
    <NForm label-placement="top" size="small">
      <NFormItem label="群聊名称" required>
        <NInput v-model:value="form.title" placeholder="例如：项目研发群、周报协作组" />
      </NFormItem>

      <NFormItem label="群简介（可选）">
        <NInput v-model:value="form.description" placeholder="说明这个群主要协作什么任务" />
      </NFormItem>

      <NFormItem label="选择群内机器人（每位成员仍是独立的 Pi 进程）" required>
        <div class="kb-member-grid">
          <button
            v-for="b in bots"
            :key="b.id"
            type="button"
            class="kb-member-card"
            :class="{ selected: form.member_bot_ids.includes(b.id) }"
            @click="toggleMember(b.id)"
          >
            <BotAvatar :name="b.name" :avatar="b.avatar" :is-default="b.is_default" size="sm" />
            <div class="kb-member-text">
              <div class="kb-member-name">{{ b.name }}</div>
              <div class="kb-member-role">{{ b.role || '本地机器人' }}</div>
            </div>
            <span class="kb-member-check">{{ form.member_bot_ids.includes(b.id) ? '✓' : '+' }}</span>
          </button>
        </div>
      </NFormItem>

      <NFormItem label="群共享工作目录（留空则自动创建群专属目录）">
        <NInput
          v-model:value="form.work_dir"
          placeholder="群内所有机器人在这个目录下协作读写文件"
        />
      </NFormItem>

      <NFormItem label="机器人间 @ 接力最大轮数（防止互相循环调用）">
        <NInputNumber v-model:value="form.max_relay_hops" :min="1" :max="8" style="width: 140px" />
      </NFormItem>
    </NForm>

    <template #footer>
      <div class="kb-modal-footer">
        <div>
          <NPopconfirm v-if="editingGroup" @positive-click="deleteGroup">
            <template #trigger>
              <NButton type="error" quaternary>解散群聊</NButton>
            </template>
            确定解散群聊「{{ editingGroup.title }}」并删除聊天记录吗？
          </NPopconfirm>
        </div>
        <NSpace>
          <NButton @click="emit('update:show', false)">取消</NButton>
          <NButton type="primary" :loading="saving" @click="submit">
            {{ editingGroup ? '保存设置' : '创建群聊' }}
          </NButton>
        </NSpace>
      </div>
    </template>
  </NModal>
</template>

<style scoped>
.kb-member-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
  width: 100%;
}
.kb-member-card {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 10px;
  border: 1px solid var(--kb-border-subtle);
  border-radius: 10px;
  background: var(--kb-bg-pill);
  color: var(--kb-text-primary);
  cursor: pointer;
  text-align: left;
}
.kb-member-card.selected {
  border-color: var(--kb-accent);
  background: var(--kb-accent-soft);
}
.kb-member-text {
  flex: 1;
  min-width: 0;
}
.kb-member-name {
  font-size: 13px;
  font-weight: 600;
  color: var(--kb-text-primary);
}
.kb-member-role {
  font-size: 11.5px;
  color: var(--kb-text-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.kb-member-check {
  font-weight: 700;
  color: var(--kb-accent);
}
.kb-modal-footer {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
</style>
