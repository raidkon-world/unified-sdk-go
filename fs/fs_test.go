package fs

import (
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/raidkon-world/unified-sdk-go/stream"
)

type fakeFs struct {
	lastPath string
	lastDest string
	lastData string

	contentVal string
	openVal    stream.Interface
	hashVal    string
	realpath   string
	info       EntityInfo
	entities   []*Entity
}

func (this *fakeFs) GetRootDir() string { return "/fake" }
func (this *fakeFs) IsOwn(path string) bool {
	this.lastPath = path
	return true
}
func (this *fakeFs) Entities(path string) PathIterator {
	this.lastPath = path
	return &sliceIterator{items: this.entities}
}
func (this *fakeFs) ClearCache(path string)          { this.lastPath = path }
func (this *fakeFs) GetInfo(path string) *EntityInfo { this.lastPath = path; return &this.info }
func (this *fakeFs) GetContent(path string, option *ReadOption) *string {
	_ = option
	this.lastPath = path
	return &this.contentVal
}
func (this *fakeFs) PutContent(path string, data string, option *WriteOption) *int {
	_ = option
	this.lastPath = path
	this.lastData = data
	n := len(data)
	return &n
}
func (this *fakeFs) Open(path string, mode string, option *OpenOption) stream.Interface {
	_ = mode
	_ = option
	this.lastPath = path
	return this.openVal
}
func (this *fakeFs) Hash(path string, algorithm string, option *HashOption) *string {
	_ = algorithm
	_ = option
	this.lastPath = path
	return &this.hashVal
}
func (this *fakeFs) SetChmod(path string, permissions uint32) *bool {
	_ = permissions
	this.lastPath = path
	v := true
	return &v
}
func (this *fakeFs) SetChown(path string, user any) *bool {
	_ = user
	this.lastPath = path
	v := true
	return &v
}
func (this *fakeFs) SetChgrp(path string, group any) *bool {
	_ = group
	this.lastPath = path
	v := true
	return &v
}
func (this *fakeFs) Touch(path string, mtime int64, atime int64) *bool {
	_ = mtime
	_ = atime
	this.lastPath = path
	v := true
	return &v
}
func (this *fakeFs) Unlink(path string, context stream.Interface) *bool {
	_ = context
	this.lastPath = path
	v := true
	return &v
}
func (this *fakeFs) Mkdir(path string, option *DirOption) *bool {
	_ = option
	this.lastPath = path
	v := true
	return &v
}
func (this *fakeFs) Rmdir(path string, context stream.Interface) *bool {
	_ = context
	this.lastPath = path
	v := true
	return &v
}
func (this *fakeFs) RenameTo(path string, destination string, context stream.Interface) *bool {
	_ = context
	this.lastPath = path
	this.lastDest = destination
	v := true
	return &v
}
func (this *fakeFs) CopyTo(path string, destination string, context stream.Interface) *bool {
	_ = context
	this.lastPath = path
	this.lastDest = destination
	v := true
	return &v
}
func (this *fakeFs) LinkTo(path string, link string, context stream.Interface) *bool {
	_ = context
	this.lastPath = path
	this.lastDest = link
	v := true
	return &v
}
func (this *fakeFs) SymlinkTo(path string, target string) *bool {
	this.lastPath = path
	this.lastDest = target
	v := true
	return &v
}
func (this *fakeFs) Realpath(path string) *string { this.lastPath = path; return &this.realpath }
func (this *fakeFs) IsUpload(path string) bool    { this.lastPath = path; return false }
func (this *fakeFs) MoveUpload(from string, to string) bool {
	this.lastPath = from
	this.lastDest = to
	return false
}
func (this *fakeFs) DiskFreeSpace(path string) int64          { this.lastPath = path; return 0 }
func (this *fakeFs) DiskTotalSpace(path string) int64         { this.lastPath = path; return 0 }
func (this *fakeFs) IsBuffering() bool                        { return false }
func (this *fakeFs) StartBuffering()                          {}
func (this *fakeFs) StopBuffering()                           {}
func (this *fakeFs) InitRegistryFiles(registry RegistryFiles) { _ = registry }

