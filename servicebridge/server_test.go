package servicebridge_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/raidkon-world/unified-sdk-go/async"
	"github.com/raidkon-world/unified-sdk-go/servicebridge/protocol"
	"github.com/raidkon-world/unified-sdk-go/servicebridge"
)

func TestGoClientServerSendCall(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(dir, "svc.sock")

	server, err := servicebridge.NewServer(servicebridge.ServerOption{Socket: sock})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()

	server.OnEvent(func(ev servicebridge.Event) {
		switch e := ev.(type) {
		case *servicebridge.EventNewMessage:
			if v, ok := e.Data().Meta["ping"].(string); !ok || v != "pong" {
				t.Errorf("unexpected message: %v", e.Data().Meta)
			}
		case *servicebridge.EventNewCall:
			if mod, _ := e.Data().Meta["module"].(string); mod == "echo" {
				_ = e.Resolve(protocol.MetaOnly(map[string]any{"ok": true}))
			}
		}
	})
	go func() { _, _ = async.Await(server.Loop(500)) }()

	time.Sleep(50 * time.Millisecond)

	client, err := servicebridge.NewClient(servicebridge.ClientOption{Socket: sock})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	ok, err := async.Await(client.Send(protocol.MetaOnly(map[string]any{"ping": "pong"})))
	if err != nil || !ok {
		t.Fatalf("send: ok=%v err=%v", ok, err)
	}

	res, err := async.Await(client.Call(protocol.MetaOnly(map[string]any{"module": "echo"})))
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := res.Meta["ok"].(bool); !v {
		t.Fatalf("call result: %v", res.Meta)
	}
}

func TestGoClientCallCancel(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(dir, "svc.sock")

	server, err := servicebridge.NewServer(servicebridge.ServerOption{Socket: sock})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()

	server.OnEvent(func(ev servicebridge.Event) {
		if e, ok := ev.(*servicebridge.EventNewCall); ok {
			time.Sleep(200 * time.Millisecond)
			if e.IsCanceled() {
				return
			}
			_ = e.Resolve(protocol.MetaOnly(nil))
		}
	})
	go func() { _, _ = async.Await(server.Loop(500)) }()

	time.Sleep(50 * time.Millisecond)
	client, err := servicebridge.NewClient(servicebridge.ClientOption{Socket: sock})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	p := client.Call(protocol.MetaOnly(map[string]any{"slow": true}))
	time.Sleep(50 * time.Millisecond)
	p.Cancel()
	_, err = async.Await(p)
	if err == nil {
		t.Fatal("expected cancel error")
	}
}

func TestMain(m *testing.M) {
	os.Exit(m.Run())
}
