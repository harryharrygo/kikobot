<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue';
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
  NSpace,
  NSpin,
  NSwitch,
  NTag,
  useMessage,
} from 'naive-ui';
import { api } from '../api/client';
import ConnectorIcon from '../components/ConnectorIcon.vue';
import BotAvatar from '../components/BotAvatar.vue';
import type {
  Bot,
  Connector,
  ConnectorAuthCapabilities,
  ConnectorAuthModeOption,
  ConnectorProviderMeta,
  ConnectorTestResult,
  GitHubWebLoginSession,
  OAuthAppConfig,
  QuickLoginResult,
} from '../types';

const props = defineProps<{
  connectors: Connector[];
  catalog: ConnectorProviderMeta[];
  bots: Bot[];
}>();

const emit = defineEmits<{ changed: [] }>();
const toast = useMessage();

// Capabilities (global OAuth Apps + local gh CLI + callback URL)
const capabilities = ref<ConnectorAuthCapabilities | null>(null);
const loadingCaps = ref(false);

// Catalog & active states
const activeCategory = ref<'all' | 'mail' | 'dev' | 'knowledge' | 'search'>('all');
const quickLoadingProvider = ref('');
const quickLoadingConnId = ref('');
const testingCardId = ref('');

// Manual / Advanced Setup Modal
const modalOpen = ref(false);
const editingConn = ref<Connector | null>(null);
const selectedMeta = ref<ConnectorProviderMeta | null>(null);
const saving = ref(false);
const testing = ref(false);
const oauthLoading = ref(false);
const testResult = ref<ConnectorTestResult | null>(null);

const form = reactive({
  name: '',
  auth_mode: '',
  config: {} as Record<string, string>,
  secrets: {} as Record<string, string>,
  bot_ids: [] as string[],
  enabled: true,
});

// GitHub Browser Web Device Login Modal
const ghModalOpen = ref(false);
const ghSession = ref<GitHubWebLoginSession | null>(null);
let ghPollTimer: ReturnType<typeof setInterval> | null = null;

// One-time OAuth App Prompt Modal (for Gmail / Slack when global OAuth app isn't configured yet)
const oauthPromptOpen = ref(false);
const oauthPromptMeta = ref<ConnectorProviderMeta | null>(null);
const oauthPromptProvider = ref<'google' | 'github' | 'slack'>('google');
const oauthPromptCallback = ref('');
const oauthPromptSaving = ref(false);
const oauthPromptForm = reactive({
  client_id: '',
  client_secret: '',
});

// Global OAuth Apps Settings Modal
const oauthAppsModalOpen = ref(false);
const savingAppProvider = ref<string>('');
const oauthAppDrafts = reactive<
  Record<'google' | 'github' | 'slack', { client_id: string; client_secret: string }>
>({
  google: { client_id: '', client_secret: '' },
  github: { client_id: '', client_secret: '' },
  slack: { client_id: '', client_secret: '' },
});

// Popup Blocker Fallback Modal
const popupFallbackOpen = ref(false);
const popupFallbackUrl = ref('');
const popupFallbackName = ref('');

const categories = [
  { key: 'all', label: '全部连接器' },
  { key: 'mail', label: '邮件与通讯' },
  { key: 'dev', label: '开发协作' },
  { key: 'knowledge', label: '知识库与文档' },
  { key: 'search', label: '联网与公开数据' },
] as const;

const oauthAppDescriptors: Array<{
  provider: 'google' | 'github' | 'slack';
  title: string;
  subtitle: string;
  consoleUrl: string;
  consoleLabel: string;
  connectorIcon: string;
}> = [
  {
    provider: 'google',
    title: 'Google (Gmail)',
    subtitle: '填一次后，所有 Gmail 账号均可点击「一键登录」直接授权收发邮件',
    consoleUrl: 'https://console.cloud.google.com/apis/credentials',
    consoleLabel: '打开 Google Cloud Console ↗',
    connectorIcon: 'gmail',
  },
  {
    provider: 'slack',
    title: 'Slack',
    subtitle: '填一次后，任意 Slack 工作区均可通过浏览器一键登录授权',
    consoleUrl: 'https://api.slack.com/apps',
    consoleLabel: '打开 Slack API Apps ↗',
    connectorIcon: 'slack',
  },
  {
    provider: 'github',
    title: 'GitHub（可选）',
    subtitle: 'GitHub 默认已支持零配置浏览器登录；配置 OAuth App 后可跳过设备验证码直接弹窗登录',
    consoleUrl: 'https://github.com/settings/developers',
    consoleLabel: '打开 GitHub OAuth Apps ↗',
    connectorIcon: 'github',
  },
];

const filteredCatalog = computed(() => {
  if (activeCategory.value === 'all') return props.catalog;
  return props.catalog.filter((p) => p.category === activeCategory.value);
});

const activeModeSpec = computed<ConnectorAuthModeOption | null>(() => {
  if (!selectedMeta.value) return null;
  return (
    selectedMeta.value.auth_modes.find((m) => m.mode === form.auth_mode) ||
    selectedMeta.value.auth_modes[0] ||
    null
  );
});

const configuredOAuthAppCount = computed(() => {
  const apps = capabilities.value?.oauth_apps || [];
  return apps.filter((a) => a.configured).length;
});

const effectiveCallbackUrl = computed(() => {
  return (
    oauthPromptCallback.value ||
    capabilities.value?.callback_url ||
    `${window.location.origin}/api/connectors/oauth/callback`
  );
});

function defaultBotIDs(): string[] {
  const kiko = props.bots.find((b) => b.is_default) || props.bots[0];
  return kiko ? [kiko.id] : [];
}

function metaFor(provider: string): ConnectorProviderMeta | undefined {
  return props.catalog.find((p) => p.provider === provider);
}

function countByProvider(provider: string): number {
  return props.connectors.filter((c) => c.provider === provider).length;
}

function oauthAppConfigFor(provider?: string): OAuthAppConfig | undefined {
  if (!provider) return undefined;
  return capabilities.value?.oauth_apps.find((a) => a.provider === provider);
}

function isOAuthAppConfigured(provider?: string): boolean {
  return Boolean(oauthAppConfigFor(provider)?.configured);
}

function authModeLabel(conn: Connector): string {
  if (conn.auth_mode === 'oauth') return '一键登录';
  if (conn.auth_mode === 'none') return '免认证';
  if (conn.auth_mode === 'app_password') return '应用密码';
  if (conn.auth_mode === 'pat') return 'PAT';
  return 'API Key';
}

function catalogBadge(meta: ConnectorProviderMeta): {
  label: string;
  type: 'success' | 'info' | 'warning' | 'default';
} {
  const count = countByProvider(meta.provider);
  if (count > 0) {
    return { label: `已添加 ${count}`, type: 'success' };
  }
  if (meta.login_style === 'one_click_dcr') {
    return { label: '零配置一键登录', type: 'success' };
  }
  if (meta.login_style === 'github_web') {
    if (isOAuthAppConfigured('github')) {
      return { label: '一键弹窗登录', type: 'success' };
    }
    if (capabilities.value?.gh_cli.logged_in && capabilities.value.gh_cli.account) {
      return { label: `本机已登录 @${capabilities.value.gh_cli.account}`, type: 'success' };
    }
    return { label: '零配置一键登录', type: 'success' };
  }
  if (meta.login_style === 'oauth_app') {
    if (isOAuthAppConfigured(meta.oauth_app_provider)) {
      return { label: '一键登录', type: 'success' };
    }
    return { label: '支持一键登录', type: 'warning' };
  }
  if (meta.login_style === 'none') {
    return { label: '免登录直连', type: 'info' };
  }
  return { label: '密钥 / 账号', type: 'default' };
}

