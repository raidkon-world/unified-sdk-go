package ufsr

import (
	"os"
)

// BuildExampleV2Image writes the minimal teaching image from docs/ufsr/example.md.
func BuildExampleV2Image(path string) error {
	const imageSize = 0x01001470
	data := make([]byte, imageSize)

	copy(data[0:4], []byte(magic))
	copy(data[4:8], packU32le(formatVersion))
	copy(data[8:16], packU64le(0x0100003F))
	copy(data[16:24], packU64le(0x01000C3F))
	copy(data[24:32], packU64le(7))
	copy(data[32:40], packU64le(63))
	copy(data[40:48], packU64le(0x0080003F))
	copy(data[48:56], packU64le(imageSize))
	copy(data[56:63], []byte("1.4;2.4"))

	// Root directory page @ 0x0100003F
	root := 0x0100003F
	data[root] = 0
	data[root+1] = 0
	copy(data[root+2:root+10], packU64le(0))
	copy(data[root+10:root+18], packU64le(0))
	copy(data[root+18:root+26], packU64le(0x01000093))

	child := 0x0100005A
	data[child] = 1 // file
	copy(data[child+1:child+5], packU32le(0))
	copy(data[child+5:child+9], packU32le(0))
	copy(data[child+9:child+13], packU32le(0))
	copy(data[child+13:child+17], packU32le(0))
	copy(data[child+17:child+21], packU32le(0o644))
	copy(data[child+21:child+23], packU16le(0))
	copy(data[child+23:child+25], packU16le(0))
	copy(data[child+25:child+29], packU32le(9))
	copy(data[child+29:child+37], packU64le(3))
	data[child+37] = 0
	copy(data[child+38:child+40], packU16le(1))
	copy(data[child+40:child+48], packU64le(0x0100043F))
	copy(data[child+48:child+57], []byte("hello.txt"))

	// hello.txt payload page
	filePage := 0x0100043F
	data[filePage] = 1
	data[filePage+1] = 0
	copy(data[filePage+2:filePage+10], packU64le(0))
	copy(data[filePage+11:filePage+14], []byte("Hi\n"))

	// Index page
	indexPage := 0x01000C3F
	data[indexPage] = 0
	data[indexPage+1] = 0
	copy(data[indexPage+2:indexPage+10], packU64le(0))
	copy(data[indexPage+11:indexPage+15], []byte{0, 0, 0, 0})
	copy(data[indexPage+15:indexPage+23], packU64le(0x1234567890ABCDEF))
	copy(data[indexPage+23:indexPage+31], packU64le(1))
	copy(data[indexPage+31:indexPage+39], packU64le(0x20B5E3EEB4792C4D))
	copy(data[indexPage+39:indexPage+47], packU64le(0x20B5E3EEB4792C4D))
	copy(data[indexPage+47:indexPage+55], packU64le(0x0100143F))

	// Index record
	record := 0x0100143F
	copy(data[record:record+8], packU64le(0x20B5E3EEB4792C4D))
	copy(data[record+8:record+16], packU64le(9))
	copy(data[record+16:record+25], []byte("hello.txt"))
	copy(data[record+25:record+33], packU64le(0x0100003F))
	copy(data[record+33:record+41], packU64le(27))
	copy(data[record+41:record+49], packU64le(0x0100043F))

	return os.WriteFile(path, data, 0o644)
}
