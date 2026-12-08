package protocol

// Data is a meta map with optional blob attachments resolved on decode.
type Data struct {
	Meta map[string]any
}

// MetaOnly builds Data with only a meta map.
func MetaOnly(m map[string]any) Data {
	if m == nil {
		m = map[string]any{}
	}
	return Data{Meta: m}
}

// WithBlob puts payload under key; large []byte are sent as out-of-band blobs on wire.
func WithBlob(key string, payload []byte) Data {
	return Data{Meta: map[string]any{key: payload}}
}

// ToBody returns the wire body map.
func (this Data) ToBody() map[string]any {
	if this.Meta == nil {
		return map[string]any{}
	}
	return this.Meta
}

// DataFromBody builds Data from decoded body.
func DataFromBody(body map[string]any) Data {
	if body == nil {
		body = map[string]any{}
	}
	return Data{Meta: body}
}
