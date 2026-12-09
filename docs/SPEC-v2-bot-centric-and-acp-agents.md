# KikoBot v2 产品与架构设计规范（SPEC）

> **状态**：草案待确认（Draft for Review）
> **版本**：v2.0
> **适用范围**：KikoBot 本地 AI 机器人客户端（`/Users/qingwang/workspace/private/maas/kikobot`）
> **核心基线**：保留「单二进制 Go 后端 + SQLite + Vue 3 前端 + 每 Bot 独立原生 Pi (`@earendil-works/pi-coding-agent`)」底座，升级交互布局与外部执行器（ACP Agent）协同体系。

---

## 1. 背景与设计目标

KikoBot v1 已跑通本地多 Bot 对话、Pi 工具执行与连接器（Gmail/GitHub/Notion 等）。在此基础上，v2 聚焦以下三个核心产品升级目标：

1. **以 Bot 为唯一交互核心**：用户面向的是一个个具象、各有所长的 **Bot**（默认 `Kiko`，以及用户按角色创建的研发 Bot、调研 Bot、运营 Bot 等），通过与 Bot 对话完成工作，而不是直接管理底层工具或命令行。
2. **极简沉浸式界面布局（参考 Grok 风格）**：首页彻底移除系统配置导航，聚焦「左侧 Bot/话题边栏 + 居中对话主画布」；所有系统级配置统一收拢至**左下角「配置」按钮**，点击后进入独立的配置中心页面。
3. **统一 ACP 接入「干活的 Agent」并由 Bot 自主派活**：支持将用户本机的 **Codex**、**Claude Code**、**AGY（Antigravity）**、**WorkBuddy**（及任意自定义 ACP Agent）通过标准 **ACP（Agent Client Protocol）** 统一接入，统称为「干活的 Agent」；Bot 接到用户任务后，按照自身定位与适合的方式自主决定直接处理，或拆解分派给一个或多个干活的 Agent 执行并汇总验收。

---

## 2. 核心概念与双层架构

为避免概念混淆，KikoBot v2 严格区分**「前台 Bot」**与**「后台干活的 Agent」**两层：

| 维度 | Bot（前台对话主体） | 干活的 Agent（后台专业执行器） |
| --- | --- | --- |
| **面向谁** | 直接面向用户对话与交付 | 面向 Bot 提供专业执行算力（默认藏于幕后，执行过程在消息流透明呈现） |
| **底层运行时** | 每个 Bot 对应一个独立原生 `Pi` 进程 | 用户本机外部 CLI/Adapter，统一通过 **ACP（JSON-RPC 2.0 / stdio）** 接入 |
| **核心职责** | 理解意图、维护人设与长期话题上下文、读写工作区、使用连接器（邮件/GitHub/Notion）、**任务拆解 + 选择合适的 Agent 派活 + 结果验收汇总** | 专注完成被分派的具体重活（复杂编码重构、深度代码库分析、脚本/排错、专项办公任务等） |
| **数量与创建** | 用户按业务/场景自由创建多个 Bot（默认内置 `Kiko`） | 用户在「配置中心 → 干活的 Agent」接入本机资源池（Codex / Claude Code / AGY / WorkBuddy 等） |

### 系统总体架构

