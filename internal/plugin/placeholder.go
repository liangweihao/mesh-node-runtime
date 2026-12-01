package plugin

import (
	"net/http"

	"mesh-node-runtime/internal/model"
)

type RelayTCPPlaceholder struct{}

func (p *RelayTCPPlaceholder) Descriptor() model.CapabilityDescriptor {
	return model.CapabilityDescriptor{
		ID: "relay.tcp", Version: "0", Mode: model.ModeBytePipe,
		Status: model.StatusPlaceholder, Summary: "字节管道中转占位（未实现）",
	}
}

func (p *RelayTCPPlaceholder) Register(mux *http.ServeMux) {}

type RealtimeWSPlaceholder struct{}

func (p *RealtimeWSPlaceholder) Descriptor() model.CapabilityDescriptor {
	return model.CapabilityDescriptor{
		ID: "rt.ws", Version: "0", Mode: model.ModeDuplexStream,
		Status: model.StatusPlaceholder, Summary: "双工实时流占位（未实现）",
	}
}

func (p *RealtimeWSPlaceholder) Register(mux *http.ServeMux) {}
