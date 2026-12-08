package plugin

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"mesh-node-runtime/internal/httpx"
	"mesh-node-runtime/internal/model"
)

// SsrScriptsPlugin — ScreenSoundRec 剧本发布 / 列表 / 下载。
// 落盘：<ScriptsDir>/{id}/meta.json · releases/{version}.py · releases.jsonl
type SsrScriptsPlugin struct {
	NodeID     string
	ScriptsDir string
	mu         sync.Mutex
}

func (p *SsrScriptsPlugin) Descriptor() model.CapabilityDescriptor {
	return model.CapabilityDescriptor{
		ID:      "api.ssr.scripts",
		Version: "1",
		Mode:    model.ModeRequestResponse,
		Status:  model.StatusReady,
		Summary: "SSR 剧本发布 / 已发布列表 / 下载 / 发布记录",
	}
}

func (p *SsrScriptsPlugin) Register(mux *http.ServeMux) {
	mux.HandleFunc("/v1/ssr/scripts/publish", p.handlePublish)
	mux.HandleFunc("/v1/ssr/scripts", p.handleList)
	mux.HandleFunc("/v1/ssr/scripts/", p.handleScriptSub)
}

type publishRequest struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Notes   string   `json:"notes"`
	Tags    []string `json:"tags"`
	Version int      `json:"version"`
	Source  string   `json:"source"`
	File    string   `json:"file"`
}

type scriptMeta struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Notes         string   `json:"notes"`
	Tags          []string `json:"tags"`
	LatestVersion int      `json:"latestVersion"`
	File          string   `json:"file,omitempty"`
	UpdatedAtMs   int64    `json:"updatedAtMs"`
}

type releaseRecord struct {
	Version     int      `json:"version"`
	Name        string   `json:"name"`
	Notes       string   `json:"notes"`
	Tags        []string `json:"tags"`
	File        string   `json:"file,omitempty"`
	PublishedAt int64    `json:"publishedAtMs"`
	SourceBytes int      `json:"sourceBytes"`
}

var idSafe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

func (p *SsrScriptsPlugin) root() (string, error) {
	dir := strings.TrimSpace(p.ScriptsDir)
	if dir == "" {
		return "", fmt.Errorf("scripts dir empty")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

func (p *SsrScriptsPlugin) handlePublish(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.WriteJSON(w, http.StatusMethodNotAllowed, model.ErrorBody{Error: "method_not_allowed"})
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		httpx.WriteJSON(w, http.StatusBadRequest, model.ErrorBody{Error: "bad_request", Detail: "read body"})
		return
	}
	var req publishRequest
	if err := json.Unmarshal(body, &req); err != nil {
		httpx.WriteJSON(w, http.StatusBadRequest, model.ErrorBody{Error: "bad_request", Detail: "json"})
		return
	}
	req.ID = strings.TrimSpace(req.ID)
	req.Name = strings.TrimSpace(req.Name)
	req.Source = strings.ReplaceAll(req.Source, "\r\n", "\n")
	if !idSafe.MatchString(req.ID) {
		httpx.WriteJSON(w, http.StatusBadRequest, model.ErrorBody{Error: "bad_request", Detail: "id"})
		return
	}
	if req.Name == "" {
		req.Name = req.ID
	}
	if strings.TrimSpace(req.Source) == "" {
		httpx.WriteJSON(w, http.StatusBadRequest, model.ErrorBody{Error: "bad_request", Detail: "source empty"})
		return
	}
	if req.Version < 1 {
		req.Version = 1
	}
	if req.Tags == nil {
		req.Tags = []string{}
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	root, err := p.root()
	if err != nil {
		httpx.WriteJSON(w, http.StatusInternalServerError, model.ErrorBody{Error: "internal", Detail: err.Error()})
		return
	}
	scriptDir := filepath.Join(root, req.ID)
	releasesDir := filepath.Join(scriptDir, "releases")
	if err := os.MkdirAll(releasesDir, 0o755); err != nil {
		httpx.WriteJSON(w, http.StatusInternalServerError, model.ErrorBody{Error: "internal", Detail: err.Error()})
		return
	}

	metaPath := filepath.Join(scriptDir, "meta.json")
	meta, _ := readMeta(metaPath)
	if meta.ID == "" {
		meta.ID = req.ID
	}
	if req.Version <= meta.LatestVersion {
		req.Version = meta.LatestVersion + 1
	}

	pyPath := filepath.Join(releasesDir, fmt.Sprintf("%d.py", req.Version))
	if err := os.WriteFile(pyPath, []byte(req.Source), 0o644); err != nil {
		httpx.WriteJSON(w, http.StatusInternalServerError, model.ErrorBody{Error: "internal", Detail: err.Error()})
		return
	}
	// 最新副本，方便直接打开
	_ = os.WriteFile(filepath.Join(scriptDir, "latest.py"), []byte(req.Source), 0o644)

	now := time.Now().UnixMilli()
	meta.Name = req.Name
	meta.Notes = req.Notes
	meta.Tags = req.Tags
	meta.LatestVersion = req.Version
	meta.File = req.File
	meta.UpdatedAtMs = now
	if err := writeJSON(metaPath, meta); err != nil {
		httpx.WriteJSON(w, http.StatusInternalServerError, model.ErrorBody{Error: "internal", Detail: err.Error()})
		return
	}

	rec := releaseRecord{
		Version:     req.Version,
		Name:        req.Name,
		Notes:       req.Notes,
		Tags:        req.Tags,
		File:        req.File,
		PublishedAt: now,
		SourceBytes: len(req.Source),
	}
	if err := appendJSONL(filepath.Join(scriptDir, "releases.jsonl"), rec); err != nil {
		httpx.WriteJSON(w, http.StatusInternalServerError, model.ErrorBody{Error: "internal", Detail: err.Error()})
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"id":      meta.ID,
		"version": meta.LatestVersion,
		"meta":    meta,
		"release": rec,
	})
}

func (p *SsrScriptsPlugin) handleList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.WriteJSON(w, http.StatusMethodNotAllowed, model.ErrorBody{Error: "method_not_allowed"})
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	root, err := p.root()
	if err != nil {
		httpx.WriteJSON(w, http.StatusInternalServerError, model.ErrorBody{Error: "internal", Detail: err.Error()})
		return
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		httpx.WriteJSON(w, http.StatusInternalServerError, model.ErrorBody{Error: "internal", Detail: err.Error()})
		return
	}
	out := make([]scriptMeta, 0)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		meta, err := readMeta(filepath.Join(root, e.Name(), "meta.json"))
		if err != nil || meta.ID == "" {
			continue
		}
		out = append(out, meta)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdatedAtMs == out[j].UpdatedAtMs {
			return out[i].ID < out[j].ID
		}
		return out[i].UpdatedAtMs > out[j].UpdatedAtMs
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"scripts": out})
}

