// Package config provides configuration management for remote installer settings,
// ported from installer/install_dev_tools/config.py.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

const (
	DefaultBranch   = "main"
	DefaultCacheDir = "~/.asi/cache/catalog-repo"

	// CatalogSourceLocal resolves the catalog from a local directory (the
	// binary's sibling catalog/ by default, or catalog.dir if set).
	CatalogSourceLocal = "local"
	// CatalogSourceRemote resolves the catalog by syncing catalog.dir (or,
	// if unset, the configured remote) into the cache directory.
	CatalogSourceRemote = "remote"
)

// Config holds the installer configuration.
type Config struct {
	Remote      Remote         `json:"remote"`
	CacheDir    string         `json:"cache_dir"`
	Catalog     Catalog        `json:"catalog"`
	AgentModels AgentModels    `json:"agent_models"`
	Gateway     Gateway        `json:"gateway"`
	LinkDocs    LinkDocsConfig `json:"link_docs"`
	Extra       map[string]any `json:"-"`
}

// LinkDocsConfig holds settings for the link-docs workflow.
type LinkDocsConfig struct {
	DevRoot          string   `json:"dev_root"`
	VaultPath        string   `json:"vault_path"`
	OutputDir        string   `json:"output_dir"`
	Extensions       []string `json:"extensions"`
	IncludeCodesight bool     `json:"include_codesight"`
	SkipRepos        []string `json:"skip_repos"`
}

// Gateway holds machine-local gateway toggle settings. Like AgentModels, this
// layer is never part of the catalog: it carries per-machine secrets (a
// machine-profile client key) that `asi gateway on/off` projects into the
// harness settings, so they apply only while gateway mode is on.
type Gateway struct {
	// ClaudeCustomHeaders is written to ANTHROPIC_CUSTOM_HEADERS when Claude
	// gateway mode is enabled and removed when it is disabled. Newline-separated
	// "Name: Value" pairs (Claude Code's format). Typical use: the llm-proxy
	// machine-profile key ("x-api-key: <MAIN_MACHINE_CLIENT_KEY>") that unlocks
	// profile-gated backends. It must never be set while gateway mode is off —
	// Claude Code would send it to api.anthropic.com directly — which is exactly
	// why it lives here instead of being hand-added to settings.json.
	ClaudeCustomHeaders string `json:"claude_custom_headers"`
}

// AgentModels holds the machine-local agent model override layer. It is never
// committed to the catalog: it lets one machine pin an agent to a different
// model than the catalog default without editing (and re-committing) the
// catalog itself.
type AgentModels struct {
	// Global applies to every agent that has no Agents entry and is not
	// listed in Exclude. Empty means "no global override".
	Global string `json:"global"`
	// Exclude lists agent IDs that Global must never touch — typically the
	// local-model fleet, which breaks if reassigned to a frontier model.
	Exclude []string `json:"exclude"`
	// Agents maps an agent ID to its model, and outranks Global.
	Agents map[string]string `json:"agents"`
}

// Remote holds remote repository settings.
type Remote struct {
	URL    string `json:"url"`
	Branch string `json:"branch"`
}

// Catalog holds catalog location settings.
type Catalog struct {
	// Source is "local" (default) or "remote".
	Source string `json:"source"`
	// Dir is an explicit local catalog directory override. When set, it
	// takes precedence over every other resolution rung.
	Dir string `json:"dir"`
}

// Dir returns the primary ASI config directory (~/.asi).
func Dir() string {
	return filepath.Join(homeDir(), ".asi")
}

// Path returns the ASI config file path (~/.asi/config.json).
func Path() string {
	return filepath.Join(Dir(), "config.json")
}

// Default returns a fresh Config with default values.
func Default() Config {
	return Config{
		Remote: Remote{
			URL:    "",
			Branch: DefaultBranch,
		},
		CacheDir: DefaultCacheDir,
		Catalog: Catalog{
			Source: CatalogSourceLocal,
			Dir:    "",
		},
		AgentModels: AgentModels{
			Global:  "",
			Exclude: []string{},
			Agents:  map[string]string{},
		},
		Gateway: Gateway{
			ClaudeCustomHeaders: "",
		},
		LinkDocs: LinkDocsConfig{
			DevRoot:          "",
			VaultPath:        "",
			OutputDir:        "",
			IncludeCodesight: false,
			SkipRepos:        nil,
		},
	}
}

var legacyWarned sync.Once

func legacyConfigPath() string {
	return filepath.Join(homeDir(), ".config", "bears-eat-beets", "config.json")
}

