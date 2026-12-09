package store_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/unrealm-ai/kikobot/backend/internal/store"
)

func openTestStore(t *testing.T) *store.Store {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"), dir)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestSeedDefaultsAndBotCRUD(t *testing.T) {
	st := openTestStore(t)

	// Default bot Kiko and starter skills are seeded automatically.
	bots, err := st.ListBots()
	if err != nil {
		t.Fatalf("list bots: %v", err)
	}
	if len(bots) != 1 || bots[0].ID != store.DefaultKikoBotID || bots[0].Name != "Kiko" || !bots[0].IsDefault {
		t.Fatalf("expected seeded default Kiko bot, got %+v", bots)
	}
	if bots[0].PrimaryConv == "" {
		t.Fatalf("expected default Kiko bot to have a primary conversation")
	}

	skills, err := st.ListSkills()
	if err != nil {
		t.Fatalf("list skills: %v", err)
	}
	if len(skills) < 3 {
		t.Fatalf("expected >= 3 seeded builtin skills, got %d", len(skills))
	}

	// Default bot Kiko cannot be deleted.
	if err := st.DeleteBot(store.DefaultKikoBotID); !errors.Is(err, store.ErrForbidden) {
		t.Fatalf("expected ErrForbidden deleting Kiko, got %v", err)
	}

	// Create custom bot.
	coder, err := st.CreateBot(store.BotInput{
		Name:         "代码工程师",
		Role:         "全栈研发",
		Avatar:       "cn-v2-02",
		SystemPrompt: "帮我写干净的代码",
		Tools:        []string{"read", "bash", "write"},
	})
	if err != nil {
		t.Fatalf("create bot: %v", err)
	}
	if _, err := os.Stat(coder.WorkDir); err != nil {
		t.Fatalf("expected bot work_dir created: %v", err)
	}

	// Update bumps config_version.
	updated, err := st.UpdateBot(coder.ID, store.BotInput{
		Name:          "高级代码工程师",
		Role:          "架构与实现",
		Avatar:        "cn-v2-02",
		SystemPrompt:  "更严谨",
		ThinkingLevel: "medium",
		WorkDir:       coder.WorkDir,
		Tools:         []string{"read", "bash"},
	})
	if err != nil {
		t.Fatalf("update bot: %v", err)
	}
	if updated.ConfigVersion <= coder.ConfigVersion {
		t.Fatalf("expected config_version bump: %d -> %d", coder.ConfigVersion, updated.ConfigVersion)
	}

	// Create additional topic for Kiko.
	topic2, err := st.CreateDirectTopic(store.DefaultKikoBotID, "代码重构话题")
	if err != nil {
		t.Fatalf("create topic: %v", err)
	}
	topics, err := st.ListBotTopics(store.DefaultKikoBotID)
	if err != nil || len(topics) != 2 {
		t.Fatalf("expected 2 topics for Kiko, got %d (err=%v)", len(topics), err)
	}
	if topic2.Kind != "direct" || topic2.BotID != store.DefaultKikoBotID {
		t.Fatalf("unexpected topic metadata: %+v", topic2)
	}

	// Create multi-bot group chat.
	grp, err := st.CreateGroupConversation(store.GroupInput{
		Title:        "研发协同群",
		Description:  "Kiko 与代码工程师一起干活",
		MemberBotIDs: []string{store.DefaultKikoBotID, coder.ID},
		MaxRelayHops: 4,
	})
	if err != nil {
		t.Fatalf("create group: %v", err)
	}
	if grp.Kind != "group" || len(grp.Members) != 2 || grp.MaxRelayHops != 4 {
		t.Fatalf("unexpected group: %+v", grp)
	}

	// Messages and tool calls persistence.
	msg := store.Message{
		ConversationID: grp.ID,
		Role:           "assistant",
		SenderBotID:    store.DefaultKikoBotID,
		SenderName:     "Kiko",
		Content:        "已完成检查",
		Status:         "completed",
	}
	if err := st.CreateMessage(&msg); err != nil {
		t.Fatalf("create message: %v", err)
	}
	if err := st.UpsertToolCall(store.ToolCall{
		ID:             store.NewID("tc"),
		MessageID:      msg.ID,
		ConversationID: grp.ID,
		BotID:          store.DefaultKikoBotID,
		ToolCallID:     "call_1",
		ToolName:       "ls",
		SourceKind:     "builtin",
		SourceName:     "pi",
		Args:           map[string]any{"path": "."},
		ResultText:     "WELCOME.md",
		Status:         "completed",
		StartedAt:      store.NowRFC3339(),
		FinishedAt:     store.NowRFC3339(),
	}); err != nil {
		t.Fatalf("upsert tool call: %v", err)
	}
	listed, err := st.ListMessages(grp.ID, 50)
	if err != nil || len(listed) != 1 || len(listed[0].ToolCalls) != 1 {
		t.Fatalf("expected 1 message with 1 tool call, got %+v (err=%v)", listed, err)
	}

	// Delete custom bot succeeds.
	if err := st.DeleteBot(coder.ID); err != nil {
		t.Fatalf("delete custom bot: %v", err)
	}
}

