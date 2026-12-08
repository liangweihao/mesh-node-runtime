package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"mesh-node-runtime/internal/config"
	"mesh-node-runtime/internal/gateway"
	"mesh-node-runtime/internal/heartbeat"
	"mesh-node-runtime/internal/identity"
	"mesh-node-runtime/internal/plugin"
	"mesh-node-runtime/internal/registry"
)

func main() {
	if hasHelp(os.Args[1:]) {
		printHelp()
		return
	}
	cfg, err := config.Parse()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config: %v\n", err)
		os.Exit(2)
	}

	port, err := gateway.PickPort(cfg.Port)
	if err != nil {
		fmt.Fprintf(os.Stderr, "no free port near %d: %v\n", cfg.Port, err)
		os.Exit(1)
	}

	id := identity.Resolve(cfg.NodeID, cfg.DisplayName)
	advertiseHost := cfg.AdvertiseHost
	if advertiseHost == "" {
		advertiseHost = preferHost()
	}
	gatewayBaseURL := fmt.Sprintf("http://%s:%d", advertiseHost, port)

	var store *registry.Store
	needsRegistry := cfg.Role == config.RoleRegistry || cfg.Role == config.RoleBoth
	needsWorker := cfg.Role == config.RoleWorker || cfg.Role == config.RoleBoth
	if needsRegistry {
		store, err = registry.Open(cfg.DataDir, cfg.NodeExpireMs)
		if err != nil {
			fmt.Fprintf(os.Stderr, "registry: %v\n", err)
			os.Exit(1)
		}
		defer store.Close()
	}

	webDir := resolveSibling("web")
	musicDir := cfg.MusicDir
	if musicDir == "" {
		musicDir = resolveSibling("music")
	}
	if err := os.MkdirAll(musicDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "music dir: %v\n", err)
		os.Exit(1)
	}
	ssrScriptsDir := filepath.Join(cfg.ResourceDir, "ssr-scripts")
	if cfg.ResourceDir == "" {
		ssrScriptsDir = resolveSibling("ssr-scripts")
	}
	if err := os.MkdirAll(ssrScriptsDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "ssr-scripts dir: %v\n", err)
		os.Exit(1)
	}

	var plugins []plugin.Plugin
	if needsWorker {
		plugins = append(plugins,
			&plugin.EchoPlugin{NodeID: id.NodeID},
			&plugin.SsrScriptsPlugin{NodeID: id.NodeID, ScriptsDir: ssrScriptsDir},
			&plugin.RelayTCPPlaceholder{},
			&plugin.RealtimeWSPlaceholder{},
		)
	}
	host := plugin.NewHost(plugins...)
	srv := gateway.New(cfg, host, store, port, webDir, musicDir)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var remote string
	switch cfg.Role {
	case config.RoleWorker:
		remote = cfg.RegistryBaseURL
	case config.RoleBoth:
		remote = cfg.RegistryBaseURL
	}
	go (&heartbeat.Loop{
		Identity:       id,
		GatewayBaseURL: gatewayBaseURL,
		Capabilities:   host.Descriptors,
		Interval:       time.Duration(cfg.HeartbeatIntervalMs) * time.Millisecond,
		Local:          store,
		RemoteBaseURL:  remote,
	}).Start(ctx)

	httpSrv := &http.Server{
		Addr:              net.JoinHostPort(cfg.BindHost, strconv.Itoa(port)),
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	fmt.Printf(`mesh-node-runtime starting (go)
  role        = %s
  nodeId      = %s
  displayName = %s
  hostHint    = %s
  bind        = %s
  advertise   = %s
  dataDir     = %s
  resourceDir = %s
  webDir      = %s
  musicDir    = %s
  ssrScripts  = %s
  listen UI   = %s/
  portFamily  = %d+
`, cfg.Role, id.NodeID, id.DisplayName, id.HostHint,
		httpSrv.Addr, gatewayBaseURL, cfg.DataDir, cfg.ResourceDir, webDir, musicDir, ssrScriptsDir, gatewayBaseURL, config.DefaultPort)

	go func() {
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
		<-ch
		fmt.Println("shutting down…")
		cancel()
		shutdownCtx, c := context.WithTimeout(context.Background(), 3*time.Second)
		defer c()
		_ = httpSrv.Shutdown(shutdownCtx)
	}()

	if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		fmt.Fprintf(os.Stderr, "server: %v\n", err)
		os.Exit(1)
	}
}

func preferHost() string {
	if h, err := os.Hostname(); err == nil && h != "" {
		return h
	}
	return "127.0.0.1"
}

func resolveSibling(name string) string {
	candidates := []string{name}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "..", name))
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), name))
	}
	if wd, err := os.Getwd(); err == nil {
		candidates = append([]string{filepath.Join(wd, name)}, candidates...)
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			abs, err := filepath.Abs(c)
			if err == nil {
				return abs
			}
			return c
		}
	}
	return name
}

func hasHelp(args []string) bool {
	for _, a := range args {
		if a == "-h" || a == "--help" {
			return true
		}
	}
	return false
}

func printHelp() {
	fmt.Print(`mesh-node-runtime — Tailscale 网格节点运行时（Go · 低内存常驻）

Usage:
  mesh-node.exe --role both
  mesh-node.exe --role registry --port 9700 --name home-server
  mesh-node.exe --role worker --registry http://home-pc:9700 --name studio

Options:
  --role registry|worker|both
  --node-id --name --port --bind --data-dir
  --resource-dir  (default E:\Resource if exists)
  --music-dir     (default <resource-dir>/music)
  --registry --advertise-host

Env:
  MESH_NODE_ID / MESH_NODE_NAME / MESH_NODE_PORT / MESH_NODE_DATA
  MESH_NODE_RESOURCE_DIR / MESH_NODE_MUSIC_DIR
  MESH_NODE_REGISTRY / MESH_NODE_BIND / MESH_NODE_ADVERTISE_HOST
  TAILSCALE_HOSTNAME

First capability:
  GET  /v1/api/echo?message=hi
  POST /v1/api/echo  {"message":"hi"}

SSR scripts:
  POST /v1/ssr/scripts/publish
  GET  /v1/ssr/scripts
  GET  /v1/ssr/scripts/{id}/download?version=
  GET  /v1/ssr/scripts/{id}/releases

Control:
  GET  /health
  GET  /v1/capabilities
  GET  /v1/nodes
  POST /v1/heartbeat
  DELETE /v1/nodes/{id}
`)
}
