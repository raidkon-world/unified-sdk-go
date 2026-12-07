package servicebridge

import "fmt"

type ServiceBridgeError struct {
	Message string
}

func (this *ServiceBridgeError) Error() string {
	if this.Message == "" {
		return "service bridge error"
	}
	return this.Message
}

type SocketError struct{ ServiceBridgeError }
type ProtocolError struct{ ServiceBridgeError }

// CallRejectedError is returned when the remote rejects a call.
type CallRejectedError struct {
	Code    string
	Message string
	Meta    map[string]any
}

func (this *CallRejectedError) Error() string {
	if this.Message != "" {
		return this.Message
	}
	return fmt.Sprintf("call rejected: %s", this.Code)
}