```mermaid
flowchart TD
    User["用户 (Browser / Desktop Web)"] --> UI["KikoBot Web UI (Grok 风格单侧栏 + 配置中心)"]
    UI -->|HTTP & SSE| Server["Go 后端服务 (127.0.0.1:19090)"]

    subgraph ControlPlane["核心编排层"]
        Server --> Runtime["Bot Runtime Manager"]
        Server --> Store["SQLite 本地存储 (~/.kikobot/kikobot.db)"]
        Server --> ConnMCP["连接器 MCP 桥接 (/mcp/connectors/{id})"]
        Server --> AgentMCP["Agent 调度 MCP 桥接 (/mcp/agents/{bot_id})"]
    end

    subgraph BotLayer["前台大脑层 (每 Bot 独立 Pi)"]
        Runtime -->|JSON RPC stdio| Pi1["Bot: Kiko (Pi 1.5.2)"]
        Runtime -->|JSON RPC stdio| Pi2["Bot: 研发工程师 (Pi 1.5.2)"]
        Runtime -->|JSON RPC stdio| PiN["Bot: 自定义 Bot (Pi 1.5.2)"]
    end

    Pi1 -->|原生 MCP| ConnMCP
    Pi1 -->|原生 MCP: dispatch_to_agent| AgentMCP
    Pi2 -->|原生 MCP: dispatch_to_agent| AgentMCP

    subgraph ACPLayer["干活的 Agent 层 (Go ACP Client Pool)"]
        AgentMCP --> ACPMgr["ACP Manager (进程池 / 会话复用 / 权限门控)"]
        ACPMgr -->|ACP stdio| Codex["Codex (codex-acp)"]
        ACPMgr -->|ACP stdio| Claude["Claude Code (claude-agent-acp)"]
        ACPMgr -->|ACP stdio| AGY["AGY (agy acp)"]
        ACPMgr -->|ACP stdio| WorkBuddy["WorkBuddy (codebuddy --acp)"]
        ACPMgr -->|ACP stdio| CustomACP["自定义 ACP Agent"]
    end
```

---

## 3. 界面布局与交互规范（参考 Grok 风格）

### 3.1 从 v1 到 v2 的布局变革

- **移除 v1 最左侧 60px 配置图标条（`kb-rail`）**：首页不再裸露「模型配置」「连接器」「Skills/MCP」「运行状态」等配置入口，消除双侧栏割裂感。
- **首页仅保留纯粹的工作对话布局**：单左侧边栏（可折叠）+ 居中克制的对话主画布 + 按需展开的右侧工作区/执行抽屉。
- **配置入口唯一收拢在左下角**：左侧边栏底部固定锚定「配置」按钮，点击后整页切换到独立的**配置中心**，配置完成后点击左上角 `← 返回对话` 回到原 Bot 会话。

### 3.2 首页布局结构（对话主视图）

```text
+-----------------------+-----------------------------------------------+-----------------------+
| KikoBot        [收起] |  [Bot 头像] Kiko · 主对话 ▾    [工作目录] [抽屉] |  工作区文件 | 执行日志 |
| [+ 新建 Bot]          |-----------------------------------------------|-----------------------|
| [🔍 搜索 Bot / 话题]  |                                               |  ~/workspace/project  |
|                       |           (空对话时：Grok 风格居中欢迎)         |  - README.md          |
| 我的 Bot              |           [Kiko 头像] 你好，今天做什么？        |  - src/               |
| ● Kiko         默认   |           +-------------------------------+   |                       |
|   ├─ 当前话题         |           | 给 Kiko 发消息或派活...        |   |  (可一键收起，宽屏    |
|   └─ 历史话题...      |           | [附件] [工作目录]  [发送]      |   |   空对话时默认收起    |
| ○ 研发助手   Codex中  |           +-------------------------------+   |   保持极简居中视觉)   |
| ○ 调研专家            |           [快捷任务1] [快捷任务2] [快捷任务3]  |                       |
|                       |                                               |                       |
| ▾ 群聊协作 (1)        |           (对话态：居中消息流 max-width 820px) |                       |
|   # 项目攻坚群        |           - 用户消息气泡                       |                       |
|                       |           - Bot 思考/回复 + [Agent委派任务卡]  |                       |
|-----------------------|           - 底部居中悬浮圆角输入框              |                       |
| [⚙ 配置]      ● 正常  |                                               |                       |
+-----------------------+-----------------------------------------------+-----------------------+
```

### 3.3 各区域交互细则