function primaryButtonText(meta: ConnectorProviderMeta): string {
  if (
    meta.login_style === 'one_click_dcr' ||
    meta.login_style === 'github_web' ||
    meta.login_style === 'oauth_app'
  ) {
    return '一键登录 ↗';
  }
  if (meta.login_style === 'none') {
    return '一键开启';
  }
  return '+ 连接';
}

function willOpenOAuthPopup(meta: ConnectorProviderMeta): boolean {
  if (meta.login_style === 'one_click_dcr') return true;
  if (meta.login_style === 'oauth_app') return isOAuthAppConfigured(meta.oauth_app_provider);
  if (meta.login_style === 'github_web') return isOAuthAppConfigured('github');
  return false;
}

function hasAlternativeManualMode(meta: ConnectorProviderMeta): boolean {
  return meta.auth_modes.some((m) => !m.supports_oauth && m.mode !== 'none');
}

function fallbackManualMode(meta: ConnectorProviderMeta): string {
  const nonOAuth = meta.auth_modes.find((m) => !m.supports_oauth);
  return nonOAuth?.mode || meta.auth_modes[0]?.mode || 'none';
}

async function loadCapabilities() {
  loadingCaps.value = true;
  try {
    const data = await api.connectorAuthCapabilities();
    capabilities.value = data;
    for (const app of data.oauth_apps) {
      if (oauthAppDrafts[app.provider]) {
        oauthAppDrafts[app.provider].client_id = app.client_id || '';
        oauthAppDrafts[app.provider].client_secret = '';
      }
    }
  } catch {
    // Non-fatal: catalog still works with defaults
  } finally {
    loadingCaps.value = false;
  }
}

async function copyText(text: string, successMsg = '已复制到剪贴板') {
  try {
    await navigator.clipboard.writeText(text);
    toast.success(successMsg);
  } catch {
    toast.warning('浏览器限制自动复制，请手动选中复制');
  }
}

function openOAuthUrlInPopup(url: string, label: string, preOpened?: Window | null) {
  let win = preOpened || null;
  if (win && !win.closed) {
    win.location.href = url;
    win.focus();
    toast.info(`已打开 ${label} 授权窗口，请在浏览器中点击确认登录`);
    return;
  }
  win = window.open(url, 'kikobot_oauth', 'width=620,height=740');
  if (win && !win.closed) {
    win.focus();
    toast.info(`已打开 ${label} 授权窗口，请在浏览器中点击确认登录`);
    return;
  }
  // Popup blocked by browser: show direct clickable link modal
  popupFallbackUrl.value = url;
  popupFallbackName.value = label;
  popupFallbackOpen.value = true;
}

function preOpenLoadingPopup(): Window | null {
  try {
    const win = window.open('about:blank', 'kikobot_oauth', 'width=620,height=740');
    if (win && !win.closed) {
      win.document.write(
        '<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>正在前往登录...</title>' +
          '<style>body{font-family:-apple-system,BlinkMacSystemFont,"PingFang SC",sans-serif;background:#F7F6F3;color:#1C1917;display:flex;align-items:center;justify-content:center;height:100vh;margin:0}' +
          '.box{background:#fff;border:1px solid #E5E2DA;border-radius:14px;padding:24px 32px;text-align:center;box-shadow:0 4px 16px rgba(0,0,0,.06)}p{color:#57534E;font-size:14px;margin:8px 0 0}</style></head>' +
          '<body><div class="box"><h3>正在准备安全登录页面…</h3><p>KikoBot 正在向官方服务发起 OAuth 注册与握手，马上跳转。</p></div></body></html>',
      );
      win.document.close();
      return win;
    }
  } catch {
    // Ignore popup pre-open failures
  }
  return null;
}

function handleQuickLoginResult(
  meta: ConnectorProviderMeta,
  res: QuickLoginResult,
  preOpened?: Window | null,
) {
  if (res.kind !== 'oauth_url' && preOpened && !preOpened.closed) {
    preOpened.close();
  }

  switch (res.kind) {
    case 'oauth_url':
      if (!res.auth_url) {
        if (preOpened && !preOpened.closed) preOpened.close();
        toast.error('未获取到授权地址');
        return;
      }
      modalOpen.value = false;
      openOAuthUrlInPopup(res.auth_url, meta.name, preOpened);
      emit('changed');
      return;

    case 'github_device':
      modalOpen.value = false;
      emit('changed');
      if (res.login?.status === 'completed') {
        toast.success(
          `已一键连接 GitHub${res.login.account_label ? ` (${res.login.account_label})` : ''}`,
        );
        void loadCapabilities();
        return;
      }
      if (res.login) {
        startGitHubPollingModal(res.login);
      }
      return;

    case 'connected':
      modalOpen.value = false;
      toast.success(
        `已开启 ${meta.name}${res.connector?.account_label ? ` (${res.connector.account_label})` : ''}`,
      );
      emit('changed');
      return;

    case 'needs_oauth_app':
      modalOpen.value = false;
      openOAuthAppPrompt(meta, res.oauth_app_provider || 'google', res.callback_url || '');
      return;

    case 'manual':
    default:
      openCreate(meta);
      return;
  }
}

async function onCatalogPrimaryClick(meta: ConnectorProviderMeta) {
  if (meta.login_style === 'manual') {
    openCreate(meta);
    return;
  }
  await startQuickLogin(meta);
}

async function startQuickLogin(meta: ConnectorProviderMeta, connectorId?: string) {
  if (connectorId) {
    quickLoadingConnId.value = connectorId;
  } else {
    quickLoadingProvider.value = meta.provider;
  }
  const preOpened = willOpenOAuthPopup(meta) ? preOpenLoadingPopup() : null;
  try {
    const res = await api.quickLoginConnector({
      connector_id: connectorId,
      provider: connectorId ? undefined : meta.provider,
      bot_ids: connectorId ? undefined : defaultBotIDs(),
    });
    handleQuickLoginResult(meta, res, preOpened);
  } catch (e) {
    if (preOpened && !preOpened.closed) preOpened.close();
    const msg = e instanceof Error ? e.message : '发起一键登录失败';
    toast.error(msg);
    // If GitHub zero-config failed (e.g., gh not installed), offer manual/config fallback.
    if (meta.provider === 'github' && !connectorId) {
      openCreate(meta, 'pat');
    }
  } finally {
    quickLoadingProvider.value = '';
    quickLoadingConnId.value = '';
  }
}

async function reloginConnector(conn: Connector) {
  const meta = metaFor(conn.provider);
  if (!meta) return;
  await startQuickLogin(meta, conn.id);
}

// ---------- GitHub Browser Device Login Modal ----------

function stopGitHubPolling() {
  if (ghPollTimer !== null) {
    clearInterval(ghPollTimer);
    ghPollTimer = null;
  }
}

