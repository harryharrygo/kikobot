export type ModelProtocol = 'chat_completions' | 'openai_responses' | 'anthropic_messages';

export interface ModelProfile {
  id: string;
  name: string;
  protocol: ModelProtocol;
  base_url: string;
  model_id: string;
  has_api_key: boolean;
  api_key_preview: string;
  supports_images: boolean;
  context_window: number;
  max_tokens: number;
  is_default: boolean;
  last_test_status: string;
  last_test_message: string;
  last_tested_at: string;
  created_at: string;
  updated_at: string;
}

export interface ModelInput {
  name: string;
  protocol: ModelProtocol;
  base_url: string;
  model_id: string;
  api_key?: string;
  clear_api_key?: boolean;
  supports_images: boolean;
  context_window: number;
  max_tokens: number;
  is_default: boolean;
}

export interface ModelTestResult {
  ok: boolean;
  latency_ms: number;
  message: string;
  reply?: string;
}

export interface Skill {
  id: string;
  slug: string;
  name: string;
  description: string;
  source_type: 'managed' | 'linked';
  path: string;
  is_builtin: boolean;
  content?: string;
  created_at: string;
  updated_at: string;
}

export interface SkillInput {
  slug: string;
  name: string;
  description: string;
  source_type: 'managed' | 'linked';
  path?: string;
  content?: string;
}

export interface MCPServer {
  id: string;
  name: string;
  display_name: string;
  description: string;
  transport: 'stdio' | 'http';
  command: string;
  args: string[];
  env: Record<string, string>;
  url: string;
  headers: Record<string, string>;
  exposure: 'direct' | 'codemode' | 'deferred';
  timeout_sec: number;
  enabled: boolean;
  created_at: string;
  updated_at: string;
}

export interface MCPServerInput {
  name: string;
  display_name: string;
  description: string;
  transport: 'stdio' | 'http';
  command?: string;
  args?: string[];
  env?: Record<string, string>;
  url?: string;
  headers?: Record<string, string>;
  exposure: 'direct' | 'codemode' | 'deferred';
  timeout_sec: number;
  enabled: boolean;
}

export interface Bot {
  id: string;
  name: string;
  role: string;
  avatar: string;
  is_default: boolean;
  system_prompt: string;
  model_id: string;
  thinking_level: 'off' | 'minimal' | 'low' | 'medium' | 'high';
  work_dir: string;
  tools: string[];
  skill_ids: string[];
  mcp_ids: string[];
  connector_ids: string[];
  dispatch_mode: 'auto' | 'prefer_agent' | 'self_only';
  preferred_agent_id: string;
  agent_scope: 'all' | 'selected';
  agent_ids: string[];
  routing_hints: string;
  config_version: number;
  created_at: string;
  updated_at: string;
  busy?: boolean;
  pi_running?: boolean;
  active_tool?: string;
  primary_conversation_id?: string;
  last_preview?: string;
  last_active_at?: string;
}

export interface BotInput {
  name: string;
  role: string;
  avatar: string;
  system_prompt: string;
  model_id: string;
  thinking_level: 'off' | 'minimal' | 'low' | 'medium' | 'high';
  work_dir: string;
  tools: string[];
  skill_ids: string[];
  mcp_ids: string[];
  connector_ids: string[];
  dispatch_mode?: 'auto' | 'prefer_agent' | 'self_only';
  preferred_agent_id?: string;
  agent_scope?: 'all' | 'selected';
  agent_ids?: string[];
  routing_hints?: string;
}

export type WorkerAgentPreset = 'codex' | 'claude-code' | 'agy' | 'workbuddy' | 'custom';
export type AgentPermissionMode = 'auto_workspace' | 'auto_all' | 'ask_always';

export interface WorkerAgent {
  id: string;
  preset: WorkerAgentPreset;
  name: string;
  description: string;
  capabilities: string[];
  command: string;
  args: string[];
  env_previews: Record<string, string>;
  permission_mode: AgentPermissionMode;
  timeout_sec: number;
  enabled: boolean;
  status: 'ready' | 'unconfigured' | 'error';
  last_error: string;
  last_tested_at: string;
  created_at: string;
  updated_at: string;
}

