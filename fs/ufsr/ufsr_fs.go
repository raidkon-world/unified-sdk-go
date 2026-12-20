package ufsr

import (
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"fmt"
	"strings"
	"time"

	ufs "github.com/raidkon-world/unified-sdk-go/fs"
	"github.com/raidkon-world/unified-sdk-go/stream"
)

const PackMount = packMount

type UfsrFs struct {
	image        *Image
	mountPath    string
	allowWrite   bool
	superblock   Superblock
	clusters     ClustersBlock
	indexTrusted bool
}

func FromFile(path string, mount string, allowWrite bool) (*UfsrFs, error) {
	if mount == "" {
		mount = PackMount
	}
	image, err := OpenImage(path, allowWrite)
	if err != nil {
		return nil, err
	}
	u := &UfsrFs{
		image:        image,
		mountPath:    mount,
		allowWrite:   allowWrite,
		indexTrusted: true,
	}
	if err := u.bootstrap(); err != nil {
		_ = image.Close()
		return nil, err
	}
	return u, nil
}

func (this *UfsrFs) bootstrap() error {
	if this.image.Size() < superblockSize {
		if !this.allowWrite {
			return fmt.Errorf("UFSR image missing")
		}
		return nil
	}
	return this.reloadLayout()
}

func (this *UfsrFs) reloadLayout() error {
	sb, err := ReadSuperblock(this.image)
	if err != nil {
		return err
	}
	clusters, err := ClustersFromImage(this.image, sb)
	if err != nil {
		return err
	}
	this.superblock = sb
	this.clusters = clusters
	return nil
}

func (this *UfsrFs) maybeRefreshSize() {
	size := this.image.RefreshSize()
	if uint64(size) != this.superblock.Size {
		this.superblock = this.superblock.WithSize(uint64(size))
	}
}

func (this *UfsrFs) GetRootDir() string { return this.mountPath }
func (this *UfsrFs) IsOwn(path string) bool {
	canonical := absolutePath(path)
	mount := strings.TrimRight(this.mountPath, "/")
	return canonical == mount || strings.HasPrefix(canonical, mount+"/")
}

func (this *UfsrFs) toInternal(path string) string {
	if !this.IsOwn(path) {
		return ""
	}
	return toInternal(this.mountPath, absolutePath(path))
}

func (this *UfsrFs) resolve(internal string) *ResolvedEntry {
	this.maybeRefreshSize()
	trusted := this.indexTrusted
	entry := ResolvePath(this.image, this.superblock, this.clusters, internal, &trusted, this.allowWrite)
	this.indexTrusted = trusted
	if !this.indexTrusted {
		if sb, err := ReadSuperblock(this.image); err == nil {
			this.superblock = sb
		}
	}
	if entry != nil && entry.IsSymlink() && entry.SymlinkTarget == nil {
		target := ReadPayload(this.image, this.clusters, entry.ContentOffset, int(entry.Size))
		entry.SymlinkTarget = &target
	}
	return entry
}

func (this *UfsrFs) Entities(path string) ufs.PathIterator {
	if !this.IsOwn(path) {
		return &entityIterator{}
	}
	internal := this.toInternal(path)
	if internal == "" && absolutePath(path) != strings.TrimRight(this.mountPath, "/") {
		return &entityIterator{}
	}
	entry := this.resolve(internal)
	if entry == nil || !entry.IsDir() {
		return &entityIterator{}
	}
	var children []string
	EachChild(this.image, this.clusters, entry.ContentOffset, func(child ChildRecord) {
		children = append(children, child.Name)
	})
	items := make([]*ufs.Entity, 0, len(children))
	for _, name := range children {
		p := fromInternal(this.mountPath, joinInternal(internal, name))
		e := ufs.NewEntity(p)
		items = append(items, &e)
	}
	return &entityIterator{items: items}
}

func (this *UfsrFs) ClearCache(path string) { _, _ = this, path }

func (this *UfsrFs) GetInfo(path string) *ufs.EntityInfo {
	if !this.IsOwn(path) {
		info := ufs.NewEntityInfo(ufs.EntityInfoValues{Path: path})
		return &info
	}
	internal := this.toInternal(path)
	if internal == "" && absolutePath(path) == strings.TrimRight(this.mountPath, "/") {
		entry := this.resolve("")
		if entry == nil {
			info := ufs.NewEntityInfo(ufs.EntityInfoValues{Path: path})
			return &info
		}
		info := this.entityInfoFor(path, *entry)
		return &info
	}
	entry := this.resolve(internal)
	if entry == nil {
		info := ufs.NewEntityInfo(ufs.EntityInfoValues{Path: path})
		return &info
	}
	info := this.entityInfoFor(path, *entry)
	return &info
}