function startGitHubPollingModal(session: GitHubWebLoginSession) {
  stopGitHubPolling();
  ghSession.value = session;
  ghModalOpen.value = true;
  ghPollTimer = setInterval(async () => {
    if (!ghSession.value) {
      stopGitHubPolling();
      return;
    }
    try {
      const updated = await api.getGitHubWebLogin(ghSession.value.id);
      ghSession.value = updated;
      if (updated.status === 'completed') {
        stopGitHubPolling();
        toast.success(
          `GitHub 登录授权成功${updated.account_label ? ` (${updated.account_label})` : ''}`,
        );
        emit('changed');
        void loadCapabilities();
        setTimeout(() => {
          ghModalOpen.value = false;
        }, 700);
      } else if (updated.status === 'failed' || updated.status === 'cancelled') {
        stopGitHubPolling();
        emit('changed');
      }
    } catch {
      // Transient polling error; keep trying until user cancels
    }
  }, 1200);
}

async function copyCodeAndOpenGitHub() {
  if (!ghSession.value) return;
  if (ghSession.value.user_code) {
    try {
      await navigator.clipboard.writeText(ghSession.value.user_code);
      toast.success(`验证码 ${ghSession.value.user_code} 已复制，请在 GitHub 页面粘贴并点击 Authorize`);
    } catch {
      toast.info('请在打开的 GitHub 页面中输入上方验证码并点击 Authorize');
    }
  }
  const url = ghSession.value.verification_uri || 'https://github.com/login/device';
  const win = window.open(url, '_blank', 'noopener,noreferrer');
  if (!win) {
    popupFallbackUrl.value = url;
    popupFallbackName.value = 'GitHub 授权页';
    popupFallbackOpen.value = true;
  }
}

async function cancelAndCloseGitHubModal() {
  stopGitHubPolling();
  const sess = ghSession.value;
  ghModalOpen.value = false;
  if (sess && (sess.status === 'pending' || sess.status === 'waiting')) {
    try {
      await api.cancelGitHubWebLogin(sess.id);
    } catch {
      // Ignore cancel errors
    }
  }
  ghSession.value = null;
  emit('changed');
}

async function switchGitHubToManualPAT() {
  const ghMeta = metaFor('github');
  await cancelAndCloseGitHubModal();
  if (ghMeta) {
    openCreate(ghMeta, 'pat');
  }
}

function onGitHubModalShowChange(show: boolean) {
  if (!show) {
    void cancelAndCloseGitHubModal();
  }
}

// ---------- One-time OAuth App Prompt Modal (Gmail / Slack) ----------

function openOAuthAppPrompt(
  meta: ConnectorProviderMeta,
  provider: 'google' | 'github' | 'slack',
  callbackUrl: string,
) {
  oauthPromptMeta.value = meta;
  oauthPromptProvider.value = provider;
  oauthPromptCallback.value = callbackUrl || capabilities.value?.callback_url || '';
  const existing = oauthAppConfigFor(provider);
  oauthPromptForm.client_id = existing?.client_id || '';
  oauthPromptForm.client_secret = '';
  oauthPromptOpen.value = true;
}

const activePromptDescriptor = computed(() => {
  return (
    oauthAppDescriptors.find((d) => d.provider === oauthPromptProvider.value) ||
    oauthAppDescriptors[0]
  );
});

async function savePromptOAuthAppAndLogin() {
  const clientId = oauthPromptForm.client_id.trim();
  const clientSecret = oauthPromptForm.client_secret.trim();
  if (!clientId) {
    toast.warning('请填写 Client ID');
    return;
  }
  const existing = oauthAppConfigFor(oauthPromptProvider.value);
  if (!clientSecret && !existing?.has_secret) {
    toast.warning('请填写 Client Secret');
    return;
  }
  const meta = oauthPromptMeta.value;
  oauthPromptSaving.value = true;
  // Pre-open popup synchronously on user click so browser won't block OAuth redirect after save!
  const preOpened = meta ? preOpenLoadingPopup() : null;
  try {
    await api.saveOAuthApp(oauthPromptProvider.value, {
      client_id: clientId,
      client_secret: clientSecret || undefined,
    });
    await loadCapabilities();
    oauthPromptOpen.value = false;
    if (meta) {
      const res = await api.quickLoginConnector({
        provider: meta.provider,
        bot_ids: defaultBotIDs(),
      });
      handleQuickLoginResult(meta, res, preOpened);
    } else if (preOpened && !preOpened.closed) {
      preOpened.close();
    }
  } catch (e) {
    if (preOpened && !preOpened.closed) preOpened.close();
    toast.error(e instanceof Error ? e.message : '保存 OAuth 应用失败');
  } finally {
    oauthPromptSaving.value = false;
  }
}

function switchPromptToManualFallback() {
  const meta = oauthPromptMeta.value;
  oauthPromptOpen.value = false;
  if (meta) {
    openCreate(meta, fallbackManualMode(meta));
  }
}

// ---------- Global OAuth Apps Settings Modal ----------

function openOAuthAppsModal() {
  void loadCapabilities();
  oauthAppsModalOpen.value = true;
}

async function saveGlobalOAuthApp(provider: 'google' | 'github' | 'slack') {
  const draft = oauthAppDrafts[provider];
  const clientId = draft.client_id.trim();
  const clientSecret = draft.client_secret.trim();
  if (!clientId) {
    toast.warning('请填写 Client ID');
    return;
  }
  const existing = oauthAppConfigFor(provider);
  if (!clientSecret && !existing?.has_secret) {
    toast.warning('首次保存请同时填写 Client Secret');
    return;
  }
  savingAppProvider.value = provider;
  try {
    await api.saveOAuthApp(provider, {
      client_id: clientId,
      client_secret: clientSecret || undefined,
    });
    draft.client_secret = '';
    await loadCapabilities();
    toast.success(`已保存 ${provider.toUpperCase()} 全局 OAuth 应用配置`);
  } catch (e) {
    toast.error(e instanceof Error ? e.message : '保存失败');
  } finally {
    savingAppProvider.value = '';
  }
}

function appSourceBadge(app?: OAuthAppConfig): {
  label: string;
  type: 'success' | 'info' | 'default';
} {
  if (!app || !app.configured) return { label: '未配置', type: 'default' };
  if (app.source === 'env') return { label: '已通过环境变量配置', type: 'info' };
  return { label: '已配置 · 可一键登录', type: 'success' };
}

// ---------- Manual / Advanced Configure & Edit Modal ----------

function openCreate(meta: ConnectorProviderMeta, preferredMode?: string) {
  editingConn.value = null;
  selectedMeta.value = meta;
  testResult.value = null;
  const chosenMode =
    (preferredMode && meta.auth_modes.find((m) => m.mode === preferredMode)) || meta.auth_modes[0];
  form.name = meta.name;
  form.auth_mode = chosenMode?.mode || 'none';
  form.config = {};
  form.secrets = {};
  form.enabled = true;
  form.bot_ids = defaultBotIDs();
  applyFieldDefaults(chosenMode);
  modalOpen.value = true;
}

function openEdit(conn: Connector) {
  const meta = metaFor(conn.provider);
  if (!meta) return;
  editingConn.value = conn;
  selectedMeta.value = meta;
  testResult.value = null;
  form.name = conn.name;
  form.auth_mode = conn.auth_mode || meta.auth_modes[0]?.mode || 'none';
  form.config = { ...(conn.config || {}) };
  form.secrets = {};
  form.enabled = conn.enabled;
  form.bot_ids = [...(conn.bot_ids || [])];
  applyFieldDefaults(meta.auth_modes.find((m) => m.mode === form.auth_mode));
  modalOpen.value = true;
}

