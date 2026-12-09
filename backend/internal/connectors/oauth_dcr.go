package connectors

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/unrealm-ai/kikobot/backend/internal/store"
)

type oauthServerMetadata struct {
	Issuer                string   `json:"issuer"`
	AuthorizationEndpoint string   `json:"authorization_endpoint"`
	TokenEndpoint         string   `json:"token_endpoint"`
	RegistrationEndpoint  string   `json:"registration_endpoint"`
	ScopesSupported       []string `json:"scopes_supported"`
}

func generatePKCE() (verifier, challenge string) {
	var b [32]byte
	_, _ = rand.Read(b[:])
	verifier = base64.RawURLEncoding.EncodeToString(b[:])
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	return verifier, challenge
}

// discoverMCPOAuth resolves RFC 9728 protected-resource metadata and RFC 8414 authorization-server metadata.
func (s *Service) discoverMCPOAuth(ctx context.Context, mcpURL string) (oauthServerMetadata, string, error) {
	u, err := url.Parse(strings.TrimSpace(mcpURL))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return oauthServerMetadata{}, "", fmt.Errorf("无效的 MCP URL: %s", mcpURL)
	}
	origin := u.Scheme + "://" + u.Host
	authServerBase := origin
	var defaultScope string

	// 1. Try RFC 9728 Protected Resource Metadata (path-qualified first, then root).
	prmCandidates := []string{}
	cleanPath := strings.TrimRight(u.Path, "/")
	if cleanPath != "" {
		prmCandidates = append(prmCandidates, origin+"/.well-known/oauth-protected-resource"+cleanPath)
	}
	prmCandidates = append(prmCandidates, origin+"/.well-known/oauth-protected-resource")
	for _, prmURL := range prmCandidates {
		var prm struct {
			AuthorizationServers []string `json:"authorization_servers"`
			ScopesSupported      []string `json:"scopes_supported"`
		}
		if s.getJSON(ctx, prmURL, &prm) == nil && len(prm.AuthorizationServers) > 0 {
			authServerBase = strings.TrimRight(prm.AuthorizationServers[0], "/")
			if len(prm.ScopesSupported) > 0 {
				defaultScope = strings.Join(prm.ScopesSupported, " ")
			}
			break
		}
	}

	// 2. Fetch RFC 8414 Authorization Server Metadata (with OpenID fallback).
	asCandidates := []string{
		authServerBase + "/.well-known/oauth-authorization-server",
		authServerBase + "/.well-known/openid-configuration",
	}
	if au, parseErr := url.Parse(authServerBase); parseErr == nil && au.Path != "" && au.Path != "/" {
		asOrigin := au.Scheme + "://" + au.Host
		asCandidates = append([]string{
			asOrigin + "/.well-known/oauth-authorization-server" + au.Path,
		}, asCandidates...)
	}

	var meta oauthServerMetadata
	for _, asURL := range asCandidates {
		if s.getJSON(ctx, asURL, &meta) == nil && meta.AuthorizationEndpoint != "" && meta.TokenEndpoint != "" {
			if defaultScope == "" && len(meta.ScopesSupported) > 0 {
				defaultScope = strings.Join(meta.ScopesSupported, " ")
			}
			return meta, defaultScope, nil
		}
	}
	return oauthServerMetadata{}, "", fmt.Errorf("无法从 %s 发现 OAuth 授权元数据", mcpURL)
}

func (s *Service) getJSON(ctx context.Context, target string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 256*1024)).Decode(out)
}

// dynamicRegisterClient performs RFC 7591 Dynamic Client Registration as a public PKCE client.
func (s *Service) dynamicRegisterClient(ctx context.Context, regEndpoint, redirectURI string) (clientID, clientSecret string, err error) {
	if regEndpoint == "" {
		return "", "", errors.New("该服务未提供动态客户端注册 (DCR) 接口")
	}
	payload := map[string]any{
		"client_name":                "KikoBot Local",
		"redirect_uris":              []string{redirectURI},
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, regEndpoint, bytes.NewReader(body))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("动态注册 OAuth 客户端失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("动态注册返回 HTTP %d: %s", resp.StatusCode, clampBody(string(raw)))
	}
	var regResp struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	}
	if err := json.Unmarshal(raw, &regResp); err != nil || regResp.ClientID == "" {
		return "", "", errors.New("动态注册未返回有效 client_id")
	}
	return regResp.ClientID, regResp.ClientSecret, nil
}

