// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package docx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"testing"
)

// TestAppPropertiesHaveNoCompany guards against writing a fixed Company
// into docProps/app.xml of generated documents.
func TestAppPropertiesHaveNoCompany(t *testing.T) {
	doc := NewDocument()
	p, err := doc.AddParagraph()
	if err != nil {
		t.Fatalf("AddParagraph: %v", err)
	}
	if _, err := p.AddRun(); err != nil {
		t.Fatalf("AddRun: %v", err)
	}

	var buf bytes.Buffer
	if _, err := doc.WriteTo(&buf); err != nil {
		t.Fatalf("WriteTo: %v", err)
	}

	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	var data []byte
	for _, f := range zr.File {
		if f.Name != "docProps/app.xml" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open app.xml: %v", err)
		}
		data, err = io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read app.xml: %v", err)
		}
	}
	if data == nil {
		t.Fatal("docProps/app.xml not found")
	}

	var props struct {
		Application string  `xml:"Application"`
		Company     *string `xml:"Company"`
	}
	if err := xml.Unmarshal(data, &props); err != nil {
		t.Fatalf("app.xml is not valid XML: %v\n%s", err, data)
	}
	if props.Company != nil {
		t.Errorf("app.xml has a Company element: %q", *props.Company)
	}
	if props.Application != "docxgo" {
		t.Errorf("Application = %q, want docxgo", props.Application)
	}
	if bytes.Contains(data, []byte("Company")) {
		t.Errorf("app.xml mentions Company:\n%s", data)
	}
}
