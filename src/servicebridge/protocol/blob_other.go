//go:build !linux

package protocol

type blobFrame struct {
	typ  byte
	body []byte
	fd   int
}

func buildBlobFrames(c *Conn, id uint32, data []byte) []blobFrame {
	if len(data) <= BlobInlineMax {
		return nil
	}
	_ = c
	return []blobFrame{buildBlobStreamFrame(id, data)}
}