function applyFieldDefaults(modeSpec?: ConnectorAuthModeOption) {
  if (!modeSpec) return;
  for (const f of modeSpec.fields) {
    if (!f.secret && f.default && !form.config[f.key]) {
      form.config[f.key] = f.default;
    }
  }
}

function onAuthModeChange(mode: string) {
  form.auth_mode = mode;
  testResult.value = null;
  applyFieldDefaults(selectedMeta.value?.auth_modes.find((m) => m.mode === mode));
}

function applyEmailPreset(preset: 'qq' | '163' | 'outlook') {
  if (preset === 'qq') {
    form.config.imap_host = 'imap.qq.com';
    form.config.imap_port = '993';
    form.config.smtp_host = 'smtp.qq.com';
    form.config.smtp_port = '465';
  } else if (preset === '163') {
    form.config.imap_host = 'imap.163.com';
    form.config.imap_port = '993';
    form.config.smtp_host = 'smtp.163.com';
    form.config.smtp_port = '465';
  } else {
    form.config.imap_host = 'outlook.office365.com';
    form.config.imap_port = '993';
    form.config.smtp_host = 'smtp.office365.com';
    form.config.smtp_port = '587';
  }
}

function toggleBot(botId: string) {
  const idx = form.bot_ids.indexOf(botId);
  if (idx >= 0) {
    form.bot_ids.splice(idx, 1);
  } else {
    form.bot_ids.push(botId);
  }
}

async function runDraftTest() {
  if (!selectedMeta.value) return;
  testing.value = true;
  testResult.value = null;
  try {
    testResult.value = await api.testDraftConnector({
      id: editingConn.value?.id,
      provider: selectedMeta.value.provider,
      name: form.name,
      auth_mode: form.auth_mode,
      config: { ...form.config },
      secrets: { ...form.secrets },
    });
    if (testResult.value.ok && editingConn.value) {
      emit('changed');
    }
  } catch (e) {
    testResult.value = {
      ok: false,
      latency_ms: 0,
      message: e instanceof Error ? e.message : '测试失败',
    };
  } finally {
    testing.value = false;
  }
}

async function saveConnector(closeAfter = true, skipProbe = false): Promise<Connector | null> {
  if (!selectedMeta.value) return null;
  saving.value = true;
  try {
    const payload = {
      provider: selectedMeta.value.provider,
      name: form.name.trim() || selectedMeta.value.name,
      auth_mode: form.auth_mode,
      config: { ...form.config },
      secrets: { ...form.secrets },
      enabled: form.enabled,
      bot_ids: [...form.bot_ids],
    };
    let saved: Connector;
    if (editingConn.value) {
      saved = await api.updateConnector(editingConn.value.id, payload);
    } else {
      saved = await api.createConnector(payload);
      editingConn.value = saved;
    }
    if (form.auth_mode !== 'oauth' && !skipProbe) {
      const probe = await api.testConnector(saved.id);
      testResult.value = probe;
      if (probe.ok) {
        toast.success(`已连接 ${saved.name}${probe.account_label ? ` (${probe.account_label})` : ''}`);
      } else {
        toast.warning(`已保存配置，但连接验证未通过：${probe.message}`);
      }
    } else if (closeAfter) {
      toast.success('已保存连接器设置');
    }
    emit('changed');
    if (closeAfter) {
      modalOpen.value = false;
    }
    return saved;
  } catch (e) {
    toast.error(e instanceof Error ? e.message : '保存连接器失败');
    return null;
  } finally {
    saving.value = false;
  }
}

async function saveAndStartOAuth() {
  if (!selectedMeta.value) return;
  const meta = selectedMeta.value;
  oauthLoading.value = true;
  const preOpened = willOpenOAuthPopup(meta) ? preOpenLoadingPopup() : null;
  try {
    const saved = await saveConnector(false, true);
    if (!saved) {
      if (preOpened && !preOpened.closed) preOpened.close();
      return;
    }
    const res = await api.quickLoginConnector({ connector_id: saved.id });
    handleQuickLoginResult(meta, res, preOpened);
  } catch (e) {
    if (preOpened && !preOpened.closed) preOpened.close();
    toast.error(e instanceof Error ? e.message : '发起一键登录失败');
  } finally {
    oauthLoading.value = false;
  }
}

async function testExisting(conn: Connector) {
  testingCardId.value = conn.id;
  try {
    const res = await api.testConnector(conn.id);
    if (res.ok) {
      toast.success(`${conn.name}: ${res.message}`);
    } else {
      toast.error(`${conn.name}: ${res.message}`);
    }
    emit('changed');
  } catch (e) {
    toast.error(e instanceof Error ? e.message : '测试失败');
  } finally {
    testingCardId.value = '';
  }
}

async function toggleEnabled(conn: Connector, val: boolean) {
  try {
    await api.updateConnector(conn.id, {
      provider: conn.provider,
      name: conn.name,
      auth_mode: conn.auth_mode,
      config: conn.config,
      secrets: {},
      enabled: val,
    });
    emit('changed');
  } catch (e) {
    toast.error(e instanceof Error ? e.message : '切换失败');
  }
}

async function removeConnector(conn: Connector) {
  try {
    await api.deleteConnector(conn.id);
    toast.success(`已移除连接器 ${conn.name}`);
    emit('changed');
  } catch (e) {
    toast.error(e instanceof Error ? e.message : '删除失败');
  }
}

function statusTag(status: Connector['status']) {
  if (status === 'connected') return { type: 'success' as const, label: '已连接' };
  if (status === 'error') return { type: 'error' as const, label: '连接异常' };
  return { type: 'warning' as const, label: '待登录授权' };
}

function onWindowMessage(ev: MessageEvent) {
  if (ev.data && ev.data.type === 'kikobot-oauth-done') {
    popupFallbackOpen.value = false;
    if (ev.data.ok) {
      toast.success(ev.data.message || '登录授权成功');
      modalOpen.value = false;
    } else {
      toast.error(ev.data.message || '登录授权未完成');
    }
    emit('changed');
    void loadCapabilities();
  }
}

onMounted(() => {
  window.addEventListener('message', onWindowMessage);
  void loadCapabilities();
});

onUnmounted(() => {
  window.removeEventListener('message', onWindowMessage);
  stopGitHubPolling();
});
</script>