export interface WorkerAgentInput {
  preset: WorkerAgentPreset;
  name: string;
  description: string;
  capabilities: string[];
  command: string;
  args: string[];
  env?: Record<string, string>;
  remove_env_keys?: string[];
  permission_mode: AgentPermissionMode;
  timeout_sec?: number;
  enabled?: boolean;
}

export interface AgentPresetMeta {
  preset: WorkerAgentPreset;
  name: string;
  tagline: string;
  description: string;
  default_command: string;
  default_args: string[];
  default_capabilities: string[];
  setup_guide: string;
  install_hint?: string;
}

export interface AgentDetectionResult {
  preset: WorkerAgentPreset;
  cli_found: boolean;
  cli_path?: string;
  adapter_found: boolean;
  adapter_path?: string;
  app_found: boolean;
  app_path?: string;
  can_quick_connect: boolean;
  recommended_command: string;
  recommended_args: string[];
  status_note: string;
}

export interface AgentTestResult {
  ok: boolean;
  latency_ms: number;
  protocol_version?: number;
  agent_name?: string;
  agent_version?: string;
  message: string;
}

export interface AgentRunEvent {
  kind: 'tool' | 'plan' | 'status' | 'permission';
  id?: string;
  title: string;
  status?: 'running' | 'completed' | 'failed' | 'pending';
  detail?: string;
  timestamp?: string;
}

export interface AgentRun {
  id: string;
  conversation_id: string;
  message_id: string;
  bot_id: string;
  agent_id: string;
  agent_name: string;
  agent_preset: string;
  acp_session_id: string;
  cwd: string;
  task_prompt: string;
  status: 'running' | 'waiting_permission' | 'completed' | 'failed' | 'cancelled';
  output_text: string;
  thinking_text: string;
  events: AgentRunEvent[];
  error_text: string;
  duration_ms: number;
  started_at: string;
  finished_at: string;
}

export interface AgentPermissionOption {
  optionId: string;
  name: string;
  kind: string;
}

export interface AgentPermissionPrompt {
  run_id: string;
  request_id: string;
  conversation_id: string;
  message_id: string;
  agent_id: string;
  agent_name: string;
  title: string;
  kind?: string;
  detail?: string;
  locations?: string[];
  options: AgentPermissionOption[];
}

export interface LiveACPSession {
  key: string;
  conversation_id: string;
  bot_id: string;
  agent_id: string;
  agent_name: string;
  agent_preset: string;
  acp_session_id: string;
  work_dir: string;
  busy: boolean;
  idle_seconds: number;
}

export interface ConnectorFieldSpec {
  key: string;
  label: string;
  placeholder: string;
  secret?: boolean;
  required?: boolean;
  default?: string;
  help?: string;
}

export interface ConnectorAuthModeOption {
  mode: string;
  label: string;
  description: string;
  supports_oauth?: boolean;
  fields: ConnectorFieldSpec[];
}

export interface ConnectorToolSummary {
  name: string;
  description: string;
}

export interface ConnectorProviderMeta {
  provider: string;
  name: string;
  category: 'mail' | 'dev' | 'knowledge' | 'search';
  description: string;
  kind: 'builtin' | 'remote_mcp' | 'remote_oauth_mcp';
  login_style: 'one_click_dcr' | 'github_web' | 'oauth_app' | 'none' | 'manual';
  oauth_app_provider?: string;
  remote_endpoint?: string;
  remote_header?: string;
  auth_modes: ConnectorAuthModeOption[];
  tools: ConnectorToolSummary[];
  setup_guide: string;
}

export interface OAuthAppConfig {
  provider: 'google' | 'github' | 'slack';
  client_id: string;
  has_secret: boolean;
  secret_preview: string;
  configured: boolean;
  source: 'db' | 'env' | 'none';
  updated_at: string;
}

export interface GitHubCLIStatus {
  available: boolean;
  logged_in: boolean;
  account?: string;
}

export interface ConnectorAuthCapabilities {
  oauth_apps: OAuthAppConfig[];
  gh_cli: GitHubCLIStatus;
  callback_url: string;
}

export interface GitHubWebLoginSession {
  id: string;
  connector_id: string;
  user_code: string;
  verification_uri: string;
  status: 'pending' | 'waiting' | 'completed' | 'failed' | 'cancelled';
  account_label?: string;
  error?: string;
}

