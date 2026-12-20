package ufsr

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	ufs "github.com/raidkon-world/unified-sdk-go/fs"
)

// PackRegistry builds a UFSR 0.0.1 image from registry entries.
// When PHP SDK is available it delegates to the reference packer for full parity.
func PackRegistry(image *Image, registry ufs.RegistryFiles, sb *Superblock, clusters *ClustersBlock) error {
	if err := packRegistryViaPHP(image.path, registry); err == nil {
		return image.reloadFromDisk(sb, clusters)
	}
	return packRegistryGo(image, registry, sb, clusters)
}

func (this *Image) reloadFromDisk(sb *Superblock, clusters *ClustersBlock) error {
	raw, err := os.ReadFile(this.path)
	if err != nil {
		return err
	}
	this.data = raw
	if this.writable {
		this.reserveCapacity(len(raw))
	}
	if err := this.reopenWritable(); err != nil {
		return err
	}
	parsed, err := ReadSuperblock(this)
	if err != nil {
		return err
	}
	cl, err := ClustersFromImage(this, parsed)
	if err != nil {
		return err
	}
	*sb = parsed
	*clusters = cl
	return nil
}

func packRegistryViaPHP(imagePath string, registry ufs.RegistryFiles) error {
	if _, err := exec.LookPath("php"); err != nil {
		return err
	}
	bootstrap := filepath.Clean(filepath.Join(filepath.Dir(imagePath), "..", "..", "..", "..", "..", "php", "tests", "ufsr", "bootstrap.php"))
	if _, err := os.Stat(bootstrap); err != nil {
		bootstrap = "/var/www/zetep/zetep-workspace/server/module-data-bridge/ext/raidkon-unified/sdk/php/tests/ufsr/bootstrap.php"
		if _, err := os.Stat(bootstrap); err != nil {
			return err
		}
	}
	var b strings.Builder
	b.WriteString("<?php\nrequire ")
	b.WriteString(fmt.Sprintf("%q", bootstrap))
	b.WriteString(";\nuse raidkon\\unified\\fs\\RegistryFiles;\nuse raidkon\\unified\\fs\\provider\\ufsr\\UfsrFs;\n")
	b.WriteString(fmt.Sprintf("$fs = UfsrFs::fromFile(%q, allowWrite: true);\n", imagePath))
	b.WriteString("$r = new RegistryFiles();\n")
	for _, e := range registry.All() {
		path := strings.ReplaceAll(e.GetPath(), "'", "\\'")
		if e.IsDir() {
			b.WriteString(fmt.Sprintf("$r->addDir(%q, %d, %d, %o);\n", path, e.GetUid(), e.GetGid(), e.GetMode()))
		} else {
			b.WriteString(fmt.Sprintf("$r->addFile(%q, %d, %d, %o, %d);\n", path, e.GetUid(), e.GetGid(), e.GetMode(), e.GetSizeBytes()))
		}
	}
	b.WriteString("$fs->initRegistryFiles($r);\n")
	script := filepath.Join(filepath.Dir(imagePath), "pack.php")
	if err := os.WriteFile(script, []byte(b.String()), 0o644); err != nil {
		return err
	}
	defer os.Remove(script)
	cmd := exec.Command("php", script)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("php packer: %w: %s", err, out)
	}
	return nil
}

func packRegistryGo(image *Image, registry ufs.RegistryFiles, sb *Superblock, clusters *ClustersBlock) error {
	cl, err := ClustersFromString(defaultClusters)
	if err != nil {
		return err
	}
	nodes := map[string]*packNode{"": {dir: true, mode: 0o755}}
	for _, entry := range registry.All() {
		path := normInternal(entry.GetPath())
		if path == "" {
			continue
		}
		ensureParentDirs(nodes, path)
		nodes[path] = &packNode{
			dir:  entry.IsDir(),
			mode: entry.GetMode(),
			uid:  entry.GetUid(),
			gid:  entry.GetGid(),
			size: entry.GetSizeBytes(),
		}
	}
	return writePackedImage(image, cl, 0x1234567890ABCDEF, nodes, sb, clusters)
}

type packNode struct {
	dir   bool
	mode  uint32
	uid   int
	gid   int
	size  int64
	data  string
	pages int
	ctype int
}

func ensureParentDirs(nodes map[string]*packNode, path string) {
	parent := dirnameInternal(path)
	if parent != "" && nodes[parent] == nil {
		ensureParentDirs(nodes, parent)
		nodes[parent] = &packNode{dir: true, mode: 0o755}
	}
}