type fakeRegistryFiles struct{}

func (this fakeRegistryFiles) All() []RegistryEntry { return nil }

func TestPathHelpersAndEntityInfo(t *testing.T) {
	if (&FsError{}).Error() != "fs error" || (&FsError{Message: "x"}).Error() != "x" {
		t.Fatal("fs error formatting mismatch")
	}
	if Normalize("a/../b") != "b" {
		t.Fatal("normalize mismatch")
	}
	abs := Absolute(".")
	if !filepath.IsAbs(abs) {
		t.Fatalf("absolute expected, got %q", abs)
	}
	p := Of("a/b")
	if p.String() != "a/b" || p.GetPath() != "a/b" {
		t.Fatal("path accessors mismatch")
	}
	p.SetPath("x/y")
	if p.GetPath() != "x/y" {
		t.Fatal("set path mismatch")
	}
	if p.ToNormalize().GetPath() != filepath.Clean("x/y") {
		t.Fatal("to normalize mismatch")
	}
	if p.GetNormalize(false) != filepath.Clean("x/y") || !filepath.IsAbs(p.GetNormalize(true)) {
		t.Fatal("get normalize mismatch")
	}
	if p.Dirname(0).GetPath() != filepath.Dir("x/y") {
		t.Fatal("dirname levels mismatch")
	}
	if NewPath("z").GetPath() != "z" {
		t.Fatal("new path mismatch")
	}

	miss := NewEntity(filepath.Join(t.TempDir(), "missing")).GetInfo()
	if miss.Exists() || miss.GetSize() != nil || miss.GetType() != nil || miss.GetPerms() != nil || miss.GetOwner() != nil || miss.GetGroup() != nil || miss.GetInode() != nil || miss.GetModificationTime() != nil || miss.GetAccessTime() != nil || miss.GetMetadataChangeTime() != nil {
		t.Fatal("missing entity info mismatch")
	}
}

