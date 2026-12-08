package ufsr

import (
	"os"
	"testing"

	ufs "github.com/raidkon-world/unified-sdk-go/fs"
)

const flysystemFixture = "/var/www/zetep/zetep-workspace/server/module-data-bridge/php-crypt/tests/flysystem/stub-ufsr-prebin/app.ufsr"

func openWritableFlysystemFixture(t *testing.T) (*UfsrFs, string) {
	t.Helper()
	if _, err := os.Stat(flysystemFixture); err != nil {
		t.Skip("flysystem fixture missing")
	}
	tmp := t.TempDir() + "/app.ufsr"
	data, err := os.ReadFile(flysystemFixture)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		t.Fatal(err)
	}
	mount := "/container/app"
	u, err := FromFile(tmp, mount, true)
	if err != nil {
		t.Fatal(err)
	}
	return u, mount
}

func TestMkdirUnderLocalFlysystemFixture(t *testing.T) {
	u, mount := openWritableFlysystemFixture(t)
	path := mount + "/src/Local/test-root"
	ok := u.Mkdir(path, &ufs.DirOption{Recursive: true, Mode: 0o755})
	if ok == nil || !*ok {
		t.Fatalf("mkdir %s failed: %v", path, ok)
	}
	info := u.GetInfo(path)
	if info == nil || !info.Exists() || !info.IsDir() {
		t.Fatalf("mkdir succeeded but entry missing: %+v", info)
	}
}

func TestRenameFileUnderLocalFlysystemFixture(t *testing.T) {
	u, mount := openWritableFlysystemFixture(t)
	root := mount + "/src/Local/test-root"
	if ok := u.Mkdir(root, &ufs.DirOption{Recursive: true, Mode: 0o755}); ok == nil || !*ok {
		t.Fatalf("mkdir root failed: %v", ok)
	}
	src := root + "/move-me.txt"
	dst := root + "/moved.txt"
	if n := u.PutContent(src, "payload", nil); n == nil || *n != len("payload") {
		t.Fatalf("putContent failed: %v", n)
	}
	if ok := u.RenameTo(src, dst, nil); ok == nil || !*ok {
		t.Fatalf("rename failed: %v", ok)
	}
	if info := u.GetInfo(src); info != nil && info.Exists() {
		t.Fatal("source still exists after rename")
	}
	got := u.GetContent(dst, nil)
	if got == nil || *got != "payload" {
		t.Fatalf("destination content mismatch: %#v", got)
	}
}

func TestRenameFileOverwritesExistingDestination(t *testing.T) {
	u, mount := openWritableFlysystemFixture(t)
	root := mount + "/src/Local/test-root"
	if ok := u.Mkdir(root, &ufs.DirOption{Recursive: true, Mode: 0o755}); ok == nil || !*ok {
		t.Fatalf("mkdir root failed: %v", ok)
	}
	src := root + "/path.txt"
	dst := root + "/new-path.txt"
	if n := u.PutContent(src, "new contents", nil); n == nil {
		t.Fatal("putContent src failed")
	}
	if n := u.PutContent(dst, "contents", nil); n == nil {
		t.Fatal("putContent dst failed")
	}
	if ok := u.RenameTo(src, dst, nil); ok == nil || !*ok {
		t.Fatalf("rename with collision failed: %v", ok)
	}
	if info := u.GetInfo(src); info != nil && info.Exists() {
		t.Fatal("source still exists after overwrite rename")
	}
	got := u.GetContent(dst, nil)
	if got == nil || *got != "new contents" {
		t.Fatalf("destination content mismatch: %#v", got)
	}
}