func TestModelSecretPreservationAndMCPCRUD(t *testing.T) {
	st := openTestStore(t)

	m, err := st.CreateModel(store.ModelInput{
		Name:     "Test OpenAI",
		Protocol: "chat_completions",
		BaseURL:  "http://127.0.0.1:9999/v1",
		ModelID:  "gpt-test",
		APIKey:   "sk-secret-1234567890",
	})
	if err != nil {
		t.Fatalf("create model: %v", err)
	}
	if !m.IsDefault || !m.HasAPIKey {
		t.Fatalf("expected first model to be default with key: %+v", m)
	}

	// Updating with blank APIKey preserves secret.
	m2, err := st.UpdateModel(m.ID, store.ModelInput{
		Name:     "Test OpenAI Renamed",
		Protocol: "chat_completions",
		BaseURL:  "http://127.0.0.1:9999/v1",
		ModelID:  "gpt-test",
		APIKey:   "",
		IsDefault: true,
	})
	if err != nil {
		t.Fatalf("update model: %v", err)
	}
	if m2.APIKey != "sk-secret-1234567890" {
		t.Fatalf("expected api key preserved, got %q", m2.APIKey)
	}

	// MCP Server CRUD.
	mcp, err := st.CreateMCPServer(store.MCPServerInput{
		Name:        "local_fs",
		DisplayName: "Filesystem",
		Transport:   "stdio",
		Command:     "npx",
		Args:        []string{"-y", "@modelcontextprotocol/server-filesystem", "."},
		Exposure:    "direct",
	})
	if err != nil {
		t.Fatalf("create mcp: %v", err)
	}
	if mcp.Name != "local_fs" || !mcp.Enabled {
		t.Fatalf("unexpected mcp: %+v", mcp)
	}
}