func (this *UfsrFs) entityInfoFor(path string, entry ResolvedEntry) ufs.EntityInfo {
	pathType := ufs.PathTypeFile
	switch {
	case entry.IsDir():
		pathType = ufs.PathTypeDir
	case entry.IsSymlink():
		pathType = ufs.PathTypeLink
	}
	return ufs.NewEntityInfo(ufs.EntityInfoValues{
		Path:     path,
		Exists:   true,
		PathType: pathType,
		Size:     int64(entry.Size),
		Mode:     entry.Mode,
		UID:      int(entry.UID),
		GID:      int(entry.GID),
		Mtime:    int64(entry.Mtime),
		Atime:    int64(entry.Atime),
		Ctime:    int64(entry.Ctime),
	})
}

func (this *UfsrFs) GetContent(path string, option *ufs.ReadOption) *string {
	if !this.IsOwn(path) {
		return nil
	}
	internal := this.toInternal(path)
	entry := this.resolve(internal)
	if entry == nil || entry.IsDir() {
		return nil
	}
	content := ReadPayload(this.image, this.clusters, entry.ContentOffset, int(entry.Size))
	if option != nil {
		if option.Offset > 0 {
			if int(option.Offset) >= len(content) {
				empty := ""
				return &empty
			}
			content = content[option.Offset:]
		}
		if option.Length != nil {
			n := int(*option.Length)
			if n < len(content) {
				content = content[:n]
			}
		}
	}
	return &content
}

func (this *UfsrFs) PutContent(path string, data string, option *ufs.WriteOption) *int {
	if !this.allowWrite {
		return nil
	}
	internal := this.toInternal(path)
	if internal == "" && absolutePath(path) != strings.TrimRight(this.mountPath, "/") {
		return nil
	}
	payload := data
	if option != nil && option.Mode == ufs.WriteModeAppend {
		entry := this.resolve(internal)
		if entry != nil && (entry.IsFile() || entry.IsSymlink()) {
			existing := ReadPayload(this.image, this.clusters, entry.ContentOffset, int(entry.Size))
			payload = existing + data
		}
	}
	n, ok := this.putContentInternal(internal, payload)
	if !ok {
		return nil
	}
	return &n
}

func (this *UfsrFs) putContentInternal(internal string, payload string) (int, bool) {
	mutator := NewImageMutator(this.image, this.superblock, this.clusters)
	entry := this.resolve(internal)
	if entry == nil {
		if !this.ensureParentDirs(internal) {
			return 0, false
		}
		if err := mutator.CreateEntry(internal, childTypeFile, 0o644, 0, 0, []byte(payload)); err != nil {
			return 0, false
		}
	} else {
		if err := mutator.RewriteFile(*entry, []byte(payload)); err != nil {
			return 0, false
		}
	}
	this.afterMutation(mutator)
	return len(payload), true
}

func (this *UfsrFs) ensureParentDirs(internal string) bool {
	parent := dirnameInternal(internal)
	if parent != "" && this.resolve(parent) == nil {
		if !this.ensureParentDirs(parent) {
			return false
		}
		mutator := NewImageMutator(this.image, this.superblock, this.clusters)
		if err := mutator.CreateEntry(parent, childTypeDir, 0o755, 0, 0, nil); err != nil {
			return false
		}
		this.afterMutation(mutator)
	}
	return true
}

func (this *UfsrFs) afterMutation(mutator *ImageMutator) {
	this.superblock = mutator.Superblock()
	this.clusters = mutator.Clusters()
	this.indexTrusted = true
	_ = this.reloadLayout()
}

func (this *UfsrFs) Open(path string, mode string, option *ufs.OpenOption) stream.Interface {
	_ = option
	if !this.IsOwn(path) {
		return nil
	}
	internal := this.toInternal(path)
	entry := this.resolve(internal)
	if entry != nil && entry.IsDir() {
		return nil
	}
	readRange := func(offset int, length int) string {
		if entry == nil {
			return ""
		}
		return ReadPayloadRange(this.image, this.clusters, entry.ContentOffset, int(entry.Size), offset, length)
	}
	if isReadOnlyMode(mode) || !this.allowWrite {
		if entry == nil {
			return nil
		}
		return newContentStream(int(entry.Size), mode, path, readRange)
	}
	persist := func(payload string) bool {
		n := this.PutContent(path, payload, nil)
		return n != nil
	}
	persistAppend := func(chunk string) bool {
		opt := &ufs.WriteOption{Mode: ufs.WriteModeAppend}
		n := this.PutContent(path, chunk, opt)
		return n != nil
	}
	if modeTruncatesOnOpen(mode) {
		return newWritableContentStream(0, mode, path, readRange, persist, persistAppend)
	}
	if entry == nil {
		if !this.ensureParentDirs(internal) {
			return nil
		}
		readEmpty := func(offset int, length int) string { return "" }
		return newWritableContentStream(0, mode, path, readEmpty, persist, persistAppend)
	}
	return newWritableContentStream(int(entry.Size), mode, path, readRange, persist, persistAppend)
}

