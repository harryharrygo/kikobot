package acp

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// PresetMeta describes a curated local Worker Agent connected via ACP.
type PresetMeta struct {
	Preset              string   `json:"preset"`
	Name                string   `json:"name"`
	Tagline             string   `json:"tagline"`
	Description         string   `json:"description"`
	DefaultCommand      string   `json:"default_command"`
	DefaultArgs         []string `json:"default_args"`
	DefaultCapabilities []string `json:"default_capabilities"`
	SetupGuide          string   `json:"setup_guide"`
	InstallHint         string   `json:"install_hint,omitempty"`
}

// DetectionResult reports whether a preset's local CLI / adapter / desktop app is detected.
type DetectionResult struct {
	Preset             string   `json:"preset"`
	CLIFound           bool     `json:"cli_found"`
	CLIPath            string   `json:"cli_path,omitempty"`
	AdapterFound       bool     `json:"adapter_found"`
	AdapterPath        string   `json:"adapter_path,omitempty"`
	AppFound           bool     `json:"app_found"`
	AppPath            string   `json:"app_path,omitempty"`
	CanQuickConnect    bool     `json:"can_quick_connect"`
	RecommendedCommand string   `json:"recommended_command"`
	RecommendedArgs    []string `json:"recommended_args"`
	StatusNote         string   `json:"status_note"`
}

// Presets returns all curated ACP Worker Agent templates.
func Presets() []PresetMeta {
	return []PresetMeta{
		{
			Preset:              "codex",
			Name:                "Codex",
			Tagline:             "OpenAI 编程与工程执行专家",
			Description:         "通过官方 @agentclientprotocol/codex-acp 适配器以 ACP 协议接入本机 Codex，自动复用本机 ~/.codex 登录态。",
			DefaultCommand:      "npx",
			DefaultArgs:         []string{"-y", "@agentclientprotocol/codex-acp"},
			DefaultCapabilities: []string{"代码生成", "大范围重构", "脚本开发", "测试与排错"},
			SetupGuide:          "复用本机 Codex 登录态（codex login 或 OPENAI_API_KEY）。KikoBot 会使用内置 Node 运行时自动拉起 @agentclientprotocol/codex-acp，也支持直接指定本地 codex-acp 二进制。",
			InstallHint:         "npm i -g @openai/codex && codex login",
		},
		{
			Preset:              "claude-code",
			Name:                "Claude Code",
			Tagline:             "Anthropic 深度架构与代码库专家",
			Description:         "通过官方 @agentclientprotocol/claude-agent-acp 适配器以 ACP 协议接入本机 Claude Code，自动复用本机 claude 登录态。",
			DefaultCommand:      "npx",
			DefaultArgs:         []string{"-y", "@agentclientprotocol/claude-agent-acp"},
			DefaultCapabilities: []string{"架构设计", "深度代码理解", "多文件改造", "Code Review"},
			SetupGuide:          "复用本机 Claude Code 登录态或 ANTHROPIC_API_KEY。首次使用 npx 启动适配器可能需要数秒下载缓存，之后即可秒级启动。",
			InstallHint:         "npm i -g @anthropic-ai/claude-code && claude",
		},
		{
			Preset:              "agy",
			Name:                "AGY (Antigravity)",
			Tagline:             "Google Antigravity 全栈自主 Agent",
			Description:         "通过 Antigravity CLI 原生内置的 `agy acp` 子命令接入，支持复杂工程规划与多步骤自主协作。",
			DefaultCommand:      "agy",
			DefaultArgs:         []string{"acp"},
			DefaultCapabilities: []string{"全栈研发", "长链路规划", "跨工具协作", "综合任务"},
			SetupGuide:          "使用 Antigravity CLI 原生 ACP 模式（`agy acp`）。若尚未安装 agy CLI，可通过官方安装脚本安装至 ~/.local/bin/agy，并运行 `agy acp --login` 完成授权。",
			InstallHint:         "curl -fsSL https://antigravity.google/cli/install.sh | bash",
		},
		{
			Preset:              "workbuddy",
			Name:                "WorkBuddy",
			Tagline:             "腾讯 WorkBuddy / CodeBuddy 工作助手",
			Description:         "通过 WorkBuddy / CodeBuddy 官方原生 `--acp` 模式接入，擅长中文语境研发协作与本地办公任务。",
			DefaultCommand:      "codebuddy",
			DefaultArgs:         []string{"--acp"},
			DefaultCapabilities: []string{"中文办公协作", "文档处理", "工程开发", "国内环境"},
			SetupGuide:          "WorkBuddy 的 ACP 服务由官方 CLI `codebuddy --acp` 提供（npm 包 @tencent-ai/codebuddy-code）。若你使用内部自定义启动命令或环境变量（如 CODEBUDDY_API_KEY），可在下方直接覆盖。",
			InstallHint:         "npm i -g @tencent-ai/codebuddy-code",
		},
		{
			Preset:              "custom",
			Name:                "自定义 ACP Agent",
			Tagline:             "任意兼容 Agent Client Protocol 的本地工具",
			Description:         "接入 Gemini CLI、Goose、OpenCode 或团队自研的任意 stdio JSON-RPC ACP 兼容 Agent。",
			DefaultCommand:      "",
			DefaultArgs:         []string{},
			DefaultCapabilities: []string{"自定义能力"},
			SetupGuide:          "填写任意支持 ACP（stdio NDJSON JSON-RPC 2.0）的命令与参数，点击「连通测试」即可验证 initialize 握手。",
		},
	}
}

