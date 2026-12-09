package connectors

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/unrealm-ai/kikobot/backend/internal/store"
)

func TestCatalogAndOAuthURLs(t *testing.T) {
	cat := Catalog()
	seen := map[string]bool{}
	for _, p := range cat {
		seen[p.Provider] = true
	}
	for _, want := range []string{"gmail", "github", "notion", "linear", "sentry", "atlassian", "slack", "email", "tavily", "exa", "stock", "feishu", "amap"} {
		if !seen[want] {
			t.Fatalf("missing provider %q in catalog", want)
		}
	}

	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	svc := NewService(st, "127.0.0.1:19090")

	// Save product-level Google OAuth App ONCE, then Gmail connector needs zero per-connector credentials!
	if _, err := st.SaveOAuthApp("google", "global-google-client", "global-google-secret", false); err != nil {
		t.Fatalf("save google oauth app: %v", err)
	}
	gmailConn, err := st.CreateConnector(store.ConnectorInput{
		Provider: "gmail",
		Name:     "我的 Gmail",
		AuthMode: "oauth",
	})
	if err != nil {
		t.Fatalf("create gmail connector: %v", err)
	}
	authURL, err := svc.StartOAuth(context.Background(), gmailConn, "http://127.0.0.1:19090")
	if err != nil {
		t.Fatalf("start gmail oauth: %v", err)
	}
	if !strings.Contains(authURL, "accounts.google.com/o/oauth2/v2/auth") || !strings.Contains(authURL, "global-google-client") || !strings.Contains(authURL, "code_challenge=") {
		t.Fatalf("unexpected gmail auth url: %s", authURL)
	}
}

func TestMCPOAuthDCRAndPKCEFlow(t *testing.T) {
	var srvURL string
	mockOAuth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/oauth-protected-resource":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"resource":              srvURL + "/mcp",
				"authorization_servers": []string{srvURL},
				"scopes_supported":      []string{"read", "write"},
			})
		case "/.well-known/oauth-authorization-server":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer":                 srvURL,
				"authorization_endpoint": srvURL + "/authorize",
				"token_endpoint":         srvURL + "/token",
				"registration_endpoint":  srvURL + "/register",
			})
		case "/register":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"client_id": "dcr_client_123",
			})
		case "/token":
			_ = r.ParseForm()
			if r.Form.Get("client_id") != "dcr_client_123" || r.Form.Get("code_verifier") == "" {
				http.Error(w, "invalid pkce", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "dcr_access_tok",
				"refresh_token": "dcr_refresh_tok",
				"expires_in":    3600,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockOAuth.Close()
	srvURL = mockOAuth.URL

	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	svc := NewService(st, "127.0.0.1:19090")

	asMeta, scope, err := svc.discoverMCPOAuth(context.Background(), srvURL+"/mcp")
	if err != nil || asMeta.RegistrationEndpoint != srvURL+"/register" || scope != "read write" {
		t.Fatalf("unexpected discovery: meta=%+v scope=%q err=%v", asMeta, scope, err)
	}
	cid, _, err := svc.dynamicRegisterClient(context.Background(), asMeta.RegistrationEndpoint, "http://127.0.0.1:19090/api/connectors/oauth/callback")
	if err != nil || cid != "dcr_client_123" {
		t.Fatalf("unexpected DCR result: cid=%q err=%v", cid, err)
	}
}

func TestGitHubConnectorAndMCPBridge(t *testing.T) {
	mockGH := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer ghp_mock_token" {
			http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/user":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"login":        "octokiko",
				"name":         "Octo Kiko",
				"public_repos": 12,
			})
		case "/user/repos":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"full_name": "octokiko/kikobot", "language": "Go", "stargazers_count": 99},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockGH.Close()

	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	svc := NewService(st, "127.0.0.1:19090")

	conn, err := st.CreateConnector(store.ConnectorInput{
		Provider: "github",
		Name:     "我的 GitHub",
		AuthMode: "pat",
		Config:   map[string]string{"api_base": mockGH.URL},
		Secrets:  map[string]string{"token": "ghp_mock_token"},
	})
	if err != nil {
		t.Fatalf("create github connector: %v", err)
	}

	// Secret must be masked in SecretPreviews and Kiko should be auto-bound by default.
	if conn.SecretPreviews["token"] == "ghp_mock_token" || conn.SecretPreviews["token"] == "" {
		t.Fatalf("expected masked token preview, got %q", conn.SecretPreviews["token"])
	}
	if len(conn.BotIDs) != 1 || conn.BotIDs[0] != store.DefaultKikoBotID {
		t.Fatalf("expected Kiko auto-bound, got %+v", conn.BotIDs)
	}

	// Connectivity test should return verified GitHub login.
	testRes := svc.Test(context.Background(), conn)
	if !testRes.OK || !strings.Contains(testRes.AccountLabel, "@octokiko") {
		t.Fatalf("expected github test OK with @octokiko, got %+v", testRes)
	}

	// Verify MCP bridge rejects unauthorized callers.
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp/connectors/{id}", svc.ServeMCP)
	unauthReq := httptest.NewRequest(http.MethodPost, "/mcp/connectors/"+conn.ID, strings.NewReader(`{}`))
	unauthRec := httptest.NewRecorder()
	mux.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthorized MCP call, got %d", unauthRec.Code)
	}

	// Verify MCP tools/call invokes github_list_repos cleanly.
	callBody, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "github_list_repos",
			"arguments": map[string]any{"limit": 5},
		},
	})
	req := httptest.NewRequest(http.MethodPost, "/mcp/connectors/"+conn.ID, bytes.NewReader(callBody))
	req.Header.Set("Authorization", "Bearer "+svc.InternalToken())
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 from MCP bridge, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "octokiko/kikobot") {
		t.Fatalf("expected repo full_name in MCP tool response, got: %s", rec.Body.String())
	}
}

func TestParseRFC822ChineseMIME(t *testing.T) {
	raw := "From: =?UTF-8?B?5byg5LiJ?= <zhangsan@example.com>\r\n" +
		"Subject: =?UTF-8?B?5ZGo5oql5rGH5oC7?=\r\n" +
		"Content-Type: text/plain; charset=UTF-8\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\n" +
		"5L2g5aW977yM6L+Z5piv5rWL6K+V6YKu5Lu25q2j5paH44CC"
	detail, err := parseRFC822Message("42", raw)
	if err != nil {
		t.Fatalf("parse RFC822: %v", err)
	}
	if detail.Subject != "周报汇总" || !strings.Contains(detail.From, "张三") || !strings.Contains(detail.Body, "测试邮件正文") {
		t.Fatalf("unexpected decoded MIME detail: %+v", detail)
	}
}
