package ufsr

import (
	"fmt"
	"time"
)

type ChildRecord struct {
	Offset        int
	Type          int
	Deleted       bool
	CreateAt      uint32
	LastUpdateAt  uint32
	Atime         uint32
	Ctime         uint32
	Mode          uint32
	UID           uint16
	GID           uint16
	Name          string
	Size          uint64
	ClusterType   int
	Pages         uint16
	ContentOffset int
}

func (this ChildRecord) IsDir() bool      { return this.Type == childTypeDir }
func (this ChildRecord) IsFile() bool     { return this.Type == childTypeFile }
func (this ChildRecord) IsSymlink() bool  { return this.Type == childTypeSymlink }

func ReadChild(image *Image, clusters ClustersBlock, offset int) (ChildRecord, error) {
	prefix := image.Read(offset, 37)
	if len(prefix) < 37 {
		return ChildRecord{}, fmt.Errorf("short child record")
	}
	flags := int(u8(prefix, 0))
	typ := flags & 3
	deleted := ((flags >> 2) & 1) == 1
	typeBytes := clusters.FileTypeBytes()
	if typ == childTypeDir {
		typeBytes = clusters.DirTypeBytes()
	}
	totalPrefix := childFixedSize + typeBytes
	bytes := image.Read(offset, totalPrefix)
	if len(bytes) < totalPrefix {
		return ChildRecord{}, fmt.Errorf("short child prefix")
	}
	nameSize := int(u32le(bytes, 25))
	if nameSize > 4096 {
		return ChildRecord{}, fmt.Errorf("invalid child name size")
	}
	full := image.Read(offset, totalPrefix+nameSize)
	if len(full) < totalPrefix+nameSize {
		return ChildRecord{}, fmt.Errorf("short child record")
	}
	name := string(full[totalPrefix:])
	return ChildRecord{
		Offset:        offset,
		Type:          typ,
		Deleted:       deleted,
		CreateAt:      u32le(bytes, 1),
		LastUpdateAt:  u32le(bytes, 5),
		Atime:         u32le(bytes, 9),
		Ctime:         u32le(bytes, 13),
		Mode:          u32le(bytes, 17),
		UID:           u16le(bytes, 21),
		GID:           u16le(bytes, 23),
		Name:          name,
		Size:          u64le(bytes, 29),
		ClusterType:   uLe(bytes, 37, clusters.FunBits),
		Pages:         u16le(bytes, 37+typeBytes),
		ContentOffset: int(u64le(bytes, 39+typeBytes)),
	}, nil
}

func childSizeBytes(clusters ClustersBlock, typ int, name string) int {
	typeBytes := clusters.FileTypeBytes()
	if typ == childTypeDir {
		typeBytes = clusters.DirTypeBytes()
	}
	return childFixedSize + typeBytes + len(name)
}

type DirectoryHeader struct {
	ParentPath    string
	EndOffset     int
	ChildrenStart int
}

func ReadDirectoryHeader(image *Image, clusters ClustersBlock, parentPageOffset int) DirectoryHeader {
	page := ReadPage(image, clusters, parentPageOffset)
	content := image.Read(page.ContentOffset, page.ContentSize)
	if len(content) < 16 {
		return DirectoryHeader{ChildrenStart: page.ContentOffset, EndOffset: page.ContentOffset}
	}
	parentPathSize := int(u64le(content, 0))
	if parentPathSize < 0 || parentPathSize > 4096 || len(content) < 16+parentPathSize {
		return DirectoryHeader{ChildrenStart: page.ContentOffset, EndOffset: page.ContentOffset}
	}
	parentPath := ""
	if parentPathSize > 0 {
		parentPath = string(content[8 : 8+parentPathSize])
	}
	endOffset := int(u64le(content, 8+parentPathSize))
	childrenStart := page.ContentOffset + 16 + parentPathSize
	return DirectoryHeader{ParentPath: parentPath, EndOffset: endOffset, ChildrenStart: childrenStart}
}

func EachChild(image *Image, clusters ClustersBlock, parentPageOffset int, consumer func(ChildRecord)) {
	header := ReadDirectoryHeader(image, clusters, parentPageOffset)
	endOffset := header.EndOffset
	pageCursor := parentPageOffset
	first := true
	offset := 0

	for pageCursor != 0 {
		page := ReadPage(image, clusters, pageCursor)
		regionStart := page.ContentOffset
		if first {
			regionStart = header.ChildrenStart
			offset = regionStart
			first = false
		} else if offset < regionStart {
			offset = regionStart
		}
		contentEnd := page.ContentOffset + page.ContentSize

		for offset < contentEnd && offset < endOffset {
			if contentEnd-offset < 37 {
				break
			}
			child, err := ReadChild(image, clusters, offset)
			if err != nil {
				break
			}
			if child.Name == "" {
				break
			}
			step := childSizeBytes(clusters, child.Type, child.Name)
			if step <= 0 || offset+step > contentEnd {
				break
			}
			if !child.Deleted {
				consumer(child)
			}
			offset += step
		}

		if page.NextOffset == 0 || offset >= endOffset {
			break
		}
		pageCursor = page.NextOffset
	}
}

