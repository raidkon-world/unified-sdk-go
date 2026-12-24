package ufsr

import (
	"fmt"
	"os"
	"strings"
)

const (
	magic               = "UFSR"
	formatVersion       = 1 // UFSR 0.0.1 on-disk format
	superblockSize      = 56
	clustersOffset      = 56
	freeListRegionSize  = 8_388_608
	packMount           = "/container/app"
	pageTypeDir         = 0
	pageTypeFile        = 1
	pageTypeSymlink     = 2
	childTypeDir        = 0
	childTypeFile       = 1
	childTypeSymlink    = 2
	typeIndexSortedHash = 0
	bucketSize          = 16
	freeRangeSize       = 16
	indexHeaderSize     = 36
	childFixedSize      = 47
	defaultClusters     = "8.16;2.4"
)

type Superblock struct {
	RootPageOffset         uint64
	IndexPageOffset        uint64
	ClustersLength         uint64
	FreeDirsClusterOffset  uint64
	FreeFilesClusterOffset uint64
	Size                   uint64
}

func (this Superblock) DataRegionStart() uint64 {
	return clustersOffset + this.ClustersLength + (2 * freeListRegionSize)
}

func (this Superblock) WithIndexPageOffset(offset uint64) Superblock {
	cp := this
	cp.IndexPageOffset = offset
	return cp
}

func (this Superblock) WithSize(size uint64) Superblock {
	cp := this
	cp.Size = size
	return cp
}

type Image struct {
	path     string
	data     []byte
	writable bool
	file     *os.File
	// size — размер образа на диске. В ленивом режиме data пуст, и Size()
	// берёт это поле: embedhost открывает бандл на каждый старт воркера, а
	// os.ReadFile 1.4 GB плюс копия давали секунды и гигабайты RAM.
	size int64
}

