import type {
  AgentDetectionResult,
  AgentPresetMeta,
  AgentRun,
  AgentTestResult,
  Attachment,
  Bot,
  BotInput,
  Connector,
  ConnectorAuthCapabilities,
  ConnectorInput,
  ConnectorProviderMeta,
  ConnectorTestResult,
  Conversation,
  FilePreview,
  GitHubWebLoginSession,
  IMChannel,
  IMChannelInput,
  IMChannelTestResult,
  IMPlatformMeta,
  MCPServer,
  MCPServerInput,
  Message,
  ModelInput,
  ModelProfile,
  ModelTestResult,
  OAuthAppConfig,
  QuickLoginResult,
  Skill,
  SkillInput,
  SystemStatus,
  WorkerAgent,
  WorkerAgentInput,
  WorkspaceEntry,
} from '../types';

export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const headers: Record<string, string> = {};
  if (init?.body && !(init.body instanceof FormData)) {
    headers['Content-Type'] = 'application/json';
  }
  const resp = await fetch(path, {
    ...init,
    headers: { ...headers, ...(init?.headers as Record<string, string> | undefined) },
  });
  if (resp.status === 204) {
    return undefined as T;
  }
  const text = await resp.text();
  let data: unknown = undefined;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = { error: text };
    }
  }
  if (!resp.ok) {
    const msg =
      typeof data === 'object' && data !== null && 'error' in data
        ? String((data as { error: unknown }).error)
        : `HTTP ${resp.status}`;
    throw new ApiError(resp.status, msg);
  }
  return data as T;
}

