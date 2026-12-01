package identity

import (
	"os"
	"strings"
)

type Identity struct {
	NodeID      string
	DisplayName string
	HostHint    string
}

func Resolve(nodeID, displayName string) Identity {
	hint := strings.TrimSpace(os.Getenv("TAILSCALE_HOSTNAME"))
	if hint == "" {
		if h, err := os.Hostname(); err == nil {
			hint = h
		}
	}
	return Identity{
		NodeID:      nodeID,
		DisplayName: displayName,
		HostHint:    hint,
	}
}
