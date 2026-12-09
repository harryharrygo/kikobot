package channels

import "strings"

type FieldSpec struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Placeholder string `json:"placeholder"`
	Secret      bool   `json:"secret,omitempty"`
	Required    bool   `json:"required,omitempty"`
	Default     string `json:"default,omitempty"`
	Help        string `json:"help,omitempty"`
}

type PlatformMeta struct {
	Platform      string      `json:"platform"`
	Name          string      `json:"name"`
	TransportTag  string      `json:"transport_tag"`
	Description   string      `json:"description"`
	ConsoleURL    string      `json:"console_url"`
	ConsoleLabel  string      `json:"console_label"`
	SetupSteps    []string    `json:"setup_steps"`
	Fields        []FieldSpec `json:"fields"`
}

// Catalog lists all zero-public-IP IM platforms supported natively by KikoBot.
func Catalog() []PlatformMeta {
	return []PlatformMeta{
		{
			Platform:     "feishu",
			Name:         "飞书 (Feishu)",
			TransportTag: "WebSocket 长连接 · 免公网 IP",
			Description:  "通过飞书开放平台官方 WebSocket 长连接模式接收私聊与群聊 @消息，本地直连无需公网域名，由绑定的 Bot 自动回复。",
			ConsoleURL:   "https://open.feishu.cn/app",
			ConsoleLabel: "打开飞书开放平台 ↗",
			SetupSteps: []string{
				"在飞书开放平台创建企业自建应用，并开启「机器人」能力。",
				"在「权限管理」中开通 im:message、im:message:send_as_bot、im:message.p2p_msg:readonly、im:message.group_at_msg:readonly 等基础收发权限。",
				"在「事件与回调 → 事件配置」中选择「使用长连接接收事件」，并添加事件 im.message.receive_v1 后发布应用版本。",
				"复制应用的 App ID 与 App Secret 填入下方即可实时在线。",
			},
			Fields: []FieldSpec{
				{Key: "app_id", Label: "App ID", Placeholder: "cli_xxxxxxxxxxxxxxxx", Required: true},
				{Key: "app_secret", Label: "App Secret", Placeholder: "输入飞书应用 App Secret", Secret: true, Required: true},
			},
		},
		{
			Platform:     "dingtalk",
			Name:         "钉钉 (DingTalk)",
			TransportTag: "Stream 长连接 · 免公网 IP",
			Description:  "通过钉钉官方 Stream 模式直连本地 KikoBot，支持单聊与群聊 @机器人，自动通过会话 Webhook 回复 Markdown 内容。",
			ConsoleURL:   "https://open-dev.dingtalk.com/",
			ConsoleLabel: "打开钉钉开放平台 ↗",
			SetupSteps: []string{
				"在钉钉开放平台创建企业内部应用，在「应用能力」中添加「机器人」。",
				"在机器人配置中将消息接收模式切换为「Stream 模式」，保存并发布应用。",
				"在「凭证与基础信息」复制 Client ID (AppKey) 与 Client Secret (AppSecret) 填入下方。",
			},
			Fields: []FieldSpec{
				{Key: "client_id", Label: "Client ID (AppKey)", Placeholder: "dingxxxxxxxxxxxxxxxx", Required: true},
				{Key: "client_secret", Label: "Client Secret (AppSecret)", Placeholder: "输入钉钉应用 Client Secret", Secret: true, Required: true},
			},
		},
		{
			Platform:     "wecom",
			Name:         "企业微信智能机器人",
			TransportTag: "AI Bot 长连接 · 免公网 IP",
			Description:  "基于企业微信官方智能机器人 WebSocket 长连接（wss://openws.work.weixin.qq.com），本地零穿透接入单聊与群聊。",
			ConsoleURL:   "https://work.weixin.qq.com/wework_admin/frame",
			ConsoleLabel: "打开企业微信管理后台 ↗",
			SetupSteps: []string{
				"在企业微信管理后台「安全与管理 / 智能机器人」中创建 API 模式智能机器人。",
				"选择「长连接」接收消息方式，获取机器人对应的 Bot ID 与 Secret。",
				"将 Bot ID 与 Secret 填入下方，开启后 KikoBot 自动保持心跳与断线重连。",
			},
			Fields: []FieldSpec{
				{Key: "bot_id", Label: "智能机器人 Bot ID", Placeholder: "aib_xxxxxxxxxxxxxxxx", Required: true},
				{Key: "secret", Label: "机器人 Secret", Placeholder: "输入智能机器人长连接 Secret", Secret: true, Required: true},
			},
		},
		{
			Platform:     "telegram",
			Name:         "Telegram Bot",
			TransportTag: "Long Polling · 免公网 IP",
			Description:  "通过官方 Bot API 长轮询（getUpdates）实时接收私聊与群组 @消息，支持系统代理，无需配置 Webhook 证书。",
			ConsoleURL:   "https://t.me/BotFather",
			ConsoleLabel: "前往 @BotFather 创建 ↗",
			SetupSteps: []string{
				"在 Telegram 中私聊 @BotFather，发送 /newbot 创建机器人并复制 Bot Token。",
				"如需在群组里接收普通消息，可在 @BotFather 中关闭 Group Privacy（或保持开启仅 @触发）。",
				"将 Bot Token 填入下方即可立即在线收发消息。",
			},
			Fields: []FieldSpec{
				{Key: "bot_token", Label: "Bot Token", Placeholder: "123456789:ABCdefGHIjklMNOpqrsTUVwxyz", Secret: true, Required: true},
				{Key: "api_base", Label: "API 地址（可选，默认官方）", Placeholder: "https://api.telegram.org", Default: "https://api.telegram.org"},
			},
		},
	}
}

func FindPlatform(platform string) (PlatformMeta, bool) {
	p := strings.ToLower(strings.TrimSpace(platform))
	for _, m := range Catalog() {
		if m.Platform == p {
			return m, true
		}
	}
	return PlatformMeta{}, false
}