1. **左侧边栏（默认宽 `260px`，折叠态 `56px`）**
   - **顶部区**：KikoBot 品牌标志 + 侧栏折叠/展开图标；下方一个高识别度的「`+ 新建 Bot`」按钮（支持从模板快速创建或自定义人设/工作目录/协作 Agent 偏好）以及轻量搜索框。
   - **Bot 与对话列表区（纯对话内容，零系统配置）**：
     - **我的 Bot**：列表展示所有 Bot（默认 `Kiko` 置顶）。每个 Bot 条目显示头像、名称、实时工作状态（空闲 / 思考中 / 正在调度如 `Codex 干活中`）。
     - **Bot 下级话题（Threads）**：选中某个 Bot 时，可在其下方展开该 Bot 最近的对话话题（支持「`+ 新对话`」、重命名、删除），切换自然顺滑，不再强依赖顶部隐藏下拉菜单。
     - **群聊协作（折叠区）**：保留多 Bot `@` 协同群聊能力，以可折叠分组展示在 Bot 列表下方，不干扰单 Bot 主流程。
   - **左下角固定区（「配置」入口）**：
     - 样式参考 Grok 左下角设置/账号卡片：显示 `⚙ 配置`（以及紧凑状态指示点：无模型时琥珀色提示、运行时正常时绿色圆点、有可用 ACP Agent 数量提示），支持快捷键 `⌘,`（macOS）/ `Ctrl+,`。
     - 折叠态下缩小为单个 `⚙` 图标按钮，hover 显示 Tooltip「配置中心」。
2. **主对话画布（居中极简排版）**
   - **新对话空状态**：仿 Grok 的视觉聚焦感——画布中央垂直居中展示当前 Bot 头像、名字、一句话职责介绍、**居中圆角大输入框**，以及下方 3~4 个契合该 Bot 角色的快捷起手任务胶囊。
   - **对话进行态**：消息流居中排布（最大宽度 `820px`，留白舒适），底部悬浮圆角输入框；输入框工具栏保持精简（附件上传、切换当前话题工作目录、查看本 Bot 已授权的 Agent/连接器状态徽标、发送/停止按钮）。
   - **Bot 快捷设定**：画布顶部保留轻量「编辑此 Bot」入口，仅修改**当前 Bot 自身**的人设、模型选择、工作目录与 Agent 分配偏好；不承载全局系统配置。
3. **右侧可折叠抽屉（按需展开）**
   - 空对话时默认收起，保持 Grok 式的干净聚焦；当用户需要查看工作区文件、预览产物、或深入检视某次 Agent 执行终端日志与 Diff 时一键展开。

### 3.4 独立「配置中心」页面

点击左下角「配置」按钮后，进入全宽的**配置中心**视图：

- **顶部栏**：`← 返回对话` 按钮（支持按 `Esc` 返回原对话）+ 页面标题「配置中心」。
- **左侧二级菜单（约 `210px`）**：
  1. **干活的 Agent（ACP）** *(默认或首要高频项)* — 接入与管理 Codex、Claude Code、AGY、WorkBuddy 及自定义 ACP Agent。
  2. **模型配置** — 管理 Bot（Pi）大脑所使用的 LLM 模型与连通性测试。
  3. **连接器** — Gmail、GitHub、Notion、Linear、Sentry、Jira、Slack 等一键登录连接器与全局 OAuth 应用设置。
  4. **Skills 与 MCP** — 自定义技能与扩展 MCP 工具库。
  5. **运行状态与系统** — 本地数据目录、Node/Pi 运行时状态、活跃 Pi 会话与活跃 ACP 进程监控。

---

## 4. 干活的 Agent（ACP 接入）规范

### 4.1 协议选型：标准 Agent Client Protocol (ACP)

KikoBot 后端新增 `backend/internal/acp/` 包，实现标准 **ACP Client**，通过子进程 `stdin/stdout` 上的**逐行 JSON-RPC 2.0（NDJSON）**与所有干活的 Agent 通信：