func TestEntityGetInfoChildrenIteratorFinder(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "f.txt")
	sub := filepath.Join(root, "sub")
	subFile := filepath.Join(sub, "s.txt")
	link := filepath.Join(root, "ln")
	if err := os.WriteFile(file, []byte("abc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(subFile, []byte("d"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}

	infoF := NewEntity(file).GetInfo()
	if !infoF.Exists() || !infoF.IsFile() || infoF.IsDir() || infoF.IsLink() || infoF.GetSize() == nil || infoF.GetType() == nil || infoF.GetPerms() == nil || infoF.GetOwner() == nil || infoF.GetGroup() == nil || infoF.GetInode() == nil || infoF.GetModificationTime() == nil || infoF.GetAccessTime() == nil || infoF.GetMetadataChangeTime() == nil {
		t.Fatal("file info mismatch")
	}
	if infoF.GetPath().GetPath() != file || !infoF.IsReadable() || !infoF.IsWritable() || !infoF.IsExecutable() {
		t.Fatal("file info flags mismatch")
	}
	infoD := NewEntity(sub).GetInfo()
	if !infoD.IsDir() {
		t.Fatal("dir info mismatch")
	}
	infoL := NewEntity(link).GetInfo()
	if !infoL.IsLink() {
		t.Fatal("link info mismatch")
	}

	eFile := NewEntity(file)
	if !eFile.Exists() || !eFile.IsFile() || eFile.IsDir() || eFile.IsLink() || !eFile.IsReadable() || !eFile.IsWritable() || !eFile.IsExecutable() {
		t.Fatal("entity file methods mismatch")
	}
	if NewEntity(root).IsExecutable() == false && runtime.GOOS != "windows" {
		t.Fatal("directory should be executable/searchable")
	}

	rootEntity := NewEntity(root)
	noRec := rootEntity.Children(&EntitiesOption{Recursive: false})
	if len(noRec) == 0 {
		t.Fatal("expected children")
	}
	rec := rootEntity.Children(&EntitiesOption{Recursive: true, Filter: func(e *Entity) bool {
		return strings.HasSuffix(e.String(), ".txt")
	}})
	if len(rec) != 2 {
		t.Fatalf("expected 2 filtered txt entities, got %d", len(rec))
	}
	if NewEntity(file).Children(nil) != nil {
		t.Fatal("non-dir children must be nil")
	}
	nestedOnly := rootEntity.Children(&EntitiesOption{Recursive: false})
	foundNestedFile := false
	for _, ch := range nestedOnly {
		if strings.HasSuffix(ch.String(), "s.txt") {
			foundNestedFile = true
		}
	}
	if foundNestedFile {
		t.Fatal("non-recursive children must not include nested files")
	}

	iter := rootEntity.GetPath().Iterator(&EntitiesOption{Recursive: true})
	if iter.Current() != nil {
		t.Fatal("current before next must be nil")
	}
	seen := 0
	for iter.Next() {
		if iter.Current() == nil {
			t.Fatal("current must be set")
		}
		seen++
	}
	if seen == 0 || iter.Next() {
		t.Fatal("iterator mismatch")
	}
	if iter.Current() == nil {
		t.Fatal("current after traversal should keep last item")
	}

	matched := (Finder{}).Match(filepath.Join(root, "*.txt"))
	if len(matched) != 1 || !strings.HasSuffix(matched[0].String(), "f.txt") {
		t.Fatalf("finder mismatch: %+v", matched)
	}
}

func TestEntityDelegatesToRegistryFS(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "delegated.txt")
	f := &fakeFs{contentVal: "c", hashVal: "h", realpath: "/rp", openVal: stream.FromReadWriteCloser(&nopRWC{}, "x"), info: EntityInfo{path: target, exists: true, pathType: PathTypeFile}}
	defaultFsRegistry.Register(root, f)
	defaultAliasRegistry.Register("alias://", []string{root}, true)

	e := NewEntity(target)
	if e.GetPath().GetPath() != target || e.String() != target {
		t.Fatal("entity path mismatch")
	}
	if *e.GetContent(nil) != "c" {
		t.Fatal("delegate get content mismatch")
	}
	if *e.PutContent("abc", nil) != 3 || f.lastData != "abc" {
		t.Fatal("delegate put content mismatch")
	}
	if e.Open("r", nil) == nil || e.Hash("sha256", nil) == nil {
		t.Fatal("delegate open/hash mismatch")
	}
	if !*e.SetChmod(0o644) || !*e.SetChown(1) || !*e.SetChgrp(1) || !*e.Touch(1, 1) || !*e.Unlink(nil) || !*e.Mkdir(nil) || !*e.Rmdir(nil) {
		t.Fatal("delegate mutators mismatch")
	}
	if !*e.RenameTo(NewEntity(target+".x"), nil) || !*e.CopyTo(NewEntity(target+".y"), nil) || !*e.LinkTo(NewEntity(target+".l"), nil) || !*e.SymlinkTo("x") {
		t.Fatal("delegate move/link mismatch")
	}
	if *e.Realpath() != "/rp" {
		t.Fatal("delegate realpath mismatch")
	}
	if Of(target).Entity().GetPath().GetPath() != target {
		t.Fatal("path entity conversion mismatch")
	}
	if Of(target).GetContent(nil) == nil || Of(target).PutContent("z", nil) == nil {
		t.Fatal("path delegation mismatch")
	}
	if Of(target).Entities(nil) != nil {
		t.Fatal("path entities mismatch")
	}

	resolved := defaultAliasRegistry.Resolve("alias://a/b")
	if !strings.HasPrefix(resolved, root) {
		t.Fatalf("alias resolve mismatch: %s", resolved)
	}
	defaultAliasRegistry.Register("alias://", []string{"/ignored"}, false)
	if defaultAliasRegistry.Resolve("alias://c") == filepath.Clean("/ignored/c") {
		t.Fatal("replace=false should keep existing mount")
	}
	defaultAliasRegistry.Register("empty://", nil, true)
	if defaultAliasRegistry.Resolve("empty://x") != "empty://x" || defaultAliasRegistry.Resolve("none://x") != "none://x" {
		t.Fatal("alias resolve fallback mismatch")
	}
}

