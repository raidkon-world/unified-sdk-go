package fs

import (
	"path/filepath"
	"strings"
)

// RoutedPath is the result of present/stream dispatch.
type RoutedPath struct {
	Present string
	Stream  string
	Fs      Fs
}

var defaultDispatch = NewDispatch(defaultAliasRegistry, defaultFsRegistry)

// Dispatch resolves present paths through AliasRegistry and FsRegistry.
type Dispatch struct {
	aliases *AliasRegistry
	fsReg   *FsRegistry
}

func NewDispatch(aliases *AliasRegistry, fsReg *FsRegistry) *Dispatch {
	return &Dispatch{aliases: aliases, fsReg: fsReg}
}

func (this *Dispatch) Route(presentPath string) RoutedPath {
	present := Normalize(presentPath)
	if !filepath.IsAbs(present) {
		present = Absolute(present)
	}
	stream := this.aliases.Resolve(present)
	return RoutedPath{
		Present: present,
		Stream:  stream,
		Fs:      this.fsReg.Resolve(stream),
	}
}

func (this *Dispatch) Unresolve(streamPath string) string {
	return this.aliases.Unresolve(streamPath)
}

func Route(presentPath string) RoutedPath {
	return defaultDispatch.Route(presentPath)
}

func UnresolveStream(streamPath string) string {
	return defaultAliasRegistry.Unresolve(streamPath)
}

func (this *AliasRegistry) Unresolve(streamPath string) string {
	this.mu.RLock()
	defer this.mu.RUnlock()
	bestMount := ""
	bestDest := ""
	for mount, dests := range this.aliases {
		if len(dests) == 0 {
			continue
		}
		dest := dests[0]
		if strings.HasPrefix(streamPath, dest) && len(dest) > len(bestDest) {
			bestMount = mount
			bestDest = dest
		}
	}
	if bestDest == "" {
		return streamPath
	}
	suffix := strings.TrimPrefix(streamPath, bestDest)
	suffix = strings.TrimPrefix(suffix, "/")
	if suffix == "" {
		return bestMount
	}
	if strings.HasSuffix(bestMount, "/") {
		return bestMount + suffix
	}
	return bestMount + "/" + suffix
}

func resolveFs(path string) Fs {
	return defaultDispatch.Route(path).Fs
}
