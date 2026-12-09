<div align="center">

<img src="web/public/brand/mark.svg" alt="KikoBot Logo" width="88" height="88" />

# KikoBot · 本地 AI 机器人客户端

**以 Bot 为核心的本地 AI 伙伴客户端：哑光极简交互、ACP 接入本机 Codex / Claude Code / AGY / WorkBuddy 干活、一键登录连接器与免公网 IP IM 渠道。**

</div>

---

## 产品定位

**KikoBot** 参考 [KikoTeam](../kikoteam) 的视觉体系与 Pi 原生 RPC 架构，面向个人与本地工作流重新打造为**零 Docker、零 PostgreSQL、开箱即用的单机本地客户端**：

- **默认机器人 Kiko + 无限自定义 Bot**：首次启动自动就绪默认机器人 **Kiko**；支持一键套用预设或自定义创建更多机器人（代码工程师、数据分析师、写作助手等），每个 Bot 独立配置模型、人设、本地工作目录、工具权限、Skills 与 MCP。
- **每一个 Bot 是一个独立 Pi**：直接使用未修改的上游 `@earendil-works/pi-coding-agent`（v1.5.2）原生 `pi --mode rpc --session <jsonl>`，按需拉起、跨轮保活复用、空闲自动优雅释放、重启无缝接续原生历史；支持在工作目录中直接调用 `read` / `write` / `edit` / `bash` / `grep` / `find` / `ls` 真实干活。
- **类 IM 聊天体验**：左侧机器人与群聊列表（实时展示工作中动画与当前执行工具），中间流式聊天窗（思考过程折叠、工具调用过程折叠卡片、Markdown 渲染、**运行中实时插话 Steer** 与一键停止），右侧可展开本地工作区文件树与拖放附件上传。
- **多话题 & 多机器人群聊**：
  - 单 Bot 默认主对话持续交流，也支持一键新建/切换独立话题（每个话题拥有独立的 Pi 原生会话）。
  - 支持拉多个 Bot 建群，共享群工作目录，输入 `@机器人名` 或 `@所有人` 协同干活，并支持受控的机器人间 `@` 接力协作。
- **干活的 Agent（ACP 接入）**：通过标准 Agent Client Protocol（stdio JSON-RPC）直连本机 **Codex**、**Claude Code**、**AGY**、**WorkBuddy** 与自定义执行器；Bot 自动分配复杂任务，对话内嵌实时进度卡与交互式权限审批卡。
- **一键登录连接器**：内置 GitHub（Web 设备登录）、Notion / Linear / Sentry / Atlassian（DCR + PKCE 一键授权）、Gmail / Slack（浏览器 OAuth）及扩展工具桥接，可按 Bot 独立授权。
- **IM 接入渠道（免公网 IP）**：原生支持 **飞书 WebSocket**、**钉钉 Stream**、**企业微信智能机器人 WebSocket**、**Telegram 长轮询**，本地直连无需公网域名，外部聊天自动同步至对应 Bot 话题。
- **本地模型中心、Skills & MCP 库**：支持 OpenAI Chat Completions / OpenAI Responses / Anthropic Messages 三协议与本地 Ollama，支持连通性测试；支持在线编辑或关联本地 `SKILL.md` 及 stdio / Streamable HTTP MCP Server。

## 快速开始

### 1. 环境要求

- **Go 1.24+**（本机编译与运行单服务后端）
- **Node.js >= 22.19**（Pi 1.5.2 运行所需；若系统 Node 低于 22.19，`./start.sh` 会自动在 `~/.kikobot/runtime/node` 安装独立 Node 24 LTS，不影响系统环境）

### 2. 一键启动

```sh
./start.sh
```

启动后浏览器打开：

```text
http://127.0.0.1:19090
```

首次进入后，点击左侧导航的「**模型配置**」添加一个模型（支持 DeepSeek、OpenAI、Claude、通义千问或本地 Ollama），即可回到「**消息**」页直接找 **Kiko** 聊天干活。

### 常用命令

| 命令 | 说明 |
| --- | --- |
| `./start.sh` | 自动准备运行时并启动 KikoBot（默认 `127.0.0.1:19090`） |
| `./start.sh --rebuild` | 重新构建前端与 Go 二进制后启动 |
| `make test` | 运行 Go 后端单测 / 集成测试与前端 TypeScript 类型检查 |
| `make dev-backend` / `make dev-web` | 前后端分离开发热更新模式（前端 `http://127.0.0.1:15175`） |

## 架构与数据目录

```text
kikobot/
├── backend/              # Go 单服务（HTTP API + SSE + 纯 Go SQLite + Pi RPC 管理器）
├── runtime/              # 锁定 @earendil-works/pi-coding-agent@1.5.2
├── web/                  # Vue 3 + TypeScript + Naive UI（KIKO 温润瓷白设计系统）
└── start.sh              # 一键启动与本地 Node 24 运行时自举脚本
```

所有本地数据默认存放在 `~/.kikobot`（可通过 `KIKOBOT_DATA_DIR` 修改）：

```text
~/.kikobot/
├── kikobot.db            # SQLite（模型、Bot、Skills、MCP、话题、群聊、消息与工具记录）
├── workspaces/<bot-id>/  # 每个 Bot 的默认本地工作目录（也可在配置中指向任意本机项目目录）
├── groups/<group-id>/    # 多机器人群聊的默认共享工作目录
├── sessions/<key>/       # 每个 Bot 会话的 Pi 原生 JSONL 历史与隔离配置
├── skills/<slug>/        # 托管的本地 Skill 目录（SKILL.md）
└── runtime/node/         # 自动准备的独立 Node 24（仅当系统 Node < 22.19 时使用）
```

## 安全说明

KikoBot 面向个人本机使用，Pi 的原生 `bash` 与文件工具以当前用户权限在 Bot 绑定的本地工作目录中运行。如需限制某个机器人仅做问答或只读检索，可在该机器人的配置中取消勾选 `bash`、`write`、`edit` 等工具。
