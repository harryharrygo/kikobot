package store

import (
	"encoding/json"
	"os"
	"path/filepath"
)

const DefaultKikoBotID = "kiko"

const defaultKikoSystemPrompt = `你是 Kiko，用户的默认本地 AI 机器人，运行在 KikoBot 本地客户端中。

你的特点与工作方式：
1. 你直接运行在用户本机的工作目录中，拥有真实的文件读写、搜索与命令行执行能力（以当前分配的工具为准）。
2. 与用户像 IM 伙伴一样自然沟通：简短问题直接回答；需要查文件、改代码、写脚本、整理文档或分析数据时，主动调用工具直接把事办妥，并汇报清晰的结论与产出文件路径。
3. 执行高风险或破坏性操作（如删除重要文件、强推 Git 等）前，先向用户说明并确认。
4. 默认使用中文回复，保持简洁、专业、直接给结果。`

type builtinSkillDef struct {
	ID          string
	Slug        string
	Name        string
	Description string
	Content     string
}

var builtinSkills = []builtinSkillDef{
	{
		ID:          "skl_builtin_code_review",
		Slug:        "code-review",
		Name:        "代码审查与重构建议",
		Description: "审查本地代码仓库的变更或指定文件，定位潜在缺陷、并发与边界问题，并给出可执行的修复建议。",
		Content: `---
name: code-review
description: 审查本地代码仓库的变更或指定文件，定位潜在缺陷、并发与边界问题，并给出可执行的修复建议。
---

# 代码审查工作方法

当用户要求审查代码、检查 PR/diff 或排查重构风险时，遵循以下步骤：

1. 使用 ` + "`bash`" + ` 或 ` + "`ls`" + ` / ` + "`find`" + ` 了解目录结构与最近的 ` + "`git status`" + ` / ` + "`git diff`" + `。
2. 逐个阅读变更的核心文件，重点检查：
   - 正确性与边界条件（空值、错误路径、并发竞争、资源泄露）
   - 安全问题（路径穿越、命令注入、凭据硬编码）
   - API 兼容性与测试覆盖情况
3. 按严重程度（P0 阻断 / P1 重要 / P2 建议）输出审查结论，附上具体文件名、行号和最小修改方案。
`,
	},
	{
		ID:          "skl_builtin_doc_summary",
		Slug:        "doc-summary",
		Name:        "文档与周报整理",
		Description: "阅读工作目录中的笔记、Markdown、日志或代码提交记录，提炼结构化的总结、会议纪要或周报文档。",
		Content: `---
name: doc-summary
description: 阅读工作目录中的笔记、Markdown、日志或代码提交记录，提炼结构化的总结、会议纪要或周报文档。
---

# 文档与周报整理

当用户让你汇总文档、写周报或整理资料时：

1. 先扫描工作目录中的相关文件（Markdown、文本、Git 提交日志等）。
2. 按「核心结论 → 关键进展 → 风险与待办 → 产出清单」组织结构化内容。
3. 如用户要求落盘，使用 ` + "`write`" + ` 将 Markdown 报告保存到工作目录并告知相对路径。
`,
	},
	{
		ID:          "skl_builtin_data_analysis",
		Slug:        "data-analyst",
		Name:        "本地数据分析助手",
		Description: "分析工作目录中的 CSV、JSON、Excel 或日志数据，通过 Python/脚本做统计汇总、异常排查与图表输出。",
		Content: `---
name: data-analyst
description: 分析工作目录中的 CSV、JSON、Excel 或日志数据，通过 Python/脚本做统计汇总、异常排查与图表输出。
---

# 本地数据分析工作方法

当用户上传数据文件或要求分析本地数据时：

1. 先检查文件大小、表头结构、编码与缺失值，不凭猜测编造数字。
2. 编写简洁可复现的 Python / Shell 脚本做聚合、同比环比和异常值筛查。
3. 给出清晰的数字结论、Markdown 表格摘要，并说明已生成的脚本或报告文件路径。
`,
	},
}

func (s *Store) seedDefaults() error {
	now := NowRFC3339()

	// 1. Seed starter builtin skills if missing.
	for _, sk := range builtinSkills {
		dir := filepath.Join(s.skillsDir, sk.Slug)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		skillFile := filepath.Join(dir, "SKILL.md")
		if _, err := os.Stat(skillFile); os.IsNotExist(err) {
			if err := os.WriteFile(skillFile, []byte(sk.Content), 0o644); err != nil {
				return err
			}
		}
		_, _ = s.db.Exec(`INSERT OR IGNORE INTO skills (id, slug, name, description, source_type, path, is_builtin, created_at, updated_at) VALUES (?, ?, ?, ?, 'managed', ?, 1, ?, ?)`,
			sk.ID, sk.Slug, sk.Name, sk.Description, dir, now, now)
	}

	// 2. Seed default bot "Kiko" if not present.
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM bots WHERE id = ?`, DefaultKikoBotID).Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		workDir := filepath.Join(s.workspacesDir, DefaultKikoBotID)
		if err := os.MkdirAll(workDir, 0o755); err != nil {
			return err
		}
		readmePath := filepath.Join(workDir, "WELCOME.md")
		if _, err := os.Stat(readmePath); os.IsNotExist(err) {
			welcome := "# Kiko 工作区\n\n这是默认机器人 **Kiko** 的本地工作目录。\n你可以直接拖入文件到这里，或在聊天里让 Kiko 读写文件、运行命令、分析数据与编写代码。\n"
			_ = os.WriteFile(readmePath, []byte(welcome), 0o644)
		}
		toolsJSON, _ := json.Marshal(DefaultTools)
		_, err := s.db.Exec(`INSERT INTO bots (id, name, role, avatar, is_default, system_prompt, model_id, thinking_level, work_dir, tools_json, skill_ids_json, mcp_ids_json, config_version, created_at, updated_at)
VALUES (?, 'Kiko', '默认本地 AI 机器人', 'kiko', 1, ?, '', 'off', ?, ?, '[]', '[]', 1, ?, ?)`,
			DefaultKikoBotID, defaultKikoSystemPrompt, workDir, string(toolsJSON), now, now)
		if err != nil {
			return err
		}
	}

	// 3. Ensure default bot Kiko has at least one direct conversation.
	var convCount int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM conversations WHERE kind = 'direct' AND bot_id = ?`, DefaultKikoBotID).Scan(&convCount); err != nil {
		return err
	}
	if convCount == 0 {
		convID := "conv_kiko_main"
		_, err := s.db.Exec(`INSERT OR IGNORE INTO conversations (id, kind, bot_id, title, description, work_dir, pinned, max_relay_hops, last_message_preview, last_message_at, created_at, updated_at)
VALUES (?, 'direct', ?, '主对话', '与 Kiko 的默认本地对话', '', 1, 0, '你好！我是 Kiko，配置好模型后就可以随时陪你聊天干活。', ?, ?, ?)`,
			convID, DefaultKikoBotID, now, now, now)
		if err != nil {
			return err
		}
	}

	return nil
}
