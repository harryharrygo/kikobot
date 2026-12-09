<script setup lang="ts">
import { computed } from 'vue';
import { renderMarkdown } from '../utils/markdown';

const props = defineProps<{
  text: string;
  conversationId?: string;
}>();

const html = computed(() => renderMarkdown(props.text, props.conversationId));
</script>

<template>
  <div class="kb-markdown" v-html="html" />
</template>

<style scoped>
.kb-markdown {
  min-width: 0;
  overflow-wrap: anywhere;
  font-size: 13.5px;
  line-height: 1.66;
  color: var(--kb-text-bubble);
  letter-spacing: 0.005em;
}
.kb-markdown :deep(> :first-child) {
  margin-top: 0;
}
.kb-markdown :deep(> :last-child) {
  margin-bottom: 0;
}
.kb-markdown :deep(p) {
  margin: 10px 0;
}
.kb-markdown :deep(strong) {
  font-weight: 600;
  color: var(--kb-text-primary);
}
.kb-markdown :deep(h1),
.kb-markdown :deep(h2),
.kb-markdown :deep(h3),
.kb-markdown :deep(h4) {
  margin: 14px 0 6px;
  line-height: 1.38;
  font-weight: 600;
  color: var(--kb-text-primary);
}
.kb-markdown :deep(h1) {
  font-size: 16.5px;
}
.kb-markdown :deep(h2) {
  font-size: 15px;
}
.kb-markdown :deep(h3) {
  font-size: 14px;
}
.kb-markdown :deep(ul),
.kb-markdown :deep(ol) {
  padding-left: 19px;
  margin: 8px 0;
}
.kb-markdown :deep(li) {
  margin: 3px 0;
}
.kb-markdown :deep(blockquote) {
  margin: 10px 0;
  padding: 6px 12px;
  border-left: 2px solid var(--kb-border-strong);
  background: rgba(255, 255, 255, 0.03);
  border-radius: 0 8px 8px 0;
  color: var(--kb-text-secondary);
}
.kb-markdown :deep(code) {
  font-family: var(--kb-font-mono);
  font-size: 12px;
  padding: 1.5px 5px;
  border-radius: 5px;
  background: rgba(255, 255, 255, 0.08);
  color: var(--kb-text-primary);
}
:global(:root[data-theme='light']) .kb-markdown :deep(code) {
  background: rgba(0, 0, 0, 0.065);
}
.kb-markdown :deep(pre) {
  max-width: 100%;
  overflow-x: auto;
  padding: 11px 13px;
  margin: 10px 0;
  border: 1px solid var(--kb-border-hairline);
  background: var(--kb-bg-code);
  border-radius: 12px;
  line-height: 1.56;
}
.kb-markdown :deep(pre code) {
  padding: 0;
  background: transparent;
  font-size: 12px;
}
.kb-markdown :deep(table) {
  display: block;
  max-width: 100%;
  width: max-content;
  overflow-x: auto;
  border-collapse: collapse;
  margin: 10px 0;
  font-size: 12.5px;
  border: 1px solid var(--kb-border-subtle);
  border-radius: 10px;
  background: var(--kb-bg-code);
}
.kb-markdown :deep(th),
.kb-markdown :deep(td) {
  padding: 7px 11px;
  border-bottom: 1px solid var(--kb-border-hairline);
  text-align: left;
}
.kb-markdown :deep(tr:last-child td) {
  border-bottom: 0;
}
.kb-markdown :deep(th) {
  background: rgba(255, 255, 255, 0.035);
  color: var(--kb-text-secondary);
  font-weight: 600;
}
:global(:root[data-theme='light']) .kb-markdown :deep(th) {
  background: rgba(0, 0, 0, 0.035);
}
.kb-markdown :deep(a) {
  color: var(--kb-link);
  text-decoration: underline;
  text-underline-offset: 2.5px;
}
.kb-markdown :deep(hr) {
  border: 0;
  border-top: 1px solid var(--kb-border-hairline);
  margin: 14px 0;
}
.kb-markdown :deep(.kb-md-img-link) {
  display: inline-block;
  margin: 6px 0;
  text-decoration: none;
}
.kb-markdown :deep(.kb-md-img) {
  display: block;
  max-width: min(380px, 100%);
  max-height: 360px;
  width: auto;
  height: auto;
  border-radius: 12px;
  border: 1px solid var(--kb-border-hairline);
  object-fit: cover;
  background: var(--kb-bg-code);
}
</style>