// ensureRemoteOAuthToken returns a valid Bearer access token for a remote OAuth MCP connector,
// refreshing transparently with refresh_token when near expiry.
func (s *Service) ensureRemoteOAuthToken(ctx context.Context, c *store.Connector) (string, error) {
	token := strings.TrimSpace(c.Secrets["access_token"])
	expiryStr := strings.TrimSpace(c.Secrets["token_expiry"])
	if token != "" && (expiryStr == "" || !tokenExpiringSoon(expiryStr)) {
		return token, nil
	}
	refresh := strings.TrimSpace(c.Secrets["refresh_token"])
	tokenEndpoint := strings.TrimSpace(c.Config["token_endpoint"])
	clientID := strings.TrimSpace(c.Config["client_id"])
	clientSecret := strings.TrimSpace(c.Secrets["client_secret"])
	if refresh == "" || tokenEndpoint == "" || clientID == "" {
		if token != "" {
			return token, nil
		}
		return "", errors.New("该连接器尚未完成浏览器登录授权，请在连接器中心点击「一键登录」")
	}

	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refresh)
	form.Set("client_id", clientID)
	if clientSecret != "" {
		form.Set("client_secret", clientSecret)
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, tokenEndpoint, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		if token != "" {
			return token, nil
		}
		return "", fmt.Errorf("刷新 OAuth Token 失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode >= 300 {
		if token != "" {
			return token, nil
		}
		return "", fmt.Errorf("刷新 OAuth Token 返回 HTTP %d: %s", resp.StatusCode, clampBody(string(raw)))
	}
	var tok struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
	}
	if err := json.Unmarshal(raw, &tok); err != nil || tok.AccessToken == "" {
		if token != "" {
			return token, nil
		}
		return "", errors.New("刷新响应缺少 access_token")
	}
	updates := map[string]string{"access_token": tok.AccessToken}
	if tok.RefreshToken != "" {
		updates["refresh_token"] = tok.RefreshToken
	}
	if tok.ExpiresIn > 0 {
		exp := time.Now().UTC().Add(time.Duration(tok.ExpiresIn) * time.Second).Format(time.RFC3339)
		updates["token_expiry"] = exp
		c.Secrets["token_expiry"] = exp
	}
	c.Secrets["access_token"] = tok.AccessToken
	_ = s.store.UpdateConnectorRuntimeSecrets(c.ID, updates, c.AccountLabel, "connected", "")
	return tok.AccessToken, nil
}

func tokenExpiringSoon(rfc3339 string) bool {
	exp, err := time.Parse(time.RFC3339, rfc3339)
	if err != nil {
		return false
	}
	return time.Until(exp) < 2*time.Minute
}

// proxyRemoteOAuthMCP forwards Streamable HTTP MCP traffic from Pi to the remote OAuth MCP server
// with an always-fresh Bearer token (never writing OAuth tokens into mcp.json).
func (s *Service) proxyRemoteOAuthMCP(w http.ResponseWriter, r *http.Request, c store.Connector, targetURL string) {
	token, err := s.ensureRemoteOAuthToken(r.Context(), &c)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnauthorized)
		return
	}
	var bodyBytes []byte
	if r.Body != nil {
		bodyBytes, _ = io.ReadAll(io.LimitReader(r.Body, 8<<20))
	}
	upReq, err := http.NewRequestWithContext(r.Context(), r.Method, targetURL, bytes.NewReader(bodyBytes))
	if err != nil {
		http.Error(w, "invalid remote MCP URL", http.StatusBadGateway)
		return
	}
	for _, h := range []string{"Content-Type", "Accept", "Mcp-Session-Id", "Mcp-Protocol-Version", "Last-Event-ID"} {
		if v := r.Header.Get(h); v != "" {
			upReq.Header.Set(h, v)
		}
	}
	upReq.Header.Set("Authorization", "Bearer "+token)

	// Use a streaming-friendly client without short total timeout for SSE MCP streams.
	proxyClient := &http.Client{Timeout: 90 * time.Second}
	resp, err := proxyClient.Do(upReq)
	if err != nil {
		http.Error(w, "remote MCP unreachable: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer func() { _ = resp.Body.Close() }()

	for _, h := range []string{"Content-Type", "Mcp-Session-Id", "Mcp-Protocol-Version", "Cache-Control"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	flusher, canFlush := w.(http.Flusher)
	buf := make([]byte, 32*1024)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			_, _ = w.Write(buf[:n])
			if canFlush {
				flusher.Flush()
			}
		}
		if readErr != nil {
			break
		}
	}
}