func FindPreset(preset string) (PresetMeta, bool) {
	p := strings.ToLower(strings.TrimSpace(preset))
	for _, item := range Presets() {
		if item.Preset == p {
			return item, true
		}
	}
	return PresetMeta{}, false
}

// DetectLocal scans KikoBot's managed ACP runtime dir, PATH, and macOS/Linux install locations for each preset.
func DetectLocal(dataDir, nodeBin string) []DetectionResult {
	home, _ := os.UserHomeDir()
	extraDirs := []string{}
	if dataDir != "" {
		extraDirs = append(extraDirs, filepath.Join(dataDir, "runtime", "acp", "node_modules", ".bin"))
	}
	if nodeBin != "" {
		extraDirs = append(extraDirs, filepath.Dir(nodeBin))
	}
	extraDirs = append(extraDirs,
		filepath.Join(home, ".local", "bin"),
		"/usr/local/bin",
		"/opt/homebrew/bin",
	)

	findBin := func(names ...string) string {
		for _, name := range names {
			for _, dir := range extraDirs {
				cand := filepath.Join(dir, name)
				if info, err := os.Stat(cand); err == nil && !info.IsDir() {
					return cand
				}
			}
			if p, err := exec.LookPath(name); err == nil && p != "" {
				return p
			}
		}
		return ""
	}
	findFirstPath := func(paths ...string) string {
		for _, p := range paths {
			if p == "" {
				continue
			}
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
		return ""
	}

	npxPath := findBin("npx")
	results := make([]DetectionResult, 0, 4)

	// 1. Codex
	codexCLI := findBin("codex")
	codexACP := findBin("codex-acp")
	codexRes := DetectionResult{
		Preset:             "codex",
		CLIFound:           codexCLI != "",
		CLIPath:            codexCLI,
		AdapterFound:       codexACP != "",
		AdapterPath:        codexACP,
		RecommendedCommand: "npx",
		RecommendedArgs:    []string{"-y", "@agentclientprotocol/codex-acp"},
	}
	if codexACP != "" {
		codexRes.RecommendedCommand = codexACP
		codexRes.RecommendedArgs = []string{}
		codexRes.CanQuickConnect = true
		codexRes.StatusNote = "已检测到本地 codex-acp，可直接一键接入"
	} else if codexCLI != "" && npxPath != "" {
		codexRes.CanQuickConnect = true
		codexRes.StatusNote = "已检测到本机 codex CLI，可通过 npx 自动拉起官方 codex-acp 适配器"
	} else if npxPath != "" {
		codexRes.CanQuickConnect = true
		codexRes.StatusNote = "可通过 npx 拉起官方 codex-acp（请确认已登录 Codex 或配置 OPENAI_API_KEY）"
	} else {
		codexRes.StatusNote = "未检测到 codex 或 npx，请先安装 Codex CLI"
	}
	results = append(results, codexRes)

	// 2. Claude Code
	claudeCLI := findBin("claude")
	claudeACP := findBin("claude-agent-acp", "claude-code-acp")
	claudeApp := findFirstPath("/Applications/Claude.app")
	claudeRes := DetectionResult{
		Preset:             "claude-code",
		CLIFound:           claudeCLI != "",
		CLIPath:            claudeCLI,
		AdapterFound:       claudeACP != "",
		AdapterPath:        claudeACP,
		AppFound:           claudeApp != "",
		AppPath:            claudeApp,
		RecommendedCommand: "npx",
		RecommendedArgs:    []string{"-y", "@agentclientprotocol/claude-agent-acp"},
	}
	if claudeACP != "" {
		claudeRes.RecommendedCommand = claudeACP
		claudeRes.RecommendedArgs = []string{}
		claudeRes.CanQuickConnect = true
		claudeRes.StatusNote = "已检测到本地 claude-agent-acp，可直接一键接入"
	} else if claudeCLI != "" && npxPath != "" {
		claudeRes.CanQuickConnect = true
		claudeRes.StatusNote = "已检测到本机 Claude Code CLI，可通过 npx 自动拉起官方 claude-agent-acp"
	} else if npxPath != "" {
		claudeRes.CanQuickConnect = true
		claudeRes.StatusNote = "可通过 npx 拉起官方 claude-agent-acp（需本机 Claude Code 登录或 ANTHROPIC_API_KEY）"
	} else {
		claudeRes.StatusNote = "未检测到 claude CLI，请先安装 Claude Code"
	}
	results = append(results, claudeRes)

	// 3. AGY (Antigravity)
	agyBin := findBin("agy")
	if agyBin == "" {
		// Check ~/.antigravity/antigravity/bin/agy only if target exists (not broken symlink).
		cand := filepath.Join(home, ".antigravity", "antigravity", "bin", "agy")
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			agyBin = cand
		}
	}
	agyApp := findFirstPath("/Applications/Antigravity.app", "/Applications/Antigravity IDE.app")
	agyRes := DetectionResult{
		Preset:             "agy",
		CLIFound:           agyBin != "",
		CLIPath:            agyBin,
		AdapterFound:       agyBin != "",
		AdapterPath:        agyBin,
		AppFound:           agyApp != "",
		AppPath:            agyApp,
		RecommendedCommand: "agy",
		RecommendedArgs:    []string{"acp"},
	}
	if agyBin != "" {
		agyRes.RecommendedCommand = agyBin
		agyRes.CanQuickConnect = true
		agyRes.StatusNote = "已检测到本机 agy CLI，原生支持 `agy acp` 一键接入"
	} else if agyApp != "" {
		agyRes.StatusNote = "已检测到 Antigravity 桌面应用，但未找到命令行 agy；请运行安装脚本将 agy 安装到 ~/.local/bin/agy 或手动指定路径"
	} else {
		agyRes.StatusNote = "未检测到 agy CLI，安装后即可使用 `agy acp` 接入"
	}
	results = append(results, agyRes)

	// 4. WorkBuddy (CodeBuddy CLI)
	wbCLI := findBin("codebuddy", "workbuddy")
	wbApp := findFirstPath("/Applications/WorkBuddy.app")
	wbRes := DetectionResult{
		Preset:             "workbuddy",
		CLIFound:           wbCLI != "",
		CLIPath:            wbCLI,
		AdapterFound:       wbCLI != "",
		AdapterPath:        wbCLI,
		AppFound:           wbApp != "",
		AppPath:            wbApp,
		RecommendedCommand: "codebuddy",
		RecommendedArgs:    []string{"--acp"},
	}
	if wbCLI != "" {
		wbRes.RecommendedCommand = wbCLI
		wbRes.CanQuickConnect = true
		wbRes.StatusNote = "已检测到本机 codebuddy CLI，原生支持 `--acp` 模式接入"
	} else if wbApp != "" {
		wbRes.StatusNote = "已检测到桌面版 WorkBuddy.app，未检测到 `codebuddy` CLI；请运行 `npm i -g @tencent-ai/codebuddy-code` 或手动填写自定义 ACP 命令"
	} else {
		wbRes.StatusNote = "未检测到 codebuddy CLI，安装 `@tencent-ai/codebuddy-code` 后即可通过 `codebuddy --acp` 接入"
	}
	results = append(results, wbRes)

	return results
}