| 阶段 | 方向 | ACP 方法 | KikoBot 处理行为 |
| --- | --- | --- | --- |
| 握手初始化 | Client → Agent | `initialize` | 协商 `protocolVersion: 1`，声明客户端能力（`fs` / `terminal` / 权限回调），读取 Agent 能力与版本信息 |
| 认证检查 | Client → Agent | `authenticate`（按需） | 若 `initialize` 返回必须认证且本机无有效登录态，在配置页给出登录引导提示 |
| 创建/复用会话 | Client → Agent | `session/new` / `session/load` | 传入任务工作目录 `cwd`（及按需透传的 `mcpServers`），获取 `sessionId` 并持久化映射 |
| 派发任务 | Client → Agent | `session/prompt` | 发送 Bot 构造的结构化任务指令与上下文 |
| 实时流式回传 | Agent → Client | `session/update`（Notification） | 实时解析 `agent_message_chunk`、`agent_thought_chunk`、`tool_call`、`tool_call_update`、`plan`，通过 SSE 推送给前端「Agent 委派任务卡」 |
| 权限门控 | Agent → Client | `session/request_permission`（Request） | 按该 Agent 配置的权限策略自动放行，或在聊天流渲染「人工确认卡」等待用户批准/拒绝后回写结果 |
| 中途中断 | Client → Agent | `session/cancel`（Notification） | 用户点击停止或超时触发优雅取消，超限宽限期后终止子进程 |

### 4.2 四大预置 Agent 与自定义扩展

配置中心「干活的 Agent」预置 4 个主流本地 Agent 卡片，并支持添加任意自定义 ACP Agent：

| 预置 ID | 显示名称 | 默认 ACP 启动命令 | 本机探测策略与说明 | 默认擅长画像（供 Bot 决策参考） |
| --- | --- | --- | --- | --- |
| `codex` | **Codex** | `npx -y @agentclientprotocol/codex-acp`（若 PATH 存在 `codex-acp` 则直调） | 探测 `codex` CLI 及 `~/.codex` 登录状态；适配器直接复用本机 Codex 凭据 | 代码生成、大范围重构、脚本开发、命令执行与自动化测试 |
| `claude-code` | **Claude Code** | `npx -y @agentclientprotocol/claude-agent-acp`（若 PATH 存在 `claude-agent-acp` 则直调） | 探测 `claude` CLI 及登录态 / `ANTHROPIC_API_KEY`；适配器复用本机 Claude Code 凭据 | 复杂代码库架构理解、多文件严谨修改、疑难 Bug 排查、Code Review |
| `agy` | **AGY (Antigravity)** | `agy acp` | 探测 `PATH`、`~/.local/bin/agy`、`~/.antigravity/antigravity/bin/agy`；原生支持 ACP 子命令，未登录时引导运行 `agy acp --login` | 综合全栈研发、长链路任务规划、跨工具/多步骤工程协作 |
| `workbuddy` | **WorkBuddy** | `codebuddy --acp`（支持自定义二进制路径与环境变量） | 探测 `codebuddy` CLI 及 `/Applications/WorkBuddy.app`；腾讯 WorkBuddy / CodeBuddy 官方 CLI 原生支持 `--acp` 模式 | 办公文档处理、企业研发协作、中文语境与本地办公工作流 |
| `custom` | **自定义 ACP Agent** | 用户自定义 `command` + `args` + `env` | 任意符合 ACP 协议的本地可执行程序（如 Gemini CLI、Goose、OpenCode 等） | 用户自定义能力标签与描述 |

> **关于适配器与本机环境的重要设计约束**：
> - `Codex` 与 `Claude Code` 的原生 CLI 均非直接 ACP 协议，采用 ACP 官方组织维护的 `@agentclientprotocol/codex-acp` 与 `@agentclientprotocol/claude-agent-acp` 适配器，利用 KikoBot 内置的 Node 24 运行时启动，用户无需重复登录。
> - `WorkBuddy` 桌面客户端（Electron App）若本机尚未安装对应的 `codebuddy` CLI（`@tencent-ai/codebuddy-code`），配置页的「自动探测」会明确提示未找到 CLI 并给出安装命令或自定义可执行路径输入框，不会静默失败。
> - 所有预置卡片均允许用户在高级选项中覆盖启动命令、参数、环境变量、额外工作目录与超时时间。

