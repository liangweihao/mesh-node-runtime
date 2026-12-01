package registry

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"mesh-node-runtime/internal/model"

	_ "modernc.org/sqlite"
)

type Store struct {
	db       *sql.DB
	expireMs int64
	mu       sync.Mutex
}

func Open(dataDir string, expireMs int64) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	dbPath := filepath.Join(dataDir, "registry.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetConnMaxLifetime(0)

	if _, err := db.Exec(`PRAGMA journal_mode=WAL;`); err != nil {
		_ = db.Close()
		return nil, err
	}
	if _, err := db.Exec(`
CREATE TABLE IF NOT EXISTS nodes (
  node_id TEXT PRIMARY KEY,
  display_name TEXT NOT NULL,
  host_hint TEXT,
  gateway_base_url TEXT NOT NULL,
  capabilities_json TEXT NOT NULL,
  seen_at_epoch_ms INTEGER NOT NULL
)`); err != nil {
		_ = db.Close()
		return nil, err
	}

	s := &Store{db: db, expireMs: expireMs}
	if err := s.migrateJSONIfPresent(filepath.Join(dataDir, "registry.json")); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.Close()
}

func (s *Store) UpsertHeartbeat(req model.HeartbeatRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := json.Marshal(req.Capabilities)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`
INSERT INTO nodes(node_id, display_name, host_hint, gateway_base_url, capabilities_json, seen_at_epoch_ms)
VALUES(?,?,?,?,?,?)
ON CONFLICT(node_id) DO UPDATE SET
  display_name=excluded.display_name,
  host_hint=excluded.host_hint,
  gateway_base_url=excluded.gateway_base_url,
  capabilities_json=excluded.capabilities_json,
  seen_at_epoch_ms=excluded.seen_at_epoch_ms
`, req.NodeID, req.DisplayName, nullIfEmpty(req.HostHint), req.GatewayBaseURL, string(raw), req.SentAtEpochMs)
	return err
}

func (s *Store) ListNodes() ([]model.NodeRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.Query(`
SELECT node_id, display_name, host_hint, gateway_base_url, capabilities_json, seen_at_epoch_ms
FROM nodes ORDER BY node_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	now := time.Now().UnixMilli()
	out := make([]model.NodeRecord, 0)
	for rows.Next() {
		var (
			rec  model.NodeRecord
			hint sql.NullString
			raw  string
		)
		if err := rows.Scan(&rec.NodeID, &rec.DisplayName, &hint, &rec.GatewayBaseURL, &raw, &rec.SeenAtEpochMs); err != nil {
			return nil, err
		}
		if hint.Valid {
			rec.HostHint = hint.String
		}
		_ = json.Unmarshal([]byte(raw), &rec.Capabilities)
		if rec.Capabilities == nil {
			rec.Capabilities = []model.CapabilityDescriptor{}
		}
		rec.Online = now-rec.SeenAtEpochMs <= s.expireMs
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (s *Store) Retire(nodeID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.Exec(`DELETE FROM nodes WHERE node_id=?`, nodeID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (s *Store) migrateJSONIfPresent(jsonPath string) error {
	raw, err := os.ReadFile(jsonPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var nodes map[string]model.NodeRecord
	if err := json.Unmarshal(raw, &nodes); err != nil {
		return err
	}
	for _, n := range nodes {
		caps := n.Capabilities
		if caps == nil {
			caps = []model.CapabilityDescriptor{}
		}
		b, _ := json.Marshal(caps)
		if _, err := s.db.Exec(`
INSERT INTO nodes(node_id, display_name, host_hint, gateway_base_url, capabilities_json, seen_at_epoch_ms)
VALUES(?,?,?,?,?,?)
ON CONFLICT(node_id) DO NOTHING
`, n.NodeID, n.DisplayName, nullIfEmpty(n.HostHint), n.GatewayBaseURL, string(b), n.SeenAtEpochMs); err != nil {
			return err
		}
	}
	_ = os.Rename(jsonPath, jsonPath+".migrated")
	return nil
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}
