package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"testing"
)

// The object the linker embeds must be the one app.manifest produces: a
// manifest edited without regenerating the .syso would silently not apply.
func TestCommittedObjectMatchesManifest(t *testing.T) {
	manifest, err := os.ReadFile("../../" + manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	syso, err := os.ReadFile("../../" + sysoPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(Build(manifest), syso) {
		t.Fatalf("%s no coincide con %s: ejecuta `go run ./tools/mkmanifest`", sysoPath, manifestPath)
	}
}

func TestBuildIgnoresLineEndings(t *testing.T) {
	lf := []byte("<a>\n<b/>\n</a>\n")
	crlf := bytes.ReplaceAll(lf, []byte("\n"), []byte("\r\n"))
	if !bytes.Equal(Build(lf), Build(crlf)) {
		t.Error("el objeto depende del fin de línea del manifiesto")
	}
}

func TestBuildIsAnAMD64ObjectHoldingTheManifest(t *testing.T) {
	manifest := []byte("<assembly>prueba</assembly>")
	obj := Build(manifest)
	if len(obj) < 20 {
		t.Fatalf("objeto de %d bytes", len(obj))
	}
	if m := binary.LittleEndian.Uint16(obj[0:]); m != machineAMD64 {
		t.Errorf("máquina = %#x, quiero %#x", m, machineAMD64)
	}
	if n := binary.LittleEndian.Uint16(obj[2:]); n != 1 {
		t.Errorf("%d secciones, quiero 1", n)
	}
	if !bytes.Contains(obj, []byte(".rsrc")) {
		t.Error("falta la sección .rsrc")
	}
	if !bytes.Contains(obj, manifest) {
		t.Error("el manifiesto no está dentro del objeto")
	}
}