### 4.3 权限策略与安全边界

每个接入的干活的 Agent 均配置独立的权限策略（`permission_mode`）：

1. **`auto_workspace`（默认推荐）**：自动放行发生在当前任务 `cwd` 目录内的读/写/常规测试命令；涉及工作区外路径、破坏性删除或 Agent 标记为高风险的权限请求时，自动暂停并在聊天流弹出「人工确认卡」，由用户点击「允许一次 / 本次任务允许 / 拒绝」。
2. **`auto_all`（完全托管）**：自动选择 ACP 返回的首个允许选项（`allow_once` / `allow_always`），适合本地全自动开发。
3. **`ask_always`（严格确认）**：所有 `session/request_permission` 回调均交由用户在对话界面确认。

### 4.4 进程池与会话生命周期

- **按需懒启动**：接入配置保存在 SQLite，仅在测试连通性或 Bot 实际派活时拉起 ACP 子进程，平时零常驻内存占用。
- **会话热复用**：按 `(conversation_id, bot_id, agent_id, cwd)` 缓存活跃 ACP 进程与 `sessionId`，同一 Bot 话题内连续追问/返工可直接复用上下文（`reuse_session: true`）；空闲超过 `IdleTimeout`（默认 10 分钟）自动优雅关闭。
- **单次运行隔离与并发上限**：单个 ACP 进程同一时刻串行处理一个 `session/prompt`，不同 Agent 之间天然支持并行执行。

---

## 5. Bot 自主分配任务机制（核心工作流）

### 5.1 为什么由 Bot（Pi）自主决策分配

用户只跟 Bot 说话（例如"帮我查一下这个报错并修好，然后顺便把 PR 摘要发我邮件"）。在这条指令里：
- **查报错、改代码、跑测试** → 适合交给专业干活的 Agent（如 Claude Code 查根因 + Codex 改代码跑测，或全部交给 AGY）。
- **发邮件 / 查 GitHub Issue** → Bot 自身已挂载连接器（Gmail / GitHub MCP）和对话上下文，由 Bot 自己直接做更合适。
- **最终汇总验收** → 由 Bot 核对 Agent 改动结果、结合业务语义统一回复用户。

因此，**Bot 自身就是总控编排者**，干活的 Agent 是 Bot 可自由调遣的专业队员。

### 5.2 零魔改 Pi 的原生 MCP 调度桥接

KikoBot 后端为每个 Bot 暴露内置本地 Streamable HTTP MCP 端点：`/mcp/agents/{bot_id}`（复用已验证稳定的 Go MCP SDK 桥接机制，无需修改 `@earendil-works/pi-coding-agent` 任何代码）。

当 Bot 启用了至少 1 个干活的 Agent 时，Pi 会自动获得以下原生工具：

| 工具名 | 参数 | 行为说明 |
| --- | --- | --- |
| `list_worker_agents` | 无 | 返回当前 Bot 可调度的干活的 Agent 清单（ID、名称、在线/就绪状态、擅长标签、描述、是否为该 Bot 主力 Agent） |
| `dispatch_to_agent` | `agent_id`, `task`, `cwd?`, `reuse_session?`, `timeout_sec?` | 向指定 Agent 派发任务；后端拉起/复用 ACP 会话执行，实时把流式进度与工具调用推送到前端任务卡，执行结束后将结构化结果（最终回复、改动摘要、状态、耗时）返回给 Bot |
| `dispatch_parallel_agents` | `tasks: [{ agent_id, task, cwd? }]` | 并行向多个不同 Agent 派发相互独立的子任务（如方案对比、代码实现与单测并行、多仓库巡检），汇总全部结果返回给 Bot |
| `cancel_agent_task` | `run_id` | 取消正在运行中的指定 Agent 任务 |

### 5.3 Bot 级调度画像与路由引导

