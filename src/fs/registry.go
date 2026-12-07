package fs

import (
	"sort"
	"strings"
	"sync"
)

type AliasRegistry struct {
	mu      sync.RWMutex
	aliases map[string][]string
}

func NewAliasRegistry() *AliasRegistry {
	return &AliasRegistry{aliases: map[string][]string{}}
}

func (this *AliasRegistry) Register(mount string, dests []string, replace bool) {
	this.mu.Lock()
	defer this.mu.Unlock()
	if !replace {
		if _, ok := this.aliases[mount]; ok {
			return
		}
	}
	this.aliases[mount] = append([]string{}, dests...)
}

func (this *AliasRegistry) Resolve(path string) string {
	this.mu.RLock()
	defer this.mu.RUnlock()
	best := ""
	for m := range this.aliases {
		if strings.HasPrefix(path, m) && len(m) > len(best) {
			best = m
		}
	}
	if best == "" {
		return path
	}
	ds := this.aliases[best]
	if len(ds) == 0 {
		return path
	}
	suffix := strings.TrimPrefix(path, best)
	suffix = strings.TrimPrefix(suffix, "/")
	dest := ds[0]
	if suffix == "" {
		return dest
	}
	if strings.HasSuffix(dest, "/") {
		return dest + suffix
	}
	return dest + "/" + suffix
}

type FsRegistry struct {
	mu     sync.RWMutex
	items  map[string]Fs
	native Fs
}

func NewFsRegistry(native Fs) *FsRegistry {
	return &FsRegistry{
		items:  map[string]Fs{},
		native: native,
	}
}

func (this *FsRegistry) Register(prefix string, handler Fs) {
	this.mu.Lock()
	this.items[prefix] = handler
	this.mu.Unlock()
}

func (this *FsRegistry) Resolve(path string) Fs {
	this.mu.RLock()
	defer this.mu.RUnlock()
	prefixes := make([]string, 0, len(this.items))
	for p := range this.items {
		if strings.HasPrefix(path, p) {
			prefixes = append(prefixes, p)
		}
	}
	if len(prefixes) == 0 {
		return this.native
	}
	sort.Slice(prefixes, func(i, j int) bool { return len(prefixes[i]) > len(prefixes[j]) })
	return this.items[prefixes[0]]
}

var (
	defaultAliasRegistry = NewAliasRegistry()
	defaultFsRegistry    = NewFsRegistry(NewNativeFs("/"))
)

func AliasRegistryDefault() *AliasRegistry { return defaultAliasRegistry }
func FsRegistryDefault() *FsRegistry       { return defaultFsRegistry }
