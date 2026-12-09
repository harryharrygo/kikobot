package acp

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/unrealm-ai/kikobot/backend/internal/pi"
	"github.com/unrealm-ai/kikobot/backend/internal/store"
)

// ToPiMCPConfig builds the built-in Streamable HTTP MCP server entry that grants a Bot
// native Pi tools to discover and delegate work to its authorized ACP Worker Agents.
func (m *Manager) ToPiMCPConfig(bot store.Bot, convID string) pi.MCPServerConfig {
	m.mu.Lock()
	addr := m.listenAddr
	m.mu.Unlock()
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	base := strings.TrimRight(addr, "/")
	if !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
		base = "http://" + base
	}
	return pi.MCPServerConfig{
		Name:        "kikobot_agents",
		Description: "KikoBot 干活的 Agent（ACP）智能调度中心：将代码开发、重构、审阅或办公任务委派给本地 Codex / Claude Code / AGY / WorkBuddy 等专业 Agent 执行",
		Transport:   "http",
		URL:         fmt.Sprintf("%s/mcp/agents/%s", base, bot.ID),
		Headers: map[string]string{
			"X-KikoBot-Internal-Token":  m.internalToken,
			"X-KikoBot-Conversation-Id": convID,
		},
		Exposure:   "direct",
		TimeoutSec: 660,
	}
}

// ServeMCP handles Streamable HTTP MCP requests from Pi subprocesses at /mcp/agents/{bot_id}.
func (m *Manager) ServeMCP(w http.ResponseWriter, r *http.Request) {
	token := r.Header.Get("X-KikoBot-Internal-Token")
	if subtle.ConstantTimeCompare([]byte(token), []byte(m.internalToken)) != 1 {
		http.Error(w, "unauthorized internal mcp caller", http.StatusUnauthorized)
		return
	}
	botID := strings.TrimSpace(r.PathValue("bot_id"))
	if botID == "" {
		http.Error(w, "missing bot id", http.StatusBadRequest)
		return
	}
	bot, err := m.store.GetBot(botID)
	if err != nil {
		http.Error(w, "bot not found", http.StatusNotFound)
		return
	}
	convID := strings.TrimSpace(r.Header.Get("X-KikoBot-Conversation-Id"))

	mcpSrv := m.buildBotAgentMCPServer(bot, convID)
	handler := sdk.NewStreamableHTTPHandler(func(_ *http.Request) *sdk.Server {
		return mcpSrv
	}, &sdk.StreamableHTTPOptions{
		Stateless:    true,
		JSONResponse: true,
	})
	handler.ServeHTTP(w, r)
}

