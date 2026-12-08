// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package reader

import (
	"strings"
	"testing"
	"time"
)

// Reconstruction used to copy the whole block list once per body element,
// so opening a document was quadratic in its paragraph count: a 1.3 KB
// archive with 43,690 empty paragraphs took 43 s. 50,000 paragraphs open in
// well under a second when linear; the bound only catches a regression.
func TestReconstruct_ManyParagraphsIsLinear(t *testing.T) {
	const n = 50000
	body := strings.Repeat("<w:p/>", n)
	data := buildRawZipPackage(t, map[string]string{
		"[Content_Types].xml": minimalContentTypes,
		"_rels/.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>` +
			`</Relationships>`,
		"word/document.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>` +
			body + `</w:body></w:document>`,
	})

	start := time.Now()
	pkg, err := LoadPackageFromBytes(data)
	if err != nil {
		t.Fatalf("LoadPackageFromBytes: %v", err)
	}
	parsed, err := ParsePackage(pkg)
	if err != nil {
		t.Fatalf("ParsePackage: %v", err)
	}
	doc, err := ReconstructDocument(parsed)
	if err != nil {
		t.Fatalf("ReconstructDocument: %v", err)
	}
	elapsed := time.Since(start)

	if got := len(doc.Blocks()); got != n {
		t.Fatalf("blocks = %d, want %d", got, n)
	}
	if elapsed > 10*time.Second {
		t.Fatalf("opening %d paragraphs took %s, want linear time", n, elapsed)
	}
}
