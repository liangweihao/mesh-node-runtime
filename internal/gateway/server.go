package gateway

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"mesh-node-runtime/internal/config"
	"mesh-node-runtime/internal/httpx"
	"mesh-node-runtime/internal/model"
	"mesh-node-runtime/internal/plugin"
	"mesh-node-runtime/internal/registry"
)

type Server struct {
	Cfg      *config.Config
	Host     *plugin.Host
	Store    *registry.Store
	Port     int
	WebDir   string
	MusicDir string
	mux      *http.ServeMux
}

func New(cfg *config.Config, host *plugin.Host, store *registry.Store, port int, webDir, musicDir string) *Server {
	s := &Server{
		Cfg: cfg, Host: host, Store: store, Port: port,
		WebDir: webDir, MusicDir: musicDir,
		mux: http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) Handler() http.Handler { return s.mux }

func (s *Server) routes() {
	s.mux.HandleFunc("/health", s.health)
	s.mux.HandleFunc("/v1/capabilities", s.capabilities)
	s.mux.HandleFunc("/api/tracks", s.tracks)

	if s.Cfg.Role == config.RoleRegistry || s.Cfg.Role == config.RoleBoth {
		s.mux.HandleFunc("/v1/heartbeat", s.heartbeat)
		s.mux.HandleFunc("/v1/nodes", s.nodes)
		s.mux.HandleFunc("/v1/nodes/", s.retire)
	}
	if s.Cfg.Role == config.RoleWorker || s.Cfg.Role == config.RoleBoth {
		s.Host.RegisterReady(s.mux)
	}

	if s.MusicDir != "" {
		_ = os.MkdirAll(s.MusicDir, 0o755)
		s.mux.Handle("/media/", http.StripPrefix("/media/", http.FileServer(http.Dir(s.MusicDir))))
	}
	if s.WebDir != "" {
		// Specific API routes above win; "/" serves the music page and other static files.
		s.mux.Handle("/", http.FileServer(http.Dir(s.WebDir)))
	}
}

type trackDTO struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

func (s *Server) tracks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.WriteJSON(w, http.StatusMethodNotAllowed, model.ErrorBody{Error: "method_not_allowed"})
		return
	}
	out := make([]trackDTO, 0)
	if s.MusicDir != "" {
		entries, err := os.ReadDir(s.MusicDir)
		if err == nil {
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				name := e.Name()
				ext := strings.ToLower(filepath.Ext(name))
				switch ext {
				case ".mp3", ".flac", ".wav", ".ogg", ".m4a", ".aac", ".opus":
				default:
					continue
				}
				base := strings.TrimSuffix(name, ext)
				out = append(out, trackDTO{
					Name: base,
					URL:  "/media/" + filepath.ToSlash(name),
				})
			}
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"tracks": out})
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.WriteJSON(w, http.StatusMethodNotAllowed, model.ErrorBody{Error: "method_not_allowed"})
		return
	}
	advertise := s.Cfg.AdvertiseHost
	if advertise == "" {
		advertise = s.Cfg.HostName
	}
	httpx.WriteJSON(w, http.StatusOK, model.HealthResponse{
		OK: true, Service: "mesh-node-runtime", APIVersion: config.APIVersion,
		Role: string(s.Cfg.Role), NodeID: s.Cfg.NodeID, Port: s.Port,
		HostName: s.Cfg.HostName, DisplayName: s.Cfg.DisplayName, AdvertiseHost: advertise,
	})
}

func (s *Server) capabilities(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.WriteJSON(w, http.StatusMethodNotAllowed, model.ErrorBody{Error: "method_not_allowed"})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, model.CapabilitiesResponse{
		NodeID: s.Cfg.NodeID, Capabilities: s.Host.Descriptors(),
	})
}

func (s *Server) heartbeat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.WriteJSON(w, http.StatusMethodNotAllowed, model.ErrorBody{Error: "method_not_allowed"})
		return
	}
	var req model.HeartbeatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.NodeID == "" {
		httpx.WriteJSON(w, http.StatusBadRequest, model.ErrorBody{Error: "bad_request", Detail: "nodeId required"})
		return
	}
	if err := s.Store.UpsertHeartbeat(req); err != nil {
		httpx.WriteJSON(w, http.StatusInternalServerError, model.ErrorBody{Error: "internal", Detail: err.Error()})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, model.HeartbeatResponse{
		Accepted: true, ServerTimeEpochMs: time.Now().UnixMilli(), ExpireAfterMs: s.Cfg.NodeExpireMs,
	})
}

func (s *Server) nodes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.WriteJSON(w, http.StatusMethodNotAllowed, model.ErrorBody{Error: "method_not_allowed"})
		return
	}
	list, err := s.Store.ListNodes()
	if err != nil {
		httpx.WriteJSON(w, http.StatusInternalServerError, model.ErrorBody{Error: "internal", Detail: err.Error()})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, model.NodesResponse{Nodes: list})
}

func (s *Server) retire(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		httpx.WriteJSON(w, http.StatusMethodNotAllowed, model.ErrorBody{Error: "method_not_allowed"})
		return
	}
	id := r.URL.Path[len("/v1/nodes/"):]
	if id == "" {
		httpx.WriteJSON(w, http.StatusBadRequest, model.ErrorBody{Error: "bad_request", Detail: "nodeId required"})
		return
	}
	ok, err := s.Store.Retire(id)
	if err != nil {
		httpx.WriteJSON(w, http.StatusInternalServerError, model.ErrorBody{Error: "internal", Detail: err.Error()})
		return
	}
	if !ok {
		httpx.WriteJSON(w, http.StatusNotFound, model.ErrorBody{Error: "not_found", Detail: id})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, model.ErrorBody{Error: "retired", Detail: id})
}

func PickPort(preferred int) (int, error) {
	for i := 0; i < config.PortFallbackCount; i++ {
		p := preferred + i
		ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(p)))
		if err != nil {
			continue
		}
		_ = ln.Close()
		return p, nil
	}
	return 0, fmt.Errorf("no free port in %d..%d", preferred, preferred+config.PortFallbackCount-1)
}