func TestDispatchPresentStreamRouting(t *testing.T) {
	aliases := NewAliasRegistry()
	fsReg := NewFsRegistry(NewNativeFs("/"))
	mountFs := &fakeFs{}
	aliases.Register("/app", []string{"vfs:///app.bundle"}, true)
	fsReg.Register("vfs:///app.bundle", mountFs)
	d := NewDispatch(aliases, fsReg)

	r := d.Route("/app/demo.txt")
	if r.Stream != "vfs:///app.bundle/demo.txt" {
		t.Fatalf("stream path mismatch: %s", r.Stream)
	}
	if r.Fs != mountFs {
		t.Fatal("fs handler mismatch")
	}
	if got := d.Unresolve("vfs:///app.bundle/demo.txt"); got != "/app/demo.txt" {
		t.Fatalf("unresolve mismatch: %s", got)
	}
}

func TestPackageDispatchHelpers(t *testing.T) {
	aliases := NewAliasRegistry()
	fsReg := NewFsRegistry(NewNativeFs("/"))
	mountFs := &fakeFs{}
	aliases.Register("/pkg", []string{"vfs:///pkg.bundle"}, true)
	fsReg.Register("vfs:///pkg.bundle", mountFs)
	oldA, oldF := defaultAliasRegistry, defaultFsRegistry
	oldD := defaultDispatch
	defaultAliasRegistry, defaultFsRegistry = aliases, fsReg
	defaultDispatch = NewDispatch(aliases, fsReg)
	defer func() {
		defaultAliasRegistry, defaultFsRegistry = oldA, oldF
		defaultDispatch = oldD
	}()
	r := Route("/pkg/item.txt")
	if r.Fs != mountFs {
		t.Fatal("package Route mismatch")
	}
	if UnresolveStream("vfs:///pkg.bundle/item.txt") != "/pkg/item.txt" {
		t.Fatal("package UnresolveStream mismatch")
	}
	if AliasRegistryDefault() == nil || FsRegistryDefault() == nil {
		t.Fatal("default registries must be non-nil")
	}
}

