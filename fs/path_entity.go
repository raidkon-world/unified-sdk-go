package fs

import (
	iofs "io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/raidkon-world/unified-sdk-go/stream"
)

type Path struct {
	path string
}

func Of(path string) Path                    { return Path{path: path} }
func Normalize(path string) string           { return filepath.Clean(path) }
func Absolute(path string) string            { a, _ := filepath.Abs(path); return a }
func NewPath(path string) Path               { return Of(path) }
func (this Path) String() string             { return this.path }
func (this Path) GetPath() string            { return this.path }
func (this *Path) SetPath(path string) *Path { this.path = path; return this }
func (this Path) ToNormalize() Path          { return Path{path: Normalize(this.path)} }
func (this Path) GetNormalize(absolute bool) string {
	n := Normalize(this.path)
	if absolute {
		return Absolute(n)
	}
	return n
}
func (this Path) Dirname(levels int) Path {
	out := this.path
	if levels <= 0 {
		levels = 1
	}
	for i := 0; i < levels; i++ {
		out = filepath.Dir(out)
	}
	return Path{path: out}
}
func (this Path) Entity() *Entity { e := NewEntity(this.path); return &e }
func (this Path) Entities(option *EntitiesOption) []*Entity {
	return NewEntity(this.path).Children(option)
}
func (this Path) Iterator(option *EntitiesOption) PathIterator {
	return &sliceIterator{items: this.Entities(option)}
}
func (this Path) GetContent(option *ReadOption) *string { return this.Entity().GetContent(option) }
func (this Path) PutContent(data string, option *WriteOption) *int {
	return this.Entity().PutContent(data, option)
}

type Entity struct {
	path string
}

func NewEntity(path string) Entity {
	return Entity{path: path}
}

func (this Entity) String() string { return this.path }
func (this Entity) GetPath() Path  { return Path{path: this.path} }
func (this Entity) fs() Fs         { return resolveFs(this.path) }
func (this Entity) GetInfo() EntityInfo {
	info, err := os.Lstat(this.path)
	if err != nil {
		return EntityInfo{path: this.path}
	}
	out := EntityInfo{
		path:   this.path,
		exists: true,
		size:   info.Size(),
		mode:   uint32(info.Mode()),
	}
	switch {
	case info.Mode().IsRegular():
		out.pathType = PathTypeFile
	case info.IsDir():
		out.pathType = PathTypeDir
	case info.Mode()&os.ModeSymlink != 0:
		out.pathType = PathTypeLink
	default:
		out.pathType = PathTypeUnknown
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		out.uid = int(stat.Uid)
		out.gid = int(stat.Gid)
		out.inode = int64(stat.Ino)
		out.atime = stat.Atim.Sec
		out.ctime = stat.Ctim.Sec
		out.mtime = stat.Mtim.Sec
	}
	return out
}
func (this Entity) GetContent(option *ReadOption) *string {
	return this.fs().GetContent(this.path, option)
}
func (this Entity) PutContent(data string, option *WriteOption) *int {
	return this.fs().PutContent(this.path, data, option)
}
func (this Entity) Open(mode string, option *OpenOption) stream.Interface {
	return this.fs().Open(this.path, mode, option)
}
func (this Entity) Exists() bool     { return this.GetInfo().Exists() }
func (this Entity) IsFile() bool     { return this.GetInfo().IsFile() }
func (this Entity) IsDir() bool      { return this.GetInfo().IsDir() }
func (this Entity) IsLink() bool     { return this.GetInfo().IsLink() }
func (this Entity) IsReadable() bool { _, err := os.Open(this.path); return err == nil }
func (this Entity) IsWritable() bool {
	f, err := os.OpenFile(this.path, os.O_WRONLY, 0)
	if err == nil {
		f.Close()
		return true
	}
	return false
}
func (this Entity) IsExecutable() bool {
	info, err := os.Stat(this.path)
	return err == nil && (info.Mode()&0o111) != 0
}
func (this Entity) Hash(algorithm string, option *HashOption) *string {
	return this.fs().Hash(this.path, algorithm, option)
}
func (this Entity) SetChmod(permissions uint32) *bool {
	return this.fs().SetChmod(this.path, permissions)
}
func (this Entity) SetChown(user any) *bool  { return this.fs().SetChown(this.path, user) }
func (this Entity) SetChgrp(group any) *bool { return this.fs().SetChgrp(this.path, group) }
func (this Entity) Touch(mtime int64, atime int64) *bool {
	return this.fs().Touch(this.path, mtime, atime)
}
func (this Entity) Unlink(context stream.Interface) *bool {
	return this.fs().Unlink(this.path, context)
}
func (this Entity) Mkdir(option *DirOption) *bool        { return this.fs().Mkdir(this.path, option) }
func (this Entity) Rmdir(context stream.Interface) *bool { return this.fs().Rmdir(this.path, context) }
func (this Entity) RenameTo(destination Entity, context stream.Interface) *bool {
	return this.fs().RenameTo(this.path, destination.path, context)
}
func (this Entity) CopyTo(destination Entity, context stream.Interface) *bool {
	return this.fs().CopyTo(this.path, destination.path, context)
}
func (this Entity) LinkTo(link Entity, context stream.Interface) *bool {
	return this.fs().LinkTo(this.path, link.path, context)
}
func (this Entity) SymlinkTo(target string) *bool { return this.fs().SymlinkTo(this.path, target) }
func (this Entity) Realpath() *string             { return this.fs().Realpath(this.path) }

