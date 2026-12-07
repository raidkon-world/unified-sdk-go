package servicebridge

import "raidkon/unified/stream"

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
