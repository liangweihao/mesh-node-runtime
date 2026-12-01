package heartbeat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"mesh-node-runtime/internal/identity"
	"mesh-node-runtime/internal/model"
	"mesh-node-runtime/internal/registry"
)

type Loop struct {
	Identity       identity.Identity
	GatewayBaseURL string
	Capabilities   func() []model.CapabilityDescriptor
	Interval       time.Duration
	Local          *registry.Store
	RemoteBaseURL  string
	Client         *http.Client
}

func (l *Loop) Start(ctx context.Context) {
	if l.Client == nil {
		l.Client = &http.Client{Timeout: 5 * time.Second}
	}
	t := time.NewTicker(l.Interval)
	defer t.Stop()
	l.beat()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			l.beat()
		}
	}
}

func (l *Loop) beat() {
	req := model.HeartbeatRequest{
		NodeID:         l.Identity.NodeID,
		DisplayName:    l.Identity.DisplayName,
		GatewayBaseURL: l.GatewayBaseURL,
		HostHint:       l.Identity.HostHint,
		Capabilities:   l.Capabilities(),
		SentAtEpochMs:  time.Now().UnixMilli(),
	}
	if l.Local != nil {
		_ = l.Local.UpsertHeartbeat(req)
	}
	if l.RemoteBaseURL == "" {
		return
	}
	raw, _ := json.Marshal(req)
	httpReq, err := http.NewRequest(http.MethodPost, l.RemoteBaseURL+"/v1/heartbeat", bytes.NewReader(raw))
	if err != nil {
		fmt.Printf("[heartbeat] build request: %v\n", err)
		return
	}
	httpReq.Header.Set("Content-Type", "application/json; charset=utf-8")
	resp, err := l.Client.Do(httpReq)
	if err != nil {
		fmt.Printf("[heartbeat] remote failed: %v\n", err)
		return
	}
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		fmt.Printf("[heartbeat] remote HTTP %d\n", resp.StatusCode)
	}
}