func TestRegistryResolveAndNativeFS(t *testing.T) {
	n := NewNativeFs("/")
	if NewNativeFs("").GetRootDir() != "/" {
		t.Fatal("empty root should fallback to /")
	}
	r := NewFsRegistry(n)
	a := &fakeFs{}
	b := &fakeFs{}
	r.Register("/a", a)
	r.Register("/a/b", b)
	if got := r.Resolve("/a/b/c"); got != b {
		t.Fatal("longest prefix resolve mismatch")
	}
	if got := r.Resolve("/x"); got != n {
		t.Fatal("native fallback resolve mismatch")
	}

	root := t.TempDir()
	nf := NewNativeFs(root)
	if nf.GetRootDir() != root || !nf.IsOwn("x") {
		t.Fatal("native getters mismatch")
	}
	nf.ClearCache("x")
	if nf.IsUpload("x") || nf.MoveUpload("a", "b") {
		t.Fatal("upload flags mismatch")
	}
	if nf.IsBuffering() {
		t.Fatal("buffering initial mismatch")
	}
	nf.StartBuffering()
	if !nf.IsBuffering() {
		t.Fatal("start buffering mismatch")
	}
	nf.StopBuffering()
	if nf.IsBuffering() {
		t.Fatal("stop buffering mismatch")
	}
	nf.InitRegistryFiles(fakeRegistryFiles{})
	if nf.DiskFreeSpace(".") < 0 {
		t.Fatal("disk free should be non-negative")
	}
	if nf.DiskTotalSpace(".") <= 0 {
		t.Fatal("disk total should be positive")
	}
	if *nf.LinkTo("a", "b", nil) {
		t.Fatal("unsupported ops mismatch")
	}

	file := "n.txt"
	dir := "d2"
	createParentsDir := "cp"
	sub := filepath.Join(createParentsDir, "s")
	if nf.GetInfo(file) == nil {
		t.Fatal("get info must return struct")
	}
	if nf.GetContent(file, nil) != nil {
		t.Fatal("get content on missing file must be nil")
	}
	if nbytes := nf.PutContent(file, "abc", nil); nbytes == nil || *nbytes != 3 {
		t.Fatal("put content mismatch")
	}
	if got := nf.GetContent(file, nil); got == nil || *got != "abc" {
		t.Fatal("get content mismatch")
	}
	if nbytes := nf.PutContent(file, "d", &WriteOption{Mode: WriteModeAppend}); nbytes == nil || *nbytes != 1 {
		t.Fatal("append mismatch")
	}
	if got := nf.GetContent(file, nil); got == nil || *got != "abcd" {
		t.Fatal("append content mismatch")
	}
	if nbytes := nf.PutContent(filepath.Join(sub, "x.txt"), "1", &WriteOption{CreateParents: CreateParentsCreate}); nbytes == nil || *nbytes != 1 {
		t.Fatal("create parents mismatch")
	}
	if nbytes := nf.PutContent(filepath.Join("missing-parent", "x.txt"), "1", nil); nbytes != nil {
		t.Fatal("put without parent creation should fail")
	}

	if nf.Open("missing", "r", nil) != nil {
		t.Fatal("open missing read must return nil")
	}
	openModes := []string{"w", "wb", "a", "ab", "r+", "rb+", "w+", "wb+", "a+", "ab+", "r"}
	for _, m := range openModes {
		s := nf.Open("mode-"+strings.ReplaceAll(m, "+", "p"), m, nil)
		if m == "r" {
			// missing read file is nil; make file first
			_ = os.WriteFile(filepath.Join(root, "mode-r"), []byte("x"), 0o644)
			s = nf.Open("mode-r", "r", nil)
		}
		if s == nil {
			t.Fatalf("open returned nil for mode %s", m)
		}
		s.Close()
	}

	sumMD5 := fmt.Sprintf("%x", md5.Sum([]byte("abcd")))
	sumSHA1 := fmt.Sprintf("%x", sha1.Sum([]byte("abcd")))
	sumSHA256 := fmt.Sprintf("%x", sha256.Sum256([]byte("abcd")))
	if h := nf.Hash(file, "md5", nil); h == nil || *h != sumMD5 {
		t.Fatal("md5 hash mismatch")
	}
	if h := nf.Hash(file, "sha1", nil); h == nil || *h != sumSHA1 {
		t.Fatal("sha1 hash mismatch")
	}
	if h := nf.Hash(file, "sha256", nil); h == nil || *h != sumSHA256 {
		t.Fatal("sha256 hash mismatch")
	}
	if h := nf.Hash("missing", "sha256", nil); h != nil {
		t.Fatal("hash missing must be nil")
	}
	absFile := filepath.Join(root, "abs.txt")
	if err := os.WriteFile(absFile, []byte("q"), 0o644); err != nil {
		t.Fatal(err)
	}
	if h := nf.Hash(absFile, "sha256", nil); h == nil {
		t.Fatal("hash absolute path mismatch")
	}
	if h := nf.Hash(file, "unknown", nil); h != nil {
		t.Fatal("unknown hash must be nil")
	}

	if ok := nf.SetChmod(file, 0o600); ok == nil || !*ok {
		t.Fatal("chmod mismatch")
	}
	if uid := os.Getuid(); *nf.SetChown(file, uid) == false {
		t.Fatal("chown with int uid mismatch")
	}
	if gid := os.Getgid(); *nf.SetChgrp(file, gid) == false {
		t.Fatal("chgrp with int gid mismatch")
	}
	if *nf.SetChown("missing", 1) {
		t.Fatal("chown missing must fail")
	}
	if ok := nf.Touch(file, 0, 0); ok == nil || !*ok {
		t.Fatal("touch now mismatch")
	}
	ts := time.Now().Unix() - 100
	if ok := nf.Touch(file, ts, ts); ok == nil || !*ok {
		t.Fatal("touch explicit mismatch")
	}

	if ok := nf.Mkdir(dir, nil); ok == nil || !*ok {
		t.Fatal("mkdir mismatch")
	}
	if ok := nf.Mkdir(filepath.Join(dir, "r1", "r2"), &DirOption{Recursive: true, Mode: 0o700}); ok == nil || !*ok {
		t.Fatal("mkdir recursive mismatch")
	}
	if ok := nf.Rmdir(filepath.Join(dir, "r1", "r2"), nil); ok == nil || !*ok {
		t.Fatal("rmdir mismatch")
	}
	if ok := nf.RenameTo(file, "renamed.txt", nil); ok == nil || !*ok {
		t.Fatal("rename mismatch")
	}
	if ok := nf.CopyTo("renamed.txt", "copy.txt", nil); ok == nil || !*ok {
		t.Fatal("copy mismatch")
	}
	if ok := nf.CopyTo("missing.txt", "copy2.txt", nil); ok == nil || *ok {
		t.Fatal("copy missing mismatch")
	}
	if ok := nf.SymlinkTo("link.txt", "renamed.txt"); ok == nil || !*ok {
		t.Fatal("symlink mismatch")
	}
	if rp := nf.Realpath("link.txt"); rp == nil || !strings.HasSuffix(*rp, "renamed.txt") {
		t.Fatal("realpath mismatch")
	}
	if rp := nf.Realpath("missing-link"); rp != nil {
		t.Fatal("realpath missing mismatch")
	}
	if ok := nf.Unlink("copy.txt", nil); ok == nil || !*ok {
		t.Fatal("unlink mismatch")
	}
	if ok := nf.Unlink("missing.txt", nil); ok == nil || *ok {
		t.Fatal("unlink missing mismatch")
	}
	if ok := nf.Rmdir(dir, nil); ok == nil || *ok {
		t.Fatal("rmdir non-empty must fail")
	}
	if ok := nf.Rmdir(filepath.Join(dir, "r1"), nil); ok == nil || !*ok {
		t.Fatal("rmdir empty mismatch")
	}
	if ents := nf.Entities(root); ents == nil || !ents.Next() {
		t.Fatal("native entities mismatch")
	}

	roDir := filepath.Join(root, "rodir")
	if err := os.Mkdir(roDir, 0o555); err != nil {
		t.Fatal(err)
	}
	if nbytes := nf.PutContent(filepath.Join(roDir, "x.txt"), "fail", &WriteOption{CreateParents: CreateParentsCreate}); nbytes != nil {
		t.Fatal("put into read-only dir should fail")
	}
}

