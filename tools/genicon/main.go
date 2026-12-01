// Command genicon 将标准 Windows .ico 图标文件编译为 Go 可直接链接的 COFF .syso 资源文件，
// 使编译出的 mdmygo.exe 在 Windows 资源管理器、桌面快捷方式、任务栏与右键菜单中原生展示软件图标。
//
// 用法：go run ./tools/genicon
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"sort"
)

const (
	rtIcon      = 3
	rtGroupIcon = 14
)

type icoDirEntry struct {
	Width       uint8
	Height      uint8
	ColorCount  uint8
	Reserved    uint8
	Planes      uint16
	BitCount    uint16
	BytesInRes  uint32
	ImageOffset uint32
}

type resLeaf struct {
	resType uint32
	resID   uint32
	langID  uint32
	data    []byte
}

func main() {
	icoPath := "internal/assets/sprout_icon.ico"
	outPath := "cmd/mdmygo/rsrc_windows_amd64.syso"

	raw, err := os.ReadFile(icoPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read %s: %v\n", icoPath, err)
		os.Exit(1)
	}
	leaves, err := parseICOToResources(raw)
	if err != nil {
		fmt.Fprintf(os.Stderr, "parse ico: %v\n", err)
		os.Exit(1)
	}
	coff := buildRsrcCOFF(leaves)
	if err := os.WriteFile(outPath, coff, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "write %s: %v\n", outPath, err)
		os.Exit(1)
	}
	fmt.Printf("Generated %s (%d bytes, %d resources)\n", outPath, len(coff), len(leaves))
}

func parseICOToResources(raw []byte) ([]resLeaf, error) {
	if len(raw) < 6 {
		return nil, fmt.Errorf("ico too small")
	}
	reserved := binary.LittleEndian.Uint16(raw[0:2])
	typ := binary.LittleEndian.Uint16(raw[2:4])
	count := int(binary.LittleEndian.Uint16(raw[4:6]))
	if reserved != 0 || typ != 1 || count <= 0 {
		return nil, fmt.Errorf("invalid ico header (reserved=%d type=%d count=%d)", reserved, typ, count)
	}
	if len(raw) < 6+count*16 {
		return nil, fmt.Errorf("truncated ico directory")
	}

	var leaves []resLeaf
	var grp bytes.Buffer
	_ = binary.Write(&grp, binary.LittleEndian, uint16(0))     // idReserved
	_ = binary.Write(&grp, binary.LittleEndian, uint16(1))     // idType (1 = icon)
	_ = binary.Write(&grp, binary.LittleEndian, uint16(count)) // idCount

	for i := 0; i < count; i++ {
		off := 6 + i*16
		var e icoDirEntry
		if err := binary.Read(bytes.NewReader(raw[off:off+16]), binary.LittleEndian, &e); err != nil {
			return nil, err
		}
		if int(e.ImageOffset)+int(e.BytesInRes) > len(raw) {
			return nil, fmt.Errorf("ico entry %d out of bounds", i)
		}
		imgData := make([]byte, e.BytesInRes)
		copy(imgData, raw[e.ImageOffset:e.ImageOffset+e.BytesInRes])

		iconID := uint16(i + 1)
		leaves = append(leaves, resLeaf{
			resType: rtIcon,
			resID:   uint32(iconID),
			langID:  0x0409, // en-US
			data:    imgData,
		})

		// GRPICONDIRENTRY (14 bytes)
		grp.WriteByte(e.Width)
		grp.WriteByte(e.Height)
		grp.WriteByte(e.ColorCount)
		grp.WriteByte(0)
		_ = binary.Write(&grp, binary.LittleEndian, e.Planes)
		_ = binary.Write(&grp, binary.LittleEndian, e.BitCount)
		_ = binary.Write(&grp, binary.LittleEndian, e.BytesInRes)
		_ = binary.Write(&grp, binary.LittleEndian, iconID)
	}

	leaves = append(leaves, resLeaf{
		resType: rtGroupIcon,
		resID:   1,
		langID:  0x0409,
		data:    grp.Bytes(),
	})
	return leaves, nil
}