export interface QuickLoginResult {
  kind: 'oauth_url' | 'github_device' | 'connected' | 'needs_oauth_app' | 'manual';
  connector?: Connector;
  auth_url?: string;
  login?: GitHubWebLoginSession;
  oauth_app_provider?: 'google' | 'github' | 'slack';
  callback_url?: string;
  message?: string;
}

export interface Connector {
  id: string;
  provider: string;
  name: string;
  auth_mode: string;
  config: Record<string, string>;
  secret_previews: Record<string, string>;
  has_secrets: boolean;
  account_label: string;
  status: 'connected' | 'pending' | 'error';
  last_error: string;
  last_tested_at: string;
  enabled: boolean;
  bot_ids?: string[];
  created_at: string;
  updated_at: string;
}

export interface ConnectorInput {
  provider: string;
  name: string;
  auth_mode: string;
  config: Record<string, string>;
  secrets: Record<string, string>;
  account_label?: string;
  enabled?: boolean;
  bot_ids?: string[];
}

export interface ConnectorTestResult {
  ok: boolean;
  latency_ms: number;
  account_label?: string;
  message: string;
}

export type IMPlatform = 'feishu' | 'dingtalk' | 'wecom' | 'telegram';
export type IMTriggerMode = 'mention_in_group' | 'direct_only' | 'all_messages';

export interface IMChannelFieldSpec {
  key: string;
  label: string;
  placeholder: string;
  secret?: boolean;
  required?: boolean;
  default?: string;
  help?: string;
}

export interface IMPlatformMeta {
  platform: IMPlatform;
  name: string;
  transport_tag: string;
  description: string;
  console_url: string;
  console_label: string;
  setup_steps: string[];
  fields: IMChannelFieldSpec[];
}

export interface IMChannel {
  id: string;
  platform: IMPlatform;
  name: string;
  bot_id: string;
  trigger_mode: IMTriggerMode;
  config: Record<string, string>;
  secret_previews: Record<string, string>;
  has_secrets: boolean;
  enabled: boolean;
  status: 'connected' | 'connecting' | 'disconnected' | 'error';
  bot_identity: string;
  last_error: string;
  last_event_at: string;
  message_count: number;
  created_at: string;
  updated_at: string;
}

export interface IMChannelInput {
  platform?: IMPlatform;
  name?: string;
  bot_id?: string;
  trigger_mode?: IMTriggerMode;
  config?: Record<string, string>;
  secrets?: Record<string, string>;
  enabled?: boolean;
}

export interface IMChannelTestResult {
  ok: boolean;
  latency_ms: number;
  bot_identity?: string;
  message: string;
}

export interface Conversation {
  id: string;
  kind: 'direct' | 'group';
  bot_id: string;
  title: string;
  description: string;
  work_dir: string;
  pinned: boolean;
  max_relay_hops: number;
  last_message_preview: string;
  last_message_at: string;
  created_at: string;
  updated_at: string;
  member_bot_ids?: string[];
  members?: Bot[];
  effective_work_dir?: string;
}

export interface Attachment {
  name: string;
  path: string;
  size: number;
  mime: string;
  is_image: boolean;
}

export interface Usage {
  input?: number;
  output?: number;
  cacheRead?: number;
  cacheWrite?: number;
  totalTokens?: number;
}

export interface ToolCall {
  id: string;
  message_id: string;
  conversation_id: string;
  bot_id: string;
  tool_call_id: string;
  tool_name: string;
  source_kind: 'builtin' | 'mcp';
  source_name: string;
  args: unknown;
  result_text: string;
  status: 'running' | 'completed' | 'failed';
  is_error: boolean;
  duration_ms: number;
  started_at: string;
  finished_at: string;
}

export interface Message {
  seq: number;
  id: string;
  conversation_id: string;
  role: 'user' | 'assistant' | 'system';
  sender_bot_id: string;
  sender_name: string;
  sender_avatar?: string;
  content: string;
  thinking: string;
  attachments: Attachment[];
  mentions: string[];
  status: 'streaming' | 'completed' | 'interrupted' | 'failed';
  error_text: string;
  usage?: Usage;
  tool_calls: ToolCall[];
  created_at: string;
  updated_at: string;
}

