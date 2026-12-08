package ufsr

import (
	"fmt"
	"time"
)

// ImageMutator applies in-place UFSR 0.0.1 mutations (create, rewrite, delete).
type ImageMutator struct {
	image      *Image
	superblock Superblock
	clusters   ClustersBlock
}

func NewImageMutator(image *Image, superblock Superblock, clusters ClustersBlock) *ImageMutator {
	return &ImageMutator{image: image, superblock: superblock, clusters: clusters}
}

func (this *ImageMutator) Superblock() Superblock   { return this.superblock }
func (this *ImageMutator) Clusters() ClustersBlock { return this.clusters }

func (this *ImageMutator) refresh() error {
	sb, err := ReadSuperblock(this.image)
	if err != nil {
		return err
	}
	cl, err := ClustersFromImage(this.image, sb)
	if err != nil {
		return err
	}
	this.superblock = sb
	this.clusters = cl
	return nil
}

func (this *ImageMutator) withLock(fn func() error) error {
	if err := fn(); err != nil {
		return err
	}
	if err := this.image.Sync(); err != nil {
		return err
	}
	return this.refresh()
}

func (this *ImageMutator) allocate(listType string, needBytes int) (int, error) {
	_ = listType
	offset := int(this.superblock.Size)
	newSize := offset + needBytes
	if newSize < int(this.superblock.DataRegionStart())+needBytes {
		newSize = int(this.superblock.DataRegionStart()) + needBytes
	}
	if newSize > this.image.Size() {
		this.superblock = this.superblock.WithSize(uint64(newSize))
		if err := this.image.Truncate(newSize); err != nil {
			return 0, err
		}
		if err := this.superblock.Write(this.image); err != nil {
			return 0, err
		}
	}
	return offset, nil
}

func (this *ImageMutator) allocatePage(listType string, pageSize int) (int, error) {
	return this.allocate(listType, pageSize)
}

func (this *ImageMutator) CreateEntry(internalPath string, childType int, mode uint32, uid, gid int, payload []byte) error {
	return this.withLock(func() error {
		name := basenameInternal(internalPath)
		parentPage, err := this.parentPageForInternal(internalPath)
		if err != nil {
			return err
		}

		var contentOffset int
		var clusterType int
		var pages uint16 = 1

		if childType == childTypeDir {
			parentPathB := []byte(internalPath)
			headerSize := pageHeaderSize(pageTypeDir, this.clusters, false)
			dirHeader := append(packU64le(uint64(len(parentPathB))), parentPathB...)
			dirHeader = append(dirHeader, packU64le(0)...)
			clusterType = this.clusters.PickDirCluster(len(dirHeader), headerSize)
			pageSize := this.clusters.PageSizeBytes(pageTypeDir, clusterType)
			contentOffset, err = this.allocate("dir", pageSize)
			if err != nil {
				return err
			}
			endOffset := contentOffset + headerSize + 16 + len(parentPathB)
			dirHeader = append(packU64le(uint64(len(parentPathB))), parentPathB...)
			dirHeader = append(dirHeader, packU64le(uint64(endOffset))...)
			page, err := encodeFirstPage(pageTypeDir, clusterType, this.clusters, 0, dirHeader)
			if err != nil {
				return err
			}
			if err := this.image.Write(contentOffset, page); err != nil {
				return err
			}
		} else {
			pageType := pageTypeFile
			if childType == childTypeSymlink {
				pageType = pageTypeSymlink
			}
			plan, err := allocateAndWritePayload(this.image, this.clusters, pageType, payload, this.allocatePage)
			if err != nil {
				return err
			}
			clusterType = plan.ClusterType
			pages = plan.Pages
			contentOffset = plan.PageOffsets[0]
		}

		childSize := childSizeBytes(this.clusters, childType, name)
		childOffset, err := reserveChild(this.image, this.clusters, &this.superblock, parentPage, childSize)
		if err != nil {
			return err
		}
		now := uint32(time.Now().Unix())
		encoded := EncodeChild(this.clusters, childType, mode, uid, gid, name, uint64(len(payload)), clusterType, pages, contentOffset, now)
		return writeDirectoryBytes(this.image, this.clusters, &this.superblock, parentPage, childOffset, encoded)
	})
}

