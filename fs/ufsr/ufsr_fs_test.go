package ufsr

import (
	"os"
	"path/filepath"
	"testing"

	ufs "github.com/raidkon-world/unified-sdk-go/fs"
)

func TestFromFileMissingImage(t *testing.T) {
	if _, err := FromFile(filepath.Join(t.TempDir(), "missing.ufsr"), "", false); err == nil {
		t.Fatal("expected error for missing image file")
	}
}

func TestPHPImageCrossRead(t *testing.T) {
	img := filepath.Join(t.TempDir(), "app.ufsr")
	buildImageViaPHP(t, img, map[string]string{"hello.txt": "Hi\n"})

	u, err := FromFile(img, PackMount, false)
	if err != nil {
		t.Fatal(err)
	}
	got := u.GetContent(PackMount+"/hello.txt", nil)
	if got == nil || *got != "Hi\n" {
		t.Fatalf("content mismatch: %#v", got)
	}
	if h := pathHash("hello.txt", ReadIndexHeader(u.image, u.clusters, int(u.superblock.IndexPageOffset)).PathHashSeed); h == 0 {
		t.Fatal("path hash must be non-zero")
	}
	info := u.GetInfo(PackMount + "/hello.txt")
	if info == nil || !info.Exists() || !info.IsFile() {
		t.Fatal("file info mismatch")
	}
	it := u.Entities(PackMount)
	found := false
	for it.Next() {
		if cur := it.Current(); cur != nil && cur.String() == PackMount+"/hello.txt" {
			found = true
		}
	}
	if !found {
		t.Fatal("entities must list hello.txt")
	}
	s := u.Open(PackMount+"/hello.txt", "r", nil)
	if s == nil || string(s.Read(0)) != "Hi\n" {
		t.Fatal("open stream mismatch")
	}
	s.Close()
}

func TestExampleFixtureSuperblock(t *testing.T) {
	img := filepath.Join(t.TempDir(), "example.ufsr")
	if err := BuildExampleV2Image(img); err != nil {
		t.Fatal(err)
	}
	image, err := OpenImage(img, false)
	if err != nil {
		t.Fatal(err)
	}
	sb, err := ReadSuperblock(image)
	if err != nil {
		t.Fatal(err)
	}
	if sb.RootPageOffset != 0x0100003F || sb.ClustersLength != 7 || sb.Size != 0x01001470 {
		t.Fatalf("superblock mismatch: %+v", sb)
	}
	cl, err := ClustersFromImage(image, sb)
	if err != nil || cl.Serialize() != "1.4;2.4" {
		t.Fatalf("clusters mismatch: %v %q", err, cl.Serialize())
	}
}

func TestWireAndSuperblockRoundtrip(t *testing.T) {
	imgPath := filepath.Join(t.TempDir(), "sb.ufsr")
	image, err := OpenImage(imgPath, true)
	if err != nil {
		t.Fatal(err)
	}
	sb := Superblock{
		RootPageOffset:         4096,
		IndexPageOffset:        8192,
		ClustersLength:         64,
		FreeDirsClusterOffset:  16384,
		FreeFilesClusterOffset: 32768,
		Size:                   65536,
	}
	if err := sb.Write(image); err != nil {
		t.Fatal(err)
	}
	back, err := ReadSuperblock(image)
	if err != nil {
		t.Fatal(err)
	}
	if back.RootPageOffset != 4096 || back.Size != 65536 {
		t.Fatalf("superblock roundtrip mismatch: %+v", back)
	}
}

func TestWritableInitRegistryViaPHP(t *testing.T) {
	img := filepath.Join(t.TempDir(), "pack.ufsr")
	buildImageViaPHP(t, img, map[string]string{"a.txt": "A"})
	u, err := FromFile(img, PackMount, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := u.GetContent(PackMount+"/a.txt", nil); got == nil || *got != "A" {
		t.Fatalf("packed content mismatch: %v", got)
	}
}

func TestEntityIterator(t *testing.T) {
	e := ufs.NewEntity("/a")
	it := &entityIterator{items: []*ufs.Entity{&e}}
	if it.Current() != nil || !it.Next() || it.Current() == nil || it.Next() {
		t.Fatal("entityIterator mismatch")
	}
}

func TestReadOnlyGuards(t *testing.T) {
	img := filepath.Join(t.TempDir(), "app.ufsr")
	buildImageViaPHP(t, img, map[string]string{"hello.txt": "Hi\n"})
	u, err := FromFile(img, PackMount, false)
	if err != nil {
		t.Fatal(err)
	}
	if u.PutContent(PackMount+"/hello.txt", "x", nil) != nil {
		t.Fatal("write must be blocked when allowWrite=false")
	}
	if u.Open(PackMount+"/missing.txt", "r", nil) != nil {
		t.Fatal("open missing must be nil")
	}
}

func TestInternalPathHelpers(t *testing.T) {
	if normInternal("/vendor/foo.php") != "vendor/foo.php" {
		t.Fatal("norm mismatch")
	}
	if toInternal("/container/app", "/container/app/vendor/foo.php") != "vendor/foo.php" {
		t.Fatal("toInternal mismatch")
	}
	if fromInternal("/container/app", "vendor/foo.php") != "/container/app/vendor/foo.php" {
		t.Fatal("fromInternal mismatch")
	}
}

func TestPathHashStable(t *testing.T) {
	seed := uint64(99)
	if pathHash("a.php", seed) != pathHash("a.php", seed) {
		t.Fatal("hash must be stable")
	}
}

func TestPackRegistryGoFallback(t *testing.T) {
	img := filepath.Join(t.TempDir(), "go-pack.ufsr")
	if err := os.WriteFile(img, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	image, err := OpenImage(img, true)
	if err != nil {
		t.Fatal(err)
	}
	reg := &testRegistry{entries: []testEntry{{path: "", dir: true, mode: 0o755}}}
	var sb Superblock
	var cl ClustersBlock
	if err := packRegistryGo(image, reg, &sb, &cl); err != nil {
		t.Fatal(err)
	}
	if sb.RootPageOffset == 0 {
		t.Fatal("go packer must set root page")
	}
}

type testEntry struct {
	path string
	dir  bool
	file bool
	mode uint32
	size int64
}

type testRegistry struct {
	entries []testEntry
}

func (this *testRegistry) All() []ufs.RegistryEntry {
	out := make([]ufs.RegistryEntry, len(this.entries))
	for i := range this.entries {
		out[i] = this.entries[i]
	}
	return out
}

func (this testEntry) GetType() ufs.RegistryEntryType {
	if this.dir {
		return ufs.RegistryEntryDir
	}
	return ufs.RegistryEntryFile
}
func (this testEntry) GetPath() string     { return this.path }
func (this testEntry) GetUid() int         { return 0 }
func (this testEntry) GetGid() int         { return 0 }
func (this testEntry) GetMode() uint32     { return this.mode }
func (this testEntry) GetSizeBytes() int64 { return this.size }
func (this testEntry) IsDir() bool         { return this.dir }
func (this testEntry) IsFile() bool        { return this.file || !this.dir }
