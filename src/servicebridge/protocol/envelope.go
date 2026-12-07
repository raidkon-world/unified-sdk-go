package protocol

// Envelope is a v2 control frame payload (MessagePack).
type Envelope struct {
	V    int            `msgpack:"v"`
	Op   string         `msgpack:"op"`
	Conn string         `msgpack:"conn"`
	Req  uint64         `msgpack:"req"`
	Body map[string]any `msgpack:"body"`
}
