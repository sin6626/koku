//go:build ignore

// gen_winres generates a Windows COFF resource object (.syso) containing:
//   - Multi-resolution RT_ICON + RT_GROUP_ICON parsed from an .ico file
//   - PerMonitorV2 DPI-aware + UTF-8 RT_MANIFEST
//   - VS_VERSION_INFO with Koku metadata and MyGoIdentifier
//
// Zero external dependencies; works on macOS, Linux, and Windows under CGO_ENABLED=0.
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
)

type icoEntry struct {
	width, height byte
	colorCount    byte
	reserved      byte
	planes        uint16
	bitCount      uint16
	payload       []byte
}

func main() {
	icoPath := flag.String("ico", "assets/icon/koku.ico", "path to multi-resolution .ico file")
	arch := flag.String("arch", "amd64", "target GOARCH (amd64 or arm64)")
	version := flag.String("version", "0.3.0", "application version (e.g. 0.3.0)")
	outPath := flag.String("out", "cmd/koku/rsrc_windows_amd64.syso", "output .syso path")
	flag.Parse()

	syso, err := buildSyso(*icoPath, *arch, *version)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gen_winres: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(*outPath, syso, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "gen_winres: write %s: %v\n", *outPath, err)
		os.Exit(1)
	}
}

func parseICO(path string) ([]icoEntry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) < 6 {
		return nil, fmt.Errorf("invalid ico: too short")
	}
	le := binary.LittleEndian
	reserved := le.Uint16(data[0:2])
	typ := le.Uint16(data[2:4])
	count := int(le.Uint16(data[4:6]))
	if reserved != 0 || typ != 1 || count == 0 {
		return nil, fmt.Errorf("invalid ico header: reserved=%d type=%d count=%d", reserved, typ, count)
	}
	if len(data) < 6+count*16 {
		return nil, fmt.Errorf("invalid ico directory")
	}

	entries := make([]icoEntry, 0, count)
	for i := 0; i < count; i++ {
		off := 6 + i*16
		size := le.Uint32(data[off+8 : off+12])
		imgOff := le.Uint32(data[off+12 : off+16])
		if uint64(imgOff)+uint64(size) > uint64(len(data)) {
			return nil, fmt.Errorf("invalid ico frame %d bounds", i)
		}
		planes := le.Uint16(data[off+4 : off+6])
		if planes == 0 {
			planes = 1
		}
		bpp := le.Uint16(data[off+6 : off+8])
		if bpp == 0 {
			bpp = 32
		}
		entries = append(entries, icoEntry{
			width:      data[off],
			height:     data[off+1],
			colorCount: data[off+2],
			reserved:   data[off+3],
			planes:     planes,
			bitCount:   bpp,
			payload:    data[imgOff : imgOff+size],
		})
	}
	return entries, nil
}