<template>
  <div class="kb-page">
    <div class="kb-page-header">
      <div>
        <h1 class="kb-page-title">连接器中心</h1>
        <p class="kb-page-sub">
          点击「一键登录」在浏览器确认即可授权；连接后机器人会通过 Pi 原生 MCP 自动获得对应工具
        </p>
      </div>
      <div class="kb-header-actions">
        <NButton size="small" secondary :loading="loadingCaps" @click="openOAuthAppsModal">
          ⚙ OAuth 应用设置
          <NTag
            v-if="configuredOAuthAppCount > 0"
            size="tiny"
            type="success"
            :bordered="false"
            style="margin-left: 6px"
          >
            {{ configuredOAuthAppCount }}/3
          </NTag>
        </NButton>
      </div>
    </div>

    <!-- Capability Hint Strip -->
    <div class="kb-cap-banner">
      <div class="kb-cap-item">
        <span class="kb-cap-dot kb-dot-green" />
        <span>
          <strong>开箱零配置一键登录：</strong>GitHub、Notion、Linear、Sentry、Jira &amp; Confluence、Exa、A股 — 无需自备密钥，直接点按钮即可登录或开启
        </span>
      </div>
      <div class="kb-cap-item">
        <span class="kb-cap-dot kb-dot-amber" />
        <span>
          <strong>Google (Gmail) / Slack：</strong>在右上角「OAuth 应用设置」填一次 Client ID/Secret 后即可永久一键登录（也可随时使用应用密码 / Token 直连）
        </span>
      </div>
    </div>

    <!-- Connected Instances -->
    <section v-if="connectors.length > 0" class="kb-section">
      <div class="kb-sec-title">已添加的连接 ({{ connectors.length }})</div>
      <div class="kb-card-grid">
        <NCard v-for="c in connectors" :key="c.id" class="kb-conn-card">
          <div class="kb-cc-head">
            <ConnectorIcon :provider="c.provider" size="md" />
            <div class="kb-cc-titles">
              <div class="kb-cc-name-row">
                <span class="kb-cc-name">{{ c.name }}</span>
                <NTag size="tiny" :type="statusTag(c.status).type" :bordered="false">
                  {{ statusTag(c.status).label }}
                </NTag>
                <NTag size="tiny" :bordered="false">{{ authModeLabel(c) }}</NTag>
              </div>
              <div class="kb-cc-sub">
                {{ c.account_label || metaFor(c.provider)?.name || c.provider }}
              </div>
            </div>
            <NSwitch :value="c.enabled" size="small" @update:value="(v) => toggleEnabled(c, v)" />
          </div>

          <div v-if="c.last_error && c.status === 'error'" class="kb-cc-err">
            {{ c.last_error }}
          </div>

          <div class="kb-cc-bots">
            <span class="kb-cc-bots-label">已授权机器人：</span>
            <template v-if="c.bot_ids && c.bot_ids.length">
              <NTag v-for="bid in c.bot_ids" :key="bid" size="tiny" :bordered="false" type="info">
                {{ bots.find((b) => b.id === bid)?.name || bid }}
              </NTag>
            </template>
            <span v-else class="kb-cc-none">未分配给任何机器人</span>
          </div>

          <template #footer>
            <div class="kb-cc-actions">
              <NButton
                v-if="c.auth_mode === 'oauth' && c.status !== 'connected'"
                size="small"
                type="primary"
                :loading="quickLoadingConnId === c.id"
                @click="reloginConnector(c)"
              >
                一键登录 ↗
              </NButton>
              <NButton
                v-else-if="c.auth_mode === 'oauth'"
                size="small"
                quaternary
                :loading="quickLoadingConnId === c.id"
                @click="reloginConnector(c)"
              >
                重新登录
              </NButton>
              <NButton
                size="small"
                secondary
                :loading="testingCardId === c.id"
                @click="testExisting(c)"
              >
                测试连接
              </NButton>
              <NButton size="small" quaternary @click="openEdit(c)">配置与授权</NButton>
              <NPopconfirm @positive-click="removeConnector(c)">
                <template #trigger>
                  <NButton size="small" quaternary type="error">删除</NButton>
                </template>
                确定移除连接器「{{ c.name }}」并解除机器人授权吗？
              </NPopconfirm>
            </div>
          </template>
        </NCard>
      </div>
    </section>

    <!-- Connector Catalog -->
    <section class="kb-section">
      <div class="kb-catalog-bar">
        <div class="kb-sec-title" style="margin: 0">连接器广场</div>
        <div class="kb-cat-pills">
          <button
            v-for="cat in categories"
            :key="cat.key"
            type="button"
            class="kb-cat-pill"
            :class="{ active: activeCategory === cat.key }"
            @click="activeCategory = cat.key"
          >
            {{ cat.label }}
          </button>
        </div>
      </div>

      <div class="kb-card-grid">
        <div
          v-for="meta in filteredCatalog"
          :key="meta.provider"
          class="kb-market-card"
          @click="onCatalogPrimaryClick(meta)"
        >
          <div class="kb-mk-top">
            <ConnectorIcon :provider="meta.provider" size="lg" />
            <div class="kb-mk-head-text">
              <div class="kb-mk-name-row">
                <span class="kb-mk-name">{{ meta.name }}</span>
                <NTag size="tiny" :type="catalogBadge(meta).type" :bordered="false">
                  {{ catalogBadge(meta).label }}
                </NTag>
              </div>
              <div class="kb-mk-tools-count">
                <template v-if="meta.kind === 'remote_oauth_mcp'">
                  官方远程 OAuth MCP · {{ meta.tools.length }}+ 工具
                </template>
                <template v-else-if="meta.kind === 'remote_mcp'">
                  公开远程 MCP · {{ meta.tools.length }} 个工具
                </template>
                <template v-else>
                  {{ meta.tools.length }} 个内置工具
                </template>
              </div>
            </div>
          </div>

          <p class="kb-mk-desc">{{ meta.description }}</p>

          <div class="kb-mk-foot">
            <div class="kb-mk-tool-chips">
              <code v-for="t in meta.tools.slice(0, 2)" :key="t.name" class="kb-tool-pill">{{ t.name }}</code>
              <span v-if="meta.tools.length > 2" class="kb-tool-more">+{{ meta.tools.length - 2 }}</span>
            </div>
            <div class="kb-mk-btns">
              <NButton
                v-if="meta.login_style !== 'manual' && hasAlternativeManualMode(meta)"
                size="tiny"
                quaternary
                @click.stop="openCreate(meta, fallbackManualMode(meta))"
              >
                高级
              </NButton>
              <NButton
                size="tiny"
                type="primary"
                :secondary="meta.login_style === 'none' || meta.login_style === 'manual'"
                :loading="quickLoadingProvider === meta.provider"
                @click.stop="onCatalogPrimaryClick(meta)"
              >
                {{ primaryButtonText(meta) }}
              </NButton>
            </div>
          </div>
        </div>
      </div>
    </section>

    <!-- Modal 1: GitHub One-Click Browser Device Login -->
    <NModal
      :show="ghModalOpen"
      preset="card"
      title="一键登录 GitHub"
      style="width: min(490px, 94vw)"
      @update:show="onGitHubModalShowChange"
    >
      <div v-if="ghSession" class="kb-gh-modal">
        <div class="kb-setup-guide">
          <ConnectorIcon provider="github" size="md" />
          <div class="kb-guide-text">
            1. 点击下方按钮（会自动复制一次性验证码并打开 GitHub 官方登录授权页）
            2. 在 GitHub 网页粘贴验证码并点击 <strong>Authorize</strong>，KikoBot 将自动完成授权并同步到机器人
          </div>
        </div>

        <div class="kb-code-box">
          <div class="kb-code-label">GitHub 一次性授权验证码</div>
          <div class="kb-code-row">
            <code class="kb-code-value">{{ ghSession.user_code || '正在生成...' }}</code>
            <NButton
              v-if="ghSession.user_code"
              size="small"
              secondary
              @click="copyText(ghSession.user_code, '验证码已复制')"
            >
              复制
            </NButton>
          </div>
        </div>

        <NButton
          type="primary"
          size="large"
          block
          :disabled="!ghSession.user_code || ghSession.status === 'completed'"
          @click="copyCodeAndOpenGitHub"
        >
          复制验证码并打开 GitHub 授权页 ↗
        </NButton>

        <div
          v-if="ghSession.status === 'pending' || ghSession.status === 'waiting'"
          class="kb-gh-status"
        >
          <NSpin size="small" />
          <span>正在等待你在 GitHub 网页确认授权（完成后自动关闭）…</span>
        </div>

        <NAlert v-else-if="ghSession.status === 'completed'" type="success" style="margin-top: 14px">
          已授权登录 {{ ghSession.account_label || 'GitHub' }}，连接已生效！
        </NAlert>

        <NAlert v-else-if="ghSession.status === 'failed'" type="error" style="margin-top: 14px">
          {{ ghSession.error || 'GitHub 登录授权未完成，请重试或改用 Token 连接' }}
        </NAlert>
      </div>

      <template #footer>
        <div class="kb-modal-foot">
          <NButton size="small" quaternary @click="switchGitHubToManualPAT">
            改用 Personal Access Token
          </NButton>
          <NButton size="small" @click="cancelAndCloseGitHubModal">取消</NButton>
        </div>
      </template>
    </NModal>

    <!-- Modal 2: Guided One-Time OAuth App Setup Prompt (Gmail / Slack) -->
    <NModal
      v-model:show="oauthPromptOpen"
      preset="card"
      :title="`首次启用 ${oauthPromptMeta?.name || ''} 浏览器一键登录`"
      style="width: min(560px, 94vw)"
    >
      <div class="kb-setup-guide">
        <ConnectorIcon :provider="oauthPromptMeta?.provider || 'gmail'" size="md" />
        <div class="kb-guide-text">
          <strong>只需配置一次即可永久一键登录：</strong>
          {{ activePromptDescriptor.subtitle }}。
          先在官方开发者后台创建一个 OAuth 应用，将下方回调地址粘贴到 Redirect URI，再把 Client ID 与 Client Secret 填到此处保存即可立即登录。
        </div>
      </div>

      <div class="kb-cb-box">
        <div class="kb-cb-label">重定向回调地址（Authorized Redirect URI）</div>
        <div class="kb-cb-row">
          <code class="kb-cb-url">{{ effectiveCallbackUrl }}</code>
          <NButton size="tiny" secondary @click="copyText(effectiveCallbackUrl, '回调地址已复制')">
            复制
          </NButton>
        </div>
      </div>

      <NForm label-placement="top" size="small" style="margin-top: 14px">
        <NFormItem label="Client ID" required>
          <NInput
            v-model:value="oauthPromptForm.client_id"
            placeholder="填入官方 OAuth 应用的 Client ID"
          />
        </NFormItem>
        <NFormItem label="Client Secret" required>
          <NInput
            v-model:value="oauthPromptForm.client_secret"
            type="password"
            show-password-on="click"
            placeholder="填入官方 OAuth 应用的 Client Secret"
          />
        </NFormItem>
      </NForm>

      <div class="kb-console-link-row">
        <a
          :href="activePromptDescriptor.consoleUrl"
          target="_blank"
          rel="noopener noreferrer"
          class="kb-ext-link"
        >
          {{ activePromptDescriptor.consoleLabel }}
        </a>
      </div>

      <template #footer>
        <div class="kb-modal-foot">
          <NButton size="small" quaternary @click="switchPromptToManualFallback">
            暂不配 OAuth，改用{{ oauthPromptMeta?.provider === 'gmail' ? '应用专用密码' : 'Bot Token' }}直连
          </NButton>
          <NSpace>
            <NButton size="small" @click="oauthPromptOpen = false">取消</NButton>
            <NButton
              size="small"
              type="primary"
              :loading="oauthPromptSaving"
              @click="savePromptOAuthAppAndLogin"
            >
              保存并立即前往登录 ↗
            </NButton>
          </NSpace>
        </div>
      </template>
    </NModal>

    <!-- Modal 3: Global OAuth Apps Settings -->
    <NModal
      v-model:show="oauthAppsModalOpen"
      preset="card"
      title="全局 OAuth 应用设置"
      style="width: min(640px, 95vw)"
    >
      <div class="kb-cb-box" style="margin-bottom: 14px">
        <div class="kb-cb-label">统一 OAuth 回调地址（在各平台开发者后台添加此 Redirect URI）</div>
        <div class="kb-cb-row">
          <code class="kb-cb-url">{{ effectiveCallbackUrl }}</code>
          <NButton size="tiny" secondary @click="copyText(effectiveCallbackUrl, '回调地址已复制')">
            复制
          </NButton>
        </div>
        <div class="kb-cb-hint">
          提示：也支持通过环境变量 <code>KIKOBOT_GOOGLE_CLIENT_ID / SECRET</code>、<code>KIKOBOT_SLACK_CLIENT_ID / SECRET</code>、<code>KIKOBOT_GITHUB_CLIENT_ID / SECRET</code> 预置。Notion、Linear、Sentry、Jira 已支持动态注册，无需在此配置。
        </div>
      </div>

      <div class="kb-oauth-app-list">
        <div v-for="desc in oauthAppDescriptors" :key="desc.provider" class="kb-oauth-app-card">
          <div class="kb-oa-head">
            <ConnectorIcon :provider="desc.connectorIcon" size="sm" />
            <div class="kb-oa-meta">
              <div class="kb-oa-title-row">
                <span class="kb-oa-title">{{ desc.title }}</span>
                <NTag
                  size="tiny"
                  :type="appSourceBadge(oauthAppConfigFor(desc.provider)).type"
                  :bordered="false"
                >
                  {{ appSourceBadge(oauthAppConfigFor(desc.provider)).label }}
                </NTag>
              </div>
              <div class="kb-oa-sub">{{ desc.subtitle }}</div>
            </div>
            <a :href="desc.consoleUrl" target="_blank" rel="noopener noreferrer" class="kb-ext-link">
              控制台 ↗
            </a>
          </div>

          <div class="kb-oa-inputs">
            <NInput
              v-model:value="oauthAppDrafts[desc.provider].client_id"
              size="small"
              placeholder="Client ID"
            />
            <NInput
              v-model:value="oauthAppDrafts[desc.provider].client_secret"
              size="small"
              type="password"
              show-password-on="click"
              :placeholder="
                oauthAppConfigFor(desc.provider)?.secret_preview
                  ? `已保存 (${oauthAppConfigFor(desc.provider)?.secret_preview})，留空保留`
                  : 'Client Secret'
              "
            />
            <NButton
              size="small"
              type="primary"
              secondary
              :loading="savingAppProvider === desc.provider"
              @click="saveGlobalOAuthApp(desc.provider)"
            >
              保存
            </NButton>
          </div>
        </div>
      </div>

      <template #footer>
        <div class="kb-modal-foot">
          <span />
          <NButton @click="oauthAppsModalOpen = false">完成</NButton>
        </div>
      </template>
    </NModal>

    <!-- Modal 4: Popup Blocker Fallback -->
    <NModal
      v-model:show="popupFallbackOpen"
      preset="card"
      :title="`继续前往 ${popupFallbackName} 授权`"
      style="width: min(460px, 92vw)"
    >
      <p style="margin: 0 0 14px; font-size: 13px; color: var(--kb-text-secondary); line-height: 1.6">
        浏览器拦截了自动弹出的登录窗口。请直接点击下方按钮在新标签页完成登录授权，授权通过后会自动同步回 KikoBot。
      </p>
      <a
        :href="popupFallbackUrl"
        target="_blank"
        rel="noopener noreferrer"
        class="kb-popup-link-btn"
        @click="popupFallbackOpen = false"
      >
        打开 {{ popupFallbackName }} 登录授权页 ↗
      </a>
    </NModal>

    <!-- Modal 5: Manual / Advanced Configure & Bot Authorization -->
    <NModal
      v-model:show="modalOpen"
      preset="card"
      :title="selectedMeta ? `${editingConn ? '配置' : '连接'} ${selectedMeta.name}` : '配置连接器'"
      style="width: min(620px, 94vw)"
    >
      <template v-if="selectedMeta">
        <div class="kb-setup-guide">
          <ConnectorIcon :provider="selectedMeta.provider" size="md" />
          <div class="kb-guide-text">{{ selectedMeta.setup_guide }}</div>
        </div>

        <NForm label-placement="top" size="small">
          <NFormItem label="连接名称">
            <NInput v-model:value="form.name" :placeholder="selectedMeta.name" />
          </NFormItem>

          <NFormItem v-if="selectedMeta.auth_modes.length > 1" label="连接方式">
            <NRadioGroup :value="form.auth_mode" size="small" @update:value="onAuthModeChange">
              <NRadioButton v-for="m in selectedMeta.auth_modes" :key="m.mode" :value="m.mode">
                {{ m.label }}
              </NRadioButton>
            </NRadioGroup>
          </NFormItem>

          <div v-if="selectedMeta.provider === 'email'" class="kb-email-presets">
            <span>常用邮箱服务器快捷填充：</span>
            <NButton size="tiny" secondary @click="applyEmailPreset('qq')">QQ 邮箱</NButton>
            <NButton size="tiny" secondary @click="applyEmailPreset('163')">网易 163</NButton>
            <NButton size="tiny" secondary @click="applyEmailPreset('outlook')">Outlook</NButton>
          </div>

          <template v-if="activeModeSpec">
            <NFormItem
              v-for="field in activeModeSpec.fields"
              :key="field.key"
              :label="
                field.secret && editingConn?.secret_previews?.[field.key]
                  ? `${field.label}（已保存 ${editingConn.secret_previews[field.key]}，留空保留原值）`
                  : field.label
              "
              :required="field.required && !(field.secret && editingConn?.secret_previews?.[field.key])"
            >
              <NInput
                v-if="field.secret"
                v-model:value="form.secrets[field.key]"
                type="password"
                show-password-on="click"
                :placeholder="field.placeholder"
              />
              <NInput
                v-else
                v-model:value="form.config[field.key]"
                :placeholder="field.placeholder"
              />
            </NFormItem>
          </template>

          <NFormItem label="授权给哪些机器人使用（勾选后下一轮对话自动生效）">
            <div class="kb-bot-pick-grid">
              <button
                v-for="b in bots"
                :key="b.id"
                type="button"
                class="kb-bot-pick"
                :class="{ selected: form.bot_ids.includes(b.id) }"
                @click="toggleBot(b.id)"
              >
                <BotAvatar :name="b.name" :avatar="b.avatar" :is-default="b.is_default" size="xs" />
                <span>{{ b.name }}</span>
                <span class="kb-pick-mark">{{ form.bot_ids.includes(b.id) ? '✓' : '+' }}</span>
              </button>
            </div>
          </NFormItem>
        </NForm>

        <!-- Tool Preview -->
        <div class="kb-tools-preview">
          <div class="kb-tp-title">连接后机器人将获得以下工具 ({{ selectedMeta.tools.length }})：</div>
          <div class="kb-tp-list">
            <div v-for="t in selectedMeta.tools" :key="t.name" class="kb-tp-row">
              <code>{{ t.name }}</code>
              <span>{{ t.description }}</span>
            </div>
          </div>
        </div>

        <NAlert v-if="testResult" :type="testResult.ok ? 'success' : 'error'" style="margin-top: 12px">
          {{ testResult.message }}
        </NAlert>
      </template>

      <template #footer>
        <div class="kb-modal-foot">
          <NButton
            v-if="activeModeSpec && !activeModeSpec.supports_oauth"
            secondary
            :loading="testing"
            @click="runDraftTest"
          >
            测试连接
          </NButton>
          <span v-else />
          <NSpace>
            <NButton @click="modalOpen = false">取消</NButton>
            <NButton
              v-if="editingConn && activeModeSpec?.supports_oauth"
              secondary
              :loading="saving"
              @click="saveConnector(true, true)"
            >
              仅保存授权范围
            </NButton>
            <NButton
              v-if="activeModeSpec?.supports_oauth"
              type="primary"
              :loading="oauthLoading || saving"
              @click="saveAndStartOAuth"
            >
              保存并前往登录 ↗
            </NButton>
            <NButton
              v-else
              type="primary"
              :loading="saving"
              @click="saveConnector(true)"
            >
              保存并连接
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
  padding: 24px 32px 40px;
}
.kb-page-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  flex-wrap: wrap;
  margin-bottom: 14px;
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
.kb-header-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.kb-cap-banner {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 11px 14px;
  border-radius: 11px;
  background: var(--kb-bg-surface);
  border: 1px solid var(--kb-border-subtle);
  margin-bottom: 20px;
  font-size: 12.5px;
  color: var(--kb-text-secondary);
  line-height: 1.5;
}
.kb-cap-item {
  display: flex;
  align-items: center;
  gap: 8px;
}
.kb-cap-dot {
  width: 7px;
  height: 7px;
  border-radius: 999px;
  flex-shrink: 0;
}
.kb-dot-green {
  background: var(--kb-mint);
}
.kb-dot-amber {
  background: var(--kb-warn);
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
.kb-catalog-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
  margin-bottom: 14px;
}
.kb-cat-pills {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
}
.kb-cat-pill {
  border: 1px solid var(--kb-border-subtle);
  background: var(--kb-bg-pill);
  color: var(--kb-text-secondary);
  padding: 4px 12px;
  border-radius: 999px;
  font-size: 12.5px;
  cursor: pointer;
}
.kb-cat-pill.active {
  background: var(--kb-accent);
  border-color: var(--kb-accent);
  color: #ffffff;
  font-weight: 600;
}
.kb-card-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(320px, 1fr));
  gap: 14px;
}
.kb-cc-head {
  display: flex;
  align-items: center;
  gap: 11px;
}
.kb-cc-titles {
  flex: 1;
  min-width: 0;
}
.kb-cc-name-row {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
.kb-cc-name {
  font-size: 14.5px;
  font-weight: 700;
}
.kb-cc-sub {
  font-size: 12px;
  color: var(--kb-text-muted);
  margin-top: 2px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.kb-cc-err {
  margin-top: 10px;
  padding: 6px 9px;
  border-radius: 8px;
  background: var(--kb-danger-soft);
  color: var(--kb-danger);
  font-size: 12px;
  line-height: 1.45;
}
.kb-cc-bots {
  margin-top: 12px;
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  font-size: 12px;
}
.kb-cc-bots-label {
  color: var(--kb-text-muted);
}
.kb-cc-none {
  color: var(--kb-text-placeholder);
}
.kb-cc-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}

/* Market Cards */
.kb-market-card {
  background: var(--kb-bg-surface);
  border: 1px solid var(--kb-border-subtle);
  border-radius: 13px;
  padding: 15px 16px;
  display: flex;
  flex-direction: column;
  cursor: pointer;
  transition: border-color 0.15s, transform 0.15s, box-shadow 0.15s;
}
.kb-market-card:hover {
  border-color: var(--kb-accent);
  transform: translateY(-1px);
  box-shadow: var(--kb-shadow-sm);
}
.kb-mk-top {
  display: flex;
  align-items: center;
  gap: 12px;
}
.kb-mk-head-text {
  min-width: 0;
  flex: 1;
}
.kb-mk-name-row {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
}
.kb-mk-name {
  font-size: 15px;
  font-weight: 700;
}
.kb-mk-tools-count {
  font-size: 11.5px;
  color: var(--kb-text-muted);
  margin-top: 2px;
}
.kb-mk-desc {
  margin: 10px 0 12px;
  font-size: 12.5px;
  color: var(--kb-text-secondary);
  line-height: 1.55;
  flex: 1;
}
.kb-mk-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding-top: 10px;
  border-top: 1px solid var(--kb-border-hairline);
}
.kb-mk-tool-chips {
  display: flex;
  align-items: center;
  gap: 5px;
  flex-wrap: wrap;
  min-width: 0;
}
.kb-mk-btns {
  display: flex;
  align-items: center;
  gap: 4px;
  flex-shrink: 0;
}
.kb-tool-pill {
  font-family: var(--kb-font-mono);
  font-size: 10.5px;
  padding: 2px 6px;
  border-radius: 5px;
  background: var(--kb-bg-muted);
  color: var(--kb-text-secondary);
}
.kb-tool-more {
  font-size: 11px;
  color: var(--kb-text-muted);
}