func TestWorkerAgentsAndRunsCRUD(t *testing.T) {
	st := openTestStore(t)

	ag, err := st.CreateWorkerAgent(store.WorkerAgentInput{
		Preset:         "codex",
		Name:           "Codex",
		Description:    "代码生成与重构专家",
		Capabilities:   []string{"coding", "refactor", "testing"},
		Command:        "npx",
		Args:           []string{"-y", "@agentclientprotocol/codex-acp"},
		Env:            map[string]string{"OPENAI_API_KEY": "sk-test-1234567890", "REGION": "cn"},
		PermissionMode: "auto_workspace",
		TimeoutSec:     300,
	})
	if err != nil {
		t.Fatalf("create worker agent: %v", err)
	}
	if ag.EnvPreviews["REGION"] != "cn" || ag.EnvPreviews["OPENAI_API_KEY"] == "sk-test-1234567890" {
		t.Fatalf("expected sensitive env masked and plain env visible: %+v", ag.EnvPreviews)
	}

	// Updating with masked/empty secret preserves stored secret.
	ag2, err := st.UpdateWorkerAgent(ag.ID, store.WorkerAgentInput{
		Name:    "Codex Pro",
		Command: "codex-acp",
		Env:     map[string]string{"OPENAI_API_KEY": ""},
	})
	if err != nil {
		t.Fatalf("update worker agent: %v", err)
	}
	if ag2.Env["OPENAI_API_KEY"] != "sk-test-1234567890" {
		t.Fatalf("expected secret env preserved, got %q", ag2.Env["OPENAI_API_KEY"])
	}

	// Default Kiko bot (dispatch_mode=auto, agent_scope=all) resolves enabled agents.
	kiko, err := st.GetBot(store.DefaultKikoBotID)
	if err != nil {
		t.Fatalf("get kiko: %v", err)
	}
	avail, err := st.GetWorkerAgentsForBot(kiko)
	if err != nil || len(avail) != 1 || avail[0].ID != ag.ID {
		t.Fatalf("expected kiko to see 1 enabled worker agent, got %+v (err=%v)", avail, err)
	}

	// AgentRun persistence.
	run := store.AgentRun{
		ConversationID: kiko.PrimaryConv,
		BotID:          kiko.ID,
		AgentID:        ag.ID,
		AgentName:      ag2.Name,
		AgentPreset:    ag2.Preset,
		Cwd:            kiko.WorkDir,
		TaskPrompt:     "Write unit tests",
		Status:         "running",
	}
	if err := st.CreateAgentRun(&run); err != nil {
		t.Fatalf("create agent run: %v", err)
	}
	run.Status = "completed"
	run.OutputText = "All tests added"
	if err := st.UpdateAgentRun(run); err != nil {
		t.Fatalf("update agent run: %v", err)
	}
	runs, err := st.ListAgentRunsByConversation(kiko.PrimaryConv, 20)
	if err != nil || len(runs) != 1 || runs[0].OutputText != "All tests added" {
		t.Fatalf("expected 1 completed run, got %+v (err=%v)", runs, err)
	}

	if err := st.DeleteWorkerAgent(ag.ID); err != nil {
		t.Fatalf("delete worker agent: %v", err)
	}
}

func TestIMChannelsCRUDAndChatBinding(t *testing.T) {
	st := openTestStore(t)

	ch, err := st.CreateIMChannel(store.IMChannelInput{
		Platform:    "feishu",
		Name:        "飞书研发助手",
		BotID:       store.DefaultKikoBotID,
		TriggerMode: "mention_in_group",
		Config:      map[string]string{"app_id": "cli_a1b2c3"},
		Secrets:     map[string]string{"app_secret": "sec-very-secret-1234"},
	})
	if err != nil {
		t.Fatalf("create im channel: %v", err)
	}
	if !ch.Enabled || !ch.HasSecrets || ch.SecretPreviews["app_secret"] == "sec-very-secret-1234" {
		t.Fatalf("expected masked secret preview, got %+v", ch)
	}

	// Updating with empty secret preserves original secret.
	ch2, err := st.UpdateIMChannel(ch.ID, store.IMChannelInput{
		Name:    "飞书研发助手 v2",
		Secrets: map[string]string{"app_secret": ""},
	})
	if err != nil {
		t.Fatalf("update im channel: %v", err)
	}
	if ch2.Secrets["app_secret"] != "sec-very-secret-1234" {
		t.Fatalf("expected app_secret preserved, got %q", ch2.Secrets["app_secret"])
	}

	// External chat maps deterministically to a Bot direct topic.
	conv1, err := st.GetOrCreateIMChatConversation(ch.ID, store.DefaultKikoBotID, "oc_chat_1", "group", "[飞书群] 项目群")
	if err != nil {
		t.Fatalf("get/create chat binding: %v", err)
	}
	conv2, err := st.GetOrCreateIMChatConversation(ch.ID, store.DefaultKikoBotID, "oc_chat_1", "group", "[飞书群] 项目群")
	if err != nil || conv1.ID != conv2.ID {
		t.Fatalf("expected same conv reused: %s vs %s (err=%v)", conv1.ID, conv2.ID, err)
	}

	if err := st.DeleteIMChannel(ch.ID); err != nil {
		t.Fatalf("delete im channel: %v", err)
	}
}