func buildSyso(icoPath, goarch, version string) ([]byte, error) {
	archInfo, ok := map[string]struct{ machine, reloc uint16 }{
		"amd64": {0x8664, 0x0003}, // IMAGE_REL_AMD64_ADDR32NB
		"arm64": {0xAA64, 0x0002}, // IMAGE_REL_ARM64_ADDR32NB
	}[goarch]
	if !ok {
		return nil, fmt.Errorf("unsupported Windows arch %q", goarch)
	}

	const (
		rtIcon      = 3
		rtGroupIcon = 14
		rtVersion   = 16
		rtManifest  = 24
		langENUS    = 0x0409
	)

	res := map[uint16]map[uint16][]byte{
		rtVersion:  {1: buildVersionInfo(version, langENUS)},
		rtManifest: {1: []byte(buildManifest(version))},
	}

	if icoPath != "" {
		entries, err := parseICO(icoPath)
		if err != nil {
			return nil, err
		}
		res[rtIcon] = make(map[uint16][]byte, len(entries))
		var group bytes.Buffer
		_ = binary.Write(&group, binary.LittleEndian, [3]uint16{0, 1, uint16(len(entries))})
		for i, e := range entries {
			id := uint16(i + 1)
			res[rtIcon][id] = e.payload
			group.Write([]byte{e.width, e.height, e.colorCount, e.reserved})
			_ = binary.Write(&group, binary.LittleEndian, e.planes)
			_ = binary.Write(&group, binary.LittleEndian, e.bitCount)
			_ = binary.Write(&group, binary.LittleEndian, uint32(len(e.payload)))
			_ = binary.Write(&group, binary.LittleEndian, id)
		}
		res[rtGroupIcon] = map[uint16][]byte{1: group.Bytes()}
	}

	types := sortedKeys(res)
	dirSize := func(n int) int { return 16 + 8*n }
	size := dirSize(len(types))
	count := 0
	for _, t := range types {
		size += dirSize(len(res[t])) + len(res[t])*dirSize(1)
		count += len(res[t])
	}
	entriesAt := size
	dataAt := entriesAt + 16*count

	raw := make([]byte, dataAt)
	le := binary.LittleEndian
	setDir := func(at, n int) {
		le.PutUint16(raw[at+14:], uint16(n))
	}

	var relocs []uint32
	var data bytes.Buffer
	setDir(0, len(types))
	next := dirSize(len(types))
	entry := entriesAt
	for i, t := range types {
		le.PutUint32(raw[16+8*i:], uint32(t))
		le.PutUint32(raw[16+8*i+4:], uint32(next)|0x80000000)
		ids := sortedKeys(res[t])
		idDir := next
		setDir(idDir, len(ids))
		next += dirSize(len(ids))
		for j, id := range ids {
			le.PutUint32(raw[idDir+16+8*j:], uint32(id))
			le.PutUint32(raw[idDir+16+8*j+4:], uint32(next)|0x80000000)
			setDir(next, 1)
			le.PutUint32(raw[next+16:], langENUS)
			le.PutUint32(raw[next+20:], uint32(entry))
			next += dirSize(1)

			for data.Len()%8 != 0 {
				data.WriteByte(0)
			}
			le.PutUint32(raw[entry:], uint32(dataAt+data.Len()))
			le.PutUint32(raw[entry+4:], uint32(len(res[t][id])))
			relocs = append(relocs, uint32(entry))
			entry += 16
			data.Write(res[t][id])
		}
	}
	raw = append(raw, data.Bytes()...)
	for len(raw)%4 != 0 {
		raw = append(raw, 0)
	}

	var out bytes.Buffer
	const headerSize, sectionHeaderSize = 20, 40
	rawAt := headerSize + sectionHeaderSize
	relocAt := rawAt + len(raw)
	symbolsAt := relocAt + 10*len(relocs)

	_ = binary.Write(&out, le, struct {
		Machine, Sections                   uint16
		Time, Symbols, SymbolCount          uint32
		OptionalHeaderSize, Characteristics uint16
	}{archInfo.machine, 1, 0, uint32(symbolsAt), 1, 0, 0})

	_ = binary.Write(&out, le, struct {
		Name                                        [8]byte
		VirtualSize, VirtualAddress, RawSize, RawAt uint32
		RelocAt, LineNumbersAt                      uint32
		Relocs, LineNumbers                         uint16
		Characteristics                             uint32
	}{[8]byte{'.', 'r', 's', 'r', 'c'}, 0, 0, uint32(len(raw)), uint32(rawAt), uint32(relocAt), 0, uint16(len(relocs)), 0, 0x40000040})

	out.Write(raw)
	for _, r := range relocs {
		_ = binary.Write(&out, le, r)
		_ = binary.Write(&out, le, uint32(0))
		_ = binary.Write(&out, le, archInfo.reloc)
	}
	out.Write([]byte{'.', 'r', 's', 'r', 'c', 0, 0, 0})
	_ = binary.Write(&out, le, uint32(0))
	_ = binary.Write(&out, le, uint16(1))
	_ = binary.Write(&out, le, uint16(0))
	out.Write([]byte{3, 0})
	_ = binary.Write(&out, le, uint32(4))
	return out.Bytes(), nil
}

