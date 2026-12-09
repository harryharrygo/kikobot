package config

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultListenAddr  = "127.0.0.1:19090"
	DefaultIdleTimeout = 10 * time.Minute
	MinNodeMajor       = 22
	MinNodeMinor       = 19
)

// Config holds runtime settings and resolved filesystem paths for KikoBot.
type Config struct {
	ListenAddr  string
	DataDir     string
	RepoRoot    string
	WebDistDir  string
	NodeBin     string
	NodeVersion string
	NodeOK      bool
	NodeNote    string
	PiEntry     string
	PiOK        bool
	PiNote      string
	IdleTimeout time.Duration
}

// Load resolves configuration from environment variables and defaults.
func Load() (*Config, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("resolve home directory: %w", err)
	}
	dataDir := strings.TrimSpace(os.Getenv("KIKOBOT_DATA_DIR"))
	if dataDir == "" {
		dataDir = filepath.Join(home, ".kikobot")
	}
	dataDir, err = filepath.Abs(expandHome(dataDir, home))
	if err != nil {
		return nil, fmt.Errorf("resolve data directory: %w", err)
	}

	repoRoot := detectRepoRoot()
	listenAddr := strings.TrimSpace(os.Getenv("KIKOBOT_ADDR"))
	if listenAddr == "" {
		listenAddr = DefaultListenAddr
	}

	webDist := strings.TrimSpace(os.Getenv("KIKOBOT_WEB_DIST"))
	if webDist == "" && repoRoot != "" {
		webDist = filepath.Join(repoRoot, "web", "dist")
	}

	idleTimeout := DefaultIdleTimeout
	if raw := strings.TrimSpace(os.Getenv("KIKOBOT_PI_IDLE_TIMEOUT")); raw != "" {
		if parsed, parseErr := time.ParseDuration(raw); parseErr == nil && parsed >= 5*time.Second {
			idleTimeout = parsed
		}
	}

	cfg := &Config{
		ListenAddr:  listenAddr,
		DataDir:     dataDir,
		RepoRoot:    repoRoot,
		WebDistDir:  webDist,
		IdleTimeout: idleTimeout,
	}

	for _, dir := range []string{
		cfg.DataDir,
		cfg.WorkspacesDir(),
		cfg.GroupsDir(),
		cfg.SessionsDir(),
		cfg.SkillsDir(),
		cfg.RuntimeDir(),
	} {
		if mkErr := os.MkdirAll(dir, 0o755); mkErr != nil {
			return nil, fmt.Errorf("create data directory %s: %w", dir, mkErr)
		}
	}

	cfg.RefreshRuntime()
	return cfg, nil
}

func (c *Config) DBPath() string        { return filepath.Join(c.DataDir, "kikobot.db") }
func (c *Config) WorkspacesDir() string { return filepath.Join(c.DataDir, "workspaces") }
func (c *Config) GroupsDir() string     { return filepath.Join(c.DataDir, "groups") }
func (c *Config) SessionsDir() string   { return filepath.Join(c.DataDir, "sessions") }
func (c *Config) SkillsDir() string     { return filepath.Join(c.DataDir, "skills") }
func (c *Config) RuntimeDir() string    { return filepath.Join(c.DataDir, "runtime") }

func (c *Config) DefaultBotWorkDir(botID string) string {
	return filepath.Join(c.WorkspacesDir(), botID)
}

func (c *Config) DefaultGroupWorkDir(convID string) string {
	return filepath.Join(c.GroupsDir(), convID, "workspace")
}

// RefreshRuntime re-checks Node.js (>=22.19) and Pi CLI availability.
func (c *Config) RefreshRuntime() {
	c.NodeBin, c.NodeVersion, c.NodeOK, c.NodeNote = detectNode(c.DataDir, c.RepoRoot)
	c.PiEntry, c.PiOK, c.PiNote = detectPiEntry(c.DataDir, c.RepoRoot)
}

func expandHome(p, home string) string {
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home, p[2:])
	}
	return p
}

func detectRepoRoot() string {
	if env := strings.TrimSpace(os.Getenv("KIKOBOT_REPO_ROOT")); env != "" {
		if abs, err := filepath.Abs(env); err == nil {
			return abs
		}
	}
	candidates := []string{}
	if cwd, err := os.Getwd(); err == nil {
		candidates = append(candidates, cwd, filepath.Dir(cwd))
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates, dir, filepath.Dir(dir), filepath.Dir(filepath.Dir(dir)))
	}
	for _, dir := range candidates {
		if dir == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, "runtime", "package.json")); err == nil {
			return dir
		}
	}
	return ""
}

