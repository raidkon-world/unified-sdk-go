package ufsr

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/zeebo/xxh3"
)

func normInternal(path string) string {
	path = strings.ReplaceAll(path, "\\", "/")
	path = strings.Trim(path, "/")
	if path == "." || path == "" {
		return ""
	}
	var segments []string
	for _, segment := range strings.Split(path, "/") {
		if segment == "" || segment == "." {
			continue
		}
		if segment == ".." {
			if len(segments) > 0 {
				segments = segments[:len(segments)-1]
			}
			continue
		}
		segments = append(segments, segment)
	}
	return strings.Join(segments, "/")
}

func toInternal(mountPath string, canonicalPath string) string {
	mount := strings.TrimRight(mountPath, "/")
	if canonicalPath == mount {
		return ""
	}
	prefix := mount + "/"
	if !strings.HasPrefix(canonicalPath, prefix) {
		return ""
	}
	return normInternal(canonicalPath[len(prefix):])
}

func fromInternal(mountPath string, internal string) string {
	mount := strings.TrimRight(mountPath, "/")
	if internal == "" {
		return mount
	}
	return mount + "/" + internal
}

func dirnameInternal(internal string) string {
	if internal == "" {
		return ""
	}
	if i := strings.LastIndex(internal, "/"); i >= 0 {
		return internal[:i]
	}
	return ""
}

func basenameInternal(internal string) string {
	if internal == "" {
		return ""
	}
	if i := strings.LastIndex(internal, "/"); i >= 0 {
		return internal[i+1:]
	}
	return internal
}

func joinInternal(parent string, name string) string {
	if parent == "" {
		return name
	}
	return parent + "/" + name
}

func segmentsInternal(internal string) []string {
	if internal == "" {
		return nil
	}
	return strings.Split(internal, "/")
}

func pathHash(internalPath string, seed uint64) uint64 {
	h := xxh3.HashStringSeed(internalPath, seed)
	hex := fmt.Sprintf("%016x", h)
	v, _ := parseHexU64(hex[:15])
	return v
}

func parseHexU64(s string) (uint64, error) {
	var v uint64
	_, err := fmt.Sscanf(s, "%x", &v)
	return v, err
}

func absolutePath(path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	a, _ := filepath.Abs(path)
	return a
}
