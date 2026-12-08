package fs

import "github.com/raidkon-world/unified-sdk-go/stream"

type PathType string

const (
	PathTypeFile    PathType = "file"
	PathTypeDir     PathType = "dir"
	PathTypeLink    PathType = "link"
	PathTypeUnknown PathType = "unknown"
)

type WriteMode int

const (
	WriteModeReplace WriteMode = iota + 1
	WriteModeAppend
)

type WriteConflictPolicy int

const (
	WriteConflictOverwrite WriteConflictPolicy = iota + 1
	WriteConflictFailIfExists
)

type CreateParentsPolicy int

const (
	CreateParentsSkip CreateParentsPolicy = iota + 1
	CreateParentsCreate
)

type AtomicWriteStrategy int

const (
	AtomicWriteNone AtomicWriteStrategy = iota + 1
	AtomicWriteTempAndRename
)

type ReadOption struct {
	UseIncludePath bool
	Context        stream.Interface
	Offset         int64
	Length         *int64
}

type OpenOption struct {
	UseIncludePath bool
	Context        stream.Interface
}

type WriteOption struct {
	Mode          WriteMode
	Conflict      WriteConflictPolicy
	CreateParents CreateParentsPolicy
	Atomic        AtomicWriteStrategy
	Lock          bool
	Context       stream.Interface
}

type DirOption struct {
	Recursive bool
	Mode      uint32
}

type HashOption struct {
	Offset int64
	Length *int64
}

type EntitiesOption struct {
	SkipDotDirs bool
	Recursive   bool
	Filter      func(*Entity) bool
}