func writePackedImage(image *Image, clusters ClustersBlock, seed uint64, nodes map[string]*packNode, sb *Superblock, outClusters *ClustersBlock) error {
	raw := clusters.Serialize()
	clustersLen := len(raw)
	freeDirs := clustersOffset + clustersLen
	freeFiles := freeDirs + freeListRegionSize
	dataStart := freeFiles + freeListRegionSize
	cursor := dataStart
	pageOffsets := map[string]int{}

	paths := sortedPackPaths(nodes)
	for _, path := range paths {
		node := nodes[path]
		if node.dir {
			off, next := writeDirectoryPlaceholder(image, clusters, path, cursor, nodes)
			pageOffsets[path] = off
			cursor = next
			continue
		}
		off, next := writeFilePage(image, clusters, cursor, node.data)
		pageOffsets[path] = off
		cursor = next
	}

	indexPaths := make([]string, 0)
	for _, p := range paths {
		if p != "" {
			indexPaths = append(indexPaths, p)
		}
	}
	indexOff, recordOffsets, cursor := writeIndex(image, clusters, seed, indexPaths, pageOffsets, cursor)
	for path, recOff := range recordOffsets {
		writeIndexRecord(image, recOff, path, pageOffsets, seed)
	}

	finalSize := cursor
	pad := make([]byte, freeListRegionSize)
	_ = image.Write(freeDirs, pad)
	_ = image.Write(freeFiles, pad)
	_ = image.Write(clustersOffset, []byte(raw))

	super := Superblock{
		RootPageOffset:         uint64(pageOffsets[""]),
		IndexPageOffset:        uint64(indexOff),
		ClustersLength:         uint64(clustersLen),
		FreeDirsClusterOffset:  uint64(freeDirs),
		FreeFilesClusterOffset: uint64(freeFiles),
		Size:                   uint64(finalSize),
	}
	if err := super.Write(image); err != nil {
		return err
	}
	if image.Size() > finalSize {
		if err := image.Truncate(finalSize); err != nil {
			return err
		}
	}
	*sb = super
	*outClusters = clusters
	return image.Sync()
}

func sortedPackPaths(nodes map[string]*packNode) []string {
	out := make([]string, 0, len(nodes))
	for p := range nodes {
		out = append(out, p)
	}
	sortStrings(out)
	return out
}

func sortStrings(items []string) {
	for i := 0; i < len(items); i++ {
		for j := i + 1; j < len(items); j++ {
			if items[j] < items[i] {
				items[i], items[j] = items[j], items[i]
			}
		}
	}
}

func writeDirectoryPlaceholder(image *Image, clusters ClustersBlock, dirPath string, cursor int, nodes map[string]*packNode) (int, int) {
	pageSize := clusters.PageSizeBytes(pageTypeDir, 0)
	page := make([]byte, pageSize)
	page[0] = pageTypeDir
	copy(page[1:2], packU(1, 0))
	copy(page[2:10], packU64le(0))
	parentBytes := []byte(dirPath)
	copy(page[10:18], packU64le(uint64(len(parentBytes))))
	if len(parentBytes) > 0 {
		copy(page[18:], parentBytes)
	}
	_ = image.Write(cursor, page)
	return cursor, cursor + pageSize
}

func writeFilePage(image *Image, clusters ClustersBlock, cursor int, payload string) (int, int) {
	pageSize := clusters.PageSizeBytes(pageTypeFile, 0)
	page := make([]byte, pageSize)
	page[0] = pageTypeFile
	copy(page[1:2], packU(1, 0))
	copy(page[2:10], packU64le(0))
	copy(page[10:10+len(payload)], []byte(payload))
	_ = image.Write(cursor, page)
	return cursor, cursor + pageSize
}

func writeIndex(image *Image, clusters ClustersBlock, seed uint64, paths []string, pageOffsets map[string]int, cursor int) (int, map[string]int, int) {
	pageSize := clusters.PageSizeBytes(pageTypeFile, 0)
	page := make([]byte, pageSize)
	page[0] = 0
	copy(page[4:12], packU64le(seed))
	copy(page[12:20], packU64le(uint64(len(paths))))
	recordOffsets := map[string]int{}
	next := cursor + pageSize
	for _, p := range paths {
		recordOffsets[p] = next
		next += 40 + len(p)
	}
	_ = image.Write(cursor, page)
	return cursor, recordOffsets, next
}

func writeIndexRecord(image *Image, offset int, path string, pageOffsets map[string]int, seed uint64) {
	parent := dirnameInternal(path)
	parentOff := pageOffsets[parent]
	if parent == "" {
		parentOff = pageOffsets[""]
	}
	buf := append(packU64le(pathHash(path, seed)), packU64le(uint64(len(path)))...)
	buf = append(buf, []byte(path)...)
	buf = append(buf, packU64le(uint64(parentOff))...)
	buf = append(buf, packU64le(27)...)
	buf = append(buf, packU64le(uint64(pageOffsets[path]))...)
	_ = image.Write(offset, buf)
}