/* GitHub Device Login Modal */
.kb-gh-modal {
  display: flex;
  flex-direction: column;
}
.kb-code-box {
  background: var(--kb-bg-subtle);
  border: 1px dashed var(--kb-border-strong);
  border-radius: 12px;
  padding: 14px 16px;
  margin-bottom: 14px;
  text-align: center;
}
.kb-code-label {
  font-size: 12px;
  color: var(--kb-text-muted);
  margin-bottom: 8px;
}
.kb-code-row {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 12px;
}
.kb-code-value {
  font-family: var(--kb-font-mono);
  font-size: 26px;
  font-weight: 700;
  letter-spacing: 0.14em;
  color: var(--kb-text-primary);
}
.kb-gh-status {
  margin-top: 14px;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 9px;
  font-size: 12.5px;
  color: var(--kb-text-secondary);
}

/* Callback & Global OAuth Apps */
.kb-cb-box {
  padding: 11px 13px;
  border-radius: 10px;
  background: var(--kb-bg-subtle);
  border: 1px solid var(--kb-border-subtle);
}
.kb-cb-label {
  font-size: 12px;
  font-weight: 600;
  color: var(--kb-text-secondary);
  margin-bottom: 6px;
}
.kb-cb-row {
  display: flex;
  align-items: center;
  gap: 8px;
}
.kb-cb-url {
  flex: 1;
  min-width: 0;
  font-family: var(--kb-font-mono);
  font-size: 12px;
  padding: 5px 8px;
  border-radius: 6px;
  background: var(--kb-bg-code);
  border: 1px solid var(--kb-border-hairline);
  color: var(--kb-text-primary);
  overflow-x: auto;
  white-space: nowrap;
}
.kb-cb-hint {
  margin-top: 8px;
  font-size: 11.5px;
  color: var(--kb-text-muted);
  line-height: 1.5;
}
.kb-cb-hint code {
  font-family: var(--kb-font-mono);
  font-size: 11px;
}
.kb-console-link-row {
  margin-top: -4px;
}
.kb-ext-link {
  font-size: 12.5px;
  color: var(--kb-accent);
  text-decoration: none;
  white-space: nowrap;
}
.kb-ext-link:hover {
  text-decoration: underline;
}
.kb-oauth-app-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.kb-oauth-app-card {
  padding: 12px 14px;
  border-radius: 11px;
  border: 1px solid var(--kb-border-subtle);
  background: var(--kb-bg-surface);
}
.kb-oa-head {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  margin-bottom: 10px;
}
.kb-oa-meta {
  flex: 1;
  min-width: 0;
}
.kb-oa-title-row {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
}
.kb-oa-title {
  font-size: 13.5px;
  font-weight: 700;
}
.kb-oa-sub {
  font-size: 12px;
  color: var(--kb-text-muted);
  margin-top: 2px;
}
.kb-oa-inputs {
  display: grid;
  grid-template-columns: 1fr 1fr auto;
  gap: 8px;
  align-items: center;
}
@media (max-width: 560px) {
  .kb-oa-inputs {
    grid-template-columns: 1fr;
  }
}