func TestEntityWritableAndUnknownTypeAndChildrenErrors(t *testing.T) {
	root := t.TempDir()
	ro := filepath.Join(root, "ro.txt")
	if err := os.WriteFile(ro, []byte("x"), 0o444); err != nil {
		t.Fatal(err)
	}
	if NewEntity(ro).IsWritable() {
		t.Fatal("read-only file should not be writable")
	}
	if NewEntity(filepath.Join(root, "missing")).IsWritable() {
		t.Fatal("missing path should not be writable")
	}

	fifo := filepath.Join(root, "pipe.fifo")
	if err := syscall.Mkfifo(fifo, 0o644); err != nil {
		t.Skip("mkfifo unavailable")
	}
	info := NewEntity(fifo).GetInfo()
	if info.Exists() && info.GetType() != nil && *info.GetType() != PathTypeUnknown {
		t.Fatalf("fifo should be unknown type, got %v", *info.GetType())
	}

	locked := filepath.Join(root, "locked")
	if err := os.Mkdir(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(locked, 0o755)
	children := NewEntity(root).Children(&EntitiesOption{Recursive: true})
	_ = children
}

func TestNativeFsCopyEdgeCases(t *testing.T) {
	root := t.TempDir()
	nf := NewNativeFs(root)
	if ok := nf.CopyTo("missing.txt", "dst.txt", nil); ok == nil || *ok {
		t.Fatal("copy missing source must fail")
	}
	if err := os.WriteFile(filepath.Join(root, "src.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if ok := nf.CopyTo("src.txt", filepath.Join(root, "sub", "dst.txt"), nil); ok == nil || *ok {
		t.Fatal("copy to missing parent must fail")
	}
}

type nopRWC struct{}

func (this nopRWC) Read(p []byte) (int, error)  { return 0, io.EOF }
func (this nopRWC) Write(p []byte) (int, error) { return len(p), nil }
func (this nopRWC) Close() error                { return nil }