// Load reads config from path. When path does not exist and no explicit path
// was provided (empty string), it falls back to legacy locations with a
// one-time deprecation warning.
func Load(path string) (Config, error) {
	if path == "" {
		path = Path()
	}

	cfg := Default()

	// Try the primary path first.
	if pathExists(path) {
		data, err := os.ReadFile(path)
		if err != nil {
			return cfg, fmt.Errorf("read config: %w", err)
		}
		return mergeConfig(data)
	}

	// Primary is absent — probe legacy only when using the default path.
	// Explicit paths (non-default) do not trigger legacy fallback.
	if path == Path() {
		legacyPath := legacyConfigPath()
		if pathExists(legacyPath) {
			legacyWarned.Do(func() {
				fmt.Fprintf(os.Stderr, "[install] WARN: config not found at %s, reading from legacy location %s. This fallback will be removed in a future release.\n", Path(), legacyPath)
			})
			data, err := os.ReadFile(legacyPath)
			if err != nil {
				return cfg, fmt.Errorf("read legacy config: %w", err)
			}
			c, err := mergeConfig(data)
			if err != nil {
				// Malformed legacy config — return defaults silently.
				return Default(), nil
			}
			return c, nil
		}

		// Second legacy fallback.
		legacy2Path := filepath.Join(homeDir(), ".bears-eat-beets", "config.json")
		if pathExists(legacy2Path) {
			legacyWarned.Do(func() {
				fmt.Fprintf(os.Stderr, "[install] WARN: config not found at %s, reading from legacy location %s. This fallback will be removed in a future release.\n", Path(), legacy2Path)
			})
			data, err := os.ReadFile(legacy2Path)
			if err != nil {
				return cfg, fmt.Errorf("read legacy config: %w", err)
			}
			c, err := mergeConfig(data)
			if err != nil {
				return Default(), nil
			}
			return c, nil
		}
	}

	return cfg, nil
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func mergeConfig(data []byte) (Config, error) {
	cfg := Default()

	// Parse as map to preserve unknown fields.
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return cfg, fmt.Errorf("invalid config format: %w", err)
	}

	cfg.Extra = make(map[string]any)

	for key, val := range raw {
		switch key {
		case "remote":
			var r Remote
			if err := json.Unmarshal(val, &r); err == nil {
				cfg.Remote = r
			}
		case "cache_dir":
			var s string
			if err := json.Unmarshal(val, &s); err == nil {
				cfg.CacheDir = s
			}
		case "catalog":
			var c Catalog
			if err := json.Unmarshal(val, &c); err == nil {
				if c.Source == "" {
					c.Source = CatalogSourceLocal
				}
				cfg.Catalog = c
			}
		case "link_docs":
			var ld LinkDocsConfig
			if err := json.Unmarshal(val, &ld); err == nil {
				cfg.LinkDocs = ld
			}
		case "agent_models":
			var am AgentModels
			if err := json.Unmarshal(val, &am); err == nil {
				if am.Exclude == nil {
					am.Exclude = []string{}
				}
				if am.Agents == nil {
					am.Agents = map[string]string{}
				}
				cfg.AgentModels = am
			}
		case "gateway":
			var g Gateway
			if err := json.Unmarshal(val, &g); err == nil {
				cfg.Gateway = g
			}
		default:
			// Unmarshal raw JSON into a proper Go type for the any map.
			var v any
			if err := json.Unmarshal(val, &v); err == nil {
				cfg.Extra[key] = v
			} else {
				cfg.Extra[key] = val
			}
		}
	}

	return cfg, nil
}

// Save writes config to path with user-only permissions on Unix.
func Save(cfg Config, path string) (string, error) {
	if path == "" {
		path = Path()
	}

	// Normalize via merge.
	normalized := mergeConfigRaw(cfg)

	data, err := json.MarshalIndent(normalized, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshal config: %w", err)
	}
	data = append(data, '\n')

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create config dir: %w", err)
	}

	if err := os.WriteFile(path, data, 0o600); err != nil {
		return "", fmt.Errorf("write config: %w", err)
	}

	// Keep config private on Unix-like systems.
	if runtime.GOOS != "windows" {
		_ = os.Chmod(dir, 0o700)
		_ = os.Chmod(path, 0o600)
	}

	return path, nil
}

func mergeConfigRaw(cfg Config) map[string]any {
	result := map[string]any{
		"remote": map[string]any{
			"url":    cfg.Remote.URL,
			"branch": cfg.Remote.Branch,
		},
		"cache_dir": cfg.CacheDir,
		"catalog": map[string]any{
			"source": cfg.Catalog.Source,
			"dir":    cfg.Catalog.Dir,
		},
		"agent_models": map[string]any{
			"global":  cfg.AgentModels.Global,
			"exclude": nonNilStrings(cfg.AgentModels.Exclude),
			"agents":  nonNilStringMap(cfg.AgentModels.Agents),
		},
		"gateway": map[string]any{
			"claude_custom_headers": cfg.Gateway.ClaudeCustomHeaders,
		},
		"link_docs": map[string]any{
			"dev_root":          cfg.LinkDocs.DevRoot,
			"vault_path":        cfg.LinkDocs.VaultPath,
			"output_dir":        cfg.LinkDocs.OutputDir,
			"extensions":        nonNilStrings(cfg.LinkDocs.Extensions),
			"include_codesight": cfg.LinkDocs.IncludeCodesight,
			"skip_repos":        nonNilStrings(cfg.LinkDocs.SkipRepos),
		},
	}
	for k, v := range cfg.Extra {
		result[k] = v
	}
	return result
}

