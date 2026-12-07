package ufsr

import "fmt"

type PageView struct {
	PageOffset       int
	PageType         int
	ClusterType      int
	PageSizeBytes    int
	ContentOffset    int
	ContentSize      int
	NextOffset       int
	IsContinuation   bool
	ChainStartOffset int
}

func ReadPage(image *Image, clusters ClustersBlock, pageOffset int) PageView {
	flags := int(u8(image.Read(pageOffset, 1), 0))
	cont := (flags >> 2) & 1
	if cont == 1 {
		header := image.Read(pageOffset, 17)
		chainStart := int(u64le(header, 1))
		nextOffset := int(u64le(header, 9))
		chain := ReadPage(image, clusters, chainStart)
		contentOffset := pageOffset + 17
		contentSize := chain.PageSizeBytes - 17
		return PageView{
			PageOffset:       pageOffset,
			PageType:         chain.PageType,
			ClusterType:      chain.ClusterType,
			PageSizeBytes:    chain.PageSizeBytes,
			ContentOffset:    contentOffset,
			ContentSize:      contentSize,
			NextOffset:       nextOffset,
			IsContinuation:   true,
			ChainStartOffset: chainStart,
		}
	}

	pageType := flags & 3
	typeBytes := clusters.FileTypeBytes()
	if pageType == pageTypeDir {
		typeBytes = clusters.DirTypeBytes()
	}
	headerSize := 1 + typeBytes + 8
	header := image.Read(pageOffset, headerSize)
	clusterType := uLe(header, 1, clusters.FunBits)
	if pageType == pageTypeDir {
		clusterType = uLe(header, 1, clusters.DunBits)
	}
	nextOffset := int(u64le(header, 1+typeBytes))
	pageSize := clusters.PageSizeBytes(pageType, clusterType)
	return PageView{
		PageOffset:       pageOffset,
		PageType:         pageType,
		ClusterType:      clusterType,
		PageSizeBytes:    pageSize,
		ContentOffset:    pageOffset + headerSize,
		ContentSize:      pageSize - headerSize,
		NextOffset:       nextOffset,
		IsContinuation:   false,
		ChainStartOffset: pageOffset,
	}
}

func pageHeaderSize(pageType int, clusters ClustersBlock, continuation bool) int {
	if continuation {
		return 17
	}
	typeBytes := clusters.FileTypeBytes()
	if pageType == pageTypeDir {
		typeBytes = clusters.DirTypeBytes()
	}
	return 1 + typeBytes + 8
}

func encodeFirstPage(pageType int, clusterType int, clusters ClustersBlock, nextOffset int, content []byte) ([]byte, error) {
	bits := clusters.FunBits
	if pageType == pageTypeDir {
		bits = clusters.DunBits
	}
	pageSize := clusters.PageSizeBytes(pageType, clusterType)
	header := append(packU8(pageType&3), packU(bits, clusterType)...)
	header = append(header, packU64le(uint64(nextOffset))...)
	padLen := pageSize - len(header) - len(content)
	if padLen < 0 {
		return nil, fmt.Errorf("page content exceeds cluster capacity")
	}
	page := append(header, content...)
	if padLen > 0 {
		page = append(page, make([]byte, padLen)...)
	}
	return page, nil
}

func encodeContinuationPage(chainStartOffset int, clusters ClustersBlock, pageType int, clusterType int, nextOffset int, content []byte) ([]byte, error) {
	pageSize := clusters.PageSizeBytes(pageType, clusterType)
	header := append(packU8(4), packU64le(uint64(chainStartOffset))...)
	header = append(header, packU64le(uint64(nextOffset))...)
	padLen := pageSize - len(header) - len(content)
	if padLen < 0 {
		return nil, fmt.Errorf("page content exceeds cluster capacity")
	}
	page := append(header, content...)
	if padLen > 0 {
		page = append(page, make([]byte, padLen)...)
	}
	return page, nil
}
