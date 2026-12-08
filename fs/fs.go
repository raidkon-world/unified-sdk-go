package fs

import "github.com/raidkon-world/unified-sdk-go/stream"

type RegistryEntryType int

const (
	RegistryEntryFile RegistryEntryType = iota + 1
	RegistryEntryDir
)

type RegistryEntry interface {
	GetType() RegistryEntryType
	GetPath() string
	GetUid() int
	GetGid() int
	GetMode() uint32
	GetSizeBytes() int64
	IsDir() bool
	IsFile() bool
}

type RegistryFiles interface {
	All() []RegistryEntry
}

type Fs interface {
	GetRootDir() string
	IsOwn(path string) bool
	Entities(path string) PathIterator
	ClearCache(path string)
	GetInfo(path string) *EntityInfo
	GetContent(path string, option *ReadOption) *string
	PutContent(path string, data string, option *WriteOption) *int
	Open(path string, mode string, option *OpenOption) stream.Interface
	Hash(path string, algorithm string, option *HashOption) *string
	SetChmod(path string, permissions uint32) *bool
	SetChown(path string, user any) *bool
	SetChgrp(path string, group any) *bool
	Touch(path string, mtime int64, atime int64) *bool
	Unlink(path string, context stream.Interface) *bool
	Mkdir(path string, option *DirOption) *bool
	Rmdir(path string, context stream.Interface) *bool
	RenameTo(path string, destination string, context stream.Interface) *bool
	CopyTo(path string, destination string, context stream.Interface) *bool
	LinkTo(path string, link string, context stream.Interface) *bool
	SymlinkTo(path string, target string) *bool
	Realpath(path string) *string
	IsUpload(path string) bool
	MoveUpload(from string, to string) bool
	DiskFreeSpace(path string) int64
	DiskTotalSpace(path string) int64
	IsBuffering() bool
	StartBuffering()
	StopBuffering()
	InitRegistryFiles(registry RegistryFiles)
}