// SetRemoteURL updates the remote URL and persists config.
func SetRemoteURL(url string, path string) (string, error) {
	cfg, err := Load(path)
	if err != nil {
		return "", err
	}
	cfg.Remote.URL = url
	return Save(cfg, path)
}

// SetRemoteBranch updates the remote branch and persists config.
func SetRemoteBranch(branch string, path string) (string, error) {
	cfg, err := Load(path)
	if err != nil {
		return "", err
	}
	if branch == "" {
		cfg.Remote.Branch = DefaultBranch
	} else {
		cfg.Remote.Branch = branch
	}
	return Save(cfg, path)
}

// SetCatalogSource updates catalog.source ("local" or "remote") and persists config.
func SetCatalogSource(source string, path string) (string, error) {
	cfg, err := Load(path)
	if err != nil {
		return "", err
	}
	switch source {
	case CatalogSourceLocal, CatalogSourceRemote:
		cfg.Catalog.Source = source
	default:
		return "", fmt.Errorf("invalid catalog source %q: must be %q or %q", source, CatalogSourceLocal, CatalogSourceRemote)
	}
	return Save(cfg, path)
}

// SetCatalogDir updates catalog.dir (an explicit local catalog directory
// override) and persists config. Pass "" to clear the override.
func SetCatalogDir(dir string, path string) (string, error) {
	cfg, err := Load(path)
	if err != nil {
		return "", err
	}
	cfg.Catalog.Dir = dir
	return Save(cfg, path)
}

// nonNilStrings guarantees a JSON array (not null) on the wire.
func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

// nonNilStringMap guarantees a JSON object (not null) on the wire.
func nonNilStringMap(in map[string]string) map[string]string {
	if in == nil {
		return map[string]string{}
	}
	return in
}

// SetAgentModel pins one agent to a model in the local override layer and
// persists config. Model must already be validated by the caller.
func SetAgentModel(agentID, model string, path string) (string, error) {
	cfg, err := Load(path)
	if err != nil {
		return "", err
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return "", fmt.Errorf("agent id must be non-empty")
	}
	if cfg.AgentModels.Agents == nil {
		cfg.AgentModels.Agents = map[string]string{}
	}
	cfg.AgentModels.Agents[agentID] = strings.TrimSpace(model)
	return Save(cfg, path)
}

// UnsetAgentModel removes one agent's local pin and persists config. Removing
// an absent pin is not an error.
func UnsetAgentModel(agentID string, path string) (string, error) {
	cfg, err := Load(path)
	if err != nil {
		return "", err
	}
	delete(cfg.AgentModels.Agents, strings.TrimSpace(agentID))
	return Save(cfg, path)
}

// SetGlobalAgentModel updates the global local override and persists config.
// Pass "" to clear it.
func SetGlobalAgentModel(model string, path string) (string, error) {
	cfg, err := Load(path)
	if err != nil {
		return "", err
	}
	cfg.AgentModels.Global = strings.TrimSpace(model)
	return Save(cfg, path)
}

// SetGatewayClaudeCustomHeaders updates the headers `asi gateway on claude`
// projects into ANTHROPIC_CUSTOM_HEADERS, and persists config. Pass "" to
// clear (a subsequent `gateway on` or `gateway off` then scrubs the variable
// from the harness settings).
func SetGatewayClaudeCustomHeaders(value string, path string) (string, error) {
	cfg, err := Load(path)
	if err != nil {
		return "", err
	}
	cfg.Gateway.ClaudeCustomHeaders = strings.TrimSpace(value)
	return Save(cfg, path)
}

// SetAgentModelExclude replaces the list of agent IDs the global override must
// never touch, and persists config.
func SetAgentModelExclude(agentIDs []string, path string) (string, error) {
	cfg, err := Load(path)
	if err != nil {
		return "", err
	}
	out := make([]string, 0, len(agentIDs))
	for _, id := range agentIDs {
		if id = strings.TrimSpace(id); id != "" {
			out = append(out, id)
		}
	}
	cfg.AgentModels.Exclude = out
	return Save(cfg, path)
}

// ExpandedCacheDir resolves cache_dir to an absolute path.
func ExpandedCacheDir(cfg Config) string {
	cacheDir := cfg.CacheDir
	if cacheDir == "" {
		cacheDir = DefaultCacheDir
	}
	return expandTilde(cacheDir)
}

// ExpandedCatalogDir resolves catalog.dir to an absolute, tilde-expanded
// path. Returns "" when no explicit override is configured.
func ExpandedCatalogDir(cfg Config) string {
	if cfg.Catalog.Dir == "" {
		return ""
	}
	return expandTilde(cfg.Catalog.Dir)
}

func expandTilde(s string) string {
	if len(s) >= 2 && s[0] == '~' {
		home := homeDir()
		if home != "" {
			return filepath.Join(home, s[1:])
		}
	}
	return s
}

func homeDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}
