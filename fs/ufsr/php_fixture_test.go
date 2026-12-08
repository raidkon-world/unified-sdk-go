package ufsr

import (
	"os"
	"path/filepath"
	"testing"

	ufs "github.com/raidkon-world/unified-sdk-go/fs"
)

const defaultPHPFixture = "/var/www/zetep/zetep-workspace/server/module-data-bridge/php-crypt/tests/glob/stub-ufsr/app.ufsr"

func phpFixturePath() string {
	if override := os.Getenv("RAIDKON_UFSR_FIXTURE"); override != "" {
		return override
	}
	return defaultPHPFixture
}

func skipPHPFixture(t *testing.T) {
	t.Helper()
	if os.Getenv("SKIP_UFSR_FIXTURE") == "1" {
		t.Skip("SKIP_UFSR_FIXTURE=1")
	}
	path := phpFixturePath()
	if _, err := os.Stat(path); err != nil {
		t.Skipf("PHP UFSR fixture not found: %s", path)
	}
}

func TestPHPPackedUFSRCrossRead(t *testing.T) {
	skipPHPFixture(t)
	u, err := FromFile(phpFixturePath(), PackMount, false)
	if err != nil {
		t.Fatal(err)
	}
	mount := PackMount
	it := u.Entities(mount)
	var children []string
	for it.Next() {
		if cur := it.Current(); cur != nil {
			children = append(children, cur.String())
		}
	}
	if len(children) == 0 {
		t.Fatal("root directory must list entries from PHP-packed image")
	}
	var filePath string
	for _, p := range children {
		info := u.GetInfo(p)
		if info != nil && info.IsFile() {
			filePath = p
			break
		}
	}
	if filePath == "" {
		t.Fatal("expected at least one file in PHP-packed image")
	}
	content := u.GetContent(filePath, nil)
	if content == nil || len(*content) == 0 {
		t.Fatalf("file content must be readable: %s", filePath)
	}
	if rp := u.Realpath(filePath); rp == nil {
		t.Fatal("realpath must resolve fixture file")
	}
}

func TestWritableMutationsViaGoMutator(t *testing.T) {
	img := filepath.Join(t.TempDir(), "mut.ufsr")
	if err := os.WriteFile(img, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	u, err := FromFile(img, PackMount, true)
	if err != nil {
		t.Fatal(err)
	}
	reg := &testRegistry{entries: []testEntry{{path: "", dir: true, mode: 0o755}}}
	u.InitRegistryFiles(reg)

	path := PackMount + "/new.txt"
	n := u.PutContent(path, "go-write", nil)
	if n == nil || *n != len("go-write") {
		t.Fatalf("putContent mismatch: %v", n)
	}
	got := u.GetContent(path, nil)
	if got == nil || *got != "go-write" {
		t.Fatalf("read after write mismatch: %v", got)
	}
	if ok := u.SetChmod(path, 0o600); ok == nil || !*ok {
		t.Fatal("setChmod failed")
	}
	linkPath := PackMount + "/probe-link"
	if ok := u.SymlinkTo(linkPath, path); ok == nil || !*ok {
		t.Fatal("symlinkTo failed")
	}
	linkInfo := u.GetInfo(linkPath)
	if linkInfo == nil || !linkInfo.IsLink() {
		t.Fatal("symlink entry must be a link")
	}
	linkTarget := u.GetContent(linkPath, nil)
	if linkTarget == nil || *linkTarget != path {
		t.Fatalf("symlink payload mismatch: %v", linkTarget)
	}
	if ok := u.Unlink(linkPath, nil); ok == nil || !*ok {
		t.Fatal("unlink symlink failed")
	}
	recursive := true
	if ok := u.Mkdir(PackMount+"/sub", &ufs.DirOption{Recursive: recursive, Mode: 0o755}); ok == nil || !*ok {
		t.Fatal("mkdir failed")
	}
	if ok := u.Unlink(path, nil); ok == nil || !*ok {
		t.Fatal("unlink failed")
	}
	if u.GetContent(path, nil) != nil {
		t.Fatal("unlinked file must be gone")
	}
}

func TestHashAndDiskSpace(t *testing.T) {
	img := filepath.Join(t.TempDir(), "hash.ufsr")
	buildImageViaPHP(t, img, map[string]string{"x.txt": "abc"})
	u, err := FromFile(img, PackMount, false)
	if err != nil {
		t.Fatal(err)
	}
	h := u.Hash(PackMount+"/x.txt", "md5", nil)
	if h == nil || *h != "900150983cd24fb0d6963f7d28e17f72" {
		t.Fatalf("md5 mismatch: %v", h)
	}
	if u.DiskTotalSpace(PackMount) <= 0 || u.DiskFreeSpace(PackMount) < 0 {
		t.Fatal("disk space mismatch")
	}
}
