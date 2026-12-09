package connectors

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/unrealm-ai/kikobot/backend/internal/store"
)

func githubAPIBase(c store.Connector) string {
	base := strings.TrimRight(strings.TrimSpace(c.Config["api_base"]), "/")
	if base == "" {
		return "https://api.github.com"
	}
	return base
}

func githubToken(c store.Connector) string {
	if t := strings.TrimSpace(c.Secrets["token"]); t != "" {
		return t
	}
	return strings.TrimSpace(c.Secrets["access_token"])
}

func (s *Service) githubAPI(ctx context.Context, c store.Connector, method, path string, body any) ([]byte, error) {
	token := githubToken(c)
	if token == "" {
		return nil, errors.New("GitHub 尚未配置 Token 或完成 OAuth 授权")
	}
	var reader io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, githubAPIBase(c)+path, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "KikoBot/0.1")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("GitHub API HTTP %d: %s", resp.StatusCode, clampBody(string(raw)))
	}
	return raw, nil
}

func (s *Service) testGitHub(ctx context.Context, c store.Connector) (string, error) {
	raw, err := s.githubAPI(ctx, c, http.MethodGet, "/user", nil)
	if err != nil {
		return "", err
	}
	var u struct {
		Login string `json:"login"`
		Name  string `json:"name"`
	}
	if err := json.Unmarshal(raw, &u); err != nil || u.Login == "" {
		return "", errors.New("GitHub 未返回有效用户信息")
	}
	if u.Name != "" {
		return fmt.Sprintf("@%s (%s)", u.Login, u.Name), nil
	}
	return "@" + u.Login, nil
}