var semverPattern = regexp.MustCompile(`v?(\d+)\.(\d+)\.(\d+)`)

func parseNodeVersion(raw string) (major, minor int, normalized string, ok bool) {
	m := semverPattern.FindStringSubmatch(strings.TrimSpace(raw))
	if len(m) < 4 {
		return 0, 0, strings.TrimSpace(raw), false
	}
	maj, err1 := strconv.Atoi(m[1])
	min, err2 := strconv.Atoi(m[2])
	if err1 != nil || err2 != nil {
		return 0, 0, strings.TrimSpace(raw), false
	}
	return maj, min, fmt.Sprintf("v%s.%s.%s", m[1], m[2], m[3]), true
}

func versionAtLeast(major, minor, wantMajor, wantMinor int) bool {
	if major != wantMajor {
		return major > wantMajor
	}
	return minor >= wantMinor
}

func probeNodeBinary(bin string) (version string, ok bool) {
	if bin == "" {
		return "", false
	}
	if _, err := os.Stat(bin); err != nil {
		if resolved, lookErr := exec.LookPath(bin); lookErr == nil {
			bin = resolved
		} else {
			return "", false
		}
	}
	out, err := exec.Command(bin, "-v").CombinedOutput()
	if err != nil {
		return "", false
	}
	maj, min, norm, parsed := parseNodeVersion(string(out))
	if !parsed {
		return strings.TrimSpace(string(out)), false
	}
	return norm, versionAtLeast(maj, min, MinNodeMajor, MinNodeMinor)
}

func detectNode(dataDir, repoRoot string) (bin, version string, ok bool, note string) {
	candidates := []string{}
	if env := strings.TrimSpace(os.Getenv("KIKOBOT_NODE_BIN")); env != "" {
		candidates = append(candidates, env)
	}
	candidates = append(candidates, filepath.Join(dataDir, "runtime", "node", "bin", "node"))
	if repoRoot != "" {
		candidates = append(candidates, filepath.Join(repoRoot, ".runtime", "node", "bin", "node"))
	}
	if sysNode, err := exec.LookPath("node"); err == nil {
		candidates = append(candidates, sysNode)
	}

	var fallbackBin, fallbackVer string
	for _, cand := range candidates {
		if cand == "" {
			continue
		}
		ver, valid := probeNodeBinary(cand)
		if ver == "" {
			continue
		}
		if valid {
			return cand, ver, true, "Node.js 运行时就绪"
		}
		if fallbackBin == "" {
			fallbackBin, fallbackVer = cand, ver
		}
	}

	if fallbackBin != "" {
		return fallbackBin, fallbackVer, false, fmt.Sprintf("当前检测到 Node %s，Pi 1.5.2 需要 Node >= %d.%d（运行 ./start.sh 可自动在本地准备独立 Node 24，不影响系统环境）", fallbackVer, MinNodeMajor, MinNodeMinor)
	}
	return "", "", false, fmt.Sprintf("未找到 Node.js，Pi 1.5.2 需要 Node >= %d.%d（运行 ./start.sh 可自动安装本地运行时）", MinNodeMajor, MinNodeMinor)
}

func detectPiEntry(dataDir, repoRoot string) (entry string, ok bool, note string) {
	candidates := []string{}
	if env := strings.TrimSpace(os.Getenv("KIKOBOT_PI_ENTRY")); env != "" {
		candidates = append(candidates, env)
	}
	if env := strings.TrimSpace(os.Getenv("KIKOBOT_PI_BIN")); env != "" {
		candidates = append(candidates, env)
	}
	relCLI := filepath.Join("node_modules", "@earendil-works", "pi-coding-agent", "dist", "bundle", "cli.js")
	if repoRoot != "" {
		candidates = append(candidates, filepath.Join(repoRoot, "runtime", relCLI))
	}
	candidates = append(candidates, filepath.Join(dataDir, "runtime", relCLI))
	if piPath, err := exec.LookPath("pi"); err == nil {
		candidates = append(candidates, piPath)
	}

	for _, cand := range candidates {
		if cand == "" {
			continue
		}
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return cand, true, "Pi 1.5.2 原生 RPC 就绪"
		}
	}
	return "", false, "未找到 @earendil-works/pi-coding-agent（请在 runtime 目录运行 npm install 或执行 ./start.sh）"
}
