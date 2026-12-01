package plugin

import (
	"encoding/json"
	"net/http"
	"time"

	"mesh-node-runtime/internal/httpx"
	"mesh-node-runtime/internal/model"
)

type EchoPlugin struct {
	NodeID string
}

func (p *EchoPlugin) Descriptor() model.CapabilityDescriptor {
	return model.CapabilityDescriptor{
		ID:      "api.echo",
		Version: "1",
		Mode:    model.ModeRequestResponse,
		Status:  model.StatusReady,
		Summary: "Q3A 首刀：request-response echo",
	}
}

func (p *EchoPlugin) Register(mux *http.ServeMux) {
	mux.HandleFunc("/v1/api/echo", p.handle)
}

func (p *EchoPlugin) handle(w http.ResponseWriter, r *http.Request) {
	msg := "ping"
	switch r.Method {
	case http.MethodGet:
		if q := r.URL.Query().Get("message"); q != "" {
			msg = q
		}
	case http.MethodPost:
		var body model.EchoRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err == nil && body.Message != "" {
			msg = body.Message
		}
	default:
		httpx.WriteJSON(w, http.StatusMethodNotAllowed, model.ErrorBody{Error: "method_not_allowed"})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, model.EchoResponse{
		NodeID:     p.NodeID,
		Echo:       msg,
		Capability: "api.echo",
		AtEpochMs:  time.Now().UnixMilli(),
	})
}
