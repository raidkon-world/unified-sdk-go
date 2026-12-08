package protocol

import (
	"bytes"
	"net"
	"testing"

	"github.com/vmihailenco/msgpack/v5"
)

func TestConnEnvelopeRoundtrip(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()

	done := make(chan error, 1)
	go func() {
		c := NewConn(b)
		err := c.WriteEnvelope(OpConnHello, "", 0, map[string]any{"role": RoleClient})
		done <- err
	}()

	c := NewConn(a)
	env, err := c.ReadEnvelope()
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if env.V != 2 || env.Op != OpConnHello {
		t.Fatalf("unexpected envelope: %+v", env)
	}
	if env.Body["role"] != RoleClient {
		t.Fatalf("role: %v", env.Body["role"])
	}
}

func TestConnInlineBlobRoundtrip(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()

	inline := bytes.Repeat([]byte("a"), 1024)
	go func() {
		c := NewConn(b)
		_ = c.WriteEnvelope(OpCallInvoke, "c1", 1, map[string]any{"data": inline})
	}()

	c := NewConn(a)
	env, err := c.ReadEnvelope()
	if err != nil {
		t.Fatal(err)
	}
	got, ok := env.Body["data"].([]byte)
	if !ok {
		t.Fatalf("expected []byte, got %T", env.Body["data"])
	}
	if !bytes.Equal(got, inline) {
		t.Fatalf("inline blob mismatch")
	}
}

func TestConnLargeBlobStreamRoundtrip(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()

	large := bytes.Repeat([]byte{0xab}, BlobInlineMax+1)
	go func() {
		c := NewConn(b)
		_ = c.WriteEnvelope(OpCallResolve, "c1", 9, map[string]any{"payload": large})
	}()

	c := NewConn(a)
	env, err := c.ReadEnvelope()
	if err != nil {
		t.Fatal(err)
	}
	got, ok := env.Body["payload"].([]byte)
	if !ok {
		t.Fatalf("expected []byte, got %T", env.Body["payload"])
	}
	if !bytes.Equal(got, large) {
		t.Fatalf("large blob mismatch: len %d vs %d", len(got), len(large))
	}
}

func TestConnUnknownFrameType(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()

	go func() {
		_ = writeFrame(b, 0xff, []byte("x"))
		_ = writeFrame(b, FrameCtrl, mustPack(t, Envelope{V: 2, Op: OpPing, Body: map[string]any{}}))
	}()

	c := NewConn(a)
	_, err := c.ReadEnvelope()
	if err == nil || err.Error() == "" {
		t.Fatalf("expected unknown frame error, got %v", err)
	}
}

func mustPack(t *testing.T, env Envelope) []byte {
	t.Helper()
	raw, err := msgpack.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