func (this *ImageMutator) RewriteFile(entry ResolvedEntry, payload []byte) error {
	return this.withLock(func() error {
		pageType := pageTypeFile
		if entry.IsSymlink() {
			pageType = pageTypeSymlink
		}
		_, err := rewriteExistingPayload(this.image, this.clusters, entry, pageType, payload, this.allocatePage)
		return err
	})
}

func (this *ImageMutator) DeleteEntry(entry ResolvedEntry) error {
	if entry.IsDir() {
		var names []string
		EachChild(this.image, this.clusters, entry.ContentOffset, func(child ChildRecord) {
			names = append(names, child.Name)
		})
		if len(names) > 0 {
			return fmt.Errorf("ENOTEMPTY")
		}
	}
	return this.withLock(func() error {
		return PatchChildDeleted(this.image, entry.ChildOffset, true)
	})
}

func (this *ImageMutator) EnsureDirectory(internalPath string, mode uint32, recursive bool) error {
	if internalPath == "" {
		return nil
	}
	parent := dirnameInternal(internalPath)
	if parent != "" && recursive {
		if this.resolveInternal(parent) == nil {
			if err := this.EnsureDirectory(parent, 0o755, true); err != nil {
				return err
			}
		}
	}
	if this.resolveInternal(internalPath) != nil {
		return nil
	}
	return this.CreateEntry(internalPath, childTypeDir, mode, 0, 0, nil)
}

func (this *ImageMutator) resolveInternal(internal string) *ResolvedEntry {
	trusted := true
	return ResolvePath(this.image, this.superblock, this.clusters, internal, &trusted, true)
}

func (this *ImageMutator) RenameEntry(entry ResolvedEntry, destInternal string) error {
	return this.withLock(func() error {
		if destInternal == "" {
			return fmt.Errorf("invalid destination")
		}
		if entry.InternalPath == destInternal {
			return nil
		}
		destExisting := this.resolveInternal(destInternal)
		if destExisting != nil {
			if destExisting.IsDir() {
				return fmt.Errorf("EISDIR")
			}
			if err := this.DeleteEntry(*destExisting); err != nil {
				return err
			}
		}
		destParentPage, err := this.parentPageForInternal(destInternal)
		if err != nil {
			return err
		}
		destName := basenameInternal(destInternal)
		child, err := ReadChild(this.image, this.clusters, entry.ChildOffset)
		if err != nil {
			return err
		}
		if child.Deleted {
			return fmt.Errorf("ENOENT")
		}
		if err := PatchChildDeleted(this.image, entry.ChildOffset, true); err != nil {
			return err
		}
		childSize := childSizeBytes(this.clusters, child.Type, destName)
		childOffset, err := reserveChild(this.image, this.clusters, &this.superblock, destParentPage, childSize)
		if err != nil {
			return err
		}
		now := uint32(time.Now().Unix())
		encoded := EncodeChild(
			this.clusters,
			child.Type,
			child.Mode,
			int(child.UID),
			int(child.GID),
			destName,
			child.Size,
			child.ClusterType,
			child.Pages,
			child.ContentOffset,
			now,
		)
		return writeDirectoryBytes(this.image, this.clusters, &this.superblock, destParentPage, childOffset, encoded)
	})
}

func (this *ImageMutator) parentPageForInternal(internalPath string) (int, error) {
	parent := dirnameInternal(internalPath)
	if parent == "" {
		return int(this.superblock.RootPageOffset), nil
	}
	entry := this.resolveInternal(parent)
	if entry == nil {
		return 0, fmt.Errorf("parent not found")
	}
	return entry.ContentOffset, nil
}
