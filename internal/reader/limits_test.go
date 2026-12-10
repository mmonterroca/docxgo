// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package reader

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	stderrors "errors"
	"hash/crc32"
	"math"
	"strings"
	"testing"

	"github.com/mmonterroca/docxgo/v2/pkg/errors"
)

const minimalContentTypes = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
	`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
	`<Default Extension="xml" ContentType="application/xml"/></Types>`

// minimalParts returns the parts loadFromZip needs, plus extra.
func minimalParts(extra map[string]string) map[string]string {
	parts := map[string]string{
		"[Content_Types].xml": minimalContentTypes,
		"word/document.xml":   `<w:document/>`,
	}
	for name, content := range extra {
		parts[name] = content
	}
	return parts
}

func isLimitExceeded(err error) bool {
	return stderrors.Is(err, &errors.DocxError{Code: errors.ErrCodeLimitExceeded})
}

func zipEntry(t *testing.T, name string, content []byte) *zip.File {
	t.Helper()
	data := buildRawZipPackage(t, map[string]string{name: string(content)})
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("zip.NewReader: %v", err)
	}
	return zr.File[0]
}

func TestLimits_DefaultsAcceptOrdinaryPackage(t *testing.T) {
	data := buildRawZipPackage(t, minimalParts(map[string]string{
		"word/media/image1.bin": strings.Repeat("x", 4096),
	}))
	pkg, err := LoadPackageFromBytes(data)
	if err != nil {
		t.Fatalf("LoadPackageFromBytes: %v", err)
	}
	if got := len(pkg.RawParts["word/media/image1.bin"]); got != 4096 {
		t.Fatalf("media part = %d bytes, want 4096", got)
	}
}

func TestLimits_PartSize(t *testing.T) {
	data := buildRawZipPackage(t, minimalParts(map[string]string{
		"word/media/bomb.bin": strings.Repeat("\x00", 4096),
	}))
	_, err := LoadPackageFromBytesWithLimits(data, Limits{MaxPartSize: 1024})
	if !isLimitExceeded(err) {
		t.Fatalf("err = %v, want LIMIT_EXCEEDED", err)
	}
}

func TestLimits_TotalSize(t *testing.T) {
	data := buildRawZipPackage(t, minimalParts(map[string]string{
		"word/media/a.bin": strings.Repeat("\x00", 600),
		"word/media/b.bin": strings.Repeat("\x00", 600),
		"word/media/c.bin": strings.Repeat("\x00", 600),
	}))
	_, err := LoadPackageFromBytesWithLimits(data, Limits{MaxPartSize: 1024, MaxTotalSize: 1500})
	if !isLimitExceeded(err) {
		t.Fatalf("err = %v, want LIMIT_EXCEEDED", err)
	}
}

func TestLimits_Entries(t *testing.T) {
	data := buildRawZipPackage(t, minimalParts(map[string]string{
		"a.xml": "a", "b.xml": "b", "c.xml": "c",
	}))
	_, err := LoadPackageFromBytesWithLimits(data, Limits{MaxEntries: 3})
	if !isLimitExceeded(err) {
		t.Fatalf("err = %v, want LIMIT_EXCEEDED", err)
	}
}

func TestLimits_PackageSize(t *testing.T) {
	data := buildRawZipPackage(t, minimalParts(nil))
	limits := Limits{MaxPackageSize: int64(len(data)) - 1}

	if _, err := LoadPackageFromBytesWithLimits(data, limits); !isLimitExceeded(err) {
		t.Fatalf("bytes: err = %v, want LIMIT_EXCEEDED", err)
	}
	if _, err := LoadPackageFromStreamWithLimits(bytes.NewReader(data), limits); !isLimitExceeded(err) {
		t.Fatalf("stream: err = %v, want LIMIT_EXCEEDED", err)
	}
}

func TestLimits_MaxInt64PackageSize(t *testing.T) {
	data := buildRawZipPackage(t, minimalParts(nil))
	limits := DefaultLimits()
	limits.MaxPackageSize = math.MaxInt64
	if _, err := LoadPackageFromStreamWithLimits(bytes.NewReader(data), limits); err != nil {
		t.Fatalf("LoadPackageFromStreamWithLimits(MaxPackageSize=MaxInt64): %v", err)
	}
}

func TestLimits_ZeroDisables(t *testing.T) {
	data := buildRawZipPackage(t, minimalParts(map[string]string{
		"word/media/big.bin": strings.Repeat("\x00", 4096),
	}))
	if _, err := LoadPackageFromStreamWithLimits(bytes.NewReader(data), Limits{}); err != nil {
		t.Fatalf("LoadPackageFromStreamWithLimits(Limits{}): %v", err)
	}
}

// A part whose header understates its size must not load. archive/zip already
// rejects reading past the declared size, so this guards the end-to-end
// outcome; TestReadZipFile_StopsAfterLimit and TestReadBudget cover the
// reader's own read-time caps, which are defense in depth behind it.
func TestLimits_ForgedDeclaredSize(t *testing.T) {
	content := bytes.Repeat([]byte{0}, 64<<10)

	var compressed bytes.Buffer
	fw, err := flate.NewWriter(&compressed, flate.BestCompression)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := fw.Close(); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range minimalParts(nil) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	w, err := zw.CreateRaw(&zip.FileHeader{
		Name:               "word/media/bomb.bin",
		Method:             zip.Deflate,
		CRC32:              crc32.ChecksumIEEE(content),
		CompressedSize64:   uint64(compressed.Len()),
		UncompressedSize64: 16,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(compressed.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	pkg, err := LoadPackageFromBytesWithLimits(buf.Bytes(), Limits{MaxPartSize: 1024})
	if err == nil {
		t.Fatalf("forged entry loaded as %d bytes", len(pkg.RawParts["word/media/bomb.bin"]))
	}
}

func TestReadZipFile_StopsAfterLimit(t *testing.T) {
	file := zipEntry(t, "bomb.bin", bytes.Repeat([]byte{0}, 4096))

	data, err := readZipFile(file, 100)
	if err != nil {
		t.Fatalf("readZipFile: %v", err)
	}
	if len(data) != 101 {
		t.Fatalf("read %d bytes, want 101 (limit+1)", len(data))
	}

	full, err := readZipFile(file, -1)
	if err != nil {
		t.Fatalf("readZipFile(-1): %v", err)
	}
	if len(full) != 4096 {
		t.Fatalf("read %d bytes, want 4096", len(full))
	}
}

func TestReadBudget(t *testing.T) {
	b := readBudget{limits: Limits{MaxPartSize: 100, MaxTotalSize: 250}}

	if got := b.next(); got != 100 {
		t.Fatalf("next() = %d, want 100", got)
	}
	if err := b.consume("a", 100); err != nil {
		t.Fatalf("consume(a): %v", err)
	}
	if err := b.consume("b", 100); err != nil {
		t.Fatalf("consume(b): %v", err)
	}
	if got := b.next(); got != 50 {
		t.Fatalf("next() = %d, want remaining 50", got)
	}
	if err := b.consume("c", 51); !isLimitExceeded(err) {
		t.Fatalf("consume over total: err = %v, want LIMIT_EXCEEDED", err)
	}

	part := readBudget{limits: Limits{MaxPartSize: 100}}
	if err := part.consume("d", 101); !isLimitExceeded(err) {
		t.Fatalf("consume over part: err = %v, want LIMIT_EXCEEDED", err)
	}

	if got := (&readBudget{}).next(); got != -1 {
		t.Fatalf("unlimited next() = %d, want -1", got)
	}
}

// fourElementDocument has 4 elements and 2 attributes, both namespace
// declarations. Each declaring element is also charged the declarations in
// its scope (1 for the root, 2 for the body), so it costs 5 attributes.
const fourElementDocument = `<w:document xmlns:w="urn:w"><w:body xmlns:x="urn:x"><w:p/><w:p/></w:body></w:document>`

func parseWithLimits(t *testing.T, pkg *Package, limits Limits) error {
	t.Helper()
	_, err := ParsePackageWithLimits(pkg, limits)
	return err
}

func TestParsePackage_MaxElements(t *testing.T) {
	pkg := &Package{MainDocument: []byte(fourElementDocument)}

	if err := parseWithLimits(t, pkg, Limits{MaxElements: 4}); err != nil {
		t.Fatalf("at the limit: %v", err)
	}
	err := parseWithLimits(t, pkg, Limits{MaxElements: 3})
	if !isLimitExceeded(err) {
		t.Fatalf("over the limit: err = %v, want LIMIT_EXCEEDED", err)
	}
	if err := parseWithLimits(t, pkg, Limits{}); err != nil {
		t.Fatalf("zero disables: %v", err)
	}
}

func TestParsePackage_MaxElementsSpansParts(t *testing.T) {
	pkg := &Package{
		MainDocument: []byte(fourElementDocument),
		Headers:      map[string][]byte{"word/header1.xml": []byte(`<w:hdr xmlns:w="urn:w"><w:p/></w:hdr>`)},
	}

	if err := parseWithLimits(t, pkg, Limits{MaxElements: 6}); err != nil {
		t.Fatalf("at the limit: %v", err)
	}
	if err := parseWithLimits(t, pkg, Limits{MaxElements: 5}); !isLimitExceeded(err) {
		t.Fatalf("over the limit: err = %v, want LIMIT_EXCEEDED", err)
	}
}

func TestParsePackage_MaxAttributes(t *testing.T) {
	pkg := &Package{MainDocument: []byte(fourElementDocument)}

	if err := parseWithLimits(t, pkg, Limits{MaxAttributes: 5}); err != nil {
		t.Fatalf("at the limit: %v", err)
	}
	if err := parseWithLimits(t, pkg, Limits{MaxAttributes: 4}); !isLimitExceeded(err) {
		t.Fatalf("over the limit: err = %v, want LIMIT_EXCEEDED", err)
	}
}

func TestParsePackage_MaxXMLDepth(t *testing.T) {
	nested := func(depth int) []byte {
		return []byte(strings.Repeat("<a>", depth) + strings.Repeat("</a>", depth))
	}

	if err := parseWithLimits(t, &Package{MainDocument: nested(MaxXMLDepth)}, Limits{}); err != nil {
		t.Fatalf("at the limit: %v", err)
	}
	// The depth limit holds even with every configurable limit removed.
	err := parseWithLimits(t, &Package{MainDocument: nested(MaxXMLDepth + 1)}, Limits{})
	if !isLimitExceeded(err) {
		t.Fatalf("over the limit: err = %v, want LIMIT_EXCEEDED", err)
	}
}

func TestDefaultLimits_ParseLimits(t *testing.T) {
	if got := DefaultLimits(); got.MaxElements != DefaultMaxElements || got.MaxAttributes != DefaultMaxAttributes {
		t.Fatalf("DefaultLimits() = %+v", got)
	}
}

func TestParsePackage_MaxElementsCountsRelationships(t *testing.T) {
	rels := `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
		`<Relationship Id="a" Type="t" Target="x"/><Relationship Id="b" Type="t" Target="y"/></Relationships>`
	header := []byte(`<w:hdr xmlns:w="urn:w"><w:p/></w:hdr>`)

	tests := map[string]*Package{
		"document": {MainDocument: []byte(fourElementDocument), DocumentRelationships: []byte(rels)},
		"header": {
			MainDocument: []byte(fourElementDocument),
			Headers:      map[string][]byte{"word/header1.xml": header},
			RawParts:     map[string][]byte{"word/_rels/header1.xml.rels": []byte(rels)},
		},
	}
	for name, pkg := range tests {
		t.Run(name, func(t *testing.T) {
			// 4 document elements, 2 header elements when present, 3 per .rels.
			limit := 7
			if pkg.Headers != nil {
				limit = 9
			}
			if err := parseWithLimits(t, pkg, Limits{MaxElements: limit}); err != nil {
				t.Fatalf("at the limit: %v", err)
			}
			if err := parseWithLimits(t, pkg, Limits{MaxElements: limit - 1}); !isLimitExceeded(err) {
				t.Fatalf("over the limit: err = %v, want LIMIT_EXCEEDED", err)
			}
		})
	}
}

// Children that redeclare a prefix under a root with many declarations are
// charged the whole scope each, so they cannot multiply it for free.
func TestParsePackage_MaxAttributesChargesDeclarationScope(t *testing.T) {
	root := `<w:document xmlns:w="urn:w" xmlns:a="urn:a" xmlns:b="urn:b"><w:body>`
	pkg := &Package{MainDocument: []byte(root + strings.Repeat(`<w:p xmlns:q="urn:q"/>`, 10) + `</w:body></w:document>`)}

	// Root: 3 attributes + scope 3. Each paragraph: 1 attribute + scope 4.
	const want = 3 + 3 + 10*(1+4)
	if err := parseWithLimits(t, pkg, Limits{MaxAttributes: want}); err != nil {
		t.Fatalf("at the limit: %v", err)
	}
	if err := parseWithLimits(t, pkg, Limits{MaxAttributes: want - 1}); !isLimitExceeded(err) {
		t.Fatalf("over the limit: err = %v, want LIMIT_EXCEEDED", err)
	}
}