export const api = {
  // System
  systemStatus: () => request<SystemStatus>('/api/system/status'),

  // Models
  listModels: () => request<{ items: ModelProfile[] }>('/api/models').then((r) => r.items),
  createModel: (input: ModelInput) =>
    request<ModelProfile>('/api/models', { method: 'POST', body: JSON.stringify(input) }),
  updateModel: (id: string, input: ModelInput) =>
    request<ModelProfile>(`/api/models/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(input),
    }),
  deleteModel: (id: string) =>
    request<void>(`/api/models/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  setDefaultModel: (id: string) =>
    request<ModelProfile>(`/api/models/${encodeURIComponent(id)}/default`, { method: 'POST' }),
  testModel: (payload: {
    id?: string;
    protocol: string;
    base_url: string;
    model_id: string;
    api_key?: string;
  }) => request<ModelTestResult>('/api/models/test', { method: 'POST', body: JSON.stringify(payload) }),

  // Skills
  listSkills: () => request<{ items: Skill[] }>('/api/skills').then((r) => r.items),
  getSkill: (id: string) => request<Skill>(`/api/skills/${encodeURIComponent(id)}`),
  createSkill: (input: SkillInput) =>
    request<Skill>('/api/skills', { method: 'POST', body: JSON.stringify(input) }),
  updateSkill: (id: string, input: SkillInput) =>
    request<Skill>(`/api/skills/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(input),
    }),
  deleteSkill: (id: string) =>
    request<void>(`/api/skills/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  // MCP Servers
  listMCPServers: () => request<{ items: MCPServer[] }>('/api/mcp-servers').then((r) => r.items),
  createMCPServer: (input: MCPServerInput) =>
    request<MCPServer>('/api/mcp-servers', { method: 'POST', body: JSON.stringify(input) }),
  updateMCPServer: (id: string, input: MCPServerInput) =>
    request<MCPServer>(`/api/mcp-servers/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(input),
    }),
  deleteMCPServer: (id: string) =>
    request<void>(`/api/mcp-servers/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  // Connectors
  connectorCatalog: () =>
    request<{ items: ConnectorProviderMeta[] }>('/api/connectors/catalog').then((r) => r.items),
  listConnectors: () =>
    request<{ items: Connector[] }>('/api/connectors').then((r) => r.items),
  createConnector: (input: ConnectorInput) =>
    request<Connector>('/api/connectors', { method: 'POST', body: JSON.stringify(input) }),
  updateConnector: (id: string, input: ConnectorInput) =>
    request<Connector>(`/api/connectors/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(input),
    }),
  deleteConnector: (id: string) =>
    request<void>(`/api/connectors/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  setConnectorBots: (id: string, botIds: string[]) =>
    request<Connector>(`/api/connectors/${encodeURIComponent(id)}/bots`, {
      method: 'POST',
      body: JSON.stringify({ bot_ids: botIds }),
    }),
  testConnector: (id: string) =>
    request<ConnectorTestResult>(`/api/connectors/${encodeURIComponent(id)}/test`, {
      method: 'POST',
    }),
  testDraftConnector: (payload: {
    id?: string;
    provider: string;
    name?: string;
    auth_mode: string;
    config: Record<string, string>;
    secrets: Record<string, string>;
  }) =>
    request<ConnectorTestResult>('/api/connectors/test', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  startConnectorOAuth: (id: string) =>
    request<{ auth_url: string }>(`/api/connectors/${encodeURIComponent(id)}/oauth/start`, {
      method: 'POST',
    }),
  connectorAuthCapabilities: () =>
    request<ConnectorAuthCapabilities>('/api/connectors/auth-capabilities'),
  saveOAuthApp: (
    provider: 'google' | 'github' | 'slack',
    payload: { client_id: string; client_secret?: string; clear_secret?: boolean },
  ) =>
    request<OAuthAppConfig>(`/api/oauth-apps/${encodeURIComponent(provider)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  quickLoginConnector: (payload: {
    connector_id?: string;
    provider?: string;
    name?: string;
    bot_ids?: string[];
  }) =>
    request<QuickLoginResult>('/api/connectors/quick-login', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  getGitHubWebLogin: (id: string) =>
    request<GitHubWebLoginSession>(`/api/connectors/github-login/${encodeURIComponent(id)}`),
  cancelGitHubWebLogin: (id: string) =>
    request<void>(`/api/connectors/github-login/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  // Worker Agents (ACP: Codex, Claude Code, AGY, WorkBuddy, custom)
  agentPresets: () =>
    request<{ items: AgentPresetMeta[] }>('/api/agents/presets').then((r) => r.items),
  detectAgents: () =>
    request<{ items: AgentDetectionResult[] }>('/api/agents/detect').then((r) => r.items),
  listAgents: () => request<{ items: WorkerAgent[] }>('/api/agents').then((r) => r.items),
  createAgent: (input: WorkerAgentInput) =>
    request<WorkerAgent>('/api/agents', { method: 'POST', body: JSON.stringify(input) }),
  updateAgent: (id: string, input: WorkerAgentInput) =>
    request<WorkerAgent>(`/api/agents/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(input),
    }),
  deleteAgent: (id: string) =>
    request<void>(`/api/agents/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  testAgent: (id: string) =>
    request<AgentTestResult>(`/api/agents/${encodeURIComponent(id)}/test`, { method: 'POST' }),
  testDraftAgent: (payload: {
    id?: string;
    preset: string;
    name?: string;
    command: string;
    args: string[];
    env?: Record<string, string>;
  }) =>
    request<AgentTestResult>('/api/agents/test', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  listAgentRuns: (convId: string, limit = 200) =>
    request<{ items: AgentRun[] }>(
      `/api/conversations/${encodeURIComponent(convId)}/agent-runs?limit=${limit}`,
    ).then((r) => r.items),
  cancelAgentRun: (runId: string) =>
    request<{ cancelled: boolean }>(`/api/agent-runs/${encodeURIComponent(runId)}/cancel`, {
      method: 'POST',
    }),
  resolveAgentPermission: (
    runId: string,
    payload: { request_id: string; option_id: string; cancelled: boolean },
  ) =>
    request<{ ok: boolean }>(`/api/agent-runs/${encodeURIComponent(runId)}/permission`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  // IM Channels (Feishu, DingTalk, WeCom AI Bot, Telegram)
  channelCatalog: () =>
    request<{ items: IMPlatformMeta[] }>('/api/channels/catalog').then((r) => r.items),
  listChannels: () => request<{ items: IMChannel[] }>('/api/channels').then((r) => r.items),
  createChannel: (input: IMChannelInput) =>
    request<IMChannel>('/api/channels', { method: 'POST', body: JSON.stringify(input) }),
  updateChannel: (id: string, input: IMChannelInput) =>
    request<IMChannel>(`/api/channels/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(input),
    }),
  deleteChannel: (id: string) =>
    request<void>(`/api/channels/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  testChannel: (id: string) =>
    request<IMChannelTestResult>(`/api/channels/${encodeURIComponent(id)}/test`, {
      method: 'POST',
    }),
  testDraftChannel: (payload: {
    id?: string;
    platform: string;
    name?: string;
    config: Record<string, string>;
    secrets: Record<string, string>;
  }) =>
    request<IMChannelTestResult>('/api/channels/test', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  reconnectChannel: (id: string) =>
    request<{ ok: boolean }>(`/api/channels/${encodeURIComponent(id)}/reconnect`, {
      method: 'POST',
    }),

  // Bots
  listBots: () => request<{ items: Bot[] }>('/api/bots').then((r) => r.items),
  getBot: (id: string) => request<Bot>(`/api/bots/${encodeURIComponent(id)}`),
  createBot: (input: BotInput) =>
    request<Bot>('/api/bots', { method: 'POST', body: JSON.stringify(input) }),
  updateBot: (id: string, input: BotInput) =>
    request<Bot>(`/api/bots/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(input),
    }),
  deleteBot: (id: string) =>
    request<void>(`/api/bots/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  listBotTopics: (botId: string) =>
    request<{ items: Conversation[] }>(`/api/bots/${encodeURIComponent(botId)}/topics`).then(
      (r) => r.items,
    ),
  createBotTopic: (botId: string, title?: string) =>
    request<Conversation>(`/api/bots/${encodeURIComponent(botId)}/topics`, {
      method: 'POST',
      body: JSON.stringify({ title: title || '新话题' }),
    }),

  // Conversations & Groups
  listConversations: (kind?: 'direct' | 'group') =>
    request<{ items: Conversation[] }>(
      kind ? `/api/conversations?kind=${encodeURIComponent(kind)}` : '/api/conversations',
    ).then((r) => r.items),
  createGroup: (input: {
    title: string;
    description?: string;
    member_bot_ids: string[];
    work_dir?: string;
    max_relay_hops?: number;
  }) =>
    request<Conversation>('/api/conversations/group', {
      method: 'POST',
      body: JSON.stringify(input),
    }),
  getConversation: (id: string) =>
    request<{ conversation: Conversation; busy: boolean }>(
      `/api/conversations/${encodeURIComponent(id)}`,
    ),
  updateConversation: (
    id: string,
    input: {
      title?: string;
      description?: string;
      work_dir?: string;
      member_bot_ids?: string[];
      max_relay_hops?: number;
      pinned?: boolean;
    },
  ) =>
    request<Conversation>(`/api/conversations/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify(input),
    }),
  deleteConversation: (id: string) =>
    request<void>(`/api/conversations/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  clearConversation: (id: string) =>
    request<{ ok: boolean }>(`/api/conversations/${encodeURIComponent(id)}/clear`, {
      method: 'POST',
    }),

  // Messages
  listMessages: (convId: string, limit = 200) =>
    request<{ items: Message[]; busy: boolean }>(
      `/api/conversations/${encodeURIComponent(convId)}/messages?limit=${limit}`,
    ),
  sendMessage: (
    convId: string,
    payload: { text: string; attachments?: Attachment[]; mentions?: string[] },
  ) =>
    request<{ message: Message; mode: 'started' | 'steered' }>(
      `/api/conversations/${encodeURIComponent(convId)}/messages`,
      { method: 'POST', body: JSON.stringify(payload) },
    ),
  stopConversation: (convId: string) =>
    request<{ ok: boolean }>(`/api/conversations/${encodeURIComponent(convId)}/stop`, {
      method: 'POST',
    }),

  // Workspace Files
  listFiles: (convId: string, relPath = '') =>
    request<{ work_dir: string; path: string; items: WorkspaceEntry[] }>(
      `/api/conversations/${encodeURIComponent(convId)}/files?path=${encodeURIComponent(relPath)}`,
    ),
  readFile: (convId: string, relPath: string) =>
    request<FilePreview>(
      `/api/conversations/${encodeURIComponent(convId)}/file?path=${encodeURIComponent(relPath)}`,
    ),
  rawFileUrl: (convId: string, relPath: string) =>
    `/api/conversations/${encodeURIComponent(convId)}/file?path=${encodeURIComponent(relPath)}&raw=1`,
  uploadFile: (convId: string, file: File) => {
    const fd = new FormData();
    fd.append('file', file);
    return request<Attachment>(`/api/conversations/${encodeURIComponent(convId)}/upload`, {
      method: 'POST',
      body: fd,
    });
  },
};

export interface SSEEvent {
  type: string;
  conversation_id?: string;
  bot_id?: string;
  payload?: any;
}

export function subscribeSSE(url: string, onEvent: (evt: SSEEvent) => void): () => void {
  const es = new EventSource(url);
  const eventTypes = [
    'ready',
    'bot.status',
    'bots.changed',
    'agents.changed',
    'channels.changed',
    'conversation.updated',
    'conversation.cleared',
    'message.created',
    'message.delta',
    'thinking.delta',
    'message.updated',
    'tool.upsert',
    'run.status',
    'run.steered',
    'agent.run.started',
    'agent.run.delta',
    'agent.run.tool',
    'agent.run.permission',
    'agent.run.permission_resolved',
    'agent.run.completed',
  ];
  for (const t of eventTypes) {
    es.addEventListener(t, (raw) => {
      try {
        const parsed = JSON.parse((raw as MessageEvent).data);
        if (parsed && typeof parsed === 'object' && 'type' in parsed) {
          onEvent(parsed as SSEEvent);
        } else {
          onEvent({ type: t, payload: parsed });
        }
      } catch {
        // Ignore malformed frames
      }
    });
  }
  return () => {
    es.close();
  };
}