每个 Bot 的配置增加「干活的 Agent 协作」区块，让不同的 Bot 按各自最适合的方式分活：

- **调度模式（`dispatch_mode`）**：
  - `auto`（**智能自主分配，默认**）：Bot 结合自身 System Prompt、可用 Agent 能力画像与任务特征自主决策——轻量任务自己直接做，专业重活委派给最匹配的 Agent，复杂任务可拆分给多个 Agent。
  - `prefer_agent`（**指定主力 Agent**）：设定一位首选 `preferred_agent_id`，Bot 接到执行类工作优先委派给该主力 Agent，自己负责需求澄清与结果把关。
  - `self_only`（**仅 Bot 自行处理**）：不挂载 Agent 调度 MCP，仅使用 Pi 自身能力与连接器。
- **可用 Agent 范围（`agent_ids`）**：支持「全部已启用 Agent（默认）」或按需勾选子集（例如：代码架构师 Bot 仅绑定 `Claude Code` + `Codex`；办公助理 Bot 绑定 `WorkBuddy`）。
- **自定义分配偏好（`routing_hints`）**：自然语言偏好说明（可留空，也可填写如「架构分析与 Review 优先 Claude Code，写代码和修测试优先 Codex，办公文档整理交给 WorkBuddy」）。
- **动态上下文注入**：每次 Bot 启动/刷新 Pi 配置时，KikoBot 自动把「当前可用干活的 Agent 能力清单 + Bot 调度模式 + 自定义分配偏好」以简洁结构化段落追加到 Bot 的 System Prompt 中，并明确**尊重用户显式点名**（例如用户直接说"让 AGY 来处理这个任务"时，Bot 优先遵从用户指定）。

### 5.4 端到端执行时序

```mermaid
sequenceDiagram
    actor U as 用户
    participant UI as Web 对话界面
    participant Srv as KikoBot 后端
    participant Bot as Bot (Pi 1.5.2)
    participant ACP as ACP Manager
    participant Ag as 干活的 Agent (如 Claude Code / Codex)

    U->>UI: 发送需求："重构支付模块并补单测"
    UI->>Srv: POST /api/conversations/{id}/messages
    Srv->>Bot: Pi RPC prompt (含可用 Agent 画像与偏好)
    Bot-->>UI: SSE 思考/说明："拆分为架构梳理与实现，先委派 Claude Code..."
    Bot->>Srv: MCP call dispatch_to_agent(agent_id="claude-code", task=...)
    Srv->>ACP: CreateOrReuseSession(cwd) & session/prompt
    ACP-->>UI: SSE agent.run.started (渲染「Agent 委派任务卡」)
    ACP->>Ag: JSON-RPC session/prompt
    loop 流式执行
        Ag-->>ACP: session/update (chunk / tool_call / plan)
        ACP-->>UI: SSE agent.run.delta / agent.run.tool (实时更新任务卡)
        opt 触发权限审批
            Ag->>ACP: session/request_permission
            ACP-->>UI: SSE agent.run.permission (显示批准/拒绝按钮)
            U->>Srv: POST /api/agent-runs/{run_id}/permission
            Srv->>ACP: 返回用户决定
            ACP-->>Ag: permission response
        end
    end
    Ag-->>ACP: stopReason: end_turn
    ACP-->>UI: SSE agent.run.completed (任务卡标记完成与耗时)
    ACP-->>Bot: 返回结构化执行结果与摘要
    Bot->>Bot: 校验结果 / 按需继续委派其他 Agent 或调用连接器
    Bot-->>UI: SSE 最终汇总回复交付给用户
```

### 5.5 聊天流中的「Agent 委派任务卡」设计

为了让用户既感受到「只和 Bot 对话」的轻松，又能清晰看见底层干活的 Agent 正在做什么：

