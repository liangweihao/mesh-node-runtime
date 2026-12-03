package config

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	DefaultPort       = 9700
	PortFallbackCount = 5
	APIVersion        = 1
)

type Role string

const (
	RoleRegistry Role = "registry"
	RoleWorker   Role = "worker"
	RoleBoth     Role = "both"
)

type Config struct {
	Role                Role
	NodeID              string
	DisplayName         string
	HostName            string
	BindHost            string
	Port                int
	DataDir             string
	ResourceDir         string
	MusicDir            string
	HeartbeatIntervalMs int64
	NodeExpireMs        int64
	RegistryBaseURL     string
	AdvertiseHost       string
}

func Parse() (*Config, error) {
	role := flag.String("role", envOr("MESH_NODE_ROLE", "both"), "registry|worker|both")
	nodeID := flag.String("node-id", envOr("MESH_NODE_ID", ""), "stable node id")
	name := flag.String("name", envOr("MESH_NODE_NAME", ""), "display name")
	bind := flag.String("bind", envOr("MESH_NODE_BIND", "0.0.0.0"), "bind host")
	port := flag.Int("port", envInt("MESH_NODE_PORT", DefaultPort), "http port")
	dataDir := flag.String("data-dir", envOr("MESH_NODE_DATA", "data"), "data directory")
	resourceDir := flag.String("resource-dir", envOr("MESH_NODE_RESOURCE_DIR", defaultResourceDir()), "shared resource root (music etc.)")
	musicDir := flag.String("music-dir", envOr("MESH_NODE_MUSIC_DIR", ""), "music directory (default: <resource-dir>/music)")
	registry := flag.String("registry", envOr("MESH_NODE_REGISTRY", ""), "remote registry base url")
	advertise := flag.String("advertise-host", envOr("MESH_NODE_ADVERTISE_HOST", ""), "host advertised in heartbeat")
	flag.Parse()

	r := Role(strings.ToLower(strings.TrimSpace(*role)))
	switch r {
	case RoleRegistry, RoleWorker, RoleBoth:
	default:
		return nil, fmt.Errorf("unknown role %q", *role)
	}

	id := strings.TrimSpace(*nodeID)
	if id == "" {
		id = defaultNodeID()
	}
	hostName := strings.TrimSpace(envOr("MESH_NODE_HOST_NAME", ""))
	if hostName == "" {
		if h, err := os.Hostname(); err == nil {
			hostName = h
		}
	}
	display := strings.TrimSpace(*name)
	if display == "" {
		display = id
	}
	// Ensure display carries host name when still the generic default.
	if strings.EqualFold(display, "home-server") && hostName != "" &&
		!strings.Contains(strings.ToLower(display), strings.ToLower(hostName)) {
		display = fmt.Sprintf("%s@%s", display, hostName)
	}

	resDir := strings.TrimSpace(*resourceDir)
	musDir := strings.TrimSpace(*musicDir)
	if musDir == "" && resDir != "" {
		musDir = filepath.Join(resDir, "music")
	}

	cfg := &Config{
		Role:                r,
		NodeID:              id,
		DisplayName:         display,
		HostName:            hostName,
		BindHost:            *bind,
		Port:                *port,
		DataDir:             *dataDir,
		ResourceDir:         resDir,
		MusicDir:            musDir,
		HeartbeatIntervalMs: 10_000,
		NodeExpireMs:        45_000,
		RegistryBaseURL:     strings.TrimRight(strings.TrimSpace(*registry), "/"),
		AdvertiseHost:       strings.TrimSpace(*advertise),
	}
	if cfg.Role == RoleWorker && cfg.RegistryBaseURL == "" {
		return nil, fmt.Errorf("worker requires --registry http://<host>:9700")
	}
	if abs, err := filepath.Abs(cfg.DataDir); err == nil {
		cfg.DataDir = abs
	}
	if cfg.ResourceDir != "" {
		if abs, err := filepath.Abs(cfg.ResourceDir); err == nil {
			cfg.ResourceDir = abs
		}
	}
	if cfg.MusicDir != "" {
		if abs, err := filepath.Abs(cfg.MusicDir); err == nil {
			cfg.MusicDir = abs
		}
	}
	return cfg, nil
}

func defaultResourceDir() string {
	for _, c := range []string{`E:\Resource`, `e:\Resource`} {
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			return c
		}
	}
	return ""
}

func defaultNodeID() string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "node-local"
	}
	h = strings.ToLower(h)
	var b strings.Builder
	b.WriteString("node-")
	for _, r := range h {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	return b.String()
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	var n int
	_, err := fmt.Sscanf(v, "%d", &n)
	if err != nil {
		return fallback
	}
	return n
}
