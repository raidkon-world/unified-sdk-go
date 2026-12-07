package ufsr

// Multi-page payload writer (parity with sdk/ts/src/ufsr/payloadWriter.ts).

type pageAllocateFunc func(listType string, pageSize int) (int, error)

type PayloadChainPlan struct {
	ClusterType int
	Pages       int
	NeedBytes   int
}

type PayloadPlan struct {
	ClusterType int
	PageType    int
	Pages       uint16
	TotalBytes  int
	PageOffsets []int
}

func planPayloadChain(clusters ClustersBlock, pageType int, dataLength int) PayloadChainPlan {
	headerSize := pageHeaderSize(pageType, clusters, false)
	contHeader := pageHeaderSize(pageType, clusters, true)
	sizes := clusters.FileSizesKib
	if pageType == pageTypeDir {
		sizes = clusters.DirSizesKib
	}

	clusterType := 0
	for index, kib := range sizes {
		pageSize := kib * 1024
		if pageSize-headerSize >= dataLength {
			clusterType = index
			break
		}
		clusterType = index
	}

	pageSize := clusters.PageSizeBytes(pageType, clusterType)
	firstCap := pageSize - headerSize
	contCap := pageSize - contHeader
	if dataLength <= firstCap {
		return PayloadChainPlan{ClusterType: clusterType, Pages: 1, NeedBytes: pageSize}
	}
	remaining := dataLength - firstCap
	extra := (remaining + contCap - 1) / contCap
	return PayloadChainPlan{
		ClusterType: clusterType,
		Pages:       1 + extra,
		NeedBytes:   pageSize * (1 + extra),
	}
}

func allocateAndWritePayload(
	image *Image,
	clusters ClustersBlock,
	pageType int,
	data []byte,
	allocate pageAllocateFunc,
) (PayloadPlan, error) {
	chain := planPayloadChain(clusters, pageType, len(data))
	listType := "file"
	if pageType == pageTypeDir {
		listType = "dir"
	}
	pageSize := clusters.PageSizeBytes(pageType, chain.ClusterType)
	offsets := make([]int, 0, chain.Pages)
	for i := 0; i < chain.Pages; i++ {
		off, err := allocate(listType, pageSize)
		if err != nil {
			return PayloadPlan{}, err
		}
		offsets = append(offsets, off)
	}

	headerSize := pageHeaderSize(pageType, clusters, false)
	contHeader := pageHeaderSize(pageType, clusters, true)
	chainStart := offsets[0]
	cursor := 0
	for i := 0; i < chain.Pages; i++ {
		nextOff := 0
		if i+1 < chain.Pages {
			nextOff = offsets[i+1]
		}
		if i == 0 {
			end := pageSize - headerSize
			if end > len(data) {
				end = len(data)
			}
			chunk := data[:end]
			cursor = len(chunk)
			page, err := encodeFirstPage(pageType, chain.ClusterType, clusters, nextOff, chunk)
			if err != nil {
				return PayloadPlan{}, err
			}
			if err := image.Write(offsets[i], page); err != nil {
				return PayloadPlan{}, err
			}
			continue
		}
		end := cursor + pageSize - contHeader
		if end > len(data) {
			end = len(data)
		}
		chunk := data[cursor:end]
		cursor = end
		page, err := encodeContinuationPage(chainStart, clusters, pageType, chain.ClusterType, nextOff, chunk)
		if err != nil {
			return PayloadPlan{}, err
		}
		if err := image.Write(offsets[i], page); err != nil {
			return PayloadPlan{}, err
		}
	}

	return PayloadPlan{
		ClusterType: chain.ClusterType,
		PageType:    pageType,
		Pages:       uint16(chain.Pages),
		TotalBytes:  len(data),
		PageOffsets: offsets,
	}, nil
}

func writePayloadInPlace(image *Image, clusters ClustersBlock, entry ResolvedEntry, data []byte) error {
	cursor := entry.ContentOffset
	remaining := data
	for len(remaining) > 0 && cursor != 0 {
		page := ReadPage(image, clusters, cursor)
		take := page.ContentSize
		if take > len(remaining) {
			take = len(remaining)
		}
		padded := make([]byte, page.ContentSize)
		copy(padded, remaining[:take])
		if err := image.Write(page.ContentOffset, padded); err != nil {
			return err
		}
		remaining = remaining[take:]
		cursor = page.NextOffset
	}

	child, err := ReadChild(image, clusters, entry.ChildOffset)
	if err != nil {
		return err
	}
	return PatchChildPayloadMeta(
		image,
		clusters,
		entry.ChildOffset,
		uint64(len(data)),
		child.ClusterType,
		child.Pages,
		entry.ContentOffset,
	)
}

func rewriteExistingPayload(
	image *Image,
	clusters ClustersBlock,
	entry ResolvedEntry,
	pageType int,
	data []byte,
	allocate pageAllocateFunc,
) (PayloadPlan, error) {
	child, err := ReadChild(image, clusters, entry.ChildOffset)
	if err != nil {
		return PayloadPlan{}, err
	}

	plan := planPayloadChain(clusters, pageType, len(data))
	if plan.Pages == int(child.Pages) && plan.ClusterType == child.ClusterType {
		if err := writePayloadInPlace(image, clusters, entry, data); err != nil {
			return PayloadPlan{}, err
		}
		return PayloadPlan{
			ClusterType: child.ClusterType,
			PageType:    pageType,
			Pages:       child.Pages,
			TotalBytes:  len(data),
			PageOffsets: []int{entry.ContentOffset},
		}, nil
	}

	pageSize := clusters.PageSizeBytes(pageType, child.ClusterType)
	headerSize := pageHeaderSize(pageType, clusters, false)
	if len(data) <= pageSize-headerSize && plan.Pages == 1 && child.Pages == 1 {
		if err := writePayloadInPlace(image, clusters, entry, data); err != nil {
			return PayloadPlan{}, err
		}
		return PayloadPlan{
			ClusterType: child.ClusterType,
			PageType:    pageType,
			Pages:       1,
			TotalBytes:  len(data),
			PageOffsets: []int{entry.ContentOffset},
		}, nil
	}

	newPlan, err := allocateAndWritePayload(image, clusters, pageType, data, allocate)
	if err != nil {
		return PayloadPlan{}, err
	}
	if err := PatchChildPayloadMeta(
		image,
		clusters,
		entry.ChildOffset,
		uint64(len(data)),
		newPlan.ClusterType,
		newPlan.Pages,
		newPlan.PageOffsets[0],
	); err != nil {
		return PayloadPlan{}, err
	}
	return newPlan, nil
}