- 消息流中紧贴 Bot 的工具调用位置展示专属的**「Agent 委派任务卡」**（区别于普通短工具调用卡）：
  - **卡片头部**：Agent 图标与名称徽章（如 `Claude Code` / `Codex` / `AGY` / `WorkBuddy`）+ 任务一句话目标 + 状态胶囊（`执行中` / `待确认` / `已完成` / `已取消` / `失败`）+ 耗时。
  - **执行中态**：默认展示简洁实时进度摘要（当前正在执行的步骤/工具名 + 最近几行输出），支持展开查看完整流式输出、Agent 内部工具调用列表，以及「停止此任务」按钮。
  - **待确认态**：高亮内嵌权限审批区，清晰列出 Agent 请求的操作类型与命令/文件路径，提供「允许」「拒绝」按钮。
  - **完成态**：自动收起为一行清爽的结果摘要卡，点击可展开复盘完整过程，不刷屏淹没 Bot 的最终答复。

---

## 6. 数据模型与 API 契约

### 6.1 SQLite 新增表与字段演进（向后兼容 v1 数据）

所有迁移均为幂等 `CREATE TABLE IF NOT EXISTS` / `ALTER TABLE ... ADD COLUMN`，完整保留用户现有 `~/.kikobot/kikobot.db` 数据：

1. **新增 `worker_agents` 表**（干活的 Agent 注册表）
   - `id` (PK), `preset` (`codex | claude-code | agy | workbuddy | custom`), `name`, `description`
   - `capabilities_json`（JSON 数组，能力标签如 `["coding", "refactor", "review"]`）
   - `command`, `args_json`, `env_json`（敏感 Key 支持脱敏预览，不向前端明文回显）
   - `permission_mode` (`auto_workspace | auto_all | ask_always`)
   - `timeout_sec`（默认 `600`）
   - `enabled` (bool), `status` (`ready | unconfigured | error`), `last_error`, `last_tested_at`
   - `created_at`, `updated_at`
2. **新增 `agent_runs` 表**（派活执行记录，用于持久化展示消息流中的委派任务卡）
   - `id` (PK), `conversation_id`, `message_id`, `bot_id`, `agent_id`, `agent_name`, `agent_preset`
   - `acp_session_id`, `cwd`, `task_prompt`
   - `status` (`running | waiting_permission | completed | failed | cancelled`)
   - `output_text`, `events_json`（精简工具/步骤轨迹）, `error_text`
   - `duration_ms`, `started_at`, `finished_at`
3. **扩展 `bots` 表**
   - `dispatch_mode` (`auto | prefer_agent | self_only`，默认 `auto`)
   - `preferred_agent_id`（可空）
   - `routing_hints`（自然语言分配偏好，默认空）
   - 新增关联表 `bot_agents(bot_id, agent_id)`（为空且 `agent_scope = 'all'` 时默认可使用全部已启用 Agent）。

### 6.2 新增 HTTP API

- `GET /api/agents/presets` — 获取 Codex / Claude Code / AGY / WorkBuddy 预置元数据与推荐命令
- `GET /api/agents/detect` — 扫描本机已安装的 CLI 与登录/环境就绪状态
- `GET /api/agents` / `POST /api/agents` / `PUT /api/agents/{id}` / `DELETE /api/agents/{id}` — 干活的 Agent CRUD
- `POST /api/agents/{id}/test` — 启动目标 ACP 子进程执行真实 `initialize` 握手并返回协议版本、Agent 信息与耗时
- `GET /api/conversations/{id}/agent-runs` — 获取会话内的 Agent 委派执行记录（刷新页面完整还原任务卡）
- `POST /api/agent-runs/{id}/cancel` — 取消运行中的 Agent 任务（发送 ACP `session/cancel`）
- `POST /api/agent-runs/{id}/permission` — 提交用户对 `session/request_permission` 的批准/拒绝决定
- `POST /mcp/agents/{bot_id}` — 供 Pi 1.5.2 调用的内部 Streamable HTTP MCP 调度端点

### 6.3 新增 SSE 事件

在现有 `/api/events/stream` 及会话 SSE 通道上扩展：

