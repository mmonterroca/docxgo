// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package docx

import (
	"archive/zip"
	"bytes"
	stderrors "errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/mmonterroca/docxgo/v2/domain"
	"github.com/mmonterroca/docxgo/v2/pkg/errors"
)

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

// sampleDocx returns a valid .docx written by docxgo.
func sampleDocx(t *testing.T) []byte {
	t.Helper()
	doc := NewDocument()
	para, err := doc.AddParagraph()
	if err != nil {
		t.Fatalf("AddParagraph: %v", err)
	}
	run, err := para.AddRun()
	if err != nil {
		t.Fatalf("AddRun: %v", err)
	}
	if err := run.SetText("limits"); err != nil {
		t.Fatalf("SetText: %v", err)
	}
	var buf bytes.Buffer
	if _, err := doc.WriteTo(&buf); err != nil {
		t.Fatalf("WriteTo: %v", err)
	}
	return buf.Bytes()
}

// withZeroPart copies docx and adds a part of n zero bytes, which deflates to
// roughly n/1000 bytes.
func withZeroPart(t *testing.T, docx []byte, name string, n int64) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(docx), int64(len(docx)))
	if err != nil {
		t.Fatalf("zip.NewReader: %v", err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range zr.File {
		if err := zw.Copy(f); err != nil {
			t.Fatalf("zip.Copy(%s): %v", f.Name, err)
		}
	}
	w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate})
	if err != nil {
		t.Fatalf("zip.CreateHeader: %v", err)
	}
	if _, err := io.CopyN(w, zeroReader{}, n); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip.Close: %v", err)
	}
	return buf.Bytes()
}

type openFunc func(t *testing.T, data []byte, opts ...OpenOption) (domain.Document, error)

var openFuncs = map[string]openFunc{
	"OpenDocument": func(t *testing.T, data []byte, opts ...OpenOption) (domain.Document, error) {
		path := filepath.Join(t.TempDir(), "doc.docx")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return OpenDocument(path, opts...)
	},
	"OpenDocumentFromBytes": func(_ *testing.T, data []byte, opts ...OpenOption) (domain.Document, error) {
		return OpenDocumentFromBytes(data, opts...)
	},
	"OpenDocumentFromReader": func(_ *testing.T, data []byte, opts ...OpenOption) (domain.Document, error) {
		return OpenDocumentFromReader(bytes.NewReader(data), opts...)
	},
}

func isLimitExceeded(err error) bool {
	return stderrors.Is(err, &errors.DocxError{Code: errors.ErrCodeLimitExceeded})
}

// The reporter's proof of concept: a deflated run of zeros just over the
// default part limit must be rejected by every entry point.
func TestOpenRejectsZipBombByDefault(t *testing.T) {
	bomb := withZeroPart(t, sampleDocx(t), "word/media/bomb.bin", DefaultMaxPartSize+1)

	for name, open := range openFuncs {
		t.Run(name, func(t *testing.T) {
			if _, err := open(t, bomb); !isLimitExceeded(err) {
				t.Fatalf("err = %v, want LIMIT_EXCEEDED", err)
			}
		})
	}
}

func TestOpenOptionsAdjustLimits(t *testing.T) {
	data := withZeroPart(t, sampleDocx(t), "word/media/blob.bin", 64<<10)

	for name, open := range openFuncs {
		t.Run(name, func(t *testing.T) {
			if _, err := open(t, data); err != nil {
				t.Fatalf("defaults: %v", err)
			}
			if _, err := open(t, data, WithMaxPartSize(32<<10)); !isLimitExceeded(err) {
				t.Fatalf("WithMaxPartSize: err = %v, want LIMIT_EXCEEDED", err)
			}
			if _, err := open(t, data, WithMaxTotalSize(32<<10)); !isLimitExceeded(err) {
				t.Fatalf("WithMaxTotalSize: err = %v, want LIMIT_EXCEEDED", err)
			}
			if _, err := open(t, data, WithMaxEntries(2)); !isLimitExceeded(err) {
				t.Fatalf("WithMaxEntries: err = %v, want LIMIT_EXCEEDED", err)
			}
			if _, err := open(t, data, WithMaxPackageSize(int64(len(data))-1)); !isLimitExceeded(err) {
				t.Fatalf("WithMaxPackageSize: err = %v, want LIMIT_EXCEEDED", err)
			}
			if _, err := open(t, data, WithMaxElements(3)); !isLimitExceeded(err) {
				t.Fatalf("WithMaxElements: err = %v, want LIMIT_EXCEEDED", err)
			}
			if _, err := open(t, data, WithMaxAttributes(1)); !isLimitExceeded(err) {
				t.Fatalf("WithMaxAttributes: err = %v, want LIMIT_EXCEEDED", err)
			}
			if _, err := open(t, data, WithMaxPartSize(32<<10), WithMaxElements(3), WithoutOpenLimits()); err != nil {
				t.Fatalf("WithoutOpenLimits: %v", err)
			}
		})
	}
}