func (this Entity) Children(option *EntitiesOption) []*Entity {
	info, err := os.Stat(this.path)
	if err != nil || !info.IsDir() {
		return nil
	}
	var out []*Entity
	_ = filepath.WalkDir(this.path, func(path string, d iofs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if path == this.path {
			return nil
		}
		rel, _ := filepath.Rel(this.path, path)
		if option != nil && !option.Recursive && strings.ContainsRune(rel, filepath.Separator) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		child := NewEntity(path)
		if option != nil && option.Filter != nil && !option.Filter(&child) {
			return nil
		}
		out = append(out, &child)
		return nil
	})
	return out
}

type EntityInfo struct {
	path     string
	exists   bool
	pathType PathType
	size     int64
	mode     uint32
	uid      int
	gid      int
	inode    int64
	atime    int64
	mtime    int64
	ctime    int64
}

type EntityInfoValues struct {
	Path     string
	Exists   bool
	PathType PathType
	Size     int64
	Mode     uint32
	UID      int
	GID      int
	Inode    int64
	Atime    int64
	Mtime    int64
	Ctime    int64
}

func NewEntityInfo(v EntityInfoValues) EntityInfo {
	return EntityInfo{
		path:     v.Path,
		exists:   v.Exists,
		pathType: v.PathType,
		size:     v.Size,
		mode:     v.Mode,
		uid:      v.UID,
		gid:      v.GID,
		inode:    v.Inode,
		atime:    v.Atime,
		mtime:    v.Mtime,
		ctime:    v.Ctime,
	}
}

func (this EntityInfo) GetPath() Path      { return Path{path: this.path} }
func (this EntityInfo) Exists() bool       { return this.exists }
func (this EntityInfo) IsFile() bool       { return this.pathType == PathTypeFile }
func (this EntityInfo) IsDir() bool        { return this.pathType == PathTypeDir }
func (this EntityInfo) IsLink() bool       { return this.pathType == PathTypeLink }
func (this EntityInfo) IsReadable() bool   { return this.exists }
func (this EntityInfo) IsWritable() bool   { return this.exists }
func (this EntityInfo) IsExecutable() bool { return this.exists && (this.mode&0o111) != 0 }
func (this EntityInfo) GetSize() *int64 {
	if !this.exists {
		return nil
	}
	v := this.size
	return &v
}
func (this EntityInfo) GetType() *PathType {
	if !this.exists {
		return nil
	}
	v := this.pathType
	return &v
}
func (this EntityInfo) GetPerms() *uint32 {
	if !this.exists {
		return nil
	}
	v := this.mode
	return &v
}
func (this EntityInfo) GetOwner() *int {
	if !this.exists {
		return nil
	}
	v := this.uid
	return &v
}
func (this EntityInfo) GetGroup() *int {
	if !this.exists {
		return nil
	}
	v := this.gid
	return &v
}
func (this EntityInfo) GetInode() *int64 {
	if !this.exists {
		return nil
	}
	v := this.inode
	return &v
}
func (this EntityInfo) GetModificationTime() *int64 {
	if !this.exists {
		return nil
	}
	v := this.mtime
	return &v
}
func (this EntityInfo) GetAccessTime() *int64 {
	if !this.exists {
		return nil
	}
	v := this.atime
	return &v
}
func (this EntityInfo) GetMetadataChangeTime() *int64 {
	if !this.exists {
		return nil
	}
	v := this.ctime
	return &v
}

type PathIterator interface {
	Next() bool
	Current() *Entity
}

type sliceIterator struct {
	items []*Entity
	idx   int
}

func (this *sliceIterator) Next() bool {
	if this.idx >= len(this.items) {
		return false
	}
	this.idx++
	return true
}

func (this *sliceIterator) Current() *Entity {
	if this.idx == 0 || this.idx > len(this.items) {
		return nil
	}
	return this.items[this.idx-1]
}

type Finder struct{}

func (this Finder) Match(pattern string) []*Entity {
	matches, _ := filepath.Glob(pattern)
	out := make([]*Entity, 0, len(matches))
	for _, m := range matches {
		e := NewEntity(m)
		out = append(out, &e)
	}
	return out
}