- `agent.run.started` — 新委派任务开始，前端立即在当前助手消息下挂载任务卡
- `agent.run.delta` — Agent 流式文本/思考增量
- `agent.run.tool` — Agent 内部工具调用状态更新
- `agent.run.permission` — 需要人工审批的权限请求负载（含 `request_id`、`title`、`options`）
- `agent.run.completed` — 任务终态（`completed | failed | cancelled`）与耗时
- `agents.changed` — 配置中心增删改启停 Agent 后全局同步状态

---

## 7. 分阶段实施路线与验收标准

| 阶段 | 目标与交付物 | 验收标准 |
| --- | --- | --- |
| **M1：Grok 风格界面重构** | 移除左侧 60px 配置图标条；实现可折叠单左侧栏（Bot 列表 + 下级话题 + 折叠群聊 + 左下角固定「配置」按钮）；实现居中 Grok 风格空状态画布；实现独立「配置中心」页面（含返回对话与二级导航） | 首页左侧不出现任何系统配置项；点击左下角「配置」可顺畅进入并切换模型/连接器/Skills/系统状态；移动端与桌面端无滚动溢出；保留全部已有对话与模型数据 |
| **M2：ACP 客户端与「干活的 Agent」管理** | 实现 `backend/internal/acp/`（JSON-RPC 2.0 stdio Client、会话管理、取消、权限回调、进程池）；新增 SQLite 表与 REST API；在配置中心落地「干活的 Agent」页面（Codex / Claude Code / AGY / WorkBuddy 预置 + 自动探测 + 一键连通测试 + 自定义 ACP） | Mock ACP Server 单元测试全绿（覆盖 `initialize`、`session/new`、`session/prompt`、`session/update`、`session/cancel`、`session/request_permission`）；本机自动探测准确识别已安装 CLI |
| **M3：Bot 自主派活与消息流任务卡** | 实现 `/mcp/agents/{bot_id}` MCP 调度桥接；升级 Bot 编辑器支持调度模式/可用 Agent/路由偏好；将 Agent 画像注入 Bot System Prompt；前端落地实时流式「Agent 委派任务卡」与内嵌「权限确认卡」 | 真实 Pi 1.5.2 端到端测试通过：向 Bot 发送任务 → Bot 自主调用 `dispatch_to_agent` → 实时 SSE 卡片渲染 → 返回结果并由 Bot 汇总回复；取消与权限确认闭环生效 |
| **M4：并行协作、会话复用与实机联调** | 支持 `dispatch_parallel_agents` 并行派活与 `reuse_session` 连续追问；运行状态页展示活跃 ACP 进程；使用用户本机已安装的真实 Agent（如 Codex / Claude Code / AGY / WorkBuddy）完成联调验收 | 多 Agent 并行派活不阻塞主会话；空闲 ACP 进程按时回收无僵尸进程；全量 `make build && make test` 通过 |

---

## 8. 实施前待确认的 3 个关键问题

在按此 SPEC 启动编码前，请确认以下 3 处细节是否符合你的预期：

1. **多 Bot 群聊的去留**：v2 首页以「单 Bot 对话」为绝对核心。你希望把现有的「多 Bot 群聊」保留在左侧边栏底部折叠分组中，还是先完全隐藏/下线，只保留单个 Bot 列表？
2. **WorkBuddy 接入方式**：本机已检测到桌面版 `/Applications/WorkBuddy.app`，但尚未检测到全局 `codebuddy` CLI（WorkBuddy 官方 ACP 模式由 `codebuddy --acp` 提供）。SPEC 中默认按 `codebuddy --acp` 对接并在配置页给出自动检测与安装引导，你这边是否也是通过 `codebuddy --acp`（或你有内部自定义启动命令）来接入？
3. **干活的 Agent 默认权限策略**：默认采用 `auto_workspace`（工作目录内操作自动放行，越界/高危操作弹窗确认），还是你更倾向默认 `auto_all`（完全托管免打扰）或 `ask_always`（每次操作都确认）？
