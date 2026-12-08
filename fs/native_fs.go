package fs

import (
	"crypto"
	_ "crypto/md5"
	_ "crypto/sha1"
	_ "crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/raidkon-world/unified-sdk-go/stream"
)

type NativeFs struct {
	root      string
	buffering bool
}

func NewNativeFs(root string) *NativeFs {
	if root == "" {
		root = "/"
	}
	return &NativeFs{root: root}
}

func (this *NativeFs) toAbs(path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(this.root, path)
}

func (this *NativeFs) GetRootDir() string                       { return this.root }
func (this *NativeFs) IsOwn(path string) bool                   { return true }
func (this *NativeFs) ClearCache(path string)                   { _, _ = this, path }
func (this *NativeFs) IsUpload(path string) bool                { return false }
func (this *NativeFs) MoveUpload(from string, to string) bool   { return false }
func (this *NativeFs) IsBuffering() bool                        { return this.buffering }
func (this *NativeFs) StartBuffering()                          { this.buffering = true }
func (this *NativeFs) StopBuffering()                           { this.buffering = false }
func (this *NativeFs) InitRegistryFiles(registry RegistryFiles) { _, _ = this, registry }
func (this *NativeFs) DiskFreeSpace(path string) int64 {
	var st syscall.Statfs_t
	target := this.toAbs(path)
	if err := syscall.Statfs(target, &st); err != nil {
		if err2 := syscall.Statfs(this.root, &st); err2 != nil {
			return 0
		}
	}
	return int64(st.Bavail) * int64(st.Bsize)
}
func (this *NativeFs) DiskTotalSpace(path string) int64 {
	var st syscall.Statfs_t
	target := this.toAbs(path)
	if err := syscall.Statfs(target, &st); err != nil {
		if err2 := syscall.Statfs(this.root, &st); err2 != nil {
			return 0
		}
	}
	return int64(st.Blocks) * int64(st.Bsize)
}
func (this *NativeFs) SetChown(path string, user any) *bool {
	uid, ok := parseID(user)
	if !ok {
		v := false
		return &v
	}
	info, err := os.Stat(this.toAbs(path))
	if err != nil {
		v := false
		return &v
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		v := false
		return &v
	}
	err = os.Chown(this.toAbs(path), uid, int(stat.Gid))
	v := err == nil
	return &v
}
func (this *NativeFs) SetChgrp(path string, group any) *bool {
	gid, ok := parseID(group)
	if !ok {
		v := false
		return &v
	}
	info, err := os.Stat(this.toAbs(path))
	if err != nil {
		v := false
		return &v
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		v := false
		return &v
	}
	err = os.Chown(this.toAbs(path), int(stat.Uid), gid)
	v := err == nil
	return &v
}

func parseID(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case uint32:
		return int(n), true
	case string:
		id, err := strconv.Atoi(n)
		return id, err == nil
	default:
		return 0, false
	}
}
func (this *NativeFs) LinkTo(path string, link string, context stream.Interface) *bool {
	v := false
	return &v
}

func (this *NativeFs) GetInfo(path string) *EntityInfo {
	e := NewEntity(path)
	info := e.GetInfo()
	return &info
}

func (this *NativeFs) Entities(path string) PathIterator {
	ents := NewPath(path).Entities(nil)
	return &sliceIterator{items: ents}
}

func (this *NativeFs) GetContent(path string, option *ReadOption) *string {
	b, err := os.ReadFile(this.toAbs(path))
	if err != nil {
		return nil
	}
	s := string(b)
	return &s
}

func (this *NativeFs) PutContent(path string, data string, option *WriteOption) *int {
	flags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	if option != nil && option.Mode == WriteModeAppend {
		flags = os.O_CREATE | os.O_WRONLY | os.O_APPEND
	}
	if option != nil && option.CreateParents == CreateParentsCreate {
		_ = os.MkdirAll(filepath.Dir(this.toAbs(path)), 0o755)
	}
	f, err := os.OpenFile(this.toAbs(path), flags, 0o644)
	if err != nil {
		return nil
	}
	defer f.Close()
	nw, err := f.WriteString(data)
	if err != nil {
		return nil
	}
	return &nw
}