func (s *Service) registerGitHubTools(srv *sdk.Server, c store.Connector) {
	type emptyArgs struct{}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "github_get_me",
		Description: "获取当前已连接 GitHub 账号的用户名、简介与仓库统计",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, _ emptyArgs) (*sdk.CallToolResult, any, error) {
		raw, err := s.githubAPI(ctx, c, http.MethodGet, "/user", nil)
		if err != nil {
			return toolErr(err)
		}
		var u map[string]any
		_ = json.Unmarshal(raw, &u)
		return nil, map[string]any{
			"login":        u["login"],
			"name":         u["name"],
			"email":        u["email"],
			"html_url":     u["html_url"],
			"public_repos": u["public_repos"],
		}, nil
	})

	type listReposArgs struct {
		Owner string `json:"owner,omitempty" jsonschema:"可选，指定用户或组织名；留空则列出当前登录用户的仓库"`
		Limit int    `json:"limit,omitempty" jsonschema:"返回条数，默认 15，最多 50"`
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "github_list_repos",
		Description: "列出当前账号或指定用户/组织的 GitHub 仓库（按最近更新排序）",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args listReposArgs) (*sdk.CallToolResult, any, error) {
		limit := clampLimit(args.Limit, 15, 50)
		path := fmt.Sprintf("/user/repos?sort=updated&per_page=%d", limit)
		if strings.TrimSpace(args.Owner) != "" {
			path = fmt.Sprintf("/users/%s/repos?sort=updated&per_page=%d", url.PathEscape(strings.TrimSpace(args.Owner)), limit)
		}
		raw, err := s.githubAPI(ctx, c, http.MethodGet, path, nil)
		if err != nil {
			return toolErr(err)
		}
		var repos []map[string]any
		_ = json.Unmarshal(raw, &repos)
		items := make([]map[string]any, 0, len(repos))
		for _, r := range repos {
			items = append(items, map[string]any{
				"full_name":      r["full_name"],
				"private":        r["private"],
				"description":    r["description"],
				"language":       r["language"],
				"default_branch": r["default_branch"],
				"stars":          r["stargazers_count"],
				"open_issues":    r["open_issues_count"],
				"updated_at":     r["updated_at"],
				"html_url":       r["html_url"],
			})
		}
		return nil, map[string]any{"count": len(items), "repos": items}, nil
	})

	type searchReposArgs struct {
		Query string `json:"query" jsonschema:"搜索关键词，如 language:go mcp"`
		Limit int    `json:"limit,omitempty" jsonschema:"返回条数，默认 10"`
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "github_search_repos",
		Description: "按关键词搜索 GitHub 仓库",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args searchReposArgs) (*sdk.CallToolResult, any, error) {
		limit := clampLimit(args.Limit, 10, 30)
		raw, err := s.githubAPI(ctx, c, http.MethodGet, "/search/repositories?q="+url.QueryEscape(args.Query)+"&per_page="+strconv.Itoa(limit), nil)
		if err != nil {
			return toolErr(err)
		}
		var resp struct {
			TotalCount int              `json:"total_count"`
			Items      []map[string]any `json:"items"`
		}
		_ = json.Unmarshal(raw, &resp)
		items := make([]map[string]any, 0, len(resp.Items))
		for _, r := range resp.Items {
			items = append(items, map[string]any{
				"full_name":   r["full_name"],
				"description": r["description"],
				"stars":       r["stargazers_count"],
				"language":    r["language"],
				"html_url":    r["html_url"],
			})
		}
		return nil, map[string]any{"total_count": resp.TotalCount, "items": items}, nil
	})

	type listIssuesArgs struct {
		Owner string `json:"owner" jsonschema:"仓库拥有者（用户或组织）"`
		Repo  string `json:"repo" jsonschema:"仓库名"`
		State string `json:"state,omitempty" jsonschema:"open | closed | all，默认 open"`
		Limit int    `json:"limit,omitempty" jsonschema:"返回条数，默认 15"`
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "github_list_issues",
		Description: "列出指定仓库的 Issues（自动过滤掉 PR）",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args listIssuesArgs) (*sdk.CallToolResult, any, error) {
		state := args.State
		if state == "" {
			state = "open"
		}
		limit := clampLimit(args.Limit, 15, 50)
		path := fmt.Sprintf("/repos/%s/%s/issues?state=%s&per_page=%d", url.PathEscape(args.Owner), url.PathEscape(args.Repo), url.QueryEscape(state), limit)
		raw, err := s.githubAPI(ctx, c, http.MethodGet, path, nil)
		if err != nil {
			return toolErr(err)
		}
		var list []map[string]any
		_ = json.Unmarshal(raw, &list)
		out := []map[string]any{}
		for _, item := range list {
			if _, isPR := item["pull_request"]; isPR {
				continue
			}
			out = append(out, map[string]any{
				"number":     item["number"],
				"title":      item["title"],
				"state":      item["state"],
				"user":       nestedString(item, "user", "login"),
				"updated_at": item["updated_at"],
				"html_url":   item["html_url"],
			})
		}
		return nil, map[string]any{"count": len(out), "issues": out}, nil
	})

	type issueNumberArgs struct {
		Owner  string `json:"owner" jsonschema:"仓库拥有者"`
		Repo   string `json:"repo" jsonschema:"仓库名"`
		Number int    `json:"number" jsonschema:"Issue 编号"`
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "github_get_issue",
		Description: "读取指定 Issue 的正文及最近评论",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args issueNumberArgs) (*sdk.CallToolResult, any, error) {
		basePath := fmt.Sprintf("/repos/%s/%s/issues/%d", url.PathEscape(args.Owner), url.PathEscape(args.Repo), args.Number)
		raw, err := s.githubAPI(ctx, c, http.MethodGet, basePath, nil)
		if err != nil {
			return toolErr(err)
		}
		var issue map[string]any
		_ = json.Unmarshal(raw, &issue)
		var comments []map[string]any
		if cRaw, cErr := s.githubAPI(ctx, c, http.MethodGet, basePath+"/comments?per_page=20", nil); cErr == nil {
			var rawComments []map[string]any
			_ = json.Unmarshal(cRaw, &rawComments)
			for _, cm := range rawComments {
				comments = append(comments, map[string]any{
					"user":       nestedString(cm, "user", "login"),
					"body":       cm["body"],
					"created_at": cm["created_at"],
				})
			}
		}
		return nil, map[string]any{
			"number":   issue["number"],
			"title":    issue["title"],
			"state":    issue["state"],
			"user":     nestedString(issue, "user", "login"),
			"body":     issue["body"],
			"html_url": issue["html_url"],
			"comments": comments,
		}, nil
	})

	type createIssueArgs struct {
		Owner  string   `json:"owner" jsonschema:"仓库拥有者"`
		Repo   string   `json:"repo" jsonschema:"仓库名"`
		Title  string   `json:"title" jsonschema:"Issue 标题"`
		Body   string   `json:"body,omitempty" jsonschema:"Issue 描述（支持 Markdown）"`
		Labels []string `json:"labels,omitempty" jsonschema:"可选标签列表"`
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "github_create_issue",
		Description: "在指定 GitHub 仓库中创建新 Issue",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args createIssueArgs) (*sdk.CallToolResult, any, error) {
		payload := map[string]any{"title": args.Title, "body": args.Body}
		if len(args.Labels) > 0 {
			payload["labels"] = args.Labels
		}
		raw, err := s.githubAPI(ctx, c, http.MethodPost, fmt.Sprintf("/repos/%s/%s/issues", url.PathEscape(args.Owner), url.PathEscape(args.Repo)), payload)
		if err != nil {
			return toolErr(err)
		}
		var created map[string]any
		_ = json.Unmarshal(raw, &created)
		return nil, map[string]any{"number": created["number"], "title": created["title"], "html_url": created["html_url"]}, nil
	})

	type commentArgs struct {
		Owner  string `json:"owner" jsonschema:"仓库拥有者"`
		Repo   string `json:"repo" jsonschema:"仓库名"`
		Number int    `json:"number" jsonschema:"Issue 或 PR 编号"`
		Body   string `json:"body" jsonschema:"评论正文"`
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "github_comment_issue",
		Description: "在 GitHub Issue 或 PR 下发表评论",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args commentArgs) (*sdk.CallToolResult, any, error) {
		raw, err := s.githubAPI(ctx, c, http.MethodPost, fmt.Sprintf("/repos/%s/%s/issues/%d/comments", url.PathEscape(args.Owner), url.PathEscape(args.Repo), args.Number), map[string]string{"body": args.Body})
		if err != nil {
			return toolErr(err)
		}
		var cm map[string]any
		_ = json.Unmarshal(raw, &cm)
		return nil, map[string]any{"id": cm["id"], "html_url": cm["html_url"]}, nil
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "github_list_pulls",
		Description: "列出指定仓库的 Pull Requests",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args listIssuesArgs) (*sdk.CallToolResult, any, error) {
		state := args.State
		if state == "" {
			state = "open"
		}
		limit := clampLimit(args.Limit, 15, 50)
		path := fmt.Sprintf("/repos/%s/%s/pulls?state=%s&per_page=%d", url.PathEscape(args.Owner), url.PathEscape(args.Repo), url.QueryEscape(state), limit)
		raw, err := s.githubAPI(ctx, c, http.MethodGet, path, nil)
		if err != nil {
			return toolErr(err)
		}
		var list []map[string]any
		_ = json.Unmarshal(raw, &list)
		out := make([]map[string]any, 0, len(list))
		for _, pr := range list {
			out = append(out, map[string]any{
				"number":     pr["number"],
				"title":      pr["title"],
				"state":      pr["state"],
				"draft":      pr["draft"],
				"user":       nestedString(pr, "user", "login"),
				"updated_at": pr["updated_at"],
				"html_url":   pr["html_url"],
			})
		}
		return nil, map[string]any{"count": len(out), "pulls": out}, nil
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "github_get_pull",
		Description: "读取指定 Pull Request 的详情与变更文件清单",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args issueNumberArgs) (*sdk.CallToolResult, any, error) {
		basePath := fmt.Sprintf("/repos/%s/%s/pulls/%d", url.PathEscape(args.Owner), url.PathEscape(args.Repo), args.Number)
		raw, err := s.githubAPI(ctx, c, http.MethodGet, basePath, nil)
		if err != nil {
			return toolErr(err)
		}
		var pr map[string]any
		_ = json.Unmarshal(raw, &pr)
		var files []map[string]any
		if fRaw, fErr := s.githubAPI(ctx, c, http.MethodGet, basePath+"/files?per_page=30", nil); fErr == nil {
			var rawFiles []map[string]any
			_ = json.Unmarshal(fRaw, &rawFiles)
			for _, f := range rawFiles {
				files = append(files, map[string]any{
					"filename":  f["filename"],
					"status":    f["status"],
					"additions": f["additions"],
					"deletions": f["deletions"],
					"patch":     clampBody(fmt.Sprintf("%v", f["patch"])),
				})
			}
		}
		return nil, map[string]any{
			"number":    pr["number"],
			"title":     pr["title"],
			"state":     pr["state"],
			"user":      nestedString(pr, "user", "login"),
			"body":      pr["body"],
			"additions": pr["additions"],
			"deletions": pr["deletions"],
			"html_url":  pr["html_url"],
			"files":     files,
		}, nil
	})

	type commitsArgs struct {
		Owner string `json:"owner" jsonschema:"仓库拥有者"`
		Repo  string `json:"repo" jsonschema:"仓库名"`
		Ref   string `json:"ref,omitempty" jsonschema:"分支名或 SHA，可选"`
		Limit int    `json:"limit,omitempty" jsonschema:"返回条数，默认 10"`
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "github_list_commits",
		Description: "查看 GitHub 仓库的最近提交记录",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args commitsArgs) (*sdk.CallToolResult, any, error) {
		limit := clampLimit(args.Limit, 10, 30)
		path := fmt.Sprintf("/repos/%s/%s/commits?per_page=%d", url.PathEscape(args.Owner), url.PathEscape(args.Repo), limit)
		if strings.TrimSpace(args.Ref) != "" {
			path += "&sha=" + url.QueryEscape(strings.TrimSpace(args.Ref))
		}
		raw, err := s.githubAPI(ctx, c, http.MethodGet, path, nil)
		if err != nil {
			return toolErr(err)
		}
		var list []map[string]any
		_ = json.Unmarshal(raw, &list)
		out := make([]map[string]any, 0, len(list))
		for _, item := range list {
			cm, _ := item["commit"].(map[string]any)
			author, _ := cm["author"].(map[string]any)
			sha, _ := item["sha"].(string)
			if len(sha) > 10 {
				sha = sha[:10]
			}
			out = append(out, map[string]any{
				"sha":     sha,
				"message": cm["message"],
				"author":  author["name"],
				"date":    author["date"],
			})
		}
		return nil, map[string]any{"count": len(out), "commits": out}, nil
	})

	type readFileArgs struct {
		Owner string `json:"owner" jsonschema:"仓库拥有者"`
		Repo  string `json:"repo" jsonschema:"仓库名"`
		Path  string `json:"path" jsonschema:"仓库内相对路径，如 README.md"`
		Ref   string `json:"ref,omitempty" jsonschema:"可选分支名或 Tag"`
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "github_read_file",
		Description: "读取指定 GitHub 仓库中的文本文件内容",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args readFileArgs) (*sdk.CallToolResult, any, error) {
		cleanPath := strings.TrimPrefix(strings.TrimSpace(args.Path), "/")
		endpoint := fmt.Sprintf("/repos/%s/%s/contents/%s", url.PathEscape(args.Owner), url.PathEscape(args.Repo), cleanPath)
		if strings.TrimSpace(args.Ref) != "" {
			endpoint += "?ref=" + url.QueryEscape(strings.TrimSpace(args.Ref))
		}
		raw, err := s.githubAPI(ctx, c, http.MethodGet, endpoint, nil)
		if err != nil {
			return toolErr(err)
		}
		var f struct {
			Name     string `json:"name"`
			Path     string `json:"path"`
			Size     int    `json:"size"`
			Encoding string `json:"encoding"`
			Content  string `json:"content"`
		}
		_ = json.Unmarshal(raw, &f)
		text := f.Content
		if f.Encoding == "base64" {
			cleaned := strings.ReplaceAll(f.Content, "\n", "")
			if dec, decErr := base64.StdEncoding.DecodeString(cleaned); decErr == nil {
				text = string(dec)
			}
		}
		return nil, map[string]any{"path": f.Path, "size": f.Size, "content": clampBody(text)}, nil
	})
}

func clampLimit(val, def, max int) int {
	if val <= 0 {
		return def
	}
	if val > max {
		return max
	}
	return val
}

func nestedString(m map[string]any, keys ...string) string {
	var cur any = m
	for _, k := range keys {
		obj, ok := cur.(map[string]any)
		if !ok {
			return ""
		}
		cur = obj[k]
	}
	s, _ := cur.(string)
	return s
}