func (m *Manager) buildBotAgentMCPServer(bot store.Bot, convID string) *sdk.Server {
	srv := sdk.NewServer(&sdk.Implementation{
		Name:    "kikobot-agents",
		Version: "2.0.0",
	}, nil)

	// Tool 1: list_worker_agents
	type listInput struct{}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "list_worker_agents",
		Description: "列出当前 Bot 可调度的本地「干活的 Agent」（通过 ACP 接入的 Codex、Claude Code、AGY、WorkBuddy 等），含各 Agent 的 ID、名称、擅长能力标签与状态。",
	}, func(_ context.Context, _ *sdk.CallToolRequest, _ listInput) (*sdk.CallToolResult, any, error) {
		freshBot, err := m.store.GetBot(bot.ID)
		if err != nil {
			freshBot = bot
		}
		agents, err := m.store.GetWorkerAgentsForBot(freshBot)
		if err != nil {
			return errToolResult(err.Error()), nil, nil
		}
		items := make([]map[string]any, 0, len(agents))
		for _, a := range agents {
			items = append(items, map[string]any{
				"agent_id":     a.ID,
				"preset":       a.Preset,
				"name":         a.Name,
				"description":  a.Description,
				"capabilities": a.Capabilities,
				"status":       a.Status,
				"is_preferred": a.ID == freshBot.PreferredAgentID,
			})
		}
		return jsonToolResult(map[string]any{
			"dispatch_mode":      freshBot.DispatchMode,
			"preferred_agent_id": freshBot.PreferredAgentID,
			"routing_hints":      freshBot.RoutingHints,
			"agents":             items,
		}), nil, nil
	})

	// Tool 2: dispatch_to_agent
	type dispatchInput struct {
		AgentID      string `json:"agent_id" jsonschema:"目标干活的 Agent 的 agent_id 或 preset（如 codex / claude-code / agy / workbuddy）"`
		Task         string `json:"task" jsonschema:"清晰、完整、可直接执行的任务指令，包含目标、约束、涉及路径与验收标准"`
		Cwd          string `json:"cwd,omitempty" jsonschema:"可选：任务工作目录绝对路径，默认继承当前会话工作目录"`
		ReuseSession *bool  `json:"reuse_session,omitempty" jsonschema:"可选：是否复用当前话题中该 Agent 的已有会话上下文（默认 true）"`
		TimeoutSec   int    `json:"timeout_sec,omitempty" jsonschema:"可选：单次任务超时秒数"`
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "dispatch_to_agent",
		Description: "将具体执行任务委派给一位指定的本地干活的 Agent（ACP）执行，并等待其完成后返回执行结果与状态。适合代码开发、多文件重构、深度代码审阅、脚本测试或专项办公任务。",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in dispatchInput) (*sdk.CallToolResult, any, error) {
		target, err := m.resolveAuthorizedAgent(bot.ID, in.AgentID)
		if err != nil {
			return errToolResult(err.Error()), nil, nil
		}
		reuse := true
		if in.ReuseSession != nil {
			reuse = *in.ReuseSession
		}
		res, dispErr := m.Dispatch(ctx, DispatchRequest{
			ConversationID: convID,
			BotID:          bot.ID,
			AgentID:        target.ID,
			Task:           in.Task,
			WorkDir:        in.Cwd,
			ReuseSession:   reuse,
			TimeoutSec:     in.TimeoutSec,
		})
		if dispErr != nil && res.RunID == "" {
			return errToolResult(dispErr.Error()), nil, nil
		}
		return jsonToolResult(res), nil, nil
	})

	// Tool 3: dispatch_parallel_agents
	type parallelTask struct {
		AgentID      string `json:"agent_id" jsonschema:"目标 Agent 的 agent_id 或 preset"`
		Task         string `json:"task" jsonschema:"分配给该 Agent 的独立子任务指令"`
		Cwd          string `json:"cwd,omitempty" jsonschema:"可选：工作目录绝对路径"`
		ReuseSession *bool  `json:"reuse_session,omitempty" jsonschema:"可选：是否复用已有会话（默认 false 避免并行冲突）"`
	}
	type parallelInput struct {
		Tasks []parallelTask `json:"tasks" jsonschema:"要并行执行的独立子任务列表（建议 2~4 项，互不修改同一文件）"`
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "dispatch_parallel_agents",
		Description: "将多个互不冲突的独立子任务并行分派给多个干活的 Agent 同时执行，并汇总返回全部结果（适合多方案对比、架构审阅与单测并行等场景）。",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in parallelInput) (*sdk.CallToolResult, any, error) {
		if len(in.Tasks) == 0 {
			return errToolResult("tasks 不能为空"), nil, nil
		}
		reqs := make([]DispatchRequest, 0, len(in.Tasks))
		for _, t := range in.Tasks {
			target, err := m.resolveAuthorizedAgent(bot.ID, t.AgentID)
			if err != nil {
				return errToolResult(err.Error()), nil, nil
			}
			reuse := false
			if t.ReuseSession != nil {
				reuse = *t.ReuseSession
			}
			reqs = append(reqs, DispatchRequest{
				ConversationID: convID,
				BotID:          bot.ID,
				AgentID:        target.ID,
				Task:           t.Task,
				WorkDir:        t.Cwd,
				ReuseSession:   reuse,
			})
		}
		results := m.DispatchParallel(ctx, reqs)
		return jsonToolResult(map[string]any{"results": results}), nil, nil
	})

	// Tool 4: cancel_agent_task
	type cancelInput struct {
		RunID string `json:"run_id" jsonschema:"要取消的 Agent 任务 run_id"`
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "cancel_agent_task",
		Description: "取消一个正在执行中的干活的 Agent 任务。",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in cancelInput) (*sdk.CallToolResult, any, error) {
		ok := m.CancelRun(strings.TrimSpace(in.RunID))
		return jsonToolResult(map[string]any{"cancelled": ok, "run_id": in.RunID}), nil, nil
	})

	return srv
}

func (m *Manager) resolveAuthorizedAgent(botID, selector string) (store.WorkerAgent, error) {
	bot, err := m.store.GetBot(botID)
	if err != nil {
		return store.WorkerAgent{}, err
	}
	agents, err := m.store.GetWorkerAgentsForBot(bot)
	if err != nil {
		return store.WorkerAgent{}, err
	}
	if len(agents) == 0 {
		return store.WorkerAgent{}, fmt.Errorf("当前 Bot 没有可用的干活的 Agent，请先在「配置中心 → 干活的 Agent」启用并授权")
	}
	q := strings.ToLower(strings.TrimSpace(selector))
	for _, a := range agents {
		if strings.ToLower(a.ID) == q {
			return a, nil
		}
	}
	for _, a := range agents {
		if strings.ToLower(a.Preset) == q || strings.ToLower(a.Name) == q {
			return a, nil
		}
	}
	names := make([]string, 0, len(agents))
	for _, a := range agents {
		names = append(names, fmt.Sprintf("%s (%s)", a.Name, a.ID))
	}
	return store.WorkerAgent{}, fmt.Errorf("未找到已授权的 Agent %q，可用列表：%s", selector, strings.Join(names, "、"))
}

func jsonToolResult(v any) *sdk.CallToolResult {
	raw, _ := json.MarshalIndent(v, "", "  ")
	return &sdk.CallToolResult{
		Content: []sdk.Content{&sdk.TextContent{Text: string(raw)}},
	}
}

func errToolResult(msg string) *sdk.CallToolResult {
	return &sdk.CallToolResult{
		IsError: true,
		Content: []sdk.Content{&sdk.TextContent{Text: msg}},
	}
}
