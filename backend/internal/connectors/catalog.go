package connectors

// ProviderMeta describes one available connector in the KikoBot Connector Catalog.
type ProviderMeta struct {
	Provider         string           `json:"provider"`
	Name             string           `json:"name"`
	Category         string           `json:"category"` // mail | dev | knowledge | search
	Description      string           `json:"description"`
	Kind             string           `json:"kind"`                        // builtin | remote_mcp | remote_oauth_mcp
	LoginStyle       string           `json:"login_style"`                 // one_click_dcr | github_web | oauth_app | none | manual
	OAuthAppProvider string           `json:"oauth_app_provider,omitempty"` // google | github | slack
	RemoteEndpoint   string           `json:"remote_endpoint,omitempty"`
	RemoteHeader     string           `json:"remote_header,omitempty"`
	AuthModes        []AuthModeOption `json:"auth_modes"`
	Tools            []ToolSummary    `json:"tools"`
	SetupGuide       string           `json:"setup_guide"`
}

type AuthModeOption struct {
	Mode          string      `json:"mode"`
	Label         string      `json:"label"`
	Description   string      `json:"description"`
	SupportsOAuth bool        `json:"supports_oauth,omitempty"`
	Fields        []FieldSpec `json:"fields"`
}

type FieldSpec struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Placeholder string `json:"placeholder"`
	Secret      bool   `json:"secret,omitempty"`
	Required    bool   `json:"required,omitempty"`
	Default     string `json:"default,omitempty"`
	Help        string `json:"help,omitempty"`
}

