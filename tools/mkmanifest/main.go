// Command mkmanifest embeds app.manifest into the executable.
//
// It writes rsrc_windows_amd64.syso: a COFF object holding a single ".rsrc"
// section with the manifest as resource RT_MANIFEST/1. The Go linker picks up
// any .syso file found in the main package, so a plain `go build` produces a
// manifested exe with no extra tooling.
//
// The manifest matters: without the Windows 8+ compatibility entries the OS
// refuses layered child windows, and the taskbar pill is exactly that.
//
//	go run ./tools/mkmanifest          # regenerate after editing app.manifest
//	go run ./tools/mkmanifest -check   # fail if the committed .syso is stale
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"os"
)

const (
	manifestPath = "app.manifest"
	sysoPath     = "rsrc_windows_amd64.syso"

	machineAMD64    = 0x8664
	relAMD64Addr32N = 0x0003 // IMAGE_REL_AMD64_ADDR32NB: 32-bit RVA
	rtManifest      = 24
	manifestID      = 1 // CREATEPROCESS_MANIFEST_RESOURCE_ID
	langEnUS        = 0x0409
	subdirectory    = 0x80000000 // high bit of a directory entry offset
)

func main() {
	check := flag.Bool("check", false, "verifica que el .syso esté al día sin escribirlo")
	flag.Parse()

	manifest, err := os.ReadFile(manifestPath)
	if err != nil {
		fatal(err)
	}
	obj := Build(manifest)

	if *check {
		cur, err := os.ReadFile(sysoPath)
		if err != nil {
			fatal(err)
		}
		if !bytes.Equal(cur, obj) {
			fatal(fmt.Errorf("%s no coincide con %s: ejecuta `go run ./tools/mkmanifest`", sysoPath, manifestPath))
		}
		fmt.Println(sysoPath, "al día")
		return
	}
	if err := os.WriteFile(sysoPath, obj, 0o644); err != nil {
		fatal(err)
	}
	fmt.Printf("%s escrito (%d bytes)\n", sysoPath, len(obj))
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "mkmanifest:", err)
	os.Exit(1)
}

// Build returns the COFF object embedding manifest. Line endings are
// normalized so the output does not depend on the checkout's autocrlf.
func Build(manifest []byte) []byte {
	manifest = bytes.ReplaceAll(manifest, []byte("\r\n"), []byte("\n"))

	// .rsrc section: three directory levels (type → name → language), each a
	// 16-byte header plus one 8-byte entry, then the data entry and the data.
	const (
		dirSize   = 16 + 8
		typeDir   = 0
		nameDir   = typeDir + dirSize
		langDir   = nameDir + dirSize
		dataEntry = langDir + dirSize
		dataStart = dataEntry + 16
	)
	le := binary.LittleEndian
	sec := new(bytes.Buffer)
	dir := func(id, offset uint32) {
		_ = binary.Write(sec, le, [3]uint32{}) // characteristics, timestamp, version
		_ = binary.Write(sec, le, uint16(0))   // named entries
		_ = binary.Write(sec, le, uint16(1))   // id entries
		_ = binary.Write(sec, le, id)
		_ = binary.Write(sec, le, offset)
	}
	dir(rtManifest, subdirectory|nameDir)
	dir(manifestID, subdirectory|langDir)
	dir(langEnUS, dataEntry)
	// IMAGE_RESOURCE_DATA_ENTRY. OffsetToData is an RVA: it holds the offset
	// inside the section and a relocation adds the section address at link time.
	_ = binary.Write(sec, le, [4]uint32{dataStart, uint32(len(manifest)), 0, 0})
	sec.Write(manifest)
	for sec.Len()%8 != 0 {
		sec.WriteByte(0)
	}

	const (
		fileHeaderSize    = 20
		sectionHeaderSize = 40
		relocSize         = 10
	)
	rawStart := uint32(fileHeaderSize + sectionHeaderSize)
	relocStart := rawStart + uint32(sec.Len())
	symStart := relocStart + relocSize

	out := new(bytes.Buffer)
	// IMAGE_FILE_HEADER
	_ = binary.Write(out, le, uint16(machineAMD64))
	_ = binary.Write(out, le, uint16(1)) // sections
	_ = binary.Write(out, le, uint32(0)) // timestamp
	_ = binary.Write(out, le, symStart)  // pointer to symbol table
	_ = binary.Write(out, le, uint32(1)) // symbols
	_ = binary.Write(out, le, uint16(0)) // optional header size
	_ = binary.Write(out, le, uint16(0)) // characteristics
	// IMAGE_SECTION_HEADER
	out.Write([]byte{'.', 'r', 's', 'r', 'c', 0, 0, 0})
	_ = binary.Write(out, le, [2]uint32{0, 0}) // virtual size, virtual address
	_ = binary.Write(out, le, uint32(sec.Len()))
	_ = binary.Write(out, le, rawStart)
	_ = binary.Write(out, le, relocStart)
	_ = binary.Write(out, le, uint32(0))          // line numbers
	_ = binary.Write(out, le, uint16(1))          // relocations
	_ = binary.Write(out, le, uint16(0))          // line number count
	_ = binary.Write(out, le, uint32(0x40000040)) // initialized data, readable
	out.Write(sec.Bytes())
	// IMAGE_RELOCATION for the data entry's OffsetToData
	_ = binary.Write(out, le, uint32(dataEntry))
	_ = binary.Write(out, le, uint32(0)) // symbol index
	_ = binary.Write(out, le, uint16(relAMD64Addr32N))
	// Symbol table: the section symbol the relocation refers to
	out.Write([]byte{'.', 'r', 's', 'r', 'c', 0, 0, 0})
	_ = binary.Write(out, le, uint32(0)) // value
	_ = binary.Write(out, le, uint16(1)) // section number
	_ = binary.Write(out, le, uint16(0)) // type
	out.WriteByte(3)                     // storage class: static
	out.WriteByte(0)                     // aux symbols
	// String table (just its own length)
	_ = binary.Write(out, le, uint32(4))
	return out.Bytes()
}