// buildRsrcCOFF 构造包含完整 3 层资源目录（Type -> ID -> Lang）与 AMD64 ADDR32NB 重定位的 COFF .syso 文件。
func buildRsrcCOFF(leaves []resLeaf) []byte {
	// 按 Type -> ID -> Lang 升序组织（Windows PE Loader 要求目录项按 ID 严格升序）
	typeMap := map[uint32]map[uint32][]resLeaf{}
	var types []uint32
	for _, lf := range leaves {
		if _, ok := typeMap[lf.resType]; !ok {
			typeMap[lf.resType] = map[uint32][]resLeaf{}
			types = append(types, lf.resType)
		}
		typeMap[lf.resType][lf.resID] = append(typeMap[lf.resType][lf.resID], lf)
	}
	sort.Slice(types, func(i, j int) bool { return types[i] < types[j] })

	// 预先计算每层目录表偏移：
	// 目录头 16 字节，每个目录项 8 字节；叶子 DATA_ENTRY 16 字节。
	const dirHdrSize = 16
	const dirEntrySize = 8
	const dataEntrySize = 16

	offset := dirHdrSize + len(types)*dirEntrySize

	typeDirOff := map[uint32]int{}
	idDirOff := map[[2]uint32]int{}
	typeIDs := map[uint32][]uint32{}

	for _, t := range types {
		typeDirOff[t] = offset
		var ids []uint32
		for id := range typeMap[t] {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		typeIDs[t] = ids
		offset += dirHdrSize + len(ids)*dirEntrySize
	}

	for _, t := range types {
		for _, id := range typeIDs[t] {
			idDirOff[[2]uint32{t, id}] = offset
			langs := typeMap[t][id]
			sort.Slice(langs, func(i, j int) bool { return langs[i].langID < langs[j].langID })
			typeMap[t][id] = langs
			offset += dirHdrSize + len(langs)*dirEntrySize
		}
	}

	// 计算所有 DATA_ENTRY 偏移
	type leafPlacement struct {
		leaf         resLeaf
		dataEntryOff int
		payloadOff   int
	}
	var placements []leafPlacement
	for _, t := range types {
		for _, id := range typeIDs[t] {
			for _, lf := range typeMap[t][id] {
				placements = append(placements, leafPlacement{
					leaf:         lf,
					dataEntryOff: offset,
				})
				offset += dataEntrySize
			}
		}
	}

	// 4 字节对齐并分配每个资源 payload 偏移
	align4 := func(n int) int { return (n + 3) &^ 3 }
	offset = align4(offset)
	for i := range placements {
		placements[i].payloadOff = offset
		offset = align4(offset + len(placements[i].leaf.data))
	}

	rsrc := make([]byte, offset)
	writeDirHeader := func(pos int, idEntries int) {
		binary.LittleEndian.PutUint16(rsrc[pos+12:pos+14], 0)                  // NumberOfNamedEntries
		binary.LittleEndian.PutUint16(rsrc[pos+14:pos+16], uint16(idEntries)) // NumberOfIdEntries
	}
	writeDirEntry := func(pos int, id uint32, target int, isSubdir bool) {
		binary.LittleEndian.PutUint32(rsrc[pos:pos+4], id)
		val := uint32(target)
		if isSubdir {
			val |= 0x80000000
		}
		binary.LittleEndian.PutUint32(rsrc[pos+4:pos+8], val)
	}

	// 第 1 层：Root (Type)
	writeDirHeader(0, len(types))
	for i, t := range types {
		writeDirEntry(dirHdrSize+i*dirEntrySize, t, typeDirOff[t], true)
	}

	// 第 2 层：ID
	for _, t := range types {
		base := typeDirOff[t]
		ids := typeIDs[t]
		writeDirHeader(base, len(ids))
		for i, id := range ids {
			writeDirEntry(base+dirHdrSize+i*dirEntrySize, id, idDirOff[[2]uint32{t, id}], true)
		}
	}

	// 第 3 层：Lang -> DATA_ENTRY + 拷贝 payload + 记录重定位偏移
	var relocVAs []uint32
	pIdx := 0
	for _, t := range types {
		for _, id := range typeIDs[t] {
			base := idDirOff[[2]uint32{t, id}]
			langs := typeMap[t][id]
			writeDirHeader(base, len(langs))
			for i := range langs {
				pl := placements[pIdx]
				pIdx++
				writeDirEntry(base+dirHdrSize+i*dirEntrySize, pl.leaf.langID, pl.dataEntryOff, false)

				// IMAGE_RESOURCE_DATA_ENTRY
				binary.LittleEndian.PutUint32(rsrc[pl.dataEntryOff:pl.dataEntryOff+4], uint32(pl.payloadOff))
				binary.LittleEndian.PutUint32(rsrc[pl.dataEntryOff+4:pl.dataEntryOff+8], uint32(len(pl.leaf.data)))
				relocVAs = append(relocVAs, uint32(pl.dataEntryOff))

				copy(rsrc[pl.payloadOff:], pl.leaf.data)
			}
		}
	}

	// 组装标准 AMD64 COFF 文件
	const (
		coffHdrSize   = 20
		secHdrSize    = 40
		relocSize     = 10
		symEntrySize  = 18
		rsrcRawOffset = coffHdrSize + secHdrSize
	)
	relocOffset := rsrcRawOffset + len(rsrc)
	symOffset := relocOffset + len(relocVAs)*relocSize

	var out bytes.Buffer
	// 1. COFF File Header (20 bytes)
	_ = binary.Write(&out, binary.LittleEndian, uint16(0x8664)) // Machine = AMD64
	_ = binary.Write(&out, binary.LittleEndian, uint16(1))      // NumberOfSections
	_ = binary.Write(&out, binary.LittleEndian, uint32(0))      // TimeDateStamp
	_ = binary.Write(&out, binary.LittleEndian, uint32(symOffset))
	_ = binary.Write(&out, binary.LittleEndian, uint32(1)) // NumberOfSymbols
	_ = binary.Write(&out, binary.LittleEndian, uint16(0)) // SizeOfOptionalHeader
	_ = binary.Write(&out, binary.LittleEndian, uint16(0)) // Characteristics

	// 2. Section Header ".rsrc" (40 bytes)
	var secName [8]byte
	copy(secName[:], ".rsrc")
	out.Write(secName[:])
	_ = binary.Write(&out, binary.LittleEndian, uint32(0))             // VirtualSize
	_ = binary.Write(&out, binary.LittleEndian, uint32(0))             // VirtualAddress
	_ = binary.Write(&out, binary.LittleEndian, uint32(len(rsrc)))     // SizeOfRawData
	_ = binary.Write(&out, binary.LittleEndian, uint32(rsrcRawOffset)) // PointerToRawData
	_ = binary.Write(&out, binary.LittleEndian, uint32(relocOffset))   // PointerToRelocations
	_ = binary.Write(&out, binary.LittleEndian, uint32(0))             // PointerToLinenumbers
	_ = binary.Write(&out, binary.LittleEndian, uint16(len(relocVAs))) // NumberOfRelocations
	_ = binary.Write(&out, binary.LittleEndian, uint16(0))             // NumberOfLinenumbers
	_ = binary.Write(&out, binary.LittleEndian, uint32(0x40000040))    // INITIALIZED_DATA | MEM_READ

	// 3. Raw .rsrc data
	out.Write(rsrc)

	// 4. Relocations (IMAGE_REL_AMD64_ADDR32NB = 3, referencing symbol 0 = .rsrc)
	for _, va := range relocVAs {
		_ = binary.Write(&out, binary.LittleEndian, va)
		_ = binary.Write(&out, binary.LittleEndian, uint32(0))
		_ = binary.Write(&out, binary.LittleEndian, uint16(3))
	}

	// 5. Symbol Table (1 section symbol ".rsrc")
	out.Write(secName[:])
	_ = binary.Write(&out, binary.LittleEndian, uint32(0)) // Value
	_ = binary.Write(&out, binary.LittleEndian, int16(1))  // SectionNumber (1-based)
	_ = binary.Write(&out, binary.LittleEndian, uint16(0)) // Type
	out.WriteByte(3)                                       // StorageClass = IMAGE_SYM_CLASS_STATIC
	out.WriteByte(0)                                       // NumberOfAuxSymbols

	// 6. String Table (empty: 4-byte length = 4)
	_ = binary.Write(&out, binary.LittleEndian, uint32(4))

	return out.Bytes()
}