.kb-popup-link-btn {
  display: block;
  text-align: center;
  padding: 10px 16px;
  border-radius: 9px;
  background: var(--kb-accent);
  color: #ffffff;
  font-weight: 600;
  font-size: 13.5px;
  text-decoration: none;
}
.kb-popup-link-btn:hover {
  background: var(--kb-accent-hover);
}

/* Modal Shared */
.kb-setup-guide {
  display: flex;
  gap: 12px;
  align-items: flex-start;
  padding: 11px 13px;
  border-radius: 10px;
  background: var(--kb-bg-subtle);
  border: 1px solid var(--kb-border-hairline);
  margin-bottom: 14px;
}
.kb-guide-text {
  font-size: 12.5px;
  line-height: 1.55;
  color: var(--kb-text-secondary);
  white-space: pre-line;
}
.kb-email-presets {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  margin-bottom: 12px;
  font-size: 12px;
  color: var(--kb-text-muted);
}
.kb-bot-pick-grid {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.kb-bot-pick {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  padding: 5px 10px;
  border-radius: 9px;
  border: 1px solid var(--kb-border-subtle);
  background: var(--kb-bg-pill);
  color: var(--kb-text-primary);
  font-size: 12.5px;
  cursor: pointer;
}
.kb-bot-pick.selected {
  border-color: var(--kb-accent);
  background: var(--kb-accent-soft);
  color: var(--kb-accent);
  font-weight: 600;
}
.kb-pick-mark {
  font-weight: 700;
}
.kb-tools-preview {
  margin-top: 8px;
  padding: 10px 12px;
  border-radius: 10px;
  background: var(--kb-bg-subtle);
  border: 1px solid var(--kb-border-hairline);
}
.kb-tp-title {
  font-size: 12px;
  font-weight: 600;
  color: var(--kb-text-secondary);
  margin-bottom: 6px;
}
.kb-tp-list {
  display: flex;
  flex-direction: column;
  gap: 4px;
  max-height: 140px;
  overflow-y: auto;
}
.kb-tp-row {
  display: flex;
  gap: 8px;
  font-size: 12px;
  color: var(--kb-text-muted);
}
.kb-tp-row code {
  font-family: var(--kb-font-mono);
  color: var(--kb-text-primary);
  flex-shrink: 0;
}
.kb-modal-foot {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}
</style>