func OpenImage(path string, writable bool) (*Image, error) {
	if writable {
		img := &Image{path: path, writable: true}
		if err := img.openWritable(); err != nil {
			return nil, err
		}
		st, err := img.file.Stat()
		if err != nil {
			_ = img.Close()
			return nil, err
		}
		img.size = st.Size()
		return img, nil
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return &Image{path: path, writable: false, file: f, size: st.Size()}, nil
}

// reserveCapacity оставляет запас ёмкости, чтобы первая же мутация не
// копировала весь образ: на flysystem (599 МБ) такое копирование — ~530 мс.
func (this *Image) reserveCapacity(size int) {
	if size <= 0 || cap(this.data) >= size+size/4 {
		return
	}
	newCap := size + size/4
	if newCap < size+64*1024 {
		newCap = size + 64*1024
	}
	buf := make([]byte, size, newCap)
	copy(buf, this.data)
	this.data = buf
}

func (this *Image) openWritable() error {
	if this.file != nil {
		return nil
	}
	f, err := os.OpenFile(this.path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	this.file = f
	return nil
}

// Close освобождает fd образа. Слой C держит fd открытым всё время жизни
// образа, поэтому здесь он тоже закрывается только при явном Close.
func (this *Image) Close() error {
	if this.file == nil {
		return nil
	}
	err := this.file.Close()
	this.file = nil
	return err
}

func (this *Image) Path() string { return this.path }
func (this *Image) Size() int {
	if this.data != nil {
		return len(this.data)
	}
	return int(this.size)
}
func (this *Image) Writable() bool { return this.writable }

func (this *Image) Read(offset int, length int) []byte {
	if length <= 0 || offset < 0 {
		return nil
	}
	if this.data != nil {
		if offset >= len(this.data) {
			return nil
		}
		end := offset + length
		if end > len(this.data) {
			end = len(this.data)
		}
		return append([]byte(nil), this.data[offset:end]...)
	}
	if this.file == nil || int64(offset) >= this.size {
		return nil
	}
	end := int64(offset) + int64(length)
	if end > this.size {
		end = this.size
	}
	buf := make([]byte, int(end)-offset)
	got, err := this.file.ReadAt(buf, int64(offset))
	if err != nil && got <= 0 {
		return nil
	}
	return buf[:got]
}

// grow расширяет буфер, не копируя образ на каждый новый размер: раньше
// Write и Truncate выделяли слайс ровно нужной длины, поэтому каждая
// мутация копировала весь образ (замер на 599 МБ — ~530 мс).
func (this *Image) grow(need int) {
	if need <= len(this.data) {
		return
	}
	if need <= cap(this.data) {
		old := len(this.data)
		this.data = this.data[:need]
		clear(this.data[old:])
		return
	}
	newCap := need + need/4
	if newCap < need+64*1024 {
		newCap = need + 64*1024
	}
	grown := make([]byte, need, newCap)
	copy(grown, this.data)
	this.data = grown
}

func (this *Image) Write(offset int, bytes []byte) error {
	if !this.writable {
		return fmt.Errorf("image is read-only")
	}
	need := offset + len(bytes)
	if need > this.Size() {
		if err := this.Truncate(need); err != nil {
			return err
		}
	}
	if this.data != nil {
		this.grow(need)
		copy(this.data[offset:], bytes)
	}
	if this.file != nil {
		if _, err := this.file.WriteAt(bytes, int64(offset)); err != nil {
			return err
		}
		if int64(need) > this.size {
			this.size = int64(need)
		}
	}
	return nil
}

// reopenWritable переоткрывает fd по пути образа. Нужен после подмены файла
// снаружи (PHP-упаковщик пишет образ сам): иначе pwrite уходит в старый inode.
func (this *Image) reopenWritable() error {
	if !this.writable {
		return nil
	}
	_ = this.Close()
	if err := this.openWritable(); err != nil {
		return err
	}
	st, err := this.file.Stat()
	if err != nil {
		return err
	}
	this.size = st.Size()
	return nil
}

func (this *Image) RefreshSize() int {
	if st, err := os.Stat(this.path); err == nil {
		this.size = st.Size()
		if this.data != nil && int(st.Size()) != len(this.data) {
			raw, err := os.ReadFile(this.path)
			if err == nil {
				this.data = raw
				if this.writable {
					this.reserveCapacity(len(raw))
				}
				_ = this.reopenWritable()
			}
		}
	}
	return this.Size()
}

func (this *Image) Truncate(size int) error {
	if !this.writable {
		return fmt.Errorf("image is read-only")
	}
	if size < 0 {
		return fmt.Errorf("negative image size")
	}
	if this.data != nil {
		if size > len(this.data) {
			this.grow(size)
		} else {
			this.data = this.data[:size]
		}
	}
	if this.file != nil {
		if err := this.file.Truncate(int64(size)); err != nil {
			return err
		}
	}
	this.size = int64(size)
	return nil
}

// Sync сбрасывает на диск уже записанные страницы.
//
// Раньше Sync переписывал файл целиком через os.WriteFile: на образе
// flysystem 599 МБ это ~550 мс на каждую мутацию, хотя менялось 2 КБ.
// C-слой делает pwrite + fsync, поэтому здесь тот же контракт:
// Write/Truncate пишут сразу в fd, Sync — только fsync.
func (this *Image) Sync() error {
	if !this.writable {
		return nil
	}
	if this.file == nil {
		if this.path == "" {
			return nil
		}
		return os.WriteFile(this.path, this.data, 0o644)
	}
	return this.file.Sync()
}

func ReadSuperblock(image *Image) (Superblock, error) {
	bytes := image.Read(0, superblockSize)
	if len(bytes) != superblockSize || string(bytes[:4]) != magic {
		return Superblock{}, fmt.Errorf("invalid UFSR superblock")
	}
	if u32le(bytes, 4) != formatVersion {
		return Superblock{}, fmt.Errorf("unsupported UFSR format version")
	}
	return Superblock{
		RootPageOffset:         u64le(bytes, 8),
		IndexPageOffset:        u64le(bytes, 16),
		ClustersLength:         u64le(bytes, 24),
		FreeDirsClusterOffset:  u64le(bytes, 32),
		FreeFilesClusterOffset: u64le(bytes, 40),
		Size:                   u64le(bytes, 48),
	}, nil
}

func (this Superblock) Write(image *Image) error {
	bytes := append([]byte(magic), packU32le(formatVersion)...)
	bytes = append(bytes, packU64le(this.RootPageOffset)...)
	bytes = append(bytes, packU64le(this.IndexPageOffset)...)
	bytes = append(bytes, packU64le(this.ClustersLength)...)
	bytes = append(bytes, packU64le(this.FreeDirsClusterOffset)...)
	bytes = append(bytes, packU64le(this.FreeFilesClusterOffset)...)
	bytes = append(bytes, packU64le(this.Size)...)
	return image.Write(0, bytes)
}

type ClustersBlock struct {
	DirSizesKib  []int
	FileSizesKib []int
	DunBits      int
	FunBits      int
}

func ClustersFromImage(image *Image, sb Superblock) (ClustersBlock, error) {
	raw := image.Read(clustersOffset, int(sb.ClustersLength))
	return ClustersFromString(string(raw))
}

func ClustersFromString(raw string) (ClustersBlock, error) {
	parts := strings.SplitN(raw, ";", 2)
	dirPart := ""
	filePart := ""
	if len(parts) > 0 {
		dirPart = parts[0]
	}
	if len(parts) > 1 {
		filePart = parts[1]
	}
	dirSizes := parseClusterPart(dirPart)
	fileSizes := parseClusterPart(filePart)
	if len(dirSizes) == 0 || len(fileSizes) == 0 {
		return ClustersBlock{}, fmt.Errorf("invalid clusters block")
	}
	return ClustersBlock{
		DirSizesKib:  dirSizes,
		FileSizesKib: fileSizes,
		DunBits:      bitsForCount(len(dirSizes)),
		FunBits:      bitsForCount(len(fileSizes)),
	}, nil
}

func (this ClustersBlock) Serialize() string {
	return formatClusterPart(this.DirSizesKib) + ";" + formatClusterPart(this.FileSizesKib)
}

func parseClusterPart(part string) []int {
	if part == "" {
		return nil
	}
	var values []int
	for _, token := range strings.Split(part, ".") {
		if token == "" {
			continue
		}
		var v int
		fmt.Sscanf(token, "%d", &v)
		values = append(values, v)
	}
	return values
}

func formatClusterPart(sizes []int) string {
	parts := make([]string, len(sizes))
	for i, v := range sizes {
		parts[i] = fmt.Sprintf("%d", v)
	}
	return strings.Join(parts, ".")
}

func bitsForCount(count int) int {
	if count <= 1 {
		return 1
	}
	bits := 0
	for n := count - 1; n > 0; n >>= 1 {
		bits++
	}
	return bits
}

func (this ClustersBlock) DirTypeBytes() int  { return int((this.DunBits + 7) / 8) }
func (this ClustersBlock) FileTypeBytes() int { return int((this.FunBits + 7) / 8) }

func (this ClustersBlock) PageSizeBytes(pageType int, clusterType int) int {
	sizes := this.FileSizesKib
	if pageType == pageTypeDir {
		sizes = this.DirSizesKib
	}
	if clusterType < 0 || clusterType >= len(sizes) {
		panic("invalid cluster_type")
	}
	return sizes[clusterType] * 1024
}

func (this ClustersBlock) PickDirCluster(needContentBytes int, headerBytes int) int {
	return pickCluster(this.DirSizesKib, needContentBytes+headerBytes)
}

func (this ClustersBlock) PickFileCluster(payloadBytes int, headerBytes int) int {
	return pickCluster(this.FileSizesKib, payloadBytes+headerBytes)
}

func pickCluster(sizesKib []int, needBytes int) int {
	for index, kib := range sizesKib {
		if kib*1024 >= needBytes {
			return index
		}
	}
	if len(sizesKib) == 0 {
		panic("empty cluster list")
	}
	return len(sizesKib) - 1
}
