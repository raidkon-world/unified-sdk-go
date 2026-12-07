package protocol

const (
	FrameCtrl       byte = 0x01
	FrameBlobStream byte = 0x02
	FrameBlobFD     byte = 0x03

	BlobInlineMax = 64 * 1024
	BlobRefTag    = "@blob"
)