func FindChild(image *Image, clusters ClustersBlock, parentPageOffset int, name string) *ChildRecord {
	var found *ChildRecord
	EachChild(image, clusters, parentPageOffset, func(child ChildRecord) {
		if child.Deleted {
			return
		}
		if child.Name == name {
			cp := child
			found = &cp
		}
	})
	return found
}

func EncodeChild(clusters ClustersBlock, childType int, mode uint32, uid, gid int, name string, size uint64, clusterType int, pages uint16, contentOffset int, now uint32) []byte {
	typeBytes := clusters.FileTypeBytes()
	bits := clusters.FunBits
	if childType == childTypeDir {
		typeBytes = clusters.DirTypeBytes()
		bits = clusters.DunBits
	}
	nameBytes := []byte(name)
	buf := append(packU8(childType&3), packU32le(int(now))...)
	buf = append(buf, packU32le(int(now))...)
	buf = append(buf, packU32le(int(now))...)
	buf = append(buf, packU32le(int(now))...)
	buf = append(buf, packU32le(int(mode))...)
	buf = append(buf, packU16le(uid)...)
	buf = append(buf, packU16le(gid)...)
	buf = append(buf, packU32le(len(nameBytes))...)
	buf = append(buf, packU64le(size)...)
	buf = append(buf, packU(bits, clusterType)...)
	buf = append(buf, packU16le(int(pages))...)
	buf = append(buf, packU64le(uint64(contentOffset))...)
	buf = append(buf, nameBytes...)
	_ = typeBytes
	return buf
}

func encodeChildState(clusters ClustersBlock, child ChildRecord, deleted bool) []byte {
	flags := (child.Type & 3)
	if deleted {
		flags |= 4
	}
	typeBytes := clusters.FileTypeBytes()
	bits := clusters.FunBits
	if child.Type == childTypeDir {
		typeBytes = clusters.DirTypeBytes()
		bits = clusters.DunBits
	}
	nameBytes := []byte(child.Name)
	buf := append(packU8(flags), packU32le(int(child.CreateAt))...)
	buf = append(buf, packU32le(int(child.LastUpdateAt))...)
	buf = append(buf, packU32le(int(child.Atime))...)
	buf = append(buf, packU32le(int(child.Ctime))...)
	buf = append(buf, packU32le(int(child.Mode))...)
	buf = append(buf, packU16le(int(child.UID))...)
	buf = append(buf, packU16le(int(child.GID))...)
	buf = append(buf, packU32le(len(nameBytes))...)
	buf = append(buf, packU64le(child.Size)...)
	buf = append(buf, packU(bits, child.ClusterType)...)
	buf = append(buf, packU16le(int(child.Pages))...)
	buf = append(buf, packU64le(uint64(child.ContentOffset))...)
	buf = append(buf, nameBytes...)
	_ = typeBytes
	return buf
}

func PatchChildDeleted(image *Image, offset int, deleted bool) error {
	flags := int(u8(image.Read(offset, 1), 0))
	if deleted {
		flags |= 4
	} else {
		flags &^= 4
	}
	return image.Write(offset, packU8(flags))
}

func PatchChildTimes(image *Image, offset int, mtime, atime, ctime *uint32) error {
	if mtime != nil {
		if err := image.Write(offset+5, packU32le(int(*mtime))); err != nil {
			return err
		}
	}
	if atime != nil {
		if err := image.Write(offset+9, packU32le(int(*atime))); err != nil {
			return err
		}
	}
	if ctime != nil {
		if err := image.Write(offset+13, packU32le(int(*ctime))); err != nil {
			return err
		}
	}
	return nil
}

func PatchChildModeOwner(image *Image, offset int, mode *uint32, uid, gid *uint16) error {
	if mode != nil {
		if err := image.Write(offset+17, packU32le(int(*mode))); err != nil {
			return err
		}
	}
	if uid != nil {
		if err := image.Write(offset+21, packU16le(int(*uid))); err != nil {
			return err
		}
	}
	if gid != nil {
		if err := image.Write(offset+23, packU16le(int(*gid))); err != nil {
			return err
		}
	}
	return nil
}

func PatchChildPayloadMeta(image *Image, clusters ClustersBlock, offset int, size uint64, clusterType int, pages uint16, contentOffset int) error {
	child, err := ReadChild(image, clusters, offset)
	if err != nil {
		return err
	}
	now := uint32(time.Now().Unix())
	child.Size = size
	child.ClusterType = clusterType
	child.Pages = pages
	child.ContentOffset = contentOffset
	child.LastUpdateAt = now
	child.Ctime = now
	return image.Write(offset, encodeChildState(clusters, child, child.Deleted))
}

func endOffsetFieldAbs(image *Image, clusters ClustersBlock, parentPageOffset int) int {
	header := ReadDirectoryHeader(image, clusters, parentPageOffset)
	return header.ChildrenStart - 8
}

