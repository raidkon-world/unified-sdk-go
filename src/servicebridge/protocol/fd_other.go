//go:build !linux

package protocol

import "net"

func tryReadBlobFDFrame(r net.Conn) (uint32, []byte, bool, error) {
	_ = r
	return 0, nil, false, nil
}