func (this *UfsrFs) Hash(path string, algorithm string, option *ufs.HashOption) *string {
	content := this.GetContent(path, nil)
	if content == nil {
		return nil
	}
	data := []byte(*content)
	if option != nil {
		if option.Offset > 0 {
			if int(option.Offset) >= len(data) {
				empty := hashBytes(algorithm, nil)
				return &empty
			}
			data = data[option.Offset:]
		}
		if option.Length != nil {
			n := int(*option.Length)
			if n < len(data) {
				data = data[:n]
			}
		}
	}
	sum := hashBytes(algorithm, data)
	if sum == "" {
		return nil
	}
	return &sum
}

func hashBytes(algorithm string, data []byte) string {
	switch algorithm {
	case "md5":
		return fmt.Sprintf("%x", md5.Sum(data))
	case "sha1":
		return fmt.Sprintf("%x", sha1.Sum(data))
	case "sha256":
		return fmt.Sprintf("%x", sha256.Sum256(data))
	default:
		return ""
	}
}

func (this *UfsrFs) SetChmod(path string, permissions uint32) *bool {
	return this.mutateAttr(path, &permissions, nil, nil, nil, nil)
}
func (this *UfsrFs) SetChown(path string, user any) *bool {
	uid, ok := user.(int)
	if !ok {
		v := false
		return &v
	}
	u := uint16(uid)
	return this.mutateAttr(path, nil, &u, nil, nil, nil)
}
func (this *UfsrFs) SetChgrp(path string, group any) *bool {
	gid, ok := group.(int)
	if !ok {
		v := false
		return &v
	}
	g := uint16(gid)
	return this.mutateAttr(path, nil, nil, &g, nil, nil)
}
func (this *UfsrFs) Touch(path string, mtime int64, atime int64) *bool {
	if !this.allowWrite {
		return nil
	}
	internal := this.toInternal(path)
	if internal == "" && absolutePath(path) != strings.TrimRight(this.mountPath, "/") {
		return nil
	}
	m := uint32(mtime)
	a := uint32(atime)
	entry := this.resolve(internal)
	if entry == nil {
		if !this.ensureParentDirs(internal) {
			v := false
			return &v
		}
		if _, ok := this.putContentInternal(internal, ""); !ok {
			v := false
			return &v
		}
	}
	return this.mutateAttr(path, nil, nil, nil, &m, &a)
}
func (this *UfsrFs) Unlink(path string, context stream.Interface) *bool {
	_ = context
	if !this.allowWrite {
		return nil
	}
	internal := this.toInternal(path)
	entry := this.resolve(internal)
	if entry == nil || entry.IsDir() {
		return nil
	}
	mutator := NewImageMutator(this.image, this.superblock, this.clusters)
	if err := mutator.DeleteEntry(*entry); err != nil {
		v := false
		return &v
	}
	this.afterMutation(mutator)
	v := true
	return &v
}
func (this *UfsrFs) Mkdir(path string, option *ufs.DirOption) *bool {
	if !this.allowWrite {
		return nil
	}
	internal := this.toInternal(path)
	if internal == "" && absolutePath(path) == strings.TrimRight(this.mountPath, "/") {
		v := true
		return &v
	}
	if internal == "" {
		return nil
	}
	mode := uint32(0o755)
	recursive := false
	if option != nil {
		if option.Mode != 0 {
			mode = option.Mode & 0o7777
		}
		recursive = option.Recursive
	}
	mutator := NewImageMutator(this.image, this.superblock, this.clusters)
	if err := mutator.EnsureDirectory(internal, mode, recursive); err != nil {
		v := false
		return &v
	}
	this.afterMutation(mutator)
	v := this.resolve(internal) != nil
	return &v
}
func (this *UfsrFs) Rmdir(path string, context stream.Interface) *bool {
	_ = context
	if !this.allowWrite {
		return nil
	}
	internal := this.toInternal(path)
	if internal == "" {
		return nil
	}
	entry := this.resolve(internal)
	if entry == nil || !entry.IsDir() {
		return nil
	}
	mutator := NewImageMutator(this.image, this.superblock, this.clusters)
	if err := mutator.DeleteEntry(*entry); err != nil {
		v := false
		return &v
	}
	this.afterMutation(mutator)
	v := true
	return &v
}
func (this *UfsrFs) RenameTo(path string, destination string, context stream.Interface) *bool {
	_ = context
	if !this.allowWrite {
		return nil
	}
	srcInternal := this.toInternal(path)
	destInternal := this.toInternal(destination)
	if srcInternal == "" || destInternal == "" {
		v := false
		return &v
	}
	if srcInternal == destInternal {
		v := true
		return &v
	}
	srcEntry := this.resolve(srcInternal)
	if srcEntry == nil {
		v := false
		return &v
	}
	destEntry := this.resolve(destInternal)
	if destEntry != nil && destEntry.IsDir() {
		v := false
		return &v
	}
	destParent := dirnameInternal(destInternal)
	if destParent != "" && this.resolve(destParent) == nil {
		v := false
		return &v
	}
	mutator := NewImageMutator(this.image, this.superblock, this.clusters)
	if err := mutator.RenameEntry(*srcEntry, destInternal); err != nil {
		v := false
		return &v
	}
	this.afterMutation(mutator)
	v := true
	return &v
}
func (this *UfsrFs) CopyTo(path string, destination string, context stream.Interface) *bool {
	_, _, _ = path, destination, context
	return nil
}
func (this *UfsrFs) LinkTo(path string, link string, context stream.Interface) *bool {
	v := false
	_, _, _ = path, link, context
	return &v
}
func (this *UfsrFs) SymlinkTo(path string, target string) *bool {
	if !this.allowWrite {
		return nil
	}
	if target == "" {
		v := false
		return &v
	}
	if !this.IsOwn(path) {
		return nil
	}
	internal := this.toInternal(path)
	if internal == "" && absolutePath(path) != strings.TrimRight(this.mountPath, "/") {
		return nil
	}
	if this.resolve(internal) != nil {
		v := false
		return &v
	}
	if !this.ensureParentDirs(internal) {
		v := false
		return &v
	}
	mutator := NewImageMutator(this.image, this.superblock, this.clusters)
	if err := mutator.CreateEntry(internal, childTypeSymlink, 0o777, 0, 0, []byte(target)); err != nil {
		v := false
		return &v
	}
	this.afterMutation(mutator)
	v := true
	return &v
}
func (this *UfsrFs) Realpath(path string) *string {
	if !this.IsOwn(path) {
		return nil
	}
	internal := this.toInternal(path)
	if internal == "" && absolutePath(path) == strings.TrimRight(this.mountPath, "/") {
		p := strings.TrimRight(this.mountPath, "/")
		return &p
	}
	if this.resolve(internal) == nil {
		return nil
	}
	p := fromInternal(this.mountPath, internal)
	return &p
}
func (this *UfsrFs) IsUpload(path string) bool                    { _ = path; return false }
func (this *UfsrFs) MoveUpload(from string, to string) bool       { _, _ = from, to; return false }
func (this *UfsrFs) DiskFreeSpace(path string) int64 {
	_ = path
	free := int64(this.superblock.Size) - int64(this.superblock.DataRegionStart())
	if free < 0 {
		return 0
	}
	return free
}
func (this *UfsrFs) DiskTotalSpace(path string) int64 { _ = path; return int64(this.superblock.Size) }
func (this *UfsrFs) IsBuffering() bool                            { return false }
func (this *UfsrFs) StartBuffering()                              { _ = this }
func (this *UfsrFs) StopBuffering()                               { _ = this }
func (this *UfsrFs) mutateAttr(path string, mode *uint32, uid, gid *uint16, mtime, atime *uint32) *bool {
	if !this.allowWrite {
		return nil
	}
	internal := this.toInternal(path)
	if internal == "" && absolutePath(path) != strings.TrimRight(this.mountPath, "/") {
		return nil
	}
	entry := this.resolve(internal)
	if entry == nil || entry.ChildOffset == 0 {
		return nil
	}
	if mode != nil {
		_ = PatchChildModeOwner(this.image, entry.ChildOffset, mode, nil, nil)
	}
	if uid != nil || gid != nil {
		_ = PatchChildModeOwner(this.image, entry.ChildOffset, nil, uid, gid)
	}
	if mtime != nil || atime != nil {
		now := uint32(time.Now().Unix())
		_ = PatchChildTimes(this.image, entry.ChildOffset, mtime, atime, &now)
	}
	_ = this.image.Sync()
	v := true
	return &v
}

func (this *UfsrFs) InitRegistryFiles(registry ufs.RegistryFiles) {
	if !this.allowWrite {
		panic("registry init requires write")
	}
	if registry == nil {
		return
	}
	if err := PackRegistry(this.image, registry, &this.superblock, &this.clusters); err != nil {
		panic(err.Error())
	}
	this.indexTrusted = true
}

func (this *UfsrFs) ImagePath() string { return this.image.Path() }

type entityIterator struct {
	items []*ufs.Entity
	idx   int
}

func (this *entityIterator) Next() bool {
	if this.idx >= len(this.items) {
		return false
	}
	this.idx++
	return true
}

func (this *entityIterator) Current() *ufs.Entity {
	if this.idx == 0 || this.idx > len(this.items) {
		return nil
	}
	return this.items[this.idx-1]
}
