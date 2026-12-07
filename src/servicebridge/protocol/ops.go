package protocol

const (
	OpConnHello      = "conn.hello"
	OpConnHelloAck   = "conn.hello.ack"
	OpMessageSend    = "message.send"
	OpMessageSendAck = "message.send.ack"
	OpCallInvoke     = "call.invoke"
	OpCallCancel     = "call.cancel"
	OpCallResolve    = "call.resolve"
	OpCallReject     = "call.reject"
	OpPing           = "ping"
	OpPong           = "pong"

	RoleClient = "client"
)