func (this *NativeFs) Open(path string, mode string, option *OpenOption) stream.Interface {
	flags := os.O_RDONLY
	switch mode {
	case "w", "wb":
		flags = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	case "a", "ab":
		flags = os.O_CREATE | os.O_WRONLY | os.O_APPEND
	case "r+", "rb+", "w+", "wb+", "a+", "ab+":
		flags = os.O_CREATE | os.O_RDWR
	}
	f, err := os.OpenFile(this.toAbs(path), flags, 0o644)
	if err != nil {
		return nil
	}
	return stream.FromReadWriteCloser(f, path)
}

func (this *NativeFs) Hash(path string, algorithm string, option *HashOption) *string {
	var h crypto.Hash
	switch algorithm {
	case "md5":
		h = crypto.MD5
	case "sha1":
		h = crypto.SHA1
	case "sha256":
		h = crypto.SHA256
	default:
		return nil
	}
	if !h.Available() {
		return nil
	}
	f, err := os.Open(this.toAbs(path))
	if err != nil {
		return nil
	}
	defer f.Close()
	hasher := h.New()
	if _, err := io.Copy(hasher, f); err != nil {
		return nil
	}
	s := fmt.Sprintf("%x", hasher.Sum(nil))
	return &s
}

func (this *NativeFs) SetChmod(path string, permissions uint32) *bool {
	err := os.Chmod(this.toAbs(path), os.FileMode(permissions))
	v := err == nil
	return &v
}

func (this *NativeFs) Touch(path string, mtime int64, atime int64) *bool {
	now := time.Now()
	mt := now
	at := now
	if mtime > 0 {
		mt = time.Unix(mtime, 0)
	}
	if atime > 0 {
		at = time.Unix(atime, 0)
	}
	err := os.Chtimes(this.toAbs(path), at, mt)
	v := err == nil
	return &v
}

func (this *NativeFs) Unlink(path string, context stream.Interface) *bool {
	err := os.Remove(this.toAbs(path))
	v := err == nil
	return &v
}

func (this *NativeFs) Mkdir(path string, option *DirOption) *bool {
	mode := os.FileMode(0o755)
	if option != nil && option.Mode != 0 {
		mode = os.FileMode(option.Mode)
	}
	var err error
	if option != nil && option.Recursive {
		err = os.MkdirAll(this.toAbs(path), mode)
	} else {
		err = os.Mkdir(this.toAbs(path), mode)
	}
	v := err == nil
	return &v
}

func (this *NativeFs) Rmdir(path string, context stream.Interface) *bool {
	err := os.Remove(this.toAbs(path))
	v := err == nil
	return &v
}

func (this *NativeFs) RenameTo(path string, destination string, context stream.Interface) *bool {
	err := os.Rename(this.toAbs(path), this.toAbs(destination))
	v := err == nil
	return &v
}

func (this *NativeFs) CopyTo(path string, destination string, context stream.Interface) *bool {
	src, err := os.Open(this.toAbs(path))
	if err != nil {
		v := false
		return &v
	}
	defer src.Close()
	dst, err := os.Create(this.toAbs(destination))
	if err != nil {
		v := false
		return &v
	}
	defer dst.Close()
	_, err = io.Copy(dst, src)
	v := err == nil
	return &v
}

func (this *NativeFs) SymlinkTo(path string, target string) *bool {
	err := os.Symlink(target, this.toAbs(path))
	v := err == nil
	return &v
}

func (this *NativeFs) Realpath(path string) *string {
	rp, err := filepath.EvalSymlinks(this.toAbs(path))
	if err != nil {
		return nil
	}
	return &rp
}
