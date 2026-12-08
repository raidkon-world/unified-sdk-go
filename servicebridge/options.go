package servicebridge

import "github.com/raidkon-world/unified-sdk-go/stream"

// ServerOption configures NewServer.
type ServerOption struct {
	Socket string
	Stream stream.Interface
}

// ClientOption configures NewClient.
type ClientOption struct {
	Socket string
	Stream stream.Interface
}