func sortedKeys[V any](m map[uint16]V) []uint16 {
	keys := make([]uint16, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func parseVersion(v string) [4]uint16 {
	var out [4]uint16
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	v, _, _ = strings.Cut(v, "-")
	for i, part := range strings.SplitN(v, ".", 4) {
		n, _ := strconv.Atoi(part)
		out[i] = uint16(n)
	}
	return out
}

func buildManifest(version string) string {
	v := parseVersion(version)
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <assemblyIdentity type="win32" name="com.sin6626.koku" version="%d.%d.%d.%d" processorArchitecture="*"/>
  <dependency>
    <dependentAssembly>
      <assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="*" publicKeyToken="6595b64144ccf1df" language="*"/>
    </dependentAssembly>
  </dependency>
  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1">
    <application>
      <supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/>
    </application>
  </compatibility>
  <application xmlns="urn:schemas-microsoft-com:asm.v3">
    <windowsSettings>
      <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true/pm</dpiAware>
      <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2</dpiAwareness>
      <activeCodePage xmlns="http://schemas.microsoft.com/SMI/2019/WindowsSettings">UTF-8</activeCodePage>
    </windowsSettings>
  </application>
</assembly>
`, v[0], v[1], v[2], v[3])
}

type verNode struct {
	key      string
	text     bool
	value    []byte
	valueLen int
	children []verNode
}

func (n verNode) encode() []byte {
	b := make([]byte, 6)
	for _, u := range utf16.Encode([]rune(n.key + "\x00")) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	pad := func() {
		for len(b)%4 != 0 {
			b = append(b, 0)
		}
	}
	pad()
	b = append(b, n.value...)
	for _, child := range n.children {
		pad()
		b = append(b, child.encode()...)
	}
	binary.LittleEndian.PutUint16(b[0:], uint16(len(b)))
	binary.LittleEndian.PutUint16(b[2:], uint16(n.valueLen))
	if n.text {
		binary.LittleEndian.PutUint16(b[4:], 1)
	}
	return b
}

func buildVersionInfo(version string, langID uint16) []byte {
	v := parseVersion(version)
	le := binary.LittleEndian
	fixed := make([]byte, 52)
	le.PutUint32(fixed[0:], 0xFEEF04BD)
	le.PutUint32(fixed[4:], 0x00010000)
	le.PutUint32(fixed[8:], uint32(v[0])<<16|uint32(v[1]))
	le.PutUint32(fixed[12:], uint32(v[2])<<16|uint32(v[3]))
	copy(fixed[16:24], fixed[8:16])
	le.PutUint32(fixed[24:], 0x3F)
	le.PutUint32(fixed[32:], 0x00040004)
	le.PutUint32(fixed[36:], 1)

	cleanVer := strings.TrimPrefix(strings.TrimSpace(version), "v")
	var strNodes []verNode
	for _, pair := range [][2]string{
		{"CompanyName", "sin6626"},
		{"FileDescription", "Koku — Local AI Token Usage Tracker"},
		{"FileVersion", cleanVer},
		{"InternalName", "Koku.exe"},
		{"LegalCopyright", "Copyright (c) 2026 sin6626"},
		{"OriginalFilename", "Koku.exe"},
		{"ProductName", "Koku"},
		{"ProductVersion", cleanVer},
		{"MyGoIdentifier", "com.sin6626.koku"},
	} {
		encoded := utf16.Encode([]rune(pair[1] + "\x00"))
		val := make([]byte, 2*len(encoded))
		for i, u := range encoded {
			le.PutUint16(val[2*i:], u)
		}
		strNodes = append(strNodes, verNode{key: pair[0], text: true, value: val, valueLen: len(encoded)})
	}

	translation := []byte{byte(langID), byte(langID >> 8), 0xB0, 0x04}
	root := verNode{
		key:      "VS_VERSION_INFO",
		value:    fixed,
		valueLen: len(fixed),
		children: []verNode{
			{
				key:  "StringFileInfo",
				text: true,
				children: []verNode{
					{key: fmt.Sprintf("%04x%04x", langID, 1200), text: true, children: strNodes},
				},
			},
			{
				key:  "VarFileInfo",
				text: true,
				children: []verNode{
					{key: "Translation", value: translation, valueLen: len(translation)},
				},
			},
		},
	}
	return root.encode()
}
