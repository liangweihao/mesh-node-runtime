package model

type CapabilityMode string

const (
	ModeRequestResponse CapabilityMode = "REQUEST_RESPONSE"
	ModeBytePipe        CapabilityMode = "BYTE_PIPE"
	ModeDuplexStream    CapabilityMode = "DUPLEX_STREAM"
)

type CapabilityStatus string

const (
	StatusReady       CapabilityStatus = "READY"
	StatusPlaceholder CapabilityStatus = "PLACEHOLDER"
	StatusDisabled    CapabilityStatus = "DISABLED"
)

type CapabilityDescriptor struct {
	ID      string           `json:"id"`
	Version string           `json:"version"`
	Mode    CapabilityMode   `json:"mode"`
	Status  CapabilityStatus `json:"status"`
	Summary string           `json:"summary"`
}

type NodeRecord struct {
	NodeID         string                 `json:"nodeId"`
	DisplayName    string                 `json:"displayName"`
	HostHint       string                 `json:"hostHint,omitempty"`
	GatewayBaseURL string                 `json:"gatewayBaseUrl"`
	Capabilities   []CapabilityDescriptor `json:"capabilities"`
	SeenAtEpochMs  int64                  `json:"seenAtEpochMs"`
	Online         bool                   `json:"online"`
}

type HeartbeatRequest struct {
	NodeID         string                 `json:"nodeId"`
	DisplayName    string                 `json:"displayName"`
	GatewayBaseURL string                 `json:"gatewayBaseUrl"`
	HostHint       string                 `json:"hostHint,omitempty"`
	Capabilities   []CapabilityDescriptor `json:"capabilities"`
	SentAtEpochMs  int64                  `json:"sentAtEpochMs"`
}

type HeartbeatResponse struct {
	Accepted         bool  `json:"accepted"`
	ServerTimeEpochMs int64 `json:"serverTimeEpochMs"`
	ExpireAfterMs    int64 `json:"expireAfterMs"`
}

type EchoRequest struct {
	Message string `json:"message"`
}

type EchoResponse struct {
	NodeID     string `json:"nodeId"`
	Echo       string `json:"echo"`
	Capability string `json:"capability"`
	AtEpochMs  int64  `json:"atEpochMs"`
}

type HealthResponse struct {
	OK            bool   `json:"ok"`
	Service       string `json:"service"`
	APIVersion    int    `json:"apiVersion"`
	Role          string `json:"role"`
	NodeID        string `json:"nodeId"`
	HostName      string `json:"hostName,omitempty"`
	DisplayName   string `json:"displayName,omitempty"`
	AdvertiseHost string `json:"advertiseHost,omitempty"`
	Port          int    `json:"port"`
}

type ErrorBody struct {
	Error  string `json:"error"`
	Detail string `json:"detail,omitempty"`
}

type NodesResponse struct {
	Nodes []NodeRecord `json:"nodes"`
}

type CapabilitiesResponse struct {
	NodeID       string                 `json:"nodeId"`
	Capabilities []CapabilityDescriptor `json:"capabilities"`
}
