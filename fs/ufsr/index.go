package ufsr

import "fmt"

type IndexHeader struct {
	TypeIndex         int
	PathHashSeed      uint64
	BucketCount       uint64
	MinHash           uint64
	MaxHash           uint64
	BucketTableOffset int
}

type IndexRecord struct {
	Offset            int
	Hash              uint64
	Path              string
	ParentOffset      int
	InnerParentOffset int
	ContentOffset     int
}

func ReadIndexHeader(image *Image, clusters ClustersBlock, indexPageOffset int) IndexHeader {
	page := ReadPage(image, clusters, indexPageOffset)
	readLen := page.ContentSize
	if readLen > indexHeaderSize {
		readLen = indexHeaderSize
	}
	content := image.Read(page.ContentOffset, readLen)
	return IndexHeader{
		TypeIndex:         int(u8(content, 0) & 0x0F),
		PathHashSeed:      u64le(content, 4),
		BucketCount:       u64le(content, 12),
		MinHash:           u64le(content, 20),
		MaxHash:           u64le(content, 28),
		BucketTableOffset: page.ContentOffset + indexHeaderSize,
	}
}

func indexFirstRegionBytes(page PageView) int {
	return page.ContentSize - indexHeaderSize
}

func indexDataByteOffset(image *Image, clusters ClustersBlock, indexPageOffset int, dataByteOffset int) int {
	cursor := indexPageOffset
	first := true
	for {
		page := ReadPage(image, clusters, cursor)
		regionStart := page.ContentOffset
		regionBytes := page.ContentSize
		if first {
			regionStart = page.ContentOffset + indexHeaderSize
			regionBytes = indexFirstRegionBytes(page)
		}
		first = false
		if dataByteOffset < regionBytes {
			return regionStart + dataByteOffset
		}
		dataByteOffset -= regionBytes
		if page.NextOffset == 0 {
			panic("index bucket offset out of range")
		}
		cursor = page.NextOffset
	}
}

func ReadBucketAt(image *Image, clusters ClustersBlock, indexPageOffset int, bucketIndex int) (hash uint64, recordOffset int) {
	abs := indexDataByteOffset(image, clusters, indexPageOffset, bucketIndex*bucketSize)
	raw := image.Read(abs, bucketSize)
	return u64le(raw, 0), int(u64le(raw, 8))
}

func FindRecordOffset(image *Image, clusters ClustersBlock, indexPageOffset int, hash uint64) *int {
	header := ReadIndexHeader(image, clusters, indexPageOffset)
	if header.TypeIndex != typeIndexSortedHash {
		return nil
	}
	if hash < header.MinHash || hash > header.MaxHash || header.BucketCount == 0 {
		return nil
	}
	low := 0
	high := int(header.BucketCount) - 1
	for low <= high {
		mid := (low + high) / 2
		bucketHash, recordOff := ReadBucketAt(image, clusters, indexPageOffset, mid)
		if bucketHash == hash {
			return &recordOff
		}
		if bucketHash < hash {
			low = mid + 1
		} else {
			high = mid - 1
		}
	}
	return nil
}

func ReadIndexRecord(image *Image, recordOffset int) (IndexRecord, error) {
	prefix := image.Read(recordOffset, 16)
	if len(prefix) < 16 {
		return IndexRecord{}, fmt.Errorf("short index record")
	}
	hash := u64le(prefix, 0)
	pathSize := int(u64le(prefix, 8))
	full := image.Read(recordOffset, 40+pathSize)
	if len(full) < 40+pathSize {
		return IndexRecord{}, fmt.Errorf("short index record body")
	}
	path := string(full[16 : 16+pathSize])
	return IndexRecord{
		Offset:            recordOffset,
		Hash:              hash,
		Path:              path,
		ParentOffset:      int(u64le(full, 16+pathSize)),
		InnerParentOffset: int(u64le(full, 24+pathSize)),
		ContentOffset:     int(u64le(full, 32+pathSize)),
	}, nil
}