func (p *SsrScriptsPlugin) handleScriptSub(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/v1/ssr/scripts/")
	path = strings.Trim(path, "/")
	parts := strings.Split(path, "/")
	if len(parts) < 1 || parts[0] == "" {
		httpx.WriteJSON(w, http.StatusNotFound, model.ErrorBody{Error: "not_found"})
		return
	}
	id := parts[0]
	if !idSafe.MatchString(id) {
		httpx.WriteJSON(w, http.StatusBadRequest, model.ErrorBody{Error: "bad_request", Detail: "id"})
		return
	}
	if len(parts) == 1 {
		switch r.Method {
		case http.MethodDelete:
			p.handleDeleteScript(w, r, id)
		case http.MethodGet:
			p.handleMeta(w, r, id)
		default:
			httpx.WriteJSON(w, http.StatusMethodNotAllowed, model.ErrorBody{Error: "method_not_allowed"})
		}
		return
	}
	switch parts[1] {
	case "download":
		p.handleDownload(w, r, id)
	case "releases":
		if len(parts) >= 3 && r.Method == http.MethodDelete {
			ver, err := strconv.Atoi(parts[2])
			if err != nil || ver < 1 {
				httpx.WriteJSON(w, http.StatusBadRequest, model.ErrorBody{Error: "bad_request", Detail: "version"})
				return
			}
			p.handleDeleteRelease(w, r, id, ver)
			return
		}
		p.handleReleases(w, r, id)
	default:
		httpx.WriteJSON(w, http.StatusNotFound, model.ErrorBody{Error: "not_found"})
	}
}

func (p *SsrScriptsPlugin) handleMeta(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		httpx.WriteJSON(w, http.StatusMethodNotAllowed, model.ErrorBody{Error: "method_not_allowed"})
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	root, err := p.root()
	if err != nil {
		httpx.WriteJSON(w, http.StatusInternalServerError, model.ErrorBody{Error: "internal", Detail: err.Error()})
		return
	}
	meta, err := readMeta(filepath.Join(root, id, "meta.json"))
	if err != nil || meta.ID == "" {
		httpx.WriteJSON(w, http.StatusNotFound, model.ErrorBody{Error: "not_found", Detail: id})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, meta)
}

func (p *SsrScriptsPlugin) handleDeleteScript(w http.ResponseWriter, r *http.Request, id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	root, err := p.root()
	if err != nil {
		httpx.WriteJSON(w, http.StatusInternalServerError, model.ErrorBody{Error: "internal", Detail: err.Error()})
		return
	}
	dir := filepath.Join(root, id)
	if _, err := os.Stat(dir); err != nil {
		httpx.WriteJSON(w, http.StatusNotFound, model.ErrorBody{Error: "not_found", Detail: id})
		return
	}
	if err := os.RemoveAll(dir); err != nil {
		httpx.WriteJSON(w, http.StatusInternalServerError, model.ErrorBody{Error: "internal", Detail: err.Error()})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "deleted": id})
}

