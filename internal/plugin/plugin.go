package plugin

import (
	"net/http"

	"mesh-node-runtime/internal/model"
)

type Plugin interface {
	Descriptor() model.CapabilityDescriptor
	Register(mux *http.ServeMux)
}

type Host struct {
	plugins []Plugin
}

func NewHost(plugins ...Plugin) *Host {
	return &Host{plugins: plugins}
}

func (h *Host) Descriptors() []model.CapabilityDescriptor {
	out := make([]model.CapabilityDescriptor, 0, len(h.plugins))
	for _, p := range h.plugins {
		out = append(out, p.Descriptor())
	}
	return out
}

func (h *Host) RegisterReady(mux *http.ServeMux) {
	for _, p := range h.plugins {
		if p.Descriptor().Status == model.StatusReady {
			p.Register(mux)
		}
	}
}