export interface WorkspaceEntry {
  name: string;
  path: string;
  is_dir: boolean;
  size: number;
  modified_at: string;
  mime?: string;
  is_image?: boolean;
}

export interface FilePreview {
  path: string;
  name: string;
  size: number;
  mime: string;
  is_text: boolean;
  is_image: boolean;
  truncated: boolean;
  content?: string;
}

export interface LivePiInfo {
  key: string;
  conversation_id: string;
  bot_id: string;
  native_session_id: string;
  work_dir: string;
  busy: boolean;
  active_tool?: string;
  idle_seconds: number;
}

export interface SystemStatus {
  product: string;
  version: string;
  listen_addr: string;
  data_dir: string;
  db_path: string;
  node_bin: string;
  node_version: string;
  node_ok: boolean;
  node_note: string;
  pi_entry: string;
  pi_ok: boolean;
  pi_note: string;
  model_count: number;
  bot_count: number;
  worker_agent_count: number;
  im_channel_count?: number;
  online_im_channel_count?: number;
  live_pis: LivePiInfo[];
  live_acp_sessions: LiveACPSession[];
}

export const AVATAR_PRESETS = [
  'kiko',
  'kiko-mint',
  'cn-v2-01',
  'cn-v2-02',
  'cn-v2-03',
  'cn-v2-04',
  'cn-v2-05',
  'cn-v2-06',
  'cn-v2-07',
  'cn-v2-08',
  'cn-v2-09',
  'cn-v2-10',
  'cn-v2-11',
  'cn-v2-12',
] as const;

export const PI_BUILTIN_TOOLS = [
  { key: 'read', label: 'read', desc: '读取文本与图片文件' },
  { key: 'write', label: 'write', desc: '创建或覆写文件' },
  { key: 'edit', label: 'edit', desc: '精准编辑文件内容' },
  { key: 'bash', label: 'bash', desc: '执行本地终端命令与脚本' },
  { key: 'grep', label: 'grep', desc: '全文检索代码与文本' },
  { key: 'find', label: 'find', desc: '按路径模式查找文件' },
  { key: 'ls', label: 'ls', desc: '列出目录内容' },
] as const;

export interface BotTemplate {
  name: string;
  role: string;
  avatar: string;
  system_prompt: string;
  tools: string[];
  thinking_level: 'off' | 'minimal' | 'low' | 'medium' | 'high';
}

export const BOT_TEMPLATES: BotTemplate[] = [
  {
    name: '代码工程师',
    role: '全栈研发与调试专家',
    avatar: 'cn-v2-02',
    system_prompt:
      '你是一名务实严谨的本地代码工程师。直接阅读项目代码、定位根因、做最小且干净的修改，并运行构建或测试验证你的改动。回答简明直给，附上修改的文件路径和验证结果。',
    tools: ['read', 'bash', 'edit', 'write', 'grep', 'find', 'ls'],
    thinking_level: 'medium',
  },
  {
    name: '数据分析师',
    role: '表格、日志与指标洞察',
    avatar: 'cn-v2-05',
    system_prompt:
      '你是本地数据分析师。面对 CSV、JSON、Excel 或日志文件时，先检查数据结构再编写可复现的 Python 脚本统计分析，不编造数字，并用清晰表格呈现核心结论。',
    tools: ['read', 'bash', 'write', 'grep', 'find', 'ls'],
    thinking_level: 'low',
  },
  {
    name: '文档与写作助手',
    role: '方案撰写、总结与润色',
    avatar: 'cn-v2-08',
    system_prompt:
      '你是一名清晰克制的中文技术与产品写作助手。善于从本地笔记和代码里提炼结构化文档、周报、PRD 与邮件，行文自然、重点前置、不堆砌空话。',
    tools: ['read', 'write', 'edit', 'grep', 'find', 'ls'],
    thinking_level: 'off',
  },
  {
    name: '轻量问答伙伴',
    role: '纯对话头脑风暴（不改文件）',
    avatar: 'cn-v2-11',
    system_prompt:
      '你是用户的随身头脑风暴伙伴，专注快速讨论想法、拆解问题和给出清晰建议，不主动修改本地文件。',
    tools: ['read', 'ls', 'find', 'grep'],
    thinking_level: 'off',
  },
];