func actualChildrenEnd(image *Image, clusters ClustersBlock, parentPageOffset int) int {
	header := ReadDirectoryHeader(image, clusters, parentPageOffset)
	tail := header.ChildrenStart
	EachChild(image, clusters, parentPageOffset, func(child ChildRecord) {
		end := child.Offset + childSizeBytes(clusters, child.Type, child.Name)
		if end > tail {
			tail = end
		}
	})
	return tail
}

func childrenPhysicalEnd(image *Image, clusters ClustersBlock, parentPageOffset int) int {
	cursor := parentPageOffset
	end := 0
	first := true
	for {
		page := ReadPage(image, clusters, cursor)
		if first {
			header := ReadDirectoryHeader(image, clusters, cursor)
			if header.ChildrenStart > end {
				end = header.ChildrenStart
			}
			first = false
		}
		regionEnd := page.ContentOffset + page.ContentSize
		if regionEnd > end {
			end = regionEnd
		}
		if page.NextOffset == 0 {
			break
		}
		cursor = page.NextOffset
	}
	return end
}

func growImageForDirPage(image *Image, sb *Superblock, needBytes int) error {
	newSize := int(sb.Size)
	if newSize < needBytes {
		newSize = needBytes
	}
	minSize := int(sb.DataRegionStart()) + needBytes
	if newSize < minSize {
		newSize = minSize
	}
	if err := image.Truncate(newSize); err != nil {
		return err
	}
	updated := sb.WithSize(uint64(newSize))
	if err := updated.Write(image); err != nil {
		return err
	}
	*sb = updated
	return nil
}

func ensureChildrenCapacity(image *Image, clusters ClustersBlock, sb *Superblock, parentPageOffset int, requiredEndOffset int) error {
	for childrenPhysicalEnd(image, clusters, parentPageOffset) < requiredEndOffset {
		cursor := parentPageOffset
		lastOffset := parentPageOffset
		for {
			page := ReadPage(image, clusters, cursor)
			lastOffset = cursor
			if page.NextOffset == 0 {
				break
			}
			cursor = page.NextOffset
		}
		lastPage := ReadPage(image, clusters, lastOffset)
		newPageOffset := lastOffset + lastPage.PageSizeBytes
		if newPageOffset+lastPage.PageSizeBytes > int(sb.Size) {
			if err := growImageForDirPage(image, sb, newPageOffset+lastPage.PageSizeBytes); err != nil {
				return err
			}
		}
		nextFieldOffset := lastOffset + 1 + clusters.DirTypeBytes()
		if lastPage.IsContinuation {
			nextFieldOffset = lastOffset + 9
		}
		if err := image.Write(nextFieldOffset, packU64le(uint64(newPageOffset))); err != nil {
			return err
		}
		continuation, err := encodeContinuationPage(parentPageOffset, clusters, pageTypeDir, lastPage.ClusterType, 0, nil)
		if err != nil {
			return err
		}
		if err := image.Write(newPageOffset, continuation); err != nil {
			return err
		}
	}
	return nil
}

func writeDirectoryBytes(image *Image, clusters ClustersBlock, sb *Superblock, parentPageOffset int, absoluteOffset int, data []byte) error {
	if err := ensureChildrenCapacity(image, clusters, sb, parentPageOffset, absoluteOffset+len(data)); err != nil {
		return err
	}
	cursor := parentPageOffset
	first := true
	remaining := data
	writeAt := absoluteOffset
	for len(remaining) > 0 {
		page := ReadPage(image, clusters, cursor)
		regionStart := page.ContentOffset
		if first {
			regionStart = ReadDirectoryHeader(image, clusters, cursor).ChildrenStart
			first = false
		}
		regionEnd := page.ContentOffset + page.ContentSize
		if writeAt >= regionEnd {
			if page.NextOffset == 0 {
				break
			}
			cursor = page.NextOffset
			continue
		}
		if writeAt < regionStart {
			writeAt = regionStart
		}
		take := len(remaining)
		if avail := regionEnd - writeAt; take > avail {
			take = avail
		}
		if err := image.Write(writeAt, remaining[:take]); err != nil {
			return err
		}
		remaining = remaining[take:]
		writeAt += take
		if len(remaining) == 0 {
			break
		}
		if page.NextOffset == 0 {
			break
		}
		cursor = page.NextOffset
	}
	if len(remaining) > 0 {
		return fmt.Errorf("directory write incomplete")
	}
	return nil
}

func reserveChild(image *Image, clusters ClustersBlock, sb *Superblock, parentPage int, childSize int) (int, error) {
	field := endOffsetFieldAbs(image, clusters, parentPage)
	endOffset := int(u64le(image.Read(field, 8), 0))
	tail := actualChildrenEnd(image, clusters, parentPage)
	if tail < endOffset {
		endOffset = tail
	}
	childOffset := endOffset
	newEnd := endOffset + childSize
	if err := ensureChildrenCapacity(image, clusters, sb, parentPage, newEnd); err != nil {
		return 0, err
	}
	if err := image.Write(field, packU64le(uint64(newEnd))); err != nil {
		return 0, err
	}
	return childOffset, nil
}