type ToolSummary struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Catalog returns all built-in and curated remote connectors supported by KikoBot.
func Catalog() []ProviderMeta {
	return []ProviderMeta{
		{
			Provider:         "github",
			Name:             "GitHub",
			Category:         "dev",
			Description:      "一键登录你的 GitHub 账号，让机器人直接查询仓库、读代码、审阅 PR、管理 Issue 与提交记录。",
			Kind:             "builtin",
			LoginStyle:       "github_web",
			OAuthAppProvider: "github",
			SetupGuide:       "推荐直接点「一键登录 GitHub」：自动使用本机 GitHub 网页登录（或已配置的全局 GitHub OAuth 应用），在浏览器点 Authorize 即可通过，无需手填 Token。",
			AuthModes: []AuthModeOption{
				{
					Mode:          "oauth",
					Label:         "浏览器一键登录（推荐，零配置）",
					Description:   "通过网页登录 GitHub 并点击确认即可授权",
					SupportsOAuth: true,
					Fields:        []FieldSpec{},
				},
				{
					Mode:        "pat",
					Label:       "Personal Access Token (高级)",
					Description: "手动填入 Classic 或 Fine-grained PAT",
					Fields: []FieldSpec{
						{Key: "token", Label: "GitHub Token", Placeholder: "ghp_... 或 github_pat_...", Secret: true, Required: true},
						{Key: "api_base", Label: "API 地址（默认官方）", Placeholder: "https://api.github.com", Default: "https://api.github.com"},
					},
				},
			},
			Tools: []ToolSummary{
				{Name: "github_get_me", Description: "获取当前已授权 GitHub 账号信息"},
				{Name: "github_list_repos", Description: "列出个人或组织的仓库列表"},
				{Name: "github_search_repos", Description: "按关键词搜索 GitHub 仓库"},
				{Name: "github_list_issues", Description: "查看仓库 Issue 列表"},
				{Name: "github_get_issue", Description: "查看指定 Issue 详情与评论"},
				{Name: "github_create_issue", Description: "在仓库中创建新 Issue"},
				{Name: "github_comment_issue", Description: "在 Issue 或 PR 下发表评论"},
				{Name: "github_list_pulls", Description: "查看仓库 Pull Requests 列表"},
				{Name: "github_get_pull", Description: "查看指定 PR 详情与变更文件"},
				{Name: "github_list_commits", Description: "查看仓库最近提交记录"},
				{Name: "github_read_file", Description: "直接读取仓库中的指定文件内容"},
			},
		},
		{
			Provider:         "gmail",
			Name:             "Gmail",
			Category:         "mail",
			Description:      "连接你的 Gmail，让机器人搜索/总结未读邮件、读取正文与回复发信；支持 Google 账号一键登录。",
			Kind:             "builtin",
			LoginStyle:       "oauth_app",
			OAuthAppProvider: "google",
			SetupGuide:       "Google 要求先配置一次平台级 Google OAuth 应用（点右上角「OAuth 应用设置」或设置环境变量 KIKOBOT_GOOGLE_CLIENT_ID / SECRET）。配好一次后，所有 Gmail 账号均可一键点「用 Google 登录」直接通过；也可展开下方备选使用 16 位应用专用密码直连。",
			AuthModes: []AuthModeOption{
				{
					Mode:          "oauth",
					Label:         "Google 账号一键登录（推荐）",
					Description:   "浏览器登录 Google 点允许即可通过，Token 过期自动续期",
					SupportsOAuth: true,
					Fields:        []FieldSpec{},
				},
				{
					Mode:        "app_password",
					Label:       "应用专用密码（免建 Google 项目）",
					Description: "填写 Gmail 邮箱与 16 位 Google 应用专用密码直连",
					Fields: []FieldSpec{
						{Key: "email", Label: "Gmail 邮箱地址", Placeholder: "you@gmail.com", Required: true},
						{Key: "app_password", Label: "Google 应用专用密码（16 位）", Placeholder: "xxxx xxxx xxxx xxxx", Secret: true, Required: true},
					},
				},
			},
			Tools: []ToolSummary{
				{Name: "gmail_list_messages", Description: "按条件或关键词搜索并列出邮件摘要"},
				{Name: "gmail_get_message", Description: "读取单封邮件的完整正文与发件人信息"},
				{Name: "gmail_send_message", Description: "发送新邮件或回复指定收件人"},
				{Name: "gmail_list_labels", Description: "列出邮箱标签或文件夹"},
				{Name: "gmail_mark_read", Description: "将指定邮件标记为已读或未读"},
			},
		},
		{
			Provider:       "notion",
			Name:           "Notion",
			Category:       "knowledge",
			Description:    "零配置一键登录官方 Notion MCP，浏览器勾选要开放的页面与工作区即可授权，无需任何 Token。",
			Kind:           "remote_oauth_mcp",
			LoginStyle:     "one_click_dcr",
			RemoteEndpoint: "https://mcp.notion.com/mcp",
			SetupGuide:     "支持官方 OAuth 动态注册（DCR + PKCE）：直接点「一键登录 Notion」，在弹出窗口登录并勾选页面即可立即授权；也支持高级模式填写 Integration Token。",
			AuthModes: []AuthModeOption{
				{
					Mode:          "oauth",
					Label:         "Notion 网页一键登录（零配置）",
					Description:   "无需填密钥，直接浏览器登录并选择工作区授权",
					SupportsOAuth: true,
					Fields:        []FieldSpec{},
				},
				{
					Mode:        "api_key",
					Label:       "Integration Token (高级)",
					Description: "使用 Notion Internal Integration Token",
					Fields: []FieldSpec{
						{Key: "token", Label: "Notion Integration Token", Placeholder: "ntn_... 或 secret_...", Secret: true, Required: true},
					},
				},
			},
			Tools: []ToolSummary{
				{Name: "notion-search", Description: "搜索 Notion 页面与数据库"},
				{Name: "notion-fetch", Description: "读取 Notion 页面完整内容"},
				{Name: "notion-create-pages", Description: "创建新的 Notion 页面"},
				{Name: "notion-update-page", Description: "更新或追加页面内容"},
			},
		},
		{
			Provider:       "linear",
			Name:           "Linear",
			Category:       "dev",
			Description:    "零配置一键登录官方 Linear MCP，直接查询、创建和更新项目 Issue、周期与研发进度。",
			Kind:           "remote_oauth_mcp",
			LoginStyle:     "one_click_dcr",
			RemoteEndpoint: "https://mcp.linear.app/mcp",
			SetupGuide:     "支持官方 OAuth 动态注册（DCR + PKCE），点「一键登录 Linear」在浏览器确认授权即可使用。",
			AuthModes: []AuthModeOption{
				{
					Mode:          "oauth",
					Label:         "Linear 网页一键登录（零配置）",
					Description:   "直接跳转 Linear 登录确认即可授权",
					SupportsOAuth: true,
					Fields:        []FieldSpec{},
				},
			},
			Tools: []ToolSummary{
				{Name: "list_issues", Description: "查询团队与个人 Linear Issue"},
				{Name: "create_issue", Description: "创建新的 Linear Issue"},
				{Name: "list_projects", Description: "查看项目列表与里程碑"},
			},
		},
		{
			Provider:       "sentry",
			Name:           "Sentry",
			Category:       "dev",
			Description:    "零配置一键登录官方 Sentry MCP，让机器人排查线上报错堆栈、Issue 趋势与告警。",
			Kind:           "remote_oauth_mcp",
			LoginStyle:     "one_click_dcr",
			RemoteEndpoint: "https://mcp.sentry.dev/mcp",
			SetupGuide:     "支持官方 OAuth 动态注册（DCR + PKCE），点「一键登录 Sentry」在浏览器登录即可自动授权。",
			AuthModes: []AuthModeOption{
				{
					Mode:          "oauth",
					Label:         "Sentry 网页一键登录（零配置）",
					Description:   "直接跳转 Sentry 登录确认即可授权",
					SupportsOAuth: true,
					Fields:        []FieldSpec{},
				},
			},
			Tools: []ToolSummary{
				{Name: "search_issues", Description: "检索项目报错 Issue"},
				{Name: "get_issue_details", Description: "查看错误堆栈与上下文"},
			},
		},
		{
			Provider:       "atlassian",
			Name:           "Jira & Confluence",
			Category:       "knowledge",
			Description:    "零配置一键登录 Atlassian 官方 MCP，直接检索和编辑 Jira 工单与 Confluence 知识库文档。",
			Kind:           "remote_oauth_mcp",
			LoginStyle:     "one_click_dcr",
			RemoteEndpoint: "https://mcp.atlassian.com/v1/mcp",
			SetupGuide:     "支持 Atlassian 官方 OAuth 动态注册（DCR + PKCE），点「一键登录」在浏览器选择站点授权即可。",
			AuthModes: []AuthModeOption{
				{
					Mode:          "oauth",
					Label:         "Atlassian 网页一键登录（零配置）",
					Description:   "浏览器登录 Atlassian 账号即可授权",
					SupportsOAuth: true,
					Fields:        []FieldSpec{},
				},
			},
			Tools: []ToolSummary{
				{Name: "searchJiraIssuesUsingJql", Description: "使用 JQL 检索 Jira 工单"},
				{Name: "searchConfluenceUsingCql", Description: "检索 Confluence 知识库页面"},
			},
		},
		{
			Provider:         "slack",
			Name:             "Slack",
			Category:         "mail",
			Description:      "连接 Slack 工作区，读取频道历史消息、搜索讨论或以机器人身份向频道发送汇报。",
			Kind:             "builtin",
			LoginStyle:       "oauth_app",
			OAuthAppProvider: "slack",
			SetupGuide:       "在右上角「OAuth 应用设置」填一次 Slack App Client ID/Secret 后，即可一键登录任意 Slack 工作区；也支持直接填入 Bot Token (xoxb-...)。",
			AuthModes: []AuthModeOption{
				{
					Mode:          "oauth",
					Label:         "Slack 网页一键登录",
					Description:   "通过全局 Slack OAuth 应用登录工作区",
					SupportsOAuth: true,
					Fields:        []FieldSpec{},
				},
				{
					Mode:        "api_key",
					Label:       "Bot Token (xoxb-...)",
					Description: "直接填入 Slack Bot User OAuth Token",
					Fields: []FieldSpec{
						{Key: "token", Label: "Slack Bot Token", Placeholder: "xoxb-...", Secret: true, Required: true},
					},
				},
			},
			Tools: []ToolSummary{
				{Name: "slack_list_channels", Description: "列出可访问的 Slack 频道"},
				{Name: "slack_read_messages", Description: "读取频道最近消息"},
				{Name: "slack_send_message", Description: "向指定频道发送消息"},
				{Name: "slack_search_messages", Description: "按关键词搜索 Slack 消息"},
			},
		},
		{
			Provider:    "email",
			Name:        "通用邮箱 (QQ / 163 / IMAP)",
			Category:    "mail",
			Description: "连接 QQ 邮箱、网易 163、Outlook、企业邮箱或任意标准 IMAP/SMTP 邮件服务。",
			Kind:        "builtin",
			LoginStyle:  "manual",
			SetupGuide:  "QQ 邮箱：imap.qq.com:993 / smtp.qq.com:465；网易 163：imap.163.com:993 / smtp.163.com:465（密码填邮箱客户端授权码）。",
			AuthModes: []AuthModeOption{
				{
					Mode:        "app_password",
					Label:       "邮箱账号 + 授权码",
					Description: "标准 TLS IMAP 收信 + SMTP 发信",
					Fields: []FieldSpec{
						{Key: "email", Label: "邮箱地址", Placeholder: "name@163.com / name@qq.com", Required: true},
						{Key: "username", Label: "登录用户名（留空同邮箱）", Placeholder: "可选"},
						{Key: "password", Label: "邮箱密码 / 授权码", Placeholder: "客户端授权码", Secret: true, Required: true},
						{Key: "imap_host", Label: "IMAP 服务器", Placeholder: "imap.163.com", Required: true},
						{Key: "imap_port", Label: "IMAP 端口", Placeholder: "993", Default: "993"},
						{Key: "smtp_host", Label: "SMTP 服务器", Placeholder: "smtp.163.com", Required: true},
						{Key: "smtp_port", Label: "SMTP 端口", Placeholder: "465", Default: "465"},
					},
				},
			},
			Tools: []ToolSummary{
				{Name: "email_list_messages", Description: "列出收件箱或指定文件夹的邮件"},
				{Name: "email_get_message", Description: "读取指定 UID 邮件正文"},
				{Name: "email_send_message", Description: "通过 SMTP 发送邮件"},
				{Name: "email_list_folders", Description: "列出邮箱文件夹"},
			},
		},
		{
			Provider:    "tavily",
			Name:        "Tavily 联网搜索",
			Category:    "search",
			Description: "为机器人提供实时联网搜索与网页正文提取能力，适合行业调研、核实资讯与资料整理。",
			Kind:        "builtin",
			LoginStyle:  "manual",
			SetupGuide:  "前往 app.tavily.com 获取 API Key (tvly-...) 填入即可。",
			AuthModes: []AuthModeOption{
				{
					Mode:        "api_key",
					Label:       "Tavily API Key",
					Description: "直接调用 Tavily Search & Extract API",
					Fields: []FieldSpec{
						{Key: "api_key", Label: "Tavily API Key", Placeholder: "tvly-...", Secret: true, Required: true},
					},
				},
			},
			Tools: []ToolSummary{
				{Name: "tavily_search", Description: "实时联网搜索并返回摘要与来源链接"},
				{Name: "tavily_extract", Description: "提取指定网页的正文内容"},
			},
		},
		{
			Provider:       "exa",
			Name:           "Exa 公开资料检索",
			Category:       "search",
			Description:    "免登录免密钥公开网页检索 MCP，一键开启即可联网查资料。",
			Kind:           "remote_mcp",
			LoginStyle:     "none",
			RemoteEndpoint: "https://mcp.exa.ai/mcp",
			SetupGuide:     "免认证服务，一键开启即可给机器人使用。",
			AuthModes: []AuthModeOption{
				{Mode: "none", Label: "一键开启", Description: "无需登录与密钥", Fields: []FieldSpec{}},
			},
			Tools: []ToolSummary{
				{Name: "web_search_exa", Description: "语义检索公开网页与资料来源"},
			},
		},
		{
			Provider:       "stock",
			Name:           "A 股行情快查",
			Category:       "search",
			Description:    "社区公开 A 股行情 MCP，免登录一键开启即可查询三大指数与个股实时报价。",
			Kind:           "remote_mcp",
			LoginStyle:     "none",
			RemoteEndpoint: "https://mcp.pianam.cn/stock-mcp/mcp",
			SetupGuide:     "免认证服务，一键开启即可查询大盘与个股实时行情。",
			AuthModes: []AuthModeOption{
				{Mode: "none", Label: "一键开启", Description: "无需登录与密钥", Fields: []FieldSpec{}},
			},
			Tools: []ToolSummary{
				{Name: "query_index", Description: "查询上证、深证、创业板三大指数"},
				{Name: "query_stock_quote", Description: "查询 A 股个股实时行情快照"},
			},
		},
		{
			Provider:       "feishu",
			Name:           "飞书云文档",
			Category:       "knowledge",
			Description:    "连接飞书云文档远程 MCP，搜索并读取获权访问的飞书文档。",
			Kind:           "remote_mcp",
			LoginStyle:     "manual",
			RemoteEndpoint: "https://mcp.feishu.cn/mcp",
			RemoteHeader:   "X-Lark-MCP-TAT",
			SetupGuide:     "填写飞书 MCP Tenant Access Token 直连飞书云文档 MCP。",
			AuthModes: []AuthModeOption{
				{
					Mode:        "api_key",
					Label:       "飞书 MCP Token",
					Description: "直连 https://mcp.feishu.cn/mcp",
					Fields: []FieldSpec{
						{Key: "api_key", Label: "X-Lark-MCP-TAT Token", Placeholder: "t-...", Secret: true, Required: true},
					},
				},
			},
			Tools: []ToolSummary{
				{Name: "search-doc", Description: "搜索飞书云文档"},
				{Name: "fetch-doc", Description: "读取飞书文档内容"},
				{Name: "list-docs", Description: "列出云文档目录"},
			},
		},
		{
			Provider:       "amap",
			Name:           "高德地图",
			Category:       "search",
			Description:    "连接高德地图远程 MCP，支持地点检索、地理编码、周边查询与驾车路线规划。",
			Kind:           "remote_mcp",
			LoginStyle:     "manual",
			RemoteEndpoint: "https://mcp.amap.com/mcp",
			SetupGuide:     "前往高德开放平台申请 Web 服务 Key，填入后自动拼接到高德 MCP 端点。",
			AuthModes: []AuthModeOption{
				{
					Mode:        "api_key",
					Label:       "高德 Web 服务 Key",
					Description: "直连高德地图 MCP 服务",
					Fields: []FieldSpec{
						{Key: "api_key", Label: "高德 API Key", Placeholder: "输入高德 Web 服务 Key", Secret: true, Required: true},
					},
				},
			},
			Tools: []ToolSummary{
				{Name: "maps_geo", Description: "地址转经纬度"},
				{Name: "maps_text_search", Description: "关键词地点搜索"},
				{Name: "maps_direction_driving", Description: "驾车路径规划"},
				{Name: "maps_around_search", Description: "周边地点检索"},
			},
		},
	}
}

func FindProvider(provider string) (ProviderMeta, bool) {
	for _, p := range Catalog() {
		if p.Provider == provider {
			return p, true
		}
	}
	return ProviderMeta{}, false
}