func (p *SsrScriptsPlugin) handleDeleteRelease(w http.ResponseWriter, r *http.Request, id string, ver int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	root, err := p.root()
	if err != nil {
		httpx.WriteJSON(w, http.StatusInternalServerError, model.ErrorBody{Error: "internal", Detail: err.Error()})
		return
	}
	scriptDir := filepath.Join(root, id)
	metaPath := filepath.Join(scriptDir, "meta.json")
	meta, err := readMeta(metaPath)
	if err != nil || meta.ID == "" {
		httpx.WriteJSON(w, http.StatusNotFound, model.ErrorBody{Error: "not_found", Detail: id})
		return
	}
	pyPath := filepath.Join(scriptDir, "releases", fmt.Sprintf("%d.py", ver))
	_ = os.Remove(pyPath)

	// 重写 releases.jsonl，去掉该版本
	path := filepath.Join(scriptDir, "releases.jsonl")
	raw, _ := os.ReadFile(path)
	kept := make([]releaseRecord, 0)
	latest := 0
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var rec releaseRecord
		if json.Unmarshal([]byte(line), &rec) != nil {
			continue
		}
		if rec.Version == ver {
			continue
		}
		kept = append(kept, rec)
		if rec.Version > latest {
			latest = rec.Version
		}
	}
	_ = os.WriteFile(path, nil, 0o644)
	for _, rec := range kept {
		_ = appendJSONL(path, rec)
	}
	meta.LatestVersion = latest
	meta.UpdatedAtMs = time.Now().UnixMilli()
	if latest > 0 {
		if data, err := os.ReadFile(filepath.Join(scriptDir, "releases", fmt.Sprintf("%d.py", latest))); err == nil {
			_ = os.WriteFile(filepath.Join(scriptDir, "latest.py"), data, 0o644)
		}
	} else {
		_ = os.Remove(filepath.Join(scriptDir, "latest.py"))
	}
	_ = writeJSON(metaPath, meta)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"ok": true, "id": id, "deletedVersion": ver, "latestVersion": latest,
	})
}

func (p *SsrScriptsPlugin) handleDownload(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		httpx.WriteJSON(w, http.StatusMethodNotAllowed, model.ErrorBody{Error: "method_not_allowed"})
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	root, err := p.root()
	if err != nil {
		httpx.WriteJSON(w, http.StatusInternalServerError, model.ErrorBody{Error: "internal", Detail: err.Error()})
		return
	}
	meta, err := readMeta(filepath.Join(root, id, "meta.json"))
	if err != nil || meta.ID == "" {
		httpx.WriteJSON(w, http.StatusNotFound, model.ErrorBody{Error: "not_found", Detail: id})
		return
	}
	ver := meta.LatestVersion
	if q := strings.TrimSpace(r.URL.Query().Get("version")); q != "" {
		n, err := strconv.Atoi(q)
		if err != nil || n < 1 {
			httpx.WriteJSON(w, http.StatusBadRequest, model.ErrorBody{Error: "bad_request", Detail: "version"})
			return
		}
		ver = n
	}
	pyPath := filepath.Join(root, id, "releases", fmt.Sprintf("%d.py", ver))
	data, err := os.ReadFile(pyPath)
	if err != nil {
		httpx.WriteJSON(w, http.StatusNotFound, model.ErrorBody{Error: "not_found", Detail: fmt.Sprintf("%s@%d", id, ver)})
		return
	}
	w.Header().Set("Content-Type", "text/x-python; charset=utf-8")
	w.Header().Set("X-Ssr-Id", id)
	w.Header().Set("X-Ssr-Version", strconv.Itoa(ver))
	w.Header().Set("X-Ssr-Name", meta.Name)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (p *SsrScriptsPlugin) handleReleases(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		httpx.WriteJSON(w, http.StatusMethodNotAllowed, model.ErrorBody{Error: "method_not_allowed"})
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	root, err := p.root()
	if err != nil {
		httpx.WriteJSON(w, http.StatusInternalServerError, model.ErrorBody{Error: "internal", Detail: err.Error()})
		return
	}
	path := filepath.Join(root, id, "releases.jsonl")
	raw, err := os.ReadFile(path)
	if err != nil {
		httpx.WriteJSON(w, http.StatusNotFound, model.ErrorBody{Error: "not_found", Detail: id})
		return
	}
	recs := make([]releaseRecord, 0)
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var rec releaseRecord
		if json.Unmarshal([]byte(line), &rec) == nil {
			recs = append(recs, rec)
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"id": id, "releases": recs})
}

func readMeta(path string) (scriptMeta, error) {
	var m scriptMeta
	b, err := os.ReadFile(path)
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return m, err
	}
	return m, nil
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

func appendJSONL(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(b, '\n'))
	return err
}
