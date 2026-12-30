// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package main

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	docx "github.com/mmonterroca/docxgo/v2"
	"github.com/mmonterroca/docxgo/v2/domain"
)

// ─── Protocol tests ───────────────────────────────────────────────────────────

func TestErrorResponse(t *testing.T) {
	r := errorResponse(42, "VALIDATION_ERROR", "bad input", "document.create")
	if r.ID != 42 {
		t.Errorf("expected ID=42, got %v", r.ID)
	}
	if r.Error == nil {
		t.Fatal("expected non-nil error")
	}
	if r.Error.Code != "VALIDATION_ERROR" {
		t.Errorf("expected code VALIDATION_ERROR, got %s", r.Error.Code)
	}
	if r.Error.Message != "bad input" {
		t.Errorf("unexpected message: %s", r.Error.Message)
	}
	if r.Error.Operation != "document.create" {
		t.Errorf("unexpected operation: %s", r.Error.Operation)
	}
	if r.Result != nil {
		t.Error("result should be nil for error response")
	}
}

func TestResponseJSON(t *testing.T) {
	resp := Response{
		ID:     1,
		Result: map[string]interface{}{"ok": true},
	}
	data, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	if !bytes.Contains(data, []byte(`"result"`)) {
		t.Error("expected result field in JSON")
	}
	if bytes.Contains(data, []byte(`"error"`)) {
		t.Error("error field should be absent when nil")
	}
}

// ─── Parse helper tests ───────────────────────────────────────────────────────

func TestParseHexColor(t *testing.T) {
	tests := []struct {
		input   string
		r, g, b uint8
		wantErr bool
	}{
		{"#FF0000", 255, 0, 0, false},
		{"FF0000", 255, 0, 0, false},
		{"#000000", 0, 0, 0, false},
		{"#FFFFFF", 255, 255, 255, false},
		{"FFF", 255, 255, 255, false}, // shorthand
		{"invalid", 0, 0, 0, true},
		{"", 0, 0, 0, true},
	}
	for _, tt := range tests {
		c, err := parseHexColor(tt.input)
		if tt.wantErr {
			if err == nil {
				t.Errorf("parseHexColor(%q): expected error", tt.input)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseHexColor(%q): unexpected error: %v", tt.input, err)
			continue
		}
		if c.R != tt.r || c.G != tt.g || c.B != tt.b {
			t.Errorf("parseHexColor(%q) = {%d,%d,%d}, want {%d,%d,%d}",
				tt.input, c.R, c.G, c.B, tt.r, tt.g, tt.b)
		}
	}
}

func TestParseAlignment(t *testing.T) {
	tests := []struct {
		input string
		ok    bool
	}{
		{"left", true},
		{"center", true},
		{"right", true},
		{"justify", true},
		{"distribute", true},
		{"CENTER", true},
		{"unknown", false},
	}
	for _, tt := range tests {
		_, ok := parseAlignment(tt.input)
		if ok != tt.ok {
			t.Errorf("parseAlignment(%q) ok=%v, want %v", tt.input, ok, tt.ok)
		}
	}
}

func TestParseUnderline(t *testing.T) {
	for _, s := range []string{"none", "single", "double", "thick", "dotted", "dashed", "wave"} {
		_, ok := parseUnderline(s)
		if !ok {
			t.Errorf("parseUnderline(%q) should be valid", s)
		}
	}
	_, ok := parseUnderline("invalid")
	if ok {
		t.Error("parseUnderline(invalid) should return false")
	}
}

func TestParsePageSize(t *testing.T) {
	tests := []struct {
		input        string
		wantW, wantH int
	}{
		{"A4", 11906, 16838},
		{"Letter", 12240, 15840},
		{"Legal", 12240, 20160},
		{"A3", 16838, 23811},
		{"Tabloid", 15840, 24480},
		{"unknown", 12240, 15840}, // defaults to Letter
	}
	for _, tt := range tests {
		ps := parsePageSize(tt.input)
		if ps.Width != tt.wantW || ps.Height != tt.wantH {
			t.Errorf("parsePageSize(%q) = {%d,%d}, want {%d,%d}",
				tt.input, ps.Width, ps.Height, tt.wantW, tt.wantH)
		}
	}
}

func TestParseMargins(t *testing.T) {
	// string presets
	normal := parseMargins("normal")
	if normal.Top != 1440 {
		t.Errorf("normal margin top: want 1440, got %d", normal.Top)
	}
	narrow := parseMargins("narrow")
	if narrow.Top != 720 {
		t.Errorf("narrow margin top: want 720, got %d", narrow.Top)
	}

	// object form
	custom := parseMargins(map[string]interface{}{
		"top": float64(500), "bottom": float64(600),
		"left": float64(700), "right": float64(800),
	})
	if custom.Top != 500 || custom.Bottom != 600 || custom.Left != 700 || custom.Right != 800 {
		t.Errorf("custom margins: got %+v", custom)
	}
}

// ─── Server / dispatch tests ─────────────────────────────────────────────────

func makeRequest(id interface{}, method string, params interface{}) *Request {
	raw, _ := json.Marshal(params)
	return &Request{ID: id, Method: method, Params: raw}
}

func TestDispatch_UnknownMethod(t *testing.T) {
	s := newServer()
	resp := s.dispatch(makeRequest(1, "document.unknown", map[string]interface{}{}))
	if resp.Error == nil {
		t.Fatal("expected error for unknown method")
	}
	if resp.Error.Code != "METHOD_NOT_FOUND" {
		t.Errorf("expected METHOD_NOT_FOUND, got %s", resp.Error.Code)
	}
}

func TestHandleCreate_BasicBuffer(t *testing.T) {
	s := newServer()
	params := map[string]interface{}{
		"content": []interface{}{
			map[string]interface{}{
				"type": "paragraph",
				"runs": []interface{}{
					map[string]interface{}{"text": "Hello World", "bold": true},
				},
			},
		},
		"output": "buffer",
	}
	resp := s.dispatch(makeRequest(1, "document.create", params))
	if resp.Error != nil {
		t.Fatalf("unexpected error: %+v", resp.Error)
	}
	result, ok := resp.Result.(map[string]interface{})
	if !ok {
		t.Fatalf("expected map result, got %T", resp.Result)
	}
	if _, ok := result["data"]; !ok {
		t.Error("expected 'data' field in result")
	}
	if _, ok := result["documentId"]; !ok {
		t.Error("expected 'documentId' field in result")
	}

	// Verify the base64 data decodes to a valid zip (docx is a zip archive)
	dataStr, _ := result["data"].(string)
	docxBytes, err := base64.StdEncoding.DecodeString(dataStr)
	if err != nil {
		t.Fatalf("failed to decode base64: %v", err)
	}
	// DOCX files start with PK (zip magic bytes)
	if len(docxBytes) < 2 || docxBytes[0] != 'P' || docxBytes[1] != 'K' {
		t.Error("result data does not look like a DOCX (zip) file")
	}
}

func TestHandleCreate_WithOptions(t *testing.T) {
	s := newServer()
	params := map[string]interface{}{
		"options": map[string]interface{}{
			"title":    "Test Doc",
			"author":   "Test Author",
			"pageSize": "A4",
			"margins":  "narrow",
		},
		"content": []interface{}{
			map[string]interface{}{
				"type": "paragraph",
				"runs": []interface{}{
					map[string]interface{}{"text": "Content"},
				},
			},
		},
		"output": "buffer",
	}
	resp := s.dispatch(makeRequest(2, "document.create", params))
	if resp.Error != nil {
		t.Fatalf("unexpected error: %+v", resp.Error)
	}
}

func TestHandleCreate_WithTable(t *testing.T) {
	s := newServer()
	params := map[string]interface{}{
		"content": []interface{}{
			map[string]interface{}{
				"type":  "table",
				"style": "TableGrid",
				"rows": []interface{}{
					map[string]interface{}{
						"cells": []interface{}{
							map[string]interface{}{
								"paragraphs": []interface{}{
									map[string]interface{}{
										"type": "paragraph",
										"runs": []interface{}{
											map[string]interface{}{"text": "Cell 1"},
										},
									},
								},
							},
							map[string]interface{}{
								"paragraphs": []interface{}{
									map[string]interface{}{
										"type": "paragraph",
										"runs": []interface{}{
											map[string]interface{}{"text": "Cell 2"},
										},
									},
								},
							},
						},
					},
				},
			},
		},
		"output": "buffer",
	}
	resp := s.dispatch(makeRequest(3, "document.create", params))
	if resp.Error != nil {
		t.Fatalf("unexpected error: %+v", resp.Error)
	}
}

func TestHandleCreate_SaveToFile(t *testing.T) {
	dir := t.TempDir()
	outPath := dir + "/test.docx"

	s := newServer()
	params := map[string]interface{}{
		"content": []interface{}{
			map[string]interface{}{
				"type": "paragraph",
				"runs": []interface{}{
					map[string]interface{}{"text": "File output test"},
				},
			},
		},
		"output":   "file",
		"filePath": outPath,
	}
	resp := s.dispatch(makeRequest(4, "document.create", params))
	if resp.Error != nil {
		t.Fatalf("unexpected error: %+v", resp.Error)
	}
	if _, err := os.Stat(outPath); err != nil {
		t.Errorf("output file not created: %v", err)
	}
}

func TestHandleCreate_PageBreak(t *testing.T) {
	s := newServer()
	params := map[string]interface{}{
		"content": []interface{}{
			map[string]interface{}{
				"type": "paragraph",
				"runs": []interface{}{
					map[string]interface{}{"text": "Page 1"},
				},
			},
			map[string]interface{}{"type": "pageBreak"},
			map[string]interface{}{
				"type": "paragraph",
				"runs": []interface{}{
					map[string]interface{}{"text": "Page 2"},
				},
			},
		},
		"output": "buffer",
	}
	resp := s.dispatch(makeRequest(5, "document.create", params))
	if resp.Error != nil {
		t.Fatalf("unexpected error: %+v", resp.Error)
	}
}

func TestHandleCreate_InvalidParams(t *testing.T) {
	s := newServer()
	req := &Request{ID: 99, Method: "document.create", Params: json.RawMessage(`not-json`)}
	resp := s.dispatch(req)
	if resp.Error == nil {
		t.Fatal("expected error for invalid params")
	}
}

func TestHandleCreate_UnknownContentType(t *testing.T) {
	s := newServer()
	params := map[string]interface{}{
		"content": []interface{}{
			map[string]interface{}{"type": "unknownType"},
		},
		"output": "buffer",
	}
	resp := s.dispatch(makeRequest(6, "document.create", params))
	if resp.Error == nil {
		t.Fatal("expected error for unknown content type")
	}
}

func TestHandleOpen_InvalidParams(t *testing.T) {
	s := newServer()
	resp := s.dispatch(makeRequest(7, "document.open", map[string]interface{}{}))
	if resp.Error == nil {
		t.Fatal("expected error when no filePath or base64 provided")
	}
}

func TestHandleOpen_NonexistentFile(t *testing.T) {
	s := newServer()
	resp := s.dispatch(makeRequest(8, "document.open", map[string]interface{}{
		"filePath": "/nonexistent/path/file.docx",
	}))
	if resp.Error == nil {
		t.Fatal("expected error for nonexistent file")
	}
}

func TestHandleOpen_ZipBombReportsLimitExceeded(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"/>`,
		"word/document.xml":   `<w:document/>`,
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	w, err := zw.Create("word/media/bomb.bin")
	if err != nil {
		t.Fatal(err)
	}
	zeros := make([]byte, 1<<20)
	for written := 0; written <= docx.DefaultMaxPartSize; written += len(zeros) {
		if _, err := w.Write(zeros); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	s := newServer()
	resp := s.dispatch(makeRequest(10, "document.open", map[string]interface{}{
		"base64": base64.StdEncoding.EncodeToString(buf.Bytes()),
	}))
	if resp.Error == nil {
		t.Fatal("expected error for zip bomb")
	}
	if resp.Error.Code != "LIMIT_EXCEEDED" {
		t.Fatalf("error code = %q, want LIMIT_EXCEEDED", resp.Error.Code)
	}
}

func TestHandleOpen_LimitsParam(t *testing.T) {
	var buf bytes.Buffer
	if _, err := docx.NewDocument().WriteTo(&buf); err != nil {
		t.Fatalf("WriteTo: %v", err)
	}
	data := base64.StdEncoding.EncodeToString(buf.Bytes())

	s := newServer()
	if resp := s.dispatch(makeRequest(11, "document.open", map[string]interface{}{"base64": data})); resp.Error != nil {
		t.Fatalf("open without limits: %v", resp.Error.Message)
	}

	for name, limits := range map[string]map[string]interface{}{
		"maxEntries":     {"maxEntries": 1},
		"maxPartSize":    {"maxPartSize": 5},
		"maxTotalSize":   {"maxTotalSize": 5},
		"maxPackageSize": {"maxPackageSize": 5},
		"maxElements":    {"maxElements": 3},
		"maxAttributes":  {"maxAttributes": 1},
	} {
		t.Run(name, func(t *testing.T) {
			resp := s.dispatch(makeRequest(12, "document.open", map[string]interface{}{
				"base64": data,
				"limits": limits,
			}))
			if resp.Error == nil || resp.Error.Code != "LIMIT_EXCEEDED" {
				t.Fatalf("resp.Error = %+v, want LIMIT_EXCEEDED", resp.Error)
			}
		})
	}

	resp := s.dispatch(makeRequest(13, "document.open", map[string]interface{}{
		"base64": data,
		"limits": map[string]interface{}{"maxPartSize": 5, "maxTotalSize": 0, "maxEntries": -1},
	}))
	if resp.Error == nil || resp.Error.Code != "LIMIT_EXCEEDED" {
		t.Fatalf("partial override: resp.Error = %+v, want LIMIT_EXCEEDED from maxPartSize", resp.Error)
	}

	resp = s.dispatch(makeRequest(14, "document.open", map[string]interface{}{
		"base64": data,
		"limits": map[string]interface{}{"maxPartSize": 0, "maxTotalSize": 0},
	}))
	if resp.Error != nil {
		t.Fatalf("limits removed: %v", resp.Error.Message)
	}
}

func TestHandleSave_NotFound(t *testing.T) {
	s := newServer()
	resp := s.dispatch(makeRequest(9, "document.save", map[string]interface{}{
		"documentId": "no-such-doc",
		"output":     "buffer",
	}))
	if resp.Error == nil {
		t.Fatal("expected error for unknown documentId")
	}
	if resp.Error.Code != "NOT_FOUND" {
		t.Errorf("expected NOT_FOUND, got %s", resp.Error.Code)
	}
}

func TestHandleValidate(t *testing.T) {
	s := newServer()
	// Create a document first
	createResp := s.dispatch(makeRequest(10, "document.create", map[string]interface{}{
		"content": []interface{}{
			map[string]interface{}{
				"type": "paragraph",
				"runs": []interface{}{
					map[string]interface{}{"text": "Hello"},
				},
			},
		},
		"output": "buffer",
	}))
	if createResp.Error != nil {
		t.Fatalf("create failed: %+v", createResp.Error)
	}
	result := createResp.Result.(map[string]interface{})
	docID := result["documentId"].(string)

	// Validate it
	validateResp := s.dispatch(makeRequest(11, "document.validate", map[string]interface{}{
		"documentId": docID,
	}))
	if validateResp.Error != nil {
		t.Fatalf("validate failed: %+v", validateResp.Error)
	}
	vResult := validateResp.Result.(map[string]interface{})
	if valid, ok := vResult["valid"].(bool); !ok || !valid {
		t.Errorf("expected valid=true, got %v", vResult)
	}
}

func TestHandleInspect(t *testing.T) {
	s := newServer()
	createResp := s.dispatch(makeRequest(12, "document.create", map[string]interface{}{
		"options": map[string]interface{}{"title": "My Title"},
		"content": []interface{}{
			map[string]interface{}{
				"type": "paragraph",
				"runs": []interface{}{
					map[string]interface{}{"text": "Inspect me"},
				},
			},
		},
		"output": "buffer",
	}))
	if createResp.Error != nil {
		t.Fatalf("create failed: %+v", createResp.Error)
	}
	result := createResp.Result.(map[string]interface{})
	docID := result["documentId"].(string)

	inspectResp := s.dispatch(makeRequest(13, "document.inspect", map[string]interface{}{
		"documentId": docID,
	}))
	if inspectResp.Error != nil {
		t.Fatalf("inspect failed: %+v", inspectResp.Error)
	}
	iResult := inspectResp.Result.(map[string]interface{})
	if _, ok := iResult["paragraphCount"]; !ok {
		t.Error("expected paragraphCount in inspect result")
	}
	if _, ok := iResult["text"]; !ok {
		t.Error("expected text in inspect result")
	}
}

func TestHandleSetMetadata(t *testing.T) {
	s := newServer()
	createResp := s.dispatch(makeRequest(14, "document.create", map[string]interface{}{
		"content": []interface{}{},
		"output":  "buffer",
	}))
	if createResp.Error != nil {
		t.Fatalf("create failed: %+v", createResp.Error)
	}
	result := createResp.Result.(map[string]interface{})
	docID := result["documentId"].(string)

	setResp := s.dispatch(makeRequest(15, "document.setMetadata", map[string]interface{}{
		"documentId": docID,
		"title":      "Updated Title",
		"creator":    "Test Author",
	}))
	if setResp.Error != nil {
		t.Fatalf("setMetadata failed: %+v", setResp.Error)
	}
}

func TestHandleSetBackgroundColor(t *testing.T) {
	s := newServer()
	createResp := s.dispatch(makeRequest(16, "document.create", map[string]interface{}{
		"content": []interface{}{},
		"output":  "buffer",
	}))
	if createResp.Error != nil {
		t.Fatalf("create failed: %+v", createResp.Error)
	}
	result := createResp.Result.(map[string]interface{})
	docID := result["documentId"].(string)

	bgResp := s.dispatch(makeRequest(17, "document.setBackgroundColor", map[string]interface{}{
		"documentId": docID,
		"color":      "#E0F0FF",
	}))
	if bgResp.Error != nil {
		t.Fatalf("setBackgroundColor failed: %+v", bgResp.Error)
	}
}

func TestHandleSetBackgroundColor_InvalidColor(t *testing.T) {
	s := newServer()
	createResp := s.dispatch(makeRequest(18, "document.create", map[string]interface{}{
		"content": []interface{}{},
		"output":  "buffer",
	}))
	if createResp.Error != nil {
		t.Fatalf("create failed: %+v", createResp.Error)
	}
	result := createResp.Result.(map[string]interface{})
	docID := result["documentId"].(string)

	bgResp := s.dispatch(makeRequest(19, "document.setBackgroundColor", map[string]interface{}{
		"documentId": docID,
		"color":      "not-a-color",
	}))
	if bgResp.Error == nil {
		t.Fatal("expected error for invalid color")
	}
}

// ─── document.setLanguage tests ───────────────────────────────────────────────

func TestHandleSetLanguage(t *testing.T) {
	s := newServer()
	createResp := s.dispatch(makeRequest(20, "document.create", map[string]interface{}{
		"content": []interface{}{},
		"output":  "buffer",
	}))
	if createResp.Error != nil {
		t.Fatalf("create failed: %+v", createResp.Error)
	}
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	setResp := s.dispatch(makeRequest(21, "document.setLanguage", map[string]interface{}{
		"documentId": docID,
		"val":        "es-MX",
	}))
	if setResp.Error != nil {
		t.Fatalf("setLanguage failed: %+v", setResp.Error)
	}

	inspResp := s.dispatch(makeRequest(22, "document.inspect", map[string]interface{}{
		"documentId": docID,
	}))
	if inspResp.Error != nil {
		t.Fatalf("inspect failed: %+v", inspResp.Error)
	}
	lang, ok := inspResp.Result.(map[string]interface{})["language"].(map[string]interface{})
	if !ok {
		t.Fatal("expected language in inspect result")
	}
	if lang["val"] != "es-MX" {
		t.Errorf("expected val=es-MX, got %v", lang["val"])
	}
}

func TestHandleSetLanguage_NotFound(t *testing.T) {
	s := newServer()
	resp := s.dispatch(makeRequest(23, "document.setLanguage", map[string]interface{}{
		"documentId": "nonexistent",
		"val":        "en-US",
	}))
	if resp.Error == nil {
		t.Fatal("expected error for nonexistent document")
	}
	if resp.Error.Code != "NOT_FOUND" {
		t.Errorf("expected NOT_FOUND, got %s", resp.Error.Code)
	}
}

func TestHandleSetLanguage_Empty(t *testing.T) {
	s := newServer()
	createResp := s.dispatch(makeRequest(24, "document.create", map[string]interface{}{
		"content": []interface{}{},
		"output":  "buffer",
	}))
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	resp := s.dispatch(makeRequest(25, "document.setLanguage", map[string]interface{}{
		"documentId": docID,
	}))
	if resp.Error == nil {
		t.Fatal("expected error when val, eastAsia, and bidi are all empty")
	}
}

// TestHandleSetLanguage_RoundTripGuard verifies that setLanguage refuses a
// document opened from bytes (round-trip preserved styles.xml/settings.xml),
// per domain.Document.SetLanguage's documented guard.
func TestHandleSetLanguage_RoundTripGuard(t *testing.T) {
	s := newServer()
	createResp := s.dispatch(makeRequest(26, "document.create", map[string]interface{}{
		"content": []interface{}{},
		"output":  "buffer",
	}))
	b64 := createResp.Result.(map[string]interface{})["data"].(string)

	openResp := s.dispatch(makeRequest(27, "document.open", map[string]interface{}{
		"base64": b64,
	}))
	if openResp.Error != nil {
		t.Fatalf("open failed: %+v", openResp.Error)
	}
	docID := openResp.Result.(map[string]interface{})["documentId"].(string)

	resp := s.dispatch(makeRequest(28, "document.setLanguage", map[string]interface{}{
		"documentId": docID,
		"val":        "en-US",
	}))
	if resp.Error == nil {
		t.Fatal("expected error setting language on a round-trip-opened document")
	}
}

// ─── Integration test: create → open → inspect → save ────────────────────────

func TestIntegration_CreateOpenInspectSave(t *testing.T) {
	dir := t.TempDir()
	docPath := dir + "/integration.docx"

	s := newServer()

	// 1. Create document and save to file
	createResp := s.dispatch(makeRequest("i1", "document.create", map[string]interface{}{
		"options": map[string]interface{}{
			"title":    "Integration Test",
			"author":   "Tester",
			"pageSize": "A4",
		},
		"content": []interface{}{
			map[string]interface{}{
				"type":      "paragraph",
				"style":     "Heading1",
				"alignment": "center",
				"runs": []interface{}{
					map[string]interface{}{"text": "Integration Heading"},
				},
			},
			map[string]interface{}{
				"type": "paragraph",
				"runs": []interface{}{
					map[string]interface{}{"text": "Bold text", "bold": true},
					map[string]interface{}{"text": " and ", "bold": false},
					map[string]interface{}{"text": "italic text", "italic": true},
				},
			},
		},
		"output":   "file",
		"filePath": docPath,
	}))
	if createResp.Error != nil {
		t.Fatalf("create failed: %+v", createResp.Error)
	}

	// 2. Open the saved file
	openResp := s.dispatch(makeRequest("i2", "document.open", map[string]interface{}{
		"filePath": docPath,
	}))
	if openResp.Error != nil {
		t.Fatalf("open failed: %+v", openResp.Error)
	}
	openResult := openResp.Result.(map[string]interface{})
	docID := openResult["documentId"].(string)

	// 3. Inspect
	inspectResp := s.dispatch(makeRequest("i3", "document.inspect", map[string]interface{}{
		"documentId": docID,
	}))
	if inspectResp.Error != nil {
		t.Fatalf("inspect failed: %+v", inspectResp.Error)
	}
	iResult := inspectResp.Result.(map[string]interface{})
	count, ok1 := iResult["paragraphCount"].(int)
	count64, ok2 := iResult["paragraphCount"].(float64)
	if ok2 {
		count = int(count64)
		ok1 = true
	}
	if !ok1 || count < 2 {
		t.Errorf("expected at least 2 paragraphs, got %v", iResult["paragraphCount"])
	}

	// 4. Save as buffer
	saveResp := s.dispatch(makeRequest("i4", "document.save", map[string]interface{}{
		"documentId": docID,
		"output":     "buffer",
	}))
	if saveResp.Error != nil {
		t.Fatalf("save failed: %+v", saveResp.Error)
	}
	saveResult := saveResp.Result.(map[string]interface{})
	if _, ok := saveResult["data"]; !ok {
		t.Error("expected data in save result")
	}
}

// ─── Edit handler tests ───────────────────────────────────────────────────────

// newEditTestDoc creates an in-memory document with one paragraph and a 2x2
// question/answer table, returning the server and documentId.
func newEditTestDoc(t *testing.T) (*server, string) {
	t.Helper()
	s := newServer()
	resp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
		"content": []interface{}{
			map[string]interface{}{
				"type": "paragraph",
				"runs": []interface{}{
					map[string]interface{}{"text": "Vendor: ACME Corp"},
				},
			},
			map[string]interface{}{
				"type": "table",
				"rows": []interface{}{
					map[string]interface{}{"cells": []interface{}{
						map[string]interface{}{"paragraphs": []interface{}{
							map[string]interface{}{"runs": []interface{}{map[string]interface{}{"text": "Question", "bold": true}}},
						}},
						map[string]interface{}{"paragraphs": []interface{}{
							map[string]interface{}{"runs": []interface{}{map[string]interface{}{"text": "Answer", "bold": true}}},
						}},
					}},
					map[string]interface{}{"cells": []interface{}{
						map[string]interface{}{"paragraphs": []interface{}{
							map[string]interface{}{"runs": []interface{}{map[string]interface{}{"text": "Do you encrypt data at rest?"}}},
						}},
						map[string]interface{}{"paragraphs": []interface{}{
							map[string]interface{}{"runs": []interface{}{map[string]interface{}{"text": "TBD"}}},
						}},
					}},
				},
			},
		},
		"output": "buffer",
	}))
	if resp.Error != nil {
		t.Fatalf("create failed: %+v", resp.Error)
	}
	docID := resp.Result.(map[string]interface{})["documentId"].(string)
	return s, docID
}

func TestHandleReplaceText(t *testing.T) {
	s, docID := newEditTestDoc(t)

	resp := s.dispatch(makeRequest(2, "document.replaceText", map[string]interface{}{
		"documentId": docID,
		"find":       "ACME Corp",
		"replace":    "Reindeer AI",
	}))
	if resp.Error != nil {
		t.Fatalf("replaceText failed: %+v", resp.Error)
	}
	result := resp.Result.(map[string]interface{})
	if result["replaced"] != 1 {
		t.Errorf("replaced = %v, want 1", result["replaced"])
	}

	listResp := s.dispatch(makeRequest(3, "paragraph.list", map[string]interface{}{
		"documentId": docID,
	}))
	paras := listResp.Result.(map[string]interface{})["paragraphs"].([]map[string]interface{})
	if paras[0]["text"] != "Vendor: Reindeer AI" {
		t.Errorf("paragraph text = %q", paras[0]["text"])
	}
}

func TestHandleReplaceText_ReachesTableCells(t *testing.T) {
	s, docID := newEditTestDoc(t)

	resp := s.dispatch(makeRequest(2, "document.replaceText", map[string]interface{}{
		"documentId": docID,
		"find":       "TBD",
		"replace":    "Yes, AES-256",
	}))
	if resp.Error != nil {
		t.Fatalf("replaceText failed: %+v", resp.Error)
	}
	if got := resp.Result.(map[string]interface{})["replaced"]; got != 1 {
		t.Errorf("replaced = %v, want 1", got)
	}

	cellResp := s.dispatch(makeRequest(3, "table.getCell", map[string]interface{}{
		"documentId": docID, "tableIndex": 0, "rowIndex": 1, "columnIndex": 1,
	}))
	if cellResp.Error != nil {
		t.Fatalf("getCell failed: %+v", cellResp.Error)
	}
	if got := cellResp.Result.(map[string]interface{})["text"]; got != "Yes, AES-256" {
		t.Errorf("cell text = %q", got)
	}
}

func TestHandleReplaceText_Validation(t *testing.T) {
	s, docID := newEditTestDoc(t)

	resp := s.dispatch(makeRequest(2, "document.replaceText", map[string]interface{}{
		"documentId": docID, "find": "", "replace": "x",
	}))
	if resp.Error == nil {
		t.Error("expected error for empty find")
	}

	resp = s.dispatch(makeRequest(3, "document.replaceText", map[string]interface{}{
		"documentId": "doc-999", "find": "a", "replace": "b",
	}))
	if resp.Error == nil || resp.Error.Code != "NOT_FOUND" {
		t.Errorf("expected NOT_FOUND for unknown doc, got %+v", resp.Error)
	}
}

// TestHandleReplaceText_RejectsUnknownField is a regression test: a request
// with a misspelled "replacement" field instead of "replace" used to decode
// via plain json.Unmarshal, silently treating params.Replace as "" and
// deleting every occurrence of "find" while reporting success. It must now
// be rejected before touching the document.
func TestHandleReplaceText_RejectsUnknownField(t *testing.T) {
	s, docID := newEditTestDoc(t)

	resp := s.dispatch(makeRequest(2, "document.replaceText", map[string]interface{}{
		"documentId":  docID,
		"find":        "ACME",
		"replacement": "OTHER",
	}))
	if resp.Error == nil || resp.Error.Code != "VALIDATION_ERROR" {
		t.Fatalf("expected VALIDATION_ERROR for unknown field, got %+v", resp.Error)
	}

	// The document must be untouched: "ACME" still present.
	listResp := s.dispatch(makeRequest(3, "paragraph.list", map[string]interface{}{
		"documentId": docID,
	}))
	paras := listResp.Result.(map[string]interface{})["paragraphs"].([]map[string]interface{})
	if paras[0]["text"] != "Vendor: ACME Corp" {
		t.Errorf("document was mutated despite rejected request: paragraph text = %q", paras[0]["text"])
	}
}

// TestHandleTableSetCell_RejectsUnknownField uses "txet" (a typo of "text")
// alongside a well-formed "text" field, so every currently-required field is
// present and only DisallowUnknownFields can catch the mistake — a request
// with the misspelled field alone would already be rejected by the "text or
// paragraphs" presence check regardless of strict decoding.
func TestHandleTableSetCell_RejectsUnknownField(t *testing.T) {
	s, docID := newEditTestDoc(t)

	resp := s.dispatch(makeRequest(2, "table.setCell", map[string]interface{}{
		"documentId": docID, "tableIndex": 0, "rowIndex": 0, "columnIndex": 0,
		"text": "Correct",
		"txet": "typo",
	}))
	if resp.Error == nil || resp.Error.Code != "VALIDATION_ERROR" {
		t.Errorf("expected VALIDATION_ERROR for unknown field, got %+v", resp.Error)
	}
}

// TestHandleTableGetCell_RejectsUnknownField includes a correctly-spelled
// "columnIndex" alongside the typo'd "colummnIndex", so every required
// pointer field is populated and only DisallowUnknownFields can catch the
// mistake.
func TestHandleTableGetCell_RejectsUnknownField(t *testing.T) {
	s, docID := newEditTestDoc(t)

	resp := s.dispatch(makeRequest(2, "table.getCell", map[string]interface{}{
		"documentId": docID, "tableIndex": 0, "rowIndex": 0, "columnIndex": 0,
		"colummnIndex": 0,
	}))
	if resp.Error == nil || resp.Error.Code != "VALIDATION_ERROR" {
		t.Errorf("expected VALIDATION_ERROR for unknown field, got %+v", resp.Error)
	}
}

func TestHandleParagraphSetText(t *testing.T) {
	s, docID := newEditTestDoc(t)

	resp := s.dispatch(makeRequest(2, "paragraph.setText", map[string]interface{}{
		"documentId": docID,
		"index":      0,
		"runs": []interface{}{
			map[string]interface{}{"text": "Completed by ", "italic": true},
			map[string]interface{}{"text": "Reindeer", "bold": true},
		},
	}))
	if resp.Error != nil {
		t.Fatalf("setText failed: %+v", resp.Error)
	}

	listResp := s.dispatch(makeRequest(3, "paragraph.list", map[string]interface{}{
		"documentId": docID,
	}))
	paras := listResp.Result.(map[string]interface{})["paragraphs"].([]map[string]interface{})
	if paras[0]["text"] != "Completed by Reindeer" {
		t.Errorf("paragraph text = %q", paras[0]["text"])
	}
}

func TestHandleParagraphSetText_IndexOutOfRange(t *testing.T) {
	s, docID := newEditTestDoc(t)

	resp := s.dispatch(makeRequest(2, "paragraph.setText", map[string]interface{}{
		"documentId": docID, "index": 99, "text": "x",
	}))
	if resp.Error == nil || resp.Error.Code != "VALIDATION_ERROR" {
		t.Errorf("expected VALIDATION_ERROR, got %+v", resp.Error)
	}
}

func TestHandleTableGetCell(t *testing.T) {
	s, docID := newEditTestDoc(t)

	resp := s.dispatch(makeRequest(2, "table.getCell", map[string]interface{}{
		"documentId": docID, "tableIndex": 0, "rowIndex": 1, "columnIndex": 0,
	}))
	if resp.Error != nil {
		t.Fatalf("getCell failed: %+v", resp.Error)
	}
	result := resp.Result.(map[string]interface{})
	if result["text"] != "Do you encrypt data at rest?" {
		t.Errorf("cell text = %q", result["text"])
	}
	if result["paragraphCount"] != 1 {
		t.Errorf("paragraphCount = %v, want 1", result["paragraphCount"])
	}

	resp = s.dispatch(makeRequest(3, "table.getCell", map[string]interface{}{
		"documentId": docID, "tableIndex": 5, "rowIndex": 0, "columnIndex": 0,
	}))
	if resp.Error == nil || resp.Error.Code != "VALIDATION_ERROR" {
		t.Errorf("expected VALIDATION_ERROR for bad table index, got %+v", resp.Error)
	}
}

func TestHandleTableList_IncludeText(t *testing.T) {
	s, docID := newEditTestDoc(t)

	resp := s.dispatch(makeRequest(2, "table.list", map[string]interface{}{
		"documentId": docID, "includeText": true,
	}))
	if resp.Error != nil {
		t.Fatalf("table.list failed: %+v", resp.Error)
	}
	tables := resp.Result.(map[string]interface{})["tables"].([]map[string]interface{})
	if len(tables) != 1 {
		t.Fatalf("table count = %d, want 1", len(tables))
	}
	cells, ok := tables[0]["cells"].([][]string)
	if !ok {
		t.Fatalf("cells missing or wrong type: %T", tables[0]["cells"])
	}
	if len(cells) != 2 || len(cells[0]) != 2 {
		t.Fatalf("cells shape = %v", cells)
	}
	if cells[1][0] != "Do you encrypt data at rest?" || cells[1][1] != "TBD" {
		t.Errorf("row 1 = %v", cells[1])
	}

	// Without the flag, cells must be absent.
	resp = s.dispatch(makeRequest(3, "table.list", map[string]interface{}{
		"documentId": docID,
	}))
	tables = resp.Result.(map[string]interface{})["tables"].([]map[string]interface{})
	if _, present := tables[0]["cells"]; present {
		t.Error("cells should be absent without includeText")
	}
}

func TestHandleTableSetCell_TextShortcut(t *testing.T) {
	s, docID := newEditTestDoc(t)

	resp := s.dispatch(makeRequest(2, "table.setCell", map[string]interface{}{
		"documentId": docID, "tableIndex": 0, "rowIndex": 1, "columnIndex": 1,
		"text": "Yes — AES-256 at rest, TLS 1.3 in transit.",
	}))
	if resp.Error != nil {
		t.Fatalf("setCell failed: %+v", resp.Error)
	}

	cellResp := s.dispatch(makeRequest(3, "table.getCell", map[string]interface{}{
		"documentId": docID, "tableIndex": 0, "rowIndex": 1, "columnIndex": 1,
	}))
	if got := cellResp.Result.(map[string]interface{})["text"]; got != "Yes — AES-256 at rest, TLS 1.3 in transit." {
		t.Errorf("cell text = %q", got)
	}
}

func TestHandleTableSetCell_RichParagraphs(t *testing.T) {
	s, docID := newEditTestDoc(t)

	resp := s.dispatch(makeRequest(2, "table.setCell", map[string]interface{}{
		"documentId": docID, "tableIndex": 0, "rowIndex": 1, "columnIndex": 1,
		"paragraphs": []interface{}{
			map[string]interface{}{"runs": []interface{}{map[string]interface{}{"text": "Yes.", "bold": true}}},
			map[string]interface{}{"runs": []interface{}{map[string]interface{}{"text": "See SOC 2 report, section 4."}}},
		},
	}))
	if resp.Error != nil {
		t.Fatalf("setCell failed: %+v", resp.Error)
	}
	result := resp.Result.(map[string]interface{})
	if result["paragraphCount"] != 2 {
		t.Errorf("paragraphCount = %v, want 2", result["paragraphCount"])
	}

	cellResp := s.dispatch(makeRequest(3, "table.getCell", map[string]interface{}{
		"documentId": docID, "tableIndex": 0, "rowIndex": 1, "columnIndex": 1,
	}))
	if got := cellResp.Result.(map[string]interface{})["text"]; got != "Yes.\nSee SOC 2 report, section 4." {
		t.Errorf("cell text = %q", got)
	}
}

// TestHandleTableSetCell_ShrinksParagraphCount covers a write with fewer
// paragraphs than the cell already had. It used to leave the leftover
// paragraphs in place (cleared but present), so paragraphCount stayed at the
// old, larger value instead of matching what was actually written.
func TestHandleTableSetCell_ShrinksParagraphCount(t *testing.T) {
	s, docID := newEditTestDoc(t)

	growResp := s.dispatch(makeRequest(2, "table.setCell", map[string]interface{}{
		"documentId": docID, "tableIndex": 0, "rowIndex": 1, "columnIndex": 1,
		"paragraphs": []interface{}{
			map[string]interface{}{"text": "one"},
			map[string]interface{}{"text": "two"},
			map[string]interface{}{"text": "three"},
		},
	}))
	if growResp.Error != nil {
		t.Fatalf("setCell (grow) failed: %+v", growResp.Error)
	}
	if got := growResp.Result.(map[string]interface{})["paragraphCount"]; got != 3 {
		t.Fatalf("paragraphCount after grow = %v, want 3", got)
	}

	shrinkResp := s.dispatch(makeRequest(3, "table.setCell", map[string]interface{}{
		"documentId": docID, "tableIndex": 0, "rowIndex": 1, "columnIndex": 1,
		"paragraphs": []interface{}{
			map[string]interface{}{"text": "only"},
		},
	}))
	if shrinkResp.Error != nil {
		t.Fatalf("setCell (shrink) failed: %+v", shrinkResp.Error)
	}
	if got := shrinkResp.Result.(map[string]interface{})["paragraphCount"]; got != 1 {
		t.Errorf("paragraphCount after shrink = %v, want 1", got)
	}

	cellResp := s.dispatch(makeRequest(4, "table.getCell", map[string]interface{}{
		"documentId": docID, "tableIndex": 0, "rowIndex": 1, "columnIndex": 1,
	}))
	result := cellResp.Result.(map[string]interface{})
	if got := result["text"]; got != "only" {
		t.Errorf("cell text = %q, want %q", got, "only")
	}
	if got := result["paragraphCount"]; got != 1 {
		t.Errorf("getCell paragraphCount = %v, want 1", got)
	}

	// In-memory counts alone don't prove serialization shrank too --
	// confirm the actual <w:p> count in the saved XML. newEditTestDoc's
	// fixture is 1 body paragraph + 4 cells * 1 paragraph = 5 <w:p>
	// elements; after growing one cell to 3 and shrinking it back to 1,
	// the total must return to exactly 5.
	xml := string(documentSavedXML(t, s, docID))
	if got := strings.Count(xml, "<w:p "); got+strings.Count(xml, "<w:p>") != 5 {
		t.Errorf("total <w:p> count = %d, want 5", got+strings.Count(xml, "<w:p>"))
	}
}

// TestHandleParagraphAdd_IndentSideCanBeSetExplicitlyToZero covers the CLI
// side of #76: indentDef fields used to be plain ints, so an explicit
// "right": 0 from a JSON caller was indistinguishable from omitting "right"
// altogether -- both produced Left/Right/FirstLine/Hanging{0,0,0,0} fed to
// a single SetIndent call, and the serializer dropped the zero side rather
// than emitting it. Pointer fields let the handler call SetIndentRight only
// when the caller actually sent "right", preserving the explicit zero.
func TestHandleParagraphAdd_IndentSideCanBeSetExplicitlyToZero(t *testing.T) {
	s, docID := newEditTestDoc(t)

	resp := s.dispatch(makeRequest(2, "paragraph.add", map[string]interface{}{
		"documentId": docID,
		"text":       "indented",
		"indent":     map[string]interface{}{"left": 720, "right": 0},
	}))
	if resp.Error != nil {
		t.Fatalf("paragraph.add failed: %+v", resp.Error)
	}

	xml := string(documentSavedXML(t, s, docID))
	idx := strings.Index(xml, "<w:ind ")
	if idx == -1 {
		t.Fatalf("no <w:ind> element found in saved document.xml: %s", xml)
	}
	end := strings.Index(xml[idx:], ">")
	if end == -1 {
		t.Fatalf("malformed <w:ind> element")
	}
	indTag := xml[idx : idx+end+1]
	if !strings.Contains(indTag, `w:left="720"`) {
		t.Errorf("expected explicit left=720, got %s", indTag)
	}
	if !strings.Contains(indTag, `w:right="0"`) {
		t.Errorf("expected explicit right=0 to survive, got %s", indTag)
	}
}

func TestHandleParagraphAdd_VertAlign(t *testing.T) {
	s, docID := newEditTestDoc(t)
	add := func(text, align string) *RPCError {
		return s.dispatch(makeRequest(2, "paragraph.add", map[string]interface{}{
			"documentId": docID,
			"runs":       []interface{}{map[string]interface{}{"text": text, "vertAlign": align}},
		})).Error
	}

	if err := add("raised", "superscript"); err != nil {
		t.Fatalf("paragraph.add: %+v", err)
	}
	if err := add("rejected", "above"); err == nil {
		t.Error("paragraph.add accepted an unknown vertAlign")
	}

	xml := string(documentSavedXML(t, s, docID))
	if !strings.Contains(xml, `<w:vertAlign w:val="superscript"`) {
		t.Errorf("saved document has no superscript run:\n%s", xml)
	}
	if strings.Contains(xml, "rejected") {
		t.Error("the rejected run was written")
	}
}

// TestHandleParagraphAdd_HyperlinkRunProducesRealLink is the CLI/RPC
// regression for issue #101. paragraph.add's "runs": [{"hyperlink": {...}}]
// shortcut (and the identical npm HyperlinkDef surface) is applyRun's only
// caller of domain.Paragraph.AddHyperlink -- this is the surface real users
// of the CLI/npm bridge actually hit, not just the Go API.
func TestHandleParagraphAdd_HyperlinkRunProducesRealLink(t *testing.T) {
	s, docID := newEditTestDoc(t)

	const url = "https://example.com/policy"
	resp := s.dispatch(makeRequest(2, "paragraph.add", map[string]interface{}{
		"documentId": docID,
		"runs": []interface{}{
			map[string]interface{}{"hyperlink": map[string]interface{}{
				"url": url, "displayText": "See the policy",
			}},
		},
	}))
	if resp.Error != nil {
		t.Fatalf("paragraph.add failed: %+v", resp.Error)
	}

	documentXML := string(documentSavedXML(t, s, docID))
	idx := strings.Index(documentXML, `<w:hyperlink`)
	if idx == -1 {
		t.Fatalf("saved document.xml does not contain a <w:hyperlink> element:\n%s", documentXML)
	}
	end := strings.Index(documentXML[idx:], ">")
	if end == -1 {
		t.Fatalf("malformed <w:hyperlink> element")
	}
	hyperlinkTag := documentXML[idx : idx+end+1]

	ridStart := strings.Index(hyperlinkTag, `r:id="`)
	if ridStart == -1 {
		t.Fatalf("<w:hyperlink> element has no r:id attribute: %s", hyperlinkTag)
	}
	ridStart += len(`r:id="`)
	ridEnd := strings.Index(hyperlinkTag[ridStart:], `"`)
	if ridEnd == -1 {
		t.Fatalf("malformed r:id attribute: %s", hyperlinkTag)
	}
	rID := hyperlinkTag[ridStart : ridStart+ridEnd]

	relsXML := string(savedPart(t, s, docID, "word/_rels/document.xml.rels"))
	if !strings.Contains(relsXML, `Id="`+rID+`"`) {
		t.Errorf("document.xml.rels has no relationship with Id=%q:\n%s", rID, relsXML)
	}
	if !strings.Contains(relsXML, `Target="`+url+`"`) {
		t.Errorf("document.xml.rels has no relationship with Target=%q:\n%s", url, relsXML)
	}
}

func TestHandleTableSetCell_TextAndParagraphsConflict(t *testing.T) {
	s, docID := newEditTestDoc(t)

	resp := s.dispatch(makeRequest(2, "table.setCell", map[string]interface{}{
		"documentId": docID, "tableIndex": 0, "rowIndex": 0, "columnIndex": 0,
		"text":       "x",
		"paragraphs": []interface{}{map[string]interface{}{"text": "y"}},
	}))
	if resp.Error == nil || resp.Error.Code != "VALIDATION_ERROR" {
		t.Errorf("expected VALIDATION_ERROR, got %+v", resp.Error)
	}
}

// cellText reads a cell's text back through table.getCell.
// documentSavedXML saves docID via document.save (buffer) and returns the raw
// bytes of word/document.xml, for tests that need to verify serialized
// output rather than just in-memory object counts.
func documentSavedXML(t *testing.T, s *server, docID string) []byte {
	t.Helper()
	return savedPart(t, s, docID, "word/document.xml")
}

// savedPart saves docID via document.save (buffer) and returns the raw bytes
// of the named part inside the resulting .docx archive.
func savedPart(t *testing.T, s *server, docID, partName string) []byte {
	t.Helper()
	saveResp := s.dispatch(makeRequest(999, "document.save", map[string]interface{}{
		"documentId": docID, "output": "buffer",
	}))
	if saveResp.Error != nil {
		t.Fatalf("document.save: %+v", saveResp.Error)
	}
	dataStr := saveResp.Result.(map[string]interface{})["data"].(string)
	docxBytes, err := base64.StdEncoding.DecodeString(dataStr)
	if err != nil {
		t.Fatalf("decode base64: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(docxBytes), int64(len(docxBytes)))
	if err != nil {
		t.Fatalf("read docx as zip: %v", err)
	}
	for _, f := range zr.File {
		if f.Name != partName {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", partName, err)
		}
		defer rc.Close()
		var buf bytes.Buffer
		if _, err := buf.ReadFrom(rc); err != nil {
			t.Fatalf("read %s: %v", partName, err)
		}
		return buf.Bytes()
	}
	t.Fatalf("%s not found in saved docx", partName)
	return nil
}

func cellText(t *testing.T, s *server, docID string, table, row, col int) string {
	t.Helper()
	resp := s.dispatch(makeRequest(99, "table.getCell", map[string]interface{}{
		"documentId": docID, "tableIndex": table, "rowIndex": row, "columnIndex": col,
	}))
	if resp.Error != nil {
		t.Fatalf("getCell: %+v", resp.Error)
	}
	return resp.Result.(map[string]interface{})["text"].(string)
}

// paragraphText reads a body paragraph's text back through paragraph.list.
func paragraphText(t *testing.T, s *server, docID string, index int) string {
	t.Helper()
	resp := s.dispatch(makeRequest(98, "paragraph.list", map[string]interface{}{
		"documentId": docID,
	}))
	if resp.Error != nil {
		t.Fatalf("paragraph.list: %+v", resp.Error)
	}
	paras := resp.Result.(map[string]interface{})["paragraphs"].([]map[string]interface{})
	return paras[index]["text"].(string)
}

// TestHandleTableSetCell_NoContentIsRejected covers a request carrying neither
// text nor paragraphs — a misspelled content field, say. It used to clear the
// cell and answer ok:true, destroying content the caller never asked to touch
// and giving no signal that anything had happened.
func TestHandleTableSetCell_NoContentIsRejected(t *testing.T) {
	s, docID := newEditTestDoc(t)
	before := cellText(t, s, docID, 0, 1, 1)

	resp := s.dispatch(makeRequest(2, "table.setCell", map[string]interface{}{
		"documentId": docID, "tableIndex": 0, "rowIndex": 1, "columnIndex": 1,
		"value": "Yes", // not a field the handler knows
	}))
	if resp.Error == nil || resp.Error.Code != "VALIDATION_ERROR" {
		t.Fatalf("expected VALIDATION_ERROR, got %+v", resp.Error)
	}
	if got := cellText(t, s, docID, 0, 1, 1); got != before {
		t.Errorf("cell text = %q, want %q (unchanged)", got, before)
	}
}

// TestHandleTableSetCell_EmptyParagraphsClears keeps the documented way to
// empty a cell working now that "no content at all" is rejected.
func TestHandleTableSetCell_EmptyParagraphsClears(t *testing.T) {
	s, docID := newEditTestDoc(t)

	resp := s.dispatch(makeRequest(2, "table.setCell", map[string]interface{}{
		"documentId": docID, "tableIndex": 0, "rowIndex": 1, "columnIndex": 1,
		"paragraphs": []interface{}{},
	}))
	if resp.Error != nil {
		t.Fatalf("unexpected error: %+v", resp.Error)
	}
	if got := cellText(t, s, docID, 0, 1, 1); got != "" {
		t.Errorf("cell text = %q, want empty", got)
	}
}

// TestHandleTableSetCell_InvalidItemLeavesCellIntact covers a request whose
// second paragraph is rejected. The handler clears the cell before writing, so
// validating only as it went left the caller with an error response and a
// destroyed cell that could not be recovered from the session.
func TestHandleTableSetCell_InvalidItemLeavesCellIntact(t *testing.T) {
	s, docID := newEditTestDoc(t)
	before := cellText(t, s, docID, 0, 1, 1)

	resp := s.dispatch(makeRequest(2, "table.setCell", map[string]interface{}{
		"documentId": docID, "tableIndex": 0, "rowIndex": 1, "columnIndex": 1,
		"paragraphs": []interface{}{
			map[string]interface{}{"text": "Yes"},
			map[string]interface{}{"runs": []interface{}{
				map[string]interface{}{"hyperlink": map[string]interface{}{"url": ""}},
			}},
		},
	}))
	if resp.Error == nil || resp.Error.Code != "VALIDATION_ERROR" {
		t.Fatalf("expected VALIDATION_ERROR, got %+v", resp.Error)
	}
	if got := cellText(t, s, docID, 0, 1, 1); got != before {
		t.Errorf("cell text = %q, want %q (unchanged)", got, before)
	}
}

// TestHandleParagraphSetText_MissingIndexIsRejected covers an omitted index
// field. Index is a Go int, so an omitted field used to decode to 0 and
// silently rewrite the first body paragraph instead of being rejected.
func TestHandleParagraphSetText_MissingIndexIsRejected(t *testing.T) {
	s, docID := newEditTestDoc(t)
	before := paragraphText(t, s, docID, 0)

	resp := s.dispatch(makeRequest(2, "paragraph.setText", map[string]interface{}{
		"documentId": docID, "text": "clobbered",
	}))
	if resp.Error == nil || resp.Error.Code != "VALIDATION_ERROR" {
		t.Fatalf("expected VALIDATION_ERROR, got %+v", resp.Error)
	}
	if got := paragraphText(t, s, docID, 0); got != before {
		t.Errorf("paragraph text = %q, want %q (unchanged)", got, before)
	}
}

// TestHandleTableSetCell_MissingCoordinateIsRejected covers an omitted
// rowIndex/columnIndex/tableIndex. Each is a Go int, so an omitted field used
// to decode to 0 and silently address (or overwrite) the first table's first
// cell instead of being rejected.
func TestHandleTableSetCell_MissingCoordinateIsRejected(t *testing.T) {
	s, docID := newEditTestDoc(t)
	before := cellText(t, s, docID, 0, 0, 0)

	resp := s.dispatch(makeRequest(2, "table.setCell", map[string]interface{}{
		"documentId": docID, "tableIndex": 0, "rowIndex": 1,
		"text": "clobbered",
	}))
	if resp.Error == nil || resp.Error.Code != "VALIDATION_ERROR" {
		t.Fatalf("expected VALIDATION_ERROR, got %+v", resp.Error)
	}
	if got := cellText(t, s, docID, 0, 0, 0); got != before {
		t.Errorf("cell (0,0) text = %q, want %q (unchanged)", got, before)
	}
}

// TestHandleTableSetCell_MisspelledContentFieldIsRejected covers a paragraph
// item whose content field is misspelled (or the wrong shape) rather than
// omitted entirely. json.Unmarshal drops unknown fields and accepts null
// silently, so {"value":"Yes"} used to decode to an empty paragraphItem, pass
// validateParagraphItem trivially (there is nothing invalid about an empty
// item), and then clear the cell instead of reporting the typo.
func TestHandleTableSetCell_MisspelledContentFieldIsRejected(t *testing.T) {
	s, docID := newEditTestDoc(t)
	before := cellText(t, s, docID, 0, 1, 1)

	resp := s.dispatch(makeRequest(2, "table.setCell", map[string]interface{}{
		"documentId": docID, "tableIndex": 0, "rowIndex": 1, "columnIndex": 1,
		"paragraphs": []interface{}{
			map[string]interface{}{"value": "Yes"},
		},
	}))
	if resp.Error == nil || resp.Error.Code != "VALIDATION_ERROR" {
		t.Fatalf("expected VALIDATION_ERROR, got %+v", resp.Error)
	}
	if got := cellText(t, s, docID, 0, 1, 1); got != before {
		t.Errorf("cell text = %q, want %q (unchanged)", got, before)
	}
}

// TestHandleTableSetCell_NullParagraphIsRejected covers a null element in the
// paragraphs array. json.Unmarshal leaves the destination at its zero value
// for a null source, so a null item used to decode to an empty paragraphItem
// and silently clear the cell for the same reason as the misspelled-field
// case above.
func TestHandleTableSetCell_NullParagraphIsRejected(t *testing.T) {
	s, docID := newEditTestDoc(t)
	before := cellText(t, s, docID, 0, 1, 1)

	resp := s.dispatch(makeRequest(2, "table.setCell", map[string]interface{}{
		"documentId": docID, "tableIndex": 0, "rowIndex": 1, "columnIndex": 1,
		"paragraphs": []interface{}{nil},
	}))
	if resp.Error == nil || resp.Error.Code != "VALIDATION_ERROR" {
		t.Fatalf("expected VALIDATION_ERROR, got %+v", resp.Error)
	}
	if got := cellText(t, s, docID, 0, 1, 1); got != before {
		t.Errorf("cell text = %q, want %q (unchanged)", got, before)
	}
}

// TestHandleTableSetCell_RejectsVerticalMergeContinuation covers a cell that
// is a vertical-merge continuation. Such a cell is still serialized (unlike a
// horizontal-merge continuation), but Word renders the vMerge-restart cell's
// content instead of its own, so a write there used to report success while
// remaining invisible to the reader.
func TestHandleTableSetCell_RejectsVerticalMergeContinuation(t *testing.T) {
	s, docID := newEditTestDoc(t)

	doc, ok := s.getDoc(docID)
	if !ok {
		t.Fatal("document not found")
	}
	row, err := doc.Tables()[0].Row(1)
	if err != nil {
		t.Fatalf("row: %v", err)
	}
	cell, err := row.Cell(1)
	if err != nil {
		t.Fatalf("cell: %v", err)
	}
	if err := cell.SetVMerge(domain.VMergeContinue); err != nil {
		t.Fatalf("SetVMerge: %v", err)
	}

	resp := s.dispatch(makeRequest(2, "table.setCell", map[string]interface{}{
		"documentId": docID, "tableIndex": 0, "rowIndex": 1, "columnIndex": 1,
		"text": "clobbered",
	}))
	if resp.Error == nil || resp.Error.Code != "VALIDATION_ERROR" {
		t.Fatalf("expected VALIDATION_ERROR, got %+v", resp.Error)
	}
}

// TestHandleParagraphSetText_InvalidContentLeavesParagraphIntact is the
// paragraph-level counterpart: a rejected request must not empty the
// paragraph it declined to rewrite.
func TestHandleParagraphSetText_InvalidContentLeavesParagraphIntact(t *testing.T) {
	s, docID := newEditTestDoc(t)
	before := paragraphText(t, s, docID, 0)

	resp := s.dispatch(makeRequest(2, "paragraph.setText", map[string]interface{}{
		"documentId": docID, "index": 0,
		"runs": []interface{}{
			map[string]interface{}{"hyperlink": map[string]interface{}{"url": ""}},
		},
	}))
	if resp.Error == nil || resp.Error.Code != "VALIDATION_ERROR" {
		t.Fatalf("expected VALIDATION_ERROR, got %+v", resp.Error)
	}
	if got := paragraphText(t, s, docID, 0); got != before {
		t.Errorf("paragraph text = %q, want %q (unchanged)", got, before)
	}
}

// TestIntegration_EditRoundTrip exercises the questionnaire flow: open a saved
// document, replace text, fill an answer cell, rewrite a paragraph, save, then
// reopen and verify all edits survived serialization.
func TestIntegration_EditRoundTrip(t *testing.T) {
	dir := t.TempDir()
	docPath := dir + "/questionnaire.docx"
	editedPath := dir + "/questionnaire-filled.docx"

	s, docID := newEditTestDoc(t)
	saveResp := s.dispatch(makeRequest(2, "document.save", map[string]interface{}{
		"documentId": docID, "output": "file", "filePath": docPath,
	}))
	if saveResp.Error != nil {
		t.Fatalf("save failed: %+v", saveResp.Error)
	}

	openResp := s.dispatch(makeRequest(3, "document.open", map[string]interface{}{
		"filePath": docPath,
	}))
	if openResp.Error != nil {
		t.Fatalf("open failed: %+v", openResp.Error)
	}
	openedID := openResp.Result.(map[string]interface{})["documentId"].(string)

	for i, req := range []map[string]interface{}{
		{"documentId": openedID, "find": "ACME Corp", "replace": "Reindeer AI"},
	} {
		resp := s.dispatch(makeRequest(10+i, "document.replaceText", req))
		if resp.Error != nil {
			t.Fatalf("replaceText failed: %+v", resp.Error)
		}
		if got := resp.Result.(map[string]interface{})["replaced"]; got != 1 {
			t.Fatalf("replaced = %v, want 1", got)
		}
	}
	setCellResp := s.dispatch(makeRequest(20, "table.setCell", map[string]interface{}{
		"documentId": openedID, "tableIndex": 0, "rowIndex": 1, "columnIndex": 1,
		"text": "Yes — AES-256.",
	}))
	if setCellResp.Error != nil {
		t.Fatalf("setCell failed: %+v", setCellResp.Error)
	}
	setParaResp := s.dispatch(makeRequest(21, "paragraph.setText", map[string]interface{}{
		"documentId": openedID, "index": 0, "text": "Vendor: Reindeer AI (reviewed)",
	}))
	if setParaResp.Error != nil {
		t.Fatalf("paragraph.setText failed: %+v", setParaResp.Error)
	}

	saveResp = s.dispatch(makeRequest(22, "document.save", map[string]interface{}{
		"documentId": openedID, "output": "file", "filePath": editedPath,
	}))
	if saveResp.Error != nil {
		t.Fatalf("save edited failed: %+v", saveResp.Error)
	}

	// Reopen and verify the edits survived the round trip.
	reopenResp := s.dispatch(makeRequest(23, "document.open", map[string]interface{}{
		"filePath": editedPath,
	}))
	if reopenResp.Error != nil {
		t.Fatalf("reopen failed: %+v", reopenResp.Error)
	}
	reopenedID := reopenResp.Result.(map[string]interface{})["documentId"].(string)

	listResp := s.dispatch(makeRequest(24, "paragraph.list", map[string]interface{}{
		"documentId": reopenedID,
	}))
	paras := listResp.Result.(map[string]interface{})["paragraphs"].([]map[string]interface{})
	if paras[0]["text"] != "Vendor: Reindeer AI (reviewed)" {
		t.Errorf("reopened paragraph text = %q", paras[0]["text"])
	}

	cellResp := s.dispatch(makeRequest(25, "table.getCell", map[string]interface{}{
		"documentId": reopenedID, "tableIndex": 0, "rowIndex": 1, "columnIndex": 1,
	}))
	if cellResp.Error != nil {
		t.Fatalf("getCell after reopen failed: %+v", cellResp.Error)
	}
	if got := cellResp.Result.(map[string]interface{})["text"]; got != "Yes — AES-256." {
		t.Errorf("reopened cell text = %q", got)
	}
}

// ─── runExec tests ────────────────────────────────────────────────────────────

func TestRunExec_WithRequestFlag(t *testing.T) {
	// Capture stdout by redirecting
	origStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	req := `{"id":1,"method":"document.create","params":{"content":[{"type":"paragraph","runs":[{"text":"exec test"}]}],"output":"buffer"}}`
	code := runExec(req)

	_ = w.Close()
	os.Stdout = origStdout

	var buf bytes.Buffer
	_, _ = buf.ReadFrom(r)
	output := strings.TrimSpace(buf.String())

	if code != 0 {
		t.Errorf("expected exit code 0, got %d", code)
	}

	var resp Response
	if err := json.Unmarshal([]byte(output), &resp); err != nil {
		t.Fatalf("failed to parse response: %v\noutput: %s", err, output)
	}
	if resp.Error != nil {
		t.Errorf("unexpected error: %+v", resp.Error)
	}
}

func TestRunExec_InvalidJSON(t *testing.T) {
	origStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	code := runExec("not valid json")

	_ = w.Close()
	os.Stdout = origStdout

	var buf bytes.Buffer
	_, _ = buf.ReadFrom(r)
	output := strings.TrimSpace(buf.String())

	if code != 1 {
		t.Errorf("expected exit code 1, got %d", code)
	}

	var resp Response
	if err := json.Unmarshal([]byte(output), &resp); err != nil {
		t.Fatalf("failed to parse error response: %v\noutput: %s", err, output)
	}
	if resp.Error == nil {
		t.Error("expected error in response")
	}
}

// ─── Open via base64 ──────────────────────────────────────────────────────────

func TestHandleOpen_Base64(t *testing.T) {
	s := newServer()

	// First create a document as a buffer
	createResp := s.dispatch(makeRequest("b1", "document.create", map[string]interface{}{
		"content": []interface{}{
			map[string]interface{}{
				"type": "paragraph",
				"runs": []interface{}{
					map[string]interface{}{"text": "base64 open test"},
				},
			},
		},
		"output": "buffer",
	}))
	if createResp.Error != nil {
		t.Fatalf("create failed: %+v", createResp.Error)
	}
	b64 := createResp.Result.(map[string]interface{})["data"].(string)

	// Open it via base64
	openResp := s.dispatch(makeRequest("b2", "document.open", map[string]interface{}{
		"base64": b64,
	}))
	if openResp.Error != nil {
		t.Fatalf("open via base64 failed: %+v", openResp.Error)
	}
	if _, ok := openResp.Result.(map[string]interface{})["documentId"]; !ok {
		t.Error("expected documentId in open result")
	}
}

// ─── document.close tests ────────────────────────────────────────────────────

func TestHandleClose(t *testing.T) {
	s := newServer()
	createResp := s.dispatch(makeRequest("c1", "document.create", map[string]interface{}{
		"content": []interface{}{},
		"output":  "buffer",
	}))
	if createResp.Error != nil {
		t.Fatalf("create failed: %+v", createResp.Error)
	}
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	// Close the document
	closeResp := s.dispatch(makeRequest("c2", "document.close", map[string]interface{}{
		"documentId": docID,
	}))
	if closeResp.Error != nil {
		t.Fatalf("close failed: %+v", closeResp.Error)
	}

	// Trying to inspect the closed document should fail
	inspectResp := s.dispatch(makeRequest("c3", "document.inspect", map[string]interface{}{
		"documentId": docID,
	}))
	if inspectResp.Error == nil {
		t.Fatal("expected error when inspecting closed document")
	}
	if inspectResp.Error.Code != "NOT_FOUND" {
		t.Errorf("expected NOT_FOUND, got %s", inspectResp.Error.Code)
	}
}

func TestHandleClose_NotFound(t *testing.T) {
	s := newServer()
	resp := s.dispatch(makeRequest("c4", "document.close", map[string]interface{}{
		"documentId": "nonexistent",
	}))
	if resp.Error == nil {
		t.Fatal("expected error for unknown documentId")
	}
	if resp.Error.Code != "NOT_FOUND" {
		t.Errorf("expected NOT_FOUND, got %s", resp.Error.Code)
	}
}

// ─── Strict output validation tests ──────────────────────────────────────────

func TestHandleCreate_InvalidOutput(t *testing.T) {
	s := newServer()
	params := map[string]interface{}{
		"content": []interface{}{
			map[string]interface{}{
				"type": "paragraph",
				"runs": []interface{}{
					map[string]interface{}{"text": "test"},
				},
			},
		},
		"output": "invalid_output",
	}
	resp := s.dispatch(makeRequest("o1", "document.create", params))
	if resp.Error == nil {
		t.Fatal("expected error for invalid output format")
	}
	if resp.Error.Code != "VALIDATION_ERROR" {
		t.Errorf("expected VALIDATION_ERROR, got %s", resp.Error.Code)
	}
}

// ─── Unknown theme tests ─────────────────────────────────────────────────────

func TestHandleCreate_UnknownTheme(t *testing.T) {
	s := newServer()
	params := map[string]interface{}{
		"options": map[string]interface{}{
			"theme": "NonExistentTheme",
		},
		"content": []interface{}{},
		"output":  "buffer",
	}
	resp := s.dispatch(makeRequest("t1", "document.create", params))
	if resp.Error == nil {
		t.Fatal("expected error for unknown theme")
	}
	if resp.Error.Code != "VALIDATION_ERROR" {
		t.Errorf("expected VALIDATION_ERROR, got %s", resp.Error.Code)
	}
}

// TestHandleCreate_FieldStyleWithQuoteRejected covers the RPC-reachable path
// for the field-code injection CodeQL flagged (go/unsafe-quoting): a quote in
// a styleRef field's style name used to break out of the quoted STYLEREF
// argument in the generated field code.
func TestHandleCreate_FieldStyleWithQuoteRejected(t *testing.T) {
	s := newServer()
	params := map[string]interface{}{
		"content": []interface{}{
			map[string]interface{}{
				"type": "paragraph",
				"runs": []interface{}{
					map[string]interface{}{
						"field": map[string]interface{}{
							"type":  "styleRef",
							"style": `Heading 1" \* MERGEFORMAT "x`,
						},
					},
				},
			},
		},
		"output": "buffer",
	}
	resp := s.dispatch(makeRequest("t1", "document.create", params))
	if resp.Error == nil {
		t.Fatal("expected error for a style name containing a double quote")
	}
	if resp.Error.Code != "VALIDATION_ERROR" {
		t.Errorf("expected VALIDATION_ERROR, got %s", resp.Error.Code)
	}
}

// ─── Nil params tests ────────────────────────────────────────────────────────

func TestHandleCreate_NilParams(t *testing.T) {
	s := newServer()
	// Simulate a request with no params at all
	req := &Request{ID: "n1", Method: "document.create"}
	resp := s.dispatch(req)
	// Should succeed with empty document (no content, default buffer output)
	if resp.Error != nil {
		t.Fatalf("unexpected error for nil params: %+v", resp.Error)
	}
}

// ─── document.addContent tests ───────────────────────────────────────────────

func TestHandleAddContent(t *testing.T) {
	s := newServer()

	// Create and store a document
	createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
		"content": []interface{}{
			map[string]interface{}{
				"type": "paragraph",
				"runs": []interface{}{map[string]interface{}{"text": "First"}},
			},
		},
		"output": "buffer",
	}))
	if createResp.Error != nil {
		t.Fatalf("create failed: %+v", createResp.Error)
	}
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	// Now add more content
	resp := s.dispatch(makeRequest(2, "document.addContent", map[string]interface{}{
		"documentId": docID,
		"content": []interface{}{
			map[string]interface{}{
				"type": "paragraph",
				"runs": []interface{}{map[string]interface{}{"text": "Second"}},
			},
			map[string]interface{}{
				"type": "paragraph",
				"runs": []interface{}{map[string]interface{}{"text": "Third"}},
			},
		},
	}))
	if resp.Error != nil {
		t.Fatalf("addContent failed: %+v", resp.Error)
	}
	result := resp.Result.(map[string]interface{})
	if result["ok"] != true {
		t.Error("expected ok=true")
	}

	// Verify via inspect
	inspResp := s.dispatch(makeRequest(3, "document.inspect", map[string]interface{}{
		"documentId": docID,
	}))
	if inspResp.Error != nil {
		t.Fatalf("inspect failed: %+v", inspResp.Error)
	}
	inspResult := inspResp.Result.(map[string]interface{})
	count := inspResult["paragraphCount"]
	// We should have at least 3 paragraphs
	if c, ok := count.(int); ok && c < 3 {
		t.Errorf("expected at least 3 paragraphs, got %d", c)
	}
}

func TestHandleAddContent_NotFound(t *testing.T) {
	s := newServer()
	resp := s.dispatch(makeRequest(1, "document.addContent", map[string]interface{}{
		"documentId": "nonexistent",
		"content": []interface{}{
			map[string]interface{}{
				"type": "paragraph",
				"runs": []interface{}{map[string]interface{}{"text": "x"}},
			},
		},
	}))
	if resp.Error == nil {
		t.Fatal("expected error for nonexistent document")
	}
	if resp.Error.Code != "NOT_FOUND" {
		t.Errorf("expected NOT_FOUND, got %s", resp.Error.Code)
	}
}

func TestHandleAddContent_EmptyContent(t *testing.T) {
	s := newServer()

	createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
		"output": "buffer",
	}))
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	resp := s.dispatch(makeRequest(2, "document.addContent", map[string]interface{}{
		"documentId": docID,
		"content":    []interface{}{},
	}))
	if resp.Error == nil {
		t.Fatal("expected error for empty content")
	}
	if resp.Error.Code != "VALIDATION_ERROR" {
		t.Errorf("expected VALIDATION_ERROR, got %s", resp.Error.Code)
	}
}

// TestHandleAddContent_RejectedItemLeavesNoPartialContent is a regression
// test: applyContent used to apply items to the real document one at a time,
// so a batch whose second item fails (e.g. a field constructor rejecting a
// quote) would still leave the first item's paragraph appended even though
// the call as a whole returned an error.
func TestHandleAddContent_RejectedItemLeavesNoPartialContent(t *testing.T) {
	s := newServer()

	createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
		"output": "buffer",
	}))
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	resp := s.dispatch(makeRequest(2, "document.addContent", map[string]interface{}{
		"documentId": docID,
		"content": []interface{}{
			map[string]interface{}{
				"type": "paragraph",
				"runs": []interface{}{map[string]interface{}{"text": "Valid first item"}},
			},
			map[string]interface{}{
				"type": "paragraph",
				"runs": []interface{}{
					map[string]interface{}{
						"field": map[string]interface{}{
							"type":  "styleRef",
							"style": `Heading 1" \* MERGEFORMAT "x`,
						},
					},
				},
			},
		},
	}))
	if resp.Error == nil {
		t.Fatal("expected error for a style name containing a double quote")
	}
	if resp.Error.Code != "VALIDATION_ERROR" {
		t.Errorf("expected VALIDATION_ERROR, got %s", resp.Error.Code)
	}

	listResp := s.dispatch(makeRequest(3, "paragraph.list", map[string]interface{}{
		"documentId": docID,
	}))
	paras := listResp.Result.(map[string]interface{})["paragraphs"].([]map[string]interface{})
	if len(paras) != 0 {
		t.Errorf("expected no paragraphs after rejected addContent batch, got %d", len(paras))
	}
}

// ─── document.addPageBreak tests ─────────────────────────────────────────────

func TestHandleAddPageBreak(t *testing.T) {
	s := newServer()

	createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
		"output": "buffer",
	}))
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	resp := s.dispatch(makeRequest(2, "document.addPageBreak", map[string]interface{}{
		"documentId": docID,
	}))
	if resp.Error != nil {
		t.Fatalf("addPageBreak failed: %+v", resp.Error)
	}
	result := resp.Result.(map[string]interface{})
	if result["ok"] != true {
		t.Error("expected ok=true")
	}
}

func TestHandleAddPageBreak_NotFound(t *testing.T) {
	s := newServer()
	resp := s.dispatch(makeRequest(1, "document.addPageBreak", map[string]interface{}{
		"documentId": "nonexistent",
	}))
	if resp.Error == nil {
		t.Fatal("expected error for nonexistent document")
	}
	if resp.Error.Code != "NOT_FOUND" {
		t.Errorf("expected NOT_FOUND, got %s", resp.Error.Code)
	}
}

// ─── paragraph.add tests ────────────────────────────────────────────────────

func TestHandleParagraphAdd(t *testing.T) {
	s := newServer()

	createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
		"output": "buffer",
	}))
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	resp := s.dispatch(makeRequest(2, "paragraph.add", map[string]interface{}{
		"documentId": docID,
		"style":      "Heading1",
		"alignment":  "center",
		"runs": []interface{}{
			map[string]interface{}{"text": "My Heading", "bold": true},
		},
	}))
	if resp.Error != nil {
		t.Fatalf("paragraph.add failed: %+v", resp.Error)
	}
	result := resp.Result.(map[string]interface{})
	if result["ok"] != true {
		t.Error("expected ok=true")
	}
	if _, ok := result["index"]; !ok {
		t.Error("expected index in result")
	}
}

func TestHandleParagraphAdd_NotFound(t *testing.T) {
	s := newServer()
	resp := s.dispatch(makeRequest(1, "paragraph.add", map[string]interface{}{
		"documentId": "nonexistent",
		"runs":       []interface{}{map[string]interface{}{"text": "x"}},
	}))
	if resp.Error == nil {
		t.Fatal("expected error for nonexistent document")
	}
	if resp.Error.Code != "NOT_FOUND" {
		t.Errorf("expected NOT_FOUND, got %s", resp.Error.Code)
	}
}

// TestHandleParagraphAdd_RejectedFieldLeavesNoOrphanParagraph is a
// regression test: paragraph.add used to call doc.AddParagraph() before
// applyParagraph could fail (e.g. a field constructor rejecting a quote in
// its style name), leaving a stray empty paragraph appended to the document
// even though the request as a whole was rejected.
func TestHandleParagraphAdd_RejectedFieldLeavesNoOrphanParagraph(t *testing.T) {
	s := newServer()

	createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
		"output": "buffer",
	}))
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	resp := s.dispatch(makeRequest(2, "paragraph.add", map[string]interface{}{
		"documentId": docID,
		"runs": []interface{}{
			map[string]interface{}{
				"field": map[string]interface{}{
					"type":  "styleRef",
					"style": `Heading 1" \* MERGEFORMAT "x`,
				},
			},
		},
	}))
	if resp.Error == nil {
		t.Fatal("expected error for a style name containing a double quote")
	}
	if resp.Error.Code != "VALIDATION_ERROR" {
		t.Errorf("expected VALIDATION_ERROR, got %s", resp.Error.Code)
	}

	listResp := s.dispatch(makeRequest(3, "paragraph.list", map[string]interface{}{
		"documentId": docID,
	}))
	paras := listResp.Result.(map[string]interface{})["paragraphs"].([]map[string]interface{})
	if len(paras) != 0 {
		t.Errorf("expected no paragraphs after rejected paragraph.add, got %d", len(paras))
	}
}

func TestHandleParagraphAdd_WithFormatting(t *testing.T) {
	s := newServer()

	createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
		"output": "buffer",
	}))
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	resp := s.dispatch(makeRequest(2, "paragraph.add", map[string]interface{}{
		"documentId":    docID,
		"spacingBefore": 240,
		"spacingAfter":  120,
		"runs": []interface{}{
			map[string]interface{}{
				"text":      "Formatted",
				"bold":      true,
				"italic":    true,
				"underline": "single",
				"color":     "#FF0000",
				"fontSize":  14,
				"font":      "Arial",
			},
		},
	}))
	if resp.Error != nil {
		t.Fatalf("paragraph.add with formatting failed: %+v", resp.Error)
	}
}

// TestHandleParagraphAdd_ExplicitZeroSpacingOnStyledParagraph guards #69
// through the actual RPC surface: spacingAfter/spacingBefore became *int so a
// JSON "spacingAfter": 0 can be told apart from omitting the field entirely.
// Before that change, applyParagraph's `> 0` guard treated an explicit 0
// exactly like "not provided" and the paragraph silently kept its Heading1
// style's own spacing instead.
func TestHandleParagraphAdd_ExplicitZeroSpacingOnStyledParagraph(t *testing.T) {
	s := newServer()

	createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
		"output": "buffer",
	}))
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	addResp := s.dispatch(makeRequest(2, "paragraph.add", map[string]interface{}{
		"documentId":   docID,
		"style":        "Heading1",
		"spacingAfter": 0,
		"runs": []interface{}{
			map[string]interface{}{"text": "Heading"},
		},
	}))
	if addResp.Error != nil {
		t.Fatalf("paragraph.add failed: %+v", addResp.Error)
	}

	saveResp := s.dispatch(makeRequest(3, "document.save", map[string]interface{}{
		"documentId": docID,
		"output":     "buffer",
	}))
	if saveResp.Error != nil {
		t.Fatalf("document.save failed: %+v", saveResp.Error)
	}

	result := saveResp.Result.(map[string]interface{})
	dataStr, _ := result["data"].(string)
	docxBytes, err := base64.StdEncoding.DecodeString(dataStr)
	if err != nil {
		t.Fatalf("failed to decode base64: %v", err)
	}

	zr, err := zip.NewReader(bytes.NewReader(docxBytes), int64(len(docxBytes)))
	if err != nil {
		t.Fatalf("failed to read docx as zip: %v", err)
	}
	var docXML []byte
	for _, f := range zr.File {
		if f.Name != "word/document.xml" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("failed to open document.xml: %v", err)
		}
		defer rc.Close()
		var buf bytes.Buffer
		if _, err := buf.ReadFrom(rc); err != nil {
			t.Fatalf("failed to read document.xml: %v", err)
		}
		docXML = buf.Bytes()
	}
	if docXML == nil {
		t.Fatal("word/document.xml not found in saved docx")
	}

	if !strings.Contains(string(docXML), `w:after="0"`) {
		t.Errorf(`expected w:after="0" for an explicit spacingAfter:0 on a Heading1 paragraph, got: %s`, docXML)
	}
}

// ─── paragraph.list tests ───────────────────────────────────────────────────

func TestHandleParagraphList(t *testing.T) {
	s := newServer()

	createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
		"content": []interface{}{
			map[string]interface{}{
				"type": "paragraph",
				"runs": []interface{}{map[string]interface{}{"text": "Alpha"}},
			},
			map[string]interface{}{
				"type": "paragraph",
				"runs": []interface{}{map[string]interface{}{"text": "Beta"}},
			},
		},
		"output": "buffer",
	}))
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	resp := s.dispatch(makeRequest(2, "paragraph.list", map[string]interface{}{
		"documentId": docID,
	}))
	if resp.Error != nil {
		t.Fatalf("paragraph.list failed: %+v", resp.Error)
	}
	result := resp.Result.(map[string]interface{})
	count, _ := result["count"].(int)
	if count < 2 {
		t.Errorf("expected at least 2 paragraphs, got %d", count)
	}
	paragraphs, ok := result["paragraphs"].([]map[string]interface{})
	if !ok {
		// try type assertion for []interface{}
		pList, ok2 := result["paragraphs"].([]interface{})
		if !ok2 {
			t.Fatalf("expected paragraphs array, got %T", result["paragraphs"])
		}
		if len(pList) < 2 {
			t.Errorf("expected at least 2 paragraphs, got %d", len(pList))
		}
		// Check first paragraph has text
		first, _ := pList[0].(map[string]interface{})
		if first["text"] != "Alpha" {
			t.Errorf("expected first paragraph text 'Alpha', got %v", first["text"])
		}
	} else {
		if paragraphs[0]["text"] != "Alpha" {
			t.Errorf("expected first paragraph text 'Alpha', got %v", paragraphs[0]["text"])
		}
	}
}

func TestHandleParagraphList_NotFound(t *testing.T) {
	s := newServer()
	resp := s.dispatch(makeRequest(1, "paragraph.list", map[string]interface{}{
		"documentId": "nonexistent",
	}))
	if resp.Error == nil {
		t.Fatal("expected error for nonexistent document")
	}
}

// ─── table.add tests ────────────────────────────────────────────────────────

func TestHandleTableAdd(t *testing.T) {
	s := newServer()

	createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
		"output": "buffer",
	}))
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	resp := s.dispatch(makeRequest(2, "table.add", map[string]interface{}{
		"documentId": docID,
		"rows": []interface{}{
			map[string]interface{}{
				"cells": []interface{}{
					map[string]interface{}{
						"paragraphs": []interface{}{
							map[string]interface{}{
								"runs": []interface{}{map[string]interface{}{"text": "A1"}},
							},
						},
					},
					map[string]interface{}{
						"paragraphs": []interface{}{
							map[string]interface{}{
								"runs": []interface{}{map[string]interface{}{"text": "B1"}},
							},
						},
					},
				},
			},
			map[string]interface{}{
				"cells": []interface{}{
					map[string]interface{}{
						"paragraphs": []interface{}{
							map[string]interface{}{
								"runs": []interface{}{map[string]interface{}{"text": "A2"}},
							},
						},
					},
					map[string]interface{}{
						"paragraphs": []interface{}{
							map[string]interface{}{
								"runs": []interface{}{map[string]interface{}{"text": "B2"}},
							},
						},
					},
				},
			},
		},
	}))
	if resp.Error != nil {
		t.Fatalf("table.add failed: %+v", resp.Error)
	}
	result := resp.Result.(map[string]interface{})
	if result["ok"] != true {
		t.Error("expected ok=true")
	}
	if _, ok := result["index"]; !ok {
		t.Error("expected index in result")
	}
}

// TestHandleTableAdd_RejectedFieldLeavesNoOrphanTable is a regression test:
// table.add used to call doc.AddTable() and start populating cells before a
// later cell's field could fail (e.g. a quote in a styleRef field's style
// name), leaving a stray, half-populated table appended to the document even
// though the request as a whole was rejected.
func TestHandleTableAdd_RejectedFieldLeavesNoOrphanTable(t *testing.T) {
	s := newServer()

	createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
		"output": "buffer",
	}))
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	resp := s.dispatch(makeRequest(2, "table.add", map[string]interface{}{
		"documentId": docID,
		"rows": []interface{}{
			map[string]interface{}{
				"cells": []interface{}{
					map[string]interface{}{
						"paragraphs": []interface{}{
							map[string]interface{}{
								"runs": []interface{}{map[string]interface{}{"text": "A1"}},
							},
						},
					},
					map[string]interface{}{
						"paragraphs": []interface{}{
							map[string]interface{}{
								"runs": []interface{}{
									map[string]interface{}{
										"field": map[string]interface{}{
											"type":  "styleRef",
											"style": `Heading 1" \* MERGEFORMAT "x`,
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}))
	if resp.Error == nil {
		t.Fatal("expected error for a style name containing a double quote")
	}
	if resp.Error.Code != "VALIDATION_ERROR" {
		t.Errorf("expected VALIDATION_ERROR, got %s", resp.Error.Code)
	}

	listResp := s.dispatch(makeRequest(3, "table.list", map[string]interface{}{
		"documentId": docID,
	}))
	result := listResp.Result.(map[string]interface{})
	if count := result["count"]; count != 0 {
		t.Errorf("expected no tables after rejected table.add, got count=%v", count)
	}
}

// TestHandleTableAdd_EmptyTableRejected is a regression test: table.add used
// to answer ok=true with the index of the last table already in the document
// (or -1 when there was none) for a table with no rows or no cells, because
// applyTable adds nothing in that case.
func TestHandleTableAdd_EmptyTableRejected(t *testing.T) {
	cell := func(text string) map[string]interface{} {
		return map[string]interface{}{
			"paragraphs": []interface{}{
				map[string]interface{}{
					"runs": []interface{}{map[string]interface{}{"text": text}},
				},
			},
		}
	}
	oneRowTable := func() map[string]interface{} {
		return map[string]interface{}{
			"rows": []interface{}{
				map[string]interface{}{"cells": []interface{}{cell("A1")}},
			},
		}
	}

	tests := []struct {
		name   string
		params map[string]interface{}
	}{
		{"no rows field", map[string]interface{}{}},
		{"empty rows", map[string]interface{}{"rows": []interface{}{}}},
		{"rows without cells", map[string]interface{}{
			"rows": []interface{}{
				map[string]interface{}{"cells": []interface{}{}},
				map[string]interface{}{},
			},
		}},
	}

	for _, tc := range tests {
		for _, existing := range []int{0, 1} {
			t.Run(fmt.Sprintf("%s with %d existing tables", tc.name, existing), func(t *testing.T) {
				s := newServer()
				createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
					"output": "buffer",
				}))
				docID := createResp.Result.(map[string]interface{})["documentId"].(string)

				for i := 0; i < existing; i++ {
					params := oneRowTable()
					params["documentId"] = docID
					if resp := s.dispatch(makeRequest(2, "table.add", params)); resp.Error != nil {
						t.Fatalf("setup table.add failed: %+v", resp.Error)
					}
				}

				params := map[string]interface{}{"documentId": docID}
				for k, v := range tc.params {
					params[k] = v
				}
				resp := s.dispatch(makeRequest(3, "table.add", params))
				if resp.Error == nil {
					t.Fatalf("expected an error, got result %+v", resp.Result)
				}
				if resp.Error.Code != "VALIDATION_ERROR" {
					t.Errorf("expected VALIDATION_ERROR, got %s", resp.Error.Code)
				}

				listResp := s.dispatch(makeRequest(4, "table.list", map[string]interface{}{
					"documentId": docID,
				}))
				result := listResp.Result.(map[string]interface{})
				if count := result["count"]; count != existing {
					t.Errorf("expected %d tables after rejected table.add, got count=%v", existing, count)
				}
			})
		}
	}
}

// TestHandleTableAdd_IndexIsNewTable checks the documented meaning of the
// result: index is the position of the table that was just added.
func TestHandleTableAdd_IndexIsNewTable(t *testing.T) {
	s := newServer()
	createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
		"output": "buffer",
	}))
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	for want := 0; want < 3; want++ {
		resp := s.dispatch(makeRequest(2, "table.add", map[string]interface{}{
			"documentId": docID,
			"rows": []interface{}{
				map[string]interface{}{
					"cells": []interface{}{
						map[string]interface{}{
							"paragraphs": []interface{}{
								map[string]interface{}{
									"runs": []interface{}{map[string]interface{}{"text": "x"}},
								},
							},
						},
					},
				},
			},
		}))
		if resp.Error != nil {
			t.Fatalf("table.add failed: %+v", resp.Error)
		}
		got := resp.Result.(map[string]interface{})["index"]
		if got != want {
			t.Errorf("table %d: expected index %d, got %v", want, want, got)
		}
	}
}

func TestHandleTableAdd_NotFound(t *testing.T) {
	s := newServer()
	resp := s.dispatch(makeRequest(1, "table.add", map[string]interface{}{
		"documentId": "nonexistent",
		"rows": []interface{}{
			map[string]interface{}{
				"cells": []interface{}{
					map[string]interface{}{
						"paragraphs": []interface{}{
							map[string]interface{}{
								"runs": []interface{}{map[string]interface{}{"text": "x"}},
							},
						},
					},
				},
			},
		},
	}))
	if resp.Error == nil {
		t.Fatal("expected error for nonexistent document")
	}
}

// ─── table.list tests ───────────────────────────────────────────────────────

func TestHandleTableList(t *testing.T) {
	s := newServer()

	createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
		"content": []interface{}{
			map[string]interface{}{
				"type": "table",
				"rows": []interface{}{
					map[string]interface{}{
						"cells": []interface{}{
							map[string]interface{}{
								"paragraphs": []interface{}{
									map[string]interface{}{
										"runs": []interface{}{map[string]interface{}{"text": "Cell"}},
									},
								},
							},
						},
					},
				},
			},
		},
		"output": "buffer",
	}))
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	resp := s.dispatch(makeRequest(2, "table.list", map[string]interface{}{
		"documentId": docID,
	}))
	if resp.Error != nil {
		t.Fatalf("table.list failed: %+v", resp.Error)
	}
	result := resp.Result.(map[string]interface{})
	count, _ := result["count"].(int)
	if count < 1 {
		t.Errorf("expected at least 1 table, got %d", count)
	}
}

func TestHandleTableList_NotFound(t *testing.T) {
	s := newServer()
	resp := s.dispatch(makeRequest(1, "table.list", map[string]interface{}{
		"documentId": "nonexistent",
	}))
	if resp.Error == nil {
		t.Fatal("expected error for nonexistent document")
	}
}

// ─── paragraph.remove / table.remove tests ────────────────────────────────────

// newMultiBlockTestDoc creates a document with three body paragraphs
// ("First", "Second", "Third") interleaved with two one-cell tables ("Cell
// A", "Cell B"), so Blocks() is [P(First), T(Cell A), P(Second), T(Cell B),
// P(Third)] while Paragraphs() and Tables() each report their own, denser
// indexing. This lets tests exercise the index mapping paragraph.remove and
// table.remove perform between the two.
func newMultiBlockTestDoc(t *testing.T) (*server, string) {
	t.Helper()
	s := newServer()
	cellContent := func(text string) interface{} {
		return map[string]interface{}{
			"type": "table",
			"rows": []interface{}{
				map[string]interface{}{"cells": []interface{}{
					map[string]interface{}{"paragraphs": []interface{}{
						map[string]interface{}{"runs": []interface{}{map[string]interface{}{"text": text}}},
					}},
				}},
			},
		}
	}
	paragraph := func(text string) interface{} {
		return map[string]interface{}{
			"type": "paragraph",
			"runs": []interface{}{map[string]interface{}{"text": text}},
		}
	}
	resp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
		"content": []interface{}{
			paragraph("First"),
			cellContent("Cell A"),
			paragraph("Second"),
			cellContent("Cell B"),
			paragraph("Third"),
		},
		"output": "buffer",
	}))
	if resp.Error != nil {
		t.Fatalf("create failed: %+v", resp.Error)
	}
	docID := resp.Result.(map[string]interface{})["documentId"].(string)
	return s, docID
}

// paragraphTexts returns the text of every body paragraph, in paragraph.list
// order.
func paragraphTexts(t *testing.T, s *server, docID string) []string {
	t.Helper()
	resp := s.dispatch(makeRequest(90, "paragraph.list", map[string]interface{}{
		"documentId": docID,
	}))
	if resp.Error != nil {
		t.Fatalf("paragraph.list failed: %+v", resp.Error)
	}
	paras := resp.Result.(map[string]interface{})["paragraphs"].([]map[string]interface{})
	texts := make([]string, len(paras))
	for i, p := range paras {
		texts[i] = p["text"].(string)
	}
	return texts
}

func TestHandleParagraphRemove(t *testing.T) {
	s, docID := newMultiBlockTestDoc(t)

	resp := s.dispatch(makeRequest(2, "paragraph.remove", map[string]interface{}{
		"documentId": docID, "index": 1, // "Second"
	}))
	if resp.Error != nil {
		t.Fatalf("paragraph.remove failed: %+v", resp.Error)
	}
	result := resp.Result.(map[string]interface{})
	if result["ok"] != true || result["index"] != 1 {
		t.Errorf("unexpected result: %+v", result)
	}

	if got, want := paragraphTexts(t, s, docID), []string{"First", "Third"}; !reflect.DeepEqual(got, want) {
		t.Errorf("paragraphs = %v, want %v", got, want)
	}

	// The tables, which sit between the removed paragraph and its
	// neighbors in Blocks(), must be untouched.
	tableResp := s.dispatch(makeRequest(3, "table.list", map[string]interface{}{
		"documentId": docID,
	}))
	if got := tableResp.Result.(map[string]interface{})["count"]; got != 2 {
		t.Errorf("table count = %v, want 2", got)
	}
}

// TestHandleParagraphRemove_IndexShiftsAfterRemoval removes the same index
// (0) twice in a row: paragraph.list indices shift after each removal, so a
// caller removing "First" and then index 0 again must land on "Second", not
// on a stale "Third" or an out-of-range error.
func TestHandleParagraphRemove_IndexShiftsAfterRemoval(t *testing.T) {
	s, docID := newMultiBlockTestDoc(t)

	resp := s.dispatch(makeRequest(2, "paragraph.remove", map[string]interface{}{
		"documentId": docID, "index": 0, // "First"
	}))
	if resp.Error != nil {
		t.Fatalf("first paragraph.remove failed: %+v", resp.Error)
	}
	if got, want := paragraphTexts(t, s, docID), []string{"Second", "Third"}; !reflect.DeepEqual(got, want) {
		t.Errorf("paragraphs after first removal = %v, want %v", got, want)
	}

	resp = s.dispatch(makeRequest(3, "paragraph.remove", map[string]interface{}{
		"documentId": docID, "index": 0, // now "Second"
	}))
	if resp.Error != nil {
		t.Fatalf("second paragraph.remove failed: %+v", resp.Error)
	}
	if got, want := paragraphTexts(t, s, docID), []string{"Third"}; !reflect.DeepEqual(got, want) {
		t.Errorf("paragraphs after second removal = %v, want %v", got, want)
	}
}

func TestHandleParagraphRemove_IndexOutOfRange(t *testing.T) {
	s, docID := newMultiBlockTestDoc(t)

	resp := s.dispatch(makeRequest(2, "paragraph.remove", map[string]interface{}{
		"documentId": docID, "index": 99,
	}))
	if resp.Error == nil || resp.Error.Code != "VALIDATION_ERROR" {
		t.Errorf("expected VALIDATION_ERROR, got %+v", resp.Error)
	}
	if got, want := paragraphTexts(t, s, docID), []string{"First", "Second", "Third"}; !reflect.DeepEqual(got, want) {
		t.Errorf("document was mutated despite rejected request: paragraphs = %v, want %v", got, want)
	}
}

func TestHandleParagraphRemove_MissingIndexIsRejected(t *testing.T) {
	s, docID := newMultiBlockTestDoc(t)

	resp := s.dispatch(makeRequest(2, "paragraph.remove", map[string]interface{}{
		"documentId": docID,
	}))
	if resp.Error == nil || resp.Error.Code != "VALIDATION_ERROR" {
		t.Errorf("expected VALIDATION_ERROR, got %+v", resp.Error)
	}
}

func TestHandleParagraphRemove_RejectsUnknownField(t *testing.T) {
	s, docID := newMultiBlockTestDoc(t)

	resp := s.dispatch(makeRequest(2, "paragraph.remove", map[string]interface{}{
		"documentId": docID, "index": 0, "idnex": 0,
	}))
	if resp.Error == nil || resp.Error.Code != "VALIDATION_ERROR" {
		t.Fatalf("expected VALIDATION_ERROR for unknown field, got %+v", resp.Error)
	}
	if got, want := paragraphTexts(t, s, docID), []string{"First", "Second", "Third"}; !reflect.DeepEqual(got, want) {
		t.Errorf("document was mutated despite rejected request: paragraphs = %v, want %v", got, want)
	}
}

func TestHandleParagraphRemove_NotFound(t *testing.T) {
	s := newServer()
	resp := s.dispatch(makeRequest(1, "paragraph.remove", map[string]interface{}{
		"documentId": "nonexistent", "index": 0,
	}))
	if resp.Error == nil || resp.Error.Code != "NOT_FOUND" {
		t.Errorf("expected NOT_FOUND, got %+v", resp.Error)
	}
}

func TestHandleTableRemove(t *testing.T) {
	s, docID := newMultiBlockTestDoc(t)

	resp := s.dispatch(makeRequest(2, "table.remove", map[string]interface{}{
		"documentId": docID, "index": 0, // "Cell A"
	}))
	if resp.Error != nil {
		t.Fatalf("table.remove failed: %+v", resp.Error)
	}
	result := resp.Result.(map[string]interface{})
	if result["ok"] != true || result["index"] != 0 {
		t.Errorf("unexpected result: %+v", result)
	}

	listResp := s.dispatch(makeRequest(3, "table.list", map[string]interface{}{
		"documentId": docID, "includeText": true,
	}))
	tables := listResp.Result.(map[string]interface{})["tables"].([]map[string]interface{})
	if len(tables) != 1 {
		t.Fatalf("table count = %d, want 1", len(tables))
	}
	cells := tables[0]["cells"].([][]string)
	if cells[0][0] != "Cell B" {
		t.Errorf("remaining table cell = %q, want %q", cells[0][0], "Cell B")
	}

	// The paragraphs, which sit between and around the removed table in
	// Blocks(), must be untouched.
	if got, want := paragraphTexts(t, s, docID), []string{"First", "Second", "Third"}; !reflect.DeepEqual(got, want) {
		t.Errorf("paragraphs = %v, want %v", got, want)
	}
}

func TestHandleTableRemove_IndexOutOfRange(t *testing.T) {
	s, docID := newMultiBlockTestDoc(t)

	resp := s.dispatch(makeRequest(2, "table.remove", map[string]interface{}{
		"documentId": docID, "index": 99,
	}))
	if resp.Error == nil || resp.Error.Code != "VALIDATION_ERROR" {
		t.Errorf("expected VALIDATION_ERROR, got %+v", resp.Error)
	}
	listResp := s.dispatch(makeRequest(3, "table.list", map[string]interface{}{
		"documentId": docID,
	}))
	if got := listResp.Result.(map[string]interface{})["count"]; got != 2 {
		t.Errorf("document was mutated despite rejected request: table count = %v, want 2", got)
	}
}

func TestHandleTableRemove_MissingIndexIsRejected(t *testing.T) {
	s, docID := newMultiBlockTestDoc(t)

	resp := s.dispatch(makeRequest(2, "table.remove", map[string]interface{}{
		"documentId": docID,
	}))
	if resp.Error == nil || resp.Error.Code != "VALIDATION_ERROR" {
		t.Errorf("expected VALIDATION_ERROR, got %+v", resp.Error)
	}
}

func TestHandleTableRemove_NotFound(t *testing.T) {
	s := newServer()
	resp := s.dispatch(makeRequest(1, "table.remove", map[string]interface{}{
		"documentId": "nonexistent", "index": 0,
	}))
	if resp.Error == nil || resp.Error.Code != "NOT_FOUND" {
		t.Errorf("expected NOT_FOUND, got %+v", resp.Error)
	}
}

// TestIntegration_RemoveBlockRoundTrip exercises paragraph.remove and
// table.remove against a document opened from a file: it removes one
// paragraph and one table, saves, reopens, and checks that the removed
// content is gone while the rest of the document — including a table that
// was never touched — survived the round trip.
func TestIntegration_RemoveBlockRoundTrip(t *testing.T) {
	dir := t.TempDir()
	docPath := dir + "/remove-block.docx"
	editedPath := dir + "/remove-block-edited.docx"

	s, docID := newMultiBlockTestDoc(t)
	saveResp := s.dispatch(makeRequest(2, "document.save", map[string]interface{}{
		"documentId": docID, "output": "file", "filePath": docPath,
	}))
	if saveResp.Error != nil {
		t.Fatalf("save failed: %+v", saveResp.Error)
	}

	openResp := s.dispatch(makeRequest(3, "document.open", map[string]interface{}{
		"filePath": docPath,
	}))
	if openResp.Error != nil {
		t.Fatalf("open failed: %+v", openResp.Error)
	}
	openedID := openResp.Result.(map[string]interface{})["documentId"].(string)

	removeParaResp := s.dispatch(makeRequest(4, "paragraph.remove", map[string]interface{}{
		"documentId": openedID, "index": 1, // "Second"
	}))
	if removeParaResp.Error != nil {
		t.Fatalf("paragraph.remove failed: %+v", removeParaResp.Error)
	}
	removeTableResp := s.dispatch(makeRequest(5, "table.remove", map[string]interface{}{
		"documentId": openedID, "index": 0, // "Cell A"
	}))
	if removeTableResp.Error != nil {
		t.Fatalf("table.remove failed: %+v", removeTableResp.Error)
	}

	saveResp = s.dispatch(makeRequest(6, "document.save", map[string]interface{}{
		"documentId": openedID, "output": "file", "filePath": editedPath,
	}))
	if saveResp.Error != nil {
		t.Fatalf("save edited failed: %+v", saveResp.Error)
	}

	reopenResp := s.dispatch(makeRequest(7, "document.open", map[string]interface{}{
		"filePath": editedPath,
	}))
	if reopenResp.Error != nil {
		t.Fatalf("reopen failed: %+v", reopenResp.Error)
	}
	reopenedID := reopenResp.Result.(map[string]interface{})["documentId"].(string)

	if got, want := paragraphTexts(t, s, reopenedID), []string{"First", "Third"}; !reflect.DeepEqual(got, want) {
		t.Errorf("reopened paragraphs = %v, want %v", got, want)
	}

	listResp := s.dispatch(makeRequest(8, "table.list", map[string]interface{}{
		"documentId": reopenedID, "includeText": true,
	}))
	tables := listResp.Result.(map[string]interface{})["tables"].([]map[string]interface{})
	if len(tables) != 1 {
		t.Fatalf("reopened table count = %d, want 1", len(tables))
	}
	cells := tables[0]["cells"].([][]string)
	if cells[0][0] != "Cell B" {
		t.Errorf("reopened remaining table cell = %q, want %q", cells[0][0], "Cell B")
	}
}

// ─── section.add tests ──────────────────────────────────────────────────────

func TestHandleSectionAdd(t *testing.T) {
	s := newServer()

	createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
		"output": "buffer",
	}))
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	resp := s.dispatch(makeRequest(2, "section.add", map[string]interface{}{
		"documentId":  docID,
		"breakType":   "nextPage",
		"pageSize":    "A4",
		"orientation": "landscape",
		"columns":     2,
	}))
	if resp.Error != nil {
		t.Fatalf("section.add failed: %+v", resp.Error)
	}
	result := resp.Result.(map[string]interface{})
	if result["ok"] != true {
		t.Error("expected ok=true")
	}
	if _, ok := result["index"]; !ok {
		t.Error("expected index in result")
	}
}

func TestLineNumbering_CreateAddAndPatch(t *testing.T) {
	s := newServer()
	numbering := func(countBy int, restart string) map[string]interface{} {
		return map[string]interface{}{"countBy": countBy, "start": 1, "restart": restart}
	}
	created := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
		"options": map[string]interface{}{"lineNumbering": numbering(5, "newPage")},
	}))
	if created.Error != nil {
		t.Fatalf("document.create: %+v", created.Error)
	}
	docID := created.Result.(map[string]interface{})["documentId"].(string)

	if resp := s.dispatch(makeRequest(2, "section.add", map[string]interface{}{
		"documentId": docID, "lineNumbering": numbering(2, "newSection"),
	})); resp.Error != nil {
		t.Fatalf("section.add: %+v", resp.Error)
	}
	if resp := s.dispatch(makeRequest(3, "document.applyPatch", map[string]interface{}{
		"documentId": docID,
		"operations": []interface{}{map[string]interface{}{"op": "appendSection", "lineNumbering": numbering(3, "continuous")}},
	})); resp.Error != nil {
		t.Fatalf("applyPatch: %+v", resp.Error)
	}

	for _, bad := range []map[string]interface{}{
		{},
		{"countBy": 101},
		{"countBy": 1, "start": 0},
		{"countBy": 1, "restart": "never"},
	} {
		if resp := s.dispatch(makeRequest(4, "section.add", map[string]interface{}{
			"documentId": docID, "lineNumbering": bad,
		})); resp.Error == nil {
			t.Errorf("section.add accepted lineNumbering %v", bad)
		}
		if resp := s.dispatch(makeRequest(5, "document.create", map[string]interface{}{
			"options": map[string]interface{}{"lineNumbering": bad},
		})); resp.Error == nil {
			t.Errorf("document.create accepted lineNumbering %v", bad)
		}
	}

	rest := string(documentSavedXML(t, s, docID))
	if got := strings.Count(rest, "<w:lnNumType"); got != 3 {
		t.Errorf("saved document has %d w:lnNumType, want 3:\n%s", got, rest)
	}
	for _, want := range []string{
		`w:countBy="5" w:restart="newPage"`, `w:countBy="2" w:restart="newSection"`, `w:countBy="3" w:restart="continuous"`,
	} {
		at := strings.Index(rest, want)
		if at < 0 {
			t.Fatalf("saved document has no %s in the expected order", want)
		}
		rest = rest[at:]
	}
}

// TestHandleSectionAdd_RollsBackOnHeaderContentError pins that a rejected
// section.add leaves the document's Sections() exactly as it was before the
// call. applySection's AddSectionWithBreak attaches the new section to the
// shared, store-persisted document immediately, before header/footer content
// is validated -- an unknown content item type later in the same request
// must not leave that half-configured section behind for every subsequent
// operation on this documentId to see.
func TestHandleSectionAdd_RollsBackOnHeaderContentError(t *testing.T) {
	s := newServer()

	createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
		"output": "buffer",
	}))
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	docBefore, ok := s.getDoc(docID)
	if !ok {
		t.Fatal("document not found after create")
	}
	before := len(docBefore.Sections())

	resp := s.dispatch(makeRequest(2, "section.add", map[string]interface{}{
		"documentId": docID,
		"breakType":  "nextPage",
		"headers": map[string]interface{}{
			"default": []interface{}{
				map[string]interface{}{
					"type": "paragraph",
					"runs": []interface{}{map[string]interface{}{"text": "ok"}},
				},
				map[string]interface{}{
					"type": "not-a-real-type",
				},
			},
		},
	}))
	if resp.Error == nil {
		t.Fatal("expected error for unknown header content type")
	}

	docAfter, ok := s.getDoc(docID)
	if !ok {
		t.Fatal("document not found after rejected section.add")
	}
	if got := len(docAfter.Sections()); got != before {
		t.Errorf("Sections() = %d after a rejected section.add, want %d (unchanged) -- the half-added section must be rolled back", got, before)
	}
}

func TestHandleSectionAdd_NotFound(t *testing.T) {
	s := newServer()
	resp := s.dispatch(makeRequest(1, "section.add", map[string]interface{}{
		"documentId": "nonexistent",
		"breakType":  "nextPage",
	}))
	if resp.Error == nil {
		t.Fatal("expected error for nonexistent document")
	}
}

// ─── Integration: open → add content → save ─────────────────────────────────

func TestIntegration_OpenAddContentSave(t *testing.T) {
	s := newServer()

	// Create initial document to file
	tmpDir := t.TempDir()
	filePath := tmpDir + "/test_add_content.docx"

	createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
		"content": []interface{}{
			map[string]interface{}{
				"type": "paragraph",
				"runs": []interface{}{map[string]interface{}{"text": "Original"}},
			},
		},
		"output":   "file",
		"filePath": filePath,
	}))
	if createResp.Error != nil {
		t.Fatalf("create failed: %+v", createResp.Error)
	}

	// Re-open the file
	openResp := s.dispatch(makeRequest(2, "document.open", map[string]interface{}{
		"filePath": filePath,
	}))
	if openResp.Error != nil {
		t.Fatalf("open failed: %+v", openResp.Error)
	}
	docID := openResp.Result.(map[string]interface{})["documentId"].(string)

	// Add content to the opened document
	addResp := s.dispatch(makeRequest(3, "document.addContent", map[string]interface{}{
		"documentId": docID,
		"content": []interface{}{
			map[string]interface{}{
				"type": "paragraph",
				"runs": []interface{}{map[string]interface{}{"text": "Appended via RPC"}},
			},
		},
	}))
	if addResp.Error != nil {
		t.Fatalf("addContent failed: %+v", addResp.Error)
	}

	// Add a paragraph directly
	paraResp := s.dispatch(makeRequest(4, "paragraph.add", map[string]interface{}{
		"documentId": docID,
		"runs":       []interface{}{map[string]interface{}{"text": "Direct paragraph"}},
	}))
	if paraResp.Error != nil {
		t.Fatalf("paragraph.add failed: %+v", paraResp.Error)
	}

	// Add a table
	tableResp := s.dispatch(makeRequest(5, "table.add", map[string]interface{}{
		"documentId": docID,
		"rows": []interface{}{
			map[string]interface{}{
				"cells": []interface{}{
					map[string]interface{}{
						"paragraphs": []interface{}{
							map[string]interface{}{
								"runs": []interface{}{map[string]interface{}{"text": "Cell"}},
							},
						},
					},
				},
			},
		},
	}))
	if tableResp.Error != nil {
		t.Fatalf("table.add failed: %+v", tableResp.Error)
	}

	// List paragraphs
	listResp := s.dispatch(makeRequest(6, "paragraph.list", map[string]interface{}{
		"documentId": docID,
	}))
	if listResp.Error != nil {
		t.Fatalf("paragraph.list failed: %+v", listResp.Error)
	}

	// List tables
	tListResp := s.dispatch(makeRequest(7, "table.list", map[string]interface{}{
		"documentId": docID,
	}))
	if tListResp.Error != nil {
		t.Fatalf("table.list failed: %+v", tListResp.Error)
	}

	// Save to a new file
	outPath := tmpDir + "/test_modified.docx"
	saveResp := s.dispatch(makeRequest(8, "document.save", map[string]interface{}{
		"documentId": docID,
		"output":     "file",
		"filePath":   outPath,
	}))
	if saveResp.Error != nil {
		t.Fatalf("save failed: %+v", saveResp.Error)
	}

	// Verify file exists and is non-empty
	info, err := os.Stat(outPath)
	if err != nil {
		t.Fatalf("output file not found: %v", err)
	}
	if info.Size() < 100 {
		t.Errorf("output file too small: %d bytes", info.Size())
	}

	// Close
	closeResp := s.dispatch(makeRequest(9, "document.close", map[string]interface{}{
		"documentId": docID,
	}))
	if closeResp.Error != nil {
		t.Fatalf("close failed: %+v", closeResp.Error)
	}
}

// ─── System method tests ──────────────────────────────────────────────────────

func TestHandleSystemPing(t *testing.T) {
	s := newServer()
	resp := s.dispatch(makeRequest(1, "system.ping", nil))
	if resp.Error != nil {
		t.Fatalf("unexpected error: %+v", resp.Error)
	}
	result := resp.Result.(map[string]interface{})
	if result["status"] != "ok" {
		t.Errorf("expected status=ok, got %v", result["status"])
	}
}

func TestHandleSystemVersion(t *testing.T) {
	s := newServer()
	resp := s.dispatch(makeRequest(1, "system.version", nil))
	if resp.Error != nil {
		t.Fatalf("unexpected error: %+v", resp.Error)
	}
	result := resp.Result.(map[string]interface{})
	if result["name"] != "docxgo" {
		t.Errorf("expected name=docxgo, got %v", result["name"])
	}
	if result["protocolVersion"] != ProtocolVersion {
		t.Errorf("expected protocolVersion=%s, got %v", ProtocolVersion, result["protocolVersion"])
	}
	if result["goVersion"] == nil || result["goVersion"] == "" {
		t.Error("goVersion should be non-empty")
	}
	if result["platform"] == nil || result["platform"] == "" {
		t.Error("platform should be non-empty")
	}
	if result["arch"] == nil || result["arch"] == "" {
		t.Error("arch should be non-empty")
	}
}

func TestHandleSystemCapabilities(t *testing.T) {
	s := newServer()
	resp := s.dispatch(makeRequest(1, "system.capabilities", nil))
	if resp.Error != nil {
		t.Fatalf("unexpected error: %+v", resp.Error)
	}
	result := resp.Result.(map[string]bool)
	if !result["rpc"] {
		t.Error("expected rpc capability to be true")
	}
	if !result["template"] {
		t.Error("expected template capability to be true")
	}
	if !result["mailMerge"] {
		t.Error("expected mailMerge capability to be true")
	}
	if !result["batch"] {
		t.Error("expected batch capability to be true")
	}
	if !result["replaceText"] {
		t.Error("expected replaceText capability to be true")
	}
	if !result["cellEdit"] {
		t.Error("expected cellEdit capability to be true")
	}
	if !result["removeBlock"] {
		t.Error("expected removeBlock capability to be true")
	}
	if !result["openLimits"] {
		t.Error("expected openLimits capability to be true")
	}
	if !result["lists"] {
		t.Error("expected lists capability to be true")
	}
	if !result["listRead"] {
		t.Error("expected listRead capability to be true")
	}
	if !result["vertAlign"] {
		t.Error("expected vertAlign capability to be true")
	}
	if !result["lineNumbering"] {
		t.Error("expected lineNumbering capability to be true")
	}
}

// ─── System batch tests ──────────────────────────────────────────────────────

func TestHandleSystemBatch_Basic(t *testing.T) {
	s := newServer()

	resp := s.dispatch(makeRequest(1, "system.batch", map[string]interface{}{
		"requests": []map[string]interface{}{
			{"method": "system.ping"},
			{"method": "system.version"},
		},
	}))
	if resp.Error != nil {
		t.Fatalf("unexpected error: %+v", resp.Error)
	}
	result := resp.Result.(map[string]interface{})
	responses := result["responses"].([]interface{})
	if len(responses) != 2 {
		t.Fatalf("expected 2 responses, got %d", len(responses))
	}

	// First should be system.ping result
	first := responses[0].(map[string]interface{})
	if first["result"] == nil {
		t.Error("first response should have result")
	}

	// Second should be system.version result
	second := responses[1].(map[string]interface{})
	if second["result"] == nil {
		t.Error("second response should have result")
	}
}

func TestHandleSystemBatch_WithError(t *testing.T) {
	s := newServer()

	resp := s.dispatch(makeRequest(1, "system.batch", map[string]interface{}{
		"requests": []map[string]interface{}{
			{"method": "system.ping"},
			{"method": "document.inspect", "params": map[string]interface{}{"documentId": "nonexistent"}},
		},
	}))
	if resp.Error != nil {
		t.Fatalf("batch itself should not error: %+v", resp.Error)
	}
	result := resp.Result.(map[string]interface{})
	responses := result["responses"].([]interface{})
	second := responses[1].(map[string]interface{})
	if second["error"] == nil {
		t.Error("second response should have an error (doc not found)")
	}
}

func TestHandleSystemBatch_RejectsNested(t *testing.T) {
	s := newServer()

	resp := s.dispatch(makeRequest(1, "system.batch", map[string]interface{}{
		"requests": []map[string]interface{}{
			{"method": "system.batch", "params": map[string]interface{}{
				"requests": []map[string]interface{}{{"method": "system.ping"}},
			}},
		},
	}))
	if resp.Error != nil {
		t.Fatalf("batch itself should not error: %+v", resp.Error)
	}
	result := resp.Result.(map[string]interface{})
	responses := result["responses"].([]interface{})
	first := responses[0].(map[string]interface{})
	if first["error"] == nil {
		t.Error("nested batch should be rejected with error")
	}
}

func TestHandleSystemBatch_EmptyRequests(t *testing.T) {
	s := newServer()

	resp := s.dispatch(makeRequest(1, "system.batch", map[string]interface{}{
		"requests": []map[string]interface{}{},
	}))
	if resp.Error == nil {
		t.Fatal("expected error for empty requests")
	}
	if resp.Error.Code != "VALIDATION_ERROR" {
		t.Errorf("expected VALIDATION_ERROR, got %s", resp.Error.Code)
	}
}

func TestHandleSystemBatch_Workflow(t *testing.T) {
	s := newServer()

	// Batch: create → add content → save to buffer in one batch
	resp := s.dispatch(makeRequest(1, "system.batch", map[string]interface{}{
		"requests": []map[string]interface{}{
			{
				"method": "document.create",
				"params": map[string]interface{}{
					"content": []map[string]interface{}{
						{
							"type": "paragraph",
							"runs": []map[string]interface{}{
								{"text": "Batch created document"},
							},
						},
					},
					"output": "buffer",
				},
			},
		},
	}))
	if resp.Error != nil {
		t.Fatalf("batch failed: %+v", resp.Error)
	}
	result := resp.Result.(map[string]interface{})
	responses := result["responses"].([]interface{})
	first := responses[0].(map[string]interface{})
	if first["error"] != nil {
		t.Fatalf("create in batch failed: %+v", first["error"])
	}
	createResult := first["result"].(map[string]interface{})
	if createResult["data"] == nil || createResult["data"] == "" {
		t.Error("expected base64 data from batch create")
	}
}

// ─── Template tests ──────────────────────────────────────────────────────────

func TestHandleTemplateInspect(t *testing.T) {
	s := newServer()

	// Create a document with placeholders
	createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
		"content": []map[string]interface{}{
			{
				"type": "paragraph",
				"runs": []map[string]interface{}{
					{"text": "Hello {{name}}, your order {{orderId}} is ready."},
				},
			},
			{
				"type": "paragraph",
				"runs": []map[string]interface{}{
					{"text": "Total: {{total}}"},
				},
			},
		},
		"output": "buffer",
	}))
	if createResp.Error != nil {
		t.Fatalf("create failed: %+v", createResp.Error)
	}
	createResult := createResp.Result.(map[string]interface{})
	docID := createResult["documentId"].(string)

	// Inspect template
	inspResp := s.dispatch(makeRequest(2, "template.inspect", map[string]interface{}{
		"documentId": docID,
	}))
	if inspResp.Error != nil {
		t.Fatalf("template.inspect failed: %+v", inspResp.Error)
	}
	result := inspResp.Result.(map[string]interface{})

	// The result types depend on how Go serializes — use JSON round-trip for reliable access
	resultJSON, _ := json.Marshal(result)
	var parsed struct {
		Placeholders []string                 `json:"placeholders"`
		Count        int                      `json:"count"`
		Occurrences  int                      `json:"occurrences"`
		Details      []map[string]interface{} `json:"details"`
	}
	json.Unmarshal(resultJSON, &parsed)

	if parsed.Count != 3 {
		t.Errorf("expected 3 unique placeholders, got %d", parsed.Count)
	}
	if parsed.Occurrences != 3 {
		t.Errorf("expected 3 occurrences, got %d", parsed.Occurrences)
	}

	names := make(map[string]bool)
	for _, p := range parsed.Placeholders {
		names[p] = true
	}
	for _, expected := range []string{"name", "orderId", "total"} {
		if !names[expected] {
			t.Errorf("expected placeholder %q not found", expected)
		}
	}

	// Placeholders in top-level paragraphs must not carry table/row/cell keys.
	for _, d := range parsed.Details {
		if d["location"] != "paragraph" {
			continue
		}
		for _, k := range []string{"table", "row", "cell"} {
			if _, ok := d[k]; ok {
				t.Errorf("paragraph placeholder %v should not have %q key, got %v", d["name"], k, d[k])
			}
		}
	}
}

// TestHandleTemplateInspect_HeaderTableCell pins that a placeholder inside a
// header table cell reports its table/row/cell coordinates in template.inspect,
// not just "location": "header". The domain walk (walkHeaderFooterTables)
// deliberately keeps Type == LocationHeader for a header table cell match --
// see its doc comment -- so the RPC handler must gate on
// Location.InTableCell, not Location.Type == LocationTableCell, or these
// coordinates silently disappear for every header/footer table placeholder.
func TestHandleTemplateInspect_HeaderTableCell(t *testing.T) {
	s := newServer()

	createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
		"content": []map[string]interface{}{
			{
				"type":      "section",
				"breakType": "nextPage",
				"headers": map[string]interface{}{
					"default": []interface{}{
						map[string]interface{}{
							"type": "table",
							"rows": []interface{}{
								map[string]interface{}{"cells": []interface{}{
									map[string]interface{}{"paragraphs": []interface{}{
										map[string]interface{}{"runs": []interface{}{
											map[string]interface{}{"text": "{{companyName}}"},
										}},
									}},
								}},
							},
						},
					},
				},
			},
		},
		"output": "buffer",
	}))
	if createResp.Error != nil {
		t.Fatalf("create failed: %+v", createResp.Error)
	}
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	inspResp := s.dispatch(makeRequest(2, "template.inspect", map[string]interface{}{
		"documentId": docID,
	}))
	if inspResp.Error != nil {
		t.Fatalf("template.inspect failed: %+v", inspResp.Error)
	}
	result := inspResp.Result.(map[string]interface{})

	resultJSON, _ := json.Marshal(result)
	var parsed struct {
		Details []map[string]interface{} `json:"details"`
	}
	json.Unmarshal(resultJSON, &parsed)

	if len(parsed.Details) != 1 {
		t.Fatalf("expected 1 placeholder occurrence, got %d: %+v", len(parsed.Details), parsed.Details)
	}
	d := parsed.Details[0]
	if d["name"] != "companyName" {
		t.Fatalf("expected placeholder %q, got %v", "companyName", d["name"])
	}
	if d["location"] != "header" {
		t.Errorf("expected location %q, got %v", "header", d["location"])
	}
	for _, k := range []string{"table", "row", "cell"} {
		if _, ok := d[k]; !ok {
			t.Errorf("header table-cell placeholder missing %q key: %+v", k, d)
		}
	}
}

func TestHandleTemplateInspect_NotFound(t *testing.T) {
	s := newServer()
	resp := s.dispatch(makeRequest(1, "template.inspect", map[string]interface{}{
		"documentId": "nonexistent",
	}))
	if resp.Error == nil {
		t.Fatal("expected error for nonexistent document")
	}
	if resp.Error.Code != "NOT_FOUND" {
		t.Errorf("expected NOT_FOUND, got %s", resp.Error.Code)
	}
}

func TestHandleTemplateRender(t *testing.T) {
	s := newServer()

	// Create a document with a placeholder
	createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
		"content": []map[string]interface{}{
			{
				"type": "paragraph",
				"runs": []map[string]interface{}{
					{"text": "Hello {{name}}!"},
				},
			},
		},
		"output": "buffer",
	}))
	if createResp.Error != nil {
		t.Fatalf("create failed: %+v", createResp.Error)
	}
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	// Render template
	renderResp := s.dispatch(makeRequest(2, "template.render", map[string]interface{}{
		"documentId": docID,
		"data": map[string]interface{}{
			"name": "World",
		},
	}))
	if renderResp.Error != nil {
		t.Fatalf("template.render failed: %+v", renderResp.Error)
	}
	result := renderResp.Result.(map[string]interface{})
	if result["ok"] != true {
		t.Error("expected ok=true")
	}

	// Verify the document was modified by inspecting it
	inspResp := s.dispatch(makeRequest(3, "document.inspect", map[string]interface{}{
		"documentId": docID,
	}))
	if inspResp.Error != nil {
		t.Fatalf("inspect failed: %+v", inspResp.Error)
	}
	inspResult := inspResp.Result.(map[string]interface{})
	texts := inspResult["text"].([]string)
	found := false
	for _, txt := range texts {
		if strings.Contains(txt, "Hello World!") {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected merged text 'Hello World!' in document, got texts: %v", texts)
	}
}

func TestHandleTemplateRender_NotFound(t *testing.T) {
	s := newServer()
	resp := s.dispatch(makeRequest(1, "template.render", map[string]interface{}{
		"documentId": "nonexistent",
		"data":       map[string]interface{}{"key": "val"},
	}))
	if resp.Error == nil {
		t.Fatal("expected error for nonexistent document")
	}
	if resp.Error.Code != "NOT_FOUND" {
		t.Errorf("expected NOT_FOUND, got %s", resp.Error.Code)
	}
}

func TestHandleTemplateRender_EmptyData(t *testing.T) {
	s := newServer()

	createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
		"content": []map[string]interface{}{
			{"type": "paragraph", "runs": []map[string]interface{}{{"text": "No placeholders here"}}},
		},
		"output": "buffer",
	}))
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	resp := s.dispatch(makeRequest(2, "template.render", map[string]interface{}{
		"documentId": docID,
		"data":       map[string]interface{}{},
	}))
	if resp.Error == nil {
		t.Fatal("expected error for empty data")
	}
	if resp.Error.Code != "VALIDATION_ERROR" {
		t.Errorf("expected VALIDATION_ERROR, got %s", resp.Error.Code)
	}
}

func TestHandleTemplateRender_StrictMode(t *testing.T) {
	s := newServer()

	// Create doc with placeholder that won't be satisfied
	createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
		"content": []map[string]interface{}{
			{"type": "paragraph", "runs": []map[string]interface{}{{"text": "{{missing}}"}}},
		},
		"output": "buffer",
	}))
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	resp := s.dispatch(makeRequest(2, "template.render", map[string]interface{}{
		"documentId": docID,
		"data":       map[string]interface{}{"other": "val"},
		"strictMode": true,
	}))
	if resp.Error == nil {
		t.Fatal("expected error in strict mode with missing key")
	}
	if resp.Error.Code != "TEMPLATE_ERROR" {
		t.Errorf("expected TEMPLATE_ERROR, got %s", resp.Error.Code)
	}
}

func TestHandleTemplateRender_WithWarnings(t *testing.T) {
	s := newServer()

	// Create doc with one placeholder, provide extra data key → should produce a warning
	createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
		"content": []map[string]interface{}{
			{"type": "paragraph", "runs": []map[string]interface{}{{"text": "Hello {{name}}!"}}},
		},
		"output": "buffer",
	}))
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	resp := s.dispatch(makeRequest(2, "template.render", map[string]interface{}{
		"documentId": docID,
		"data":       map[string]interface{}{"name": "Alice", "unused": "val"},
	}))
	if resp.Error != nil {
		t.Fatalf("unexpected error: %+v", resp.Error)
	}
	result := resp.Result.(map[string]interface{})
	if result["ok"] != true {
		t.Error("expected ok=true")
	}
	// Should have a warning about the unused key
	if result["warnings"] != nil {
		warnings := result["warnings"].([]map[string]interface{})
		if len(warnings) == 0 {
			t.Error("expected at least one warning about unused key")
		}
	}
}

// ─── ApplyPatch tests ────────────────────────────────────────────────────────

func TestHandleApplyPatch_Basic(t *testing.T) {
	s := newServer()

	// Create empty doc
	createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
		"output": "buffer",
	}))
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	// Apply patch with multiple operations
	patchResp := s.dispatch(makeRequest(2, "document.applyPatch", map[string]interface{}{
		"documentId": docID,
		"operations": []map[string]interface{}{
			{
				"op":   "appendParagraph",
				"runs": []map[string]interface{}{{"text": "First paragraph", "bold": true}},
			},
			{
				"op":    "appendParagraph",
				"runs":  []map[string]interface{}{{"text": "Second paragraph"}},
				"style": "Heading1",
			},
			{
				"op": "appendPageBreak",
			},
			{
				"op": "appendTable",
				"rows": []map[string]interface{}{
					{
						"cells": []map[string]interface{}{
							{"paragraphs": []map[string]interface{}{{"runs": []map[string]interface{}{{"text": "A1"}}}}},
							{"paragraphs": []map[string]interface{}{{"runs": []map[string]interface{}{{"text": "B1"}}}}},
						},
					},
				},
			},
		},
	}))
	if patchResp.Error != nil {
		t.Fatalf("applyPatch failed: %+v", patchResp.Error)
	}
	result := patchResp.Result.(map[string]interface{})
	if result["ok"] != true {
		t.Error("expected ok=true")
	}
	applied := result["applied"]
	if applied != 4 {
		t.Errorf("expected 4 applied operations, got %v", applied)
	}

	// Verify by inspecting
	inspResp := s.dispatch(makeRequest(3, "document.inspect", map[string]interface{}{
		"documentId": docID,
	}))
	inspResult := inspResp.Result.(map[string]interface{})
	pCount := inspResult["paragraphCount"].(int)
	tCount := inspResult["tableCount"].(int)
	// At least 2 paragraphs + the generated ones from the page break and table
	if pCount < 2 {
		t.Errorf("expected at least 2 paragraphs, got %d", pCount)
	}
	if tCount < 1 {
		t.Errorf("expected at least 1 table, got %d", tCount)
	}
}

func TestHandleApplyPatch_NotFound(t *testing.T) {
	s := newServer()
	resp := s.dispatch(makeRequest(1, "document.applyPatch", map[string]interface{}{
		"documentId": "nonexistent",
		"operations": []map[string]interface{}{
			{"op": "appendParagraph", "runs": []map[string]interface{}{{"text": "test"}}},
		},
	}))
	if resp.Error == nil {
		t.Fatal("expected error for nonexistent document")
	}
	if resp.Error.Code != "NOT_FOUND" {
		t.Errorf("expected NOT_FOUND, got %s", resp.Error.Code)
	}
}

func TestHandleApplyPatch_EmptyOperations(t *testing.T) {
	s := newServer()
	createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{"output": "buffer"}))
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	resp := s.dispatch(makeRequest(2, "document.applyPatch", map[string]interface{}{
		"documentId": docID,
		"operations": []map[string]interface{}{},
	}))
	if resp.Error == nil {
		t.Fatal("expected error for empty operations")
	}
	if resp.Error.Code != "VALIDATION_ERROR" {
		t.Errorf("expected VALIDATION_ERROR, got %s", resp.Error.Code)
	}
}

func TestHandleApplyPatch_UnknownOp(t *testing.T) {
	s := newServer()
	createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{"output": "buffer"}))
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	resp := s.dispatch(makeRequest(2, "document.applyPatch", map[string]interface{}{
		"documentId": docID,
		"operations": []map[string]interface{}{
			{"op": "unknownOp"},
		},
	}))
	if resp.Error == nil {
		t.Fatal("expected error for unknown op")
	}
	if resp.Error.Code != "VALIDATION_ERROR" {
		t.Errorf("expected VALIDATION_ERROR, got %s", resp.Error.Code)
	}
	// Check that error has data with index
	if resp.Error.Data == nil {
		t.Error("expected error data with index")
	}
}

func TestHandleApplyPatch_FailedAppendLeavesNothing(t *testing.T) {
	badRuns := []map[string]interface{}{{"text": "x", "vertAlign": "above"}}
	for name, op := range map[string]map[string]interface{}{
		"paragraph": {"op": "appendParagraph", "runs": badRuns},
		"table": {"op": "appendTable", "rows": []map[string]interface{}{
			{"cells": []map[string]interface{}{{"paragraphs": []map[string]interface{}{{"runs": badRuns}}}}},
		}},
	} {
		t.Run(name, func(t *testing.T) {
			s, docID := newEditTestDoc(t)
			doc, ok := s.getDoc(docID)
			if !ok {
				t.Fatal("document not found")
			}
			before := len(doc.Blocks())
			resp := s.dispatch(makeRequest(2, "document.applyPatch", map[string]interface{}{
				"documentId": docID,
				"operations": []map[string]interface{}{op},
			}))
			if resp.Error == nil {
				t.Fatal("expected an error for an unknown vertAlign")
			}
			if after := len(doc.Blocks()); after != before {
				t.Errorf("document has %d blocks after the failed operation, want %d", after, before)
			}
		})
	}
}

func TestHandleApplyPatch_SetMetadata(t *testing.T) {
	s := newServer()
	createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{"output": "buffer"}))
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	resp := s.dispatch(makeRequest(2, "document.applyPatch", map[string]interface{}{
		"documentId": docID,
		"operations": []map[string]interface{}{
			{
				"op":    "setMetadata",
				"title": "Patched Title",
			},
			{
				"op":    "setBackgroundColor",
				"color": "#FF0000",
			},
		},
	}))
	if resp.Error != nil {
		t.Fatalf("applyPatch failed: %+v", resp.Error)
	}
	result := resp.Result.(map[string]interface{})
	if result["applied"] != 2 {
		t.Errorf("expected 2 applied, got %v", result["applied"])
	}
}

func TestHandleApplyPatch_SetLanguage(t *testing.T) {
	s := newServer()
	createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{"output": "buffer"}))
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	resp := s.dispatch(makeRequest(2, "document.applyPatch", map[string]interface{}{
		"documentId": docID,
		"operations": []map[string]interface{}{
			{
				"op":  "setLanguage",
				"val": "fr-FR",
			},
		},
	}))
	if resp.Error != nil {
		t.Fatalf("applyPatch failed: %+v", resp.Error)
	}
	result := resp.Result.(map[string]interface{})
	if result["applied"] != 1 {
		t.Errorf("expected 1 applied, got %v", result["applied"])
	}

	inspResp := s.dispatch(makeRequest(3, "document.inspect", map[string]interface{}{
		"documentId": docID,
	}))
	lang := inspResp.Result.(map[string]interface{})["language"].(map[string]interface{})
	if lang["val"] != "fr-FR" {
		t.Errorf("expected val=fr-FR, got %v", lang["val"])
	}
}

func TestHandleApplyPatch_AppendSection(t *testing.T) {
	s := newServer()
	createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{"output": "buffer"}))
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	resp := s.dispatch(makeRequest(2, "document.applyPatch", map[string]interface{}{
		"documentId": docID,
		"operations": []map[string]interface{}{
			{
				"op":        "appendSection",
				"breakType": "nextPage",
			},
		},
	}))
	if resp.Error != nil {
		t.Fatalf("applyPatch with section failed: %+v", resp.Error)
	}
}

// ─── RPCError Data field tests ────────────────────────────────────────────────

func TestErrorResponseWithData(t *testing.T) {
	r := errorResponseWithData(1, "VALIDATION_ERROR", "bad op", "document.applyPatch",
		map[string]interface{}{"index": 3, "retryable": false})
	if r.Error == nil {
		t.Fatal("expected non-nil error")
	}
	if r.Error.Data == nil {
		t.Fatal("expected non-nil data")
	}
	if r.Error.Data["index"] != 3 {
		t.Errorf("expected index=3, got %v", r.Error.Data["index"])
	}
	if r.Error.Data["retryable"] != false {
		t.Errorf("expected retryable=false, got %v", r.Error.Data["retryable"])
	}

	// Verify it serializes correctly
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	if !bytes.Contains(data, []byte(`"data"`)) {
		t.Error("expected data field in JSON")
	}
}

// ─── Integration: template workflow ──────────────────────────────────────────

func TestIntegration_TemplateWorkflow(t *testing.T) {
	s := newServer()

	// 1. Create doc with template placeholders
	createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
		"options": map[string]interface{}{"title": "Invoice Template"},
		"content": []map[string]interface{}{
			{"type": "paragraph", "runs": []map[string]interface{}{{"text": "Invoice for {{customer}}"}}},
			{"type": "paragraph", "runs": []map[string]interface{}{{"text": "Amount: {{amount}}"}}},
		},
		"output": "buffer",
	}))
	if createResp.Error != nil {
		t.Fatalf("create failed: %+v", createResp.Error)
	}
	docID := createResp.Result.(map[string]interface{})["documentId"].(string)

	// 2. Inspect template
	inspResp := s.dispatch(makeRequest(2, "template.inspect", map[string]interface{}{
		"documentId": docID,
	}))
	if inspResp.Error != nil {
		t.Fatalf("inspect failed: %+v", inspResp.Error)
	}
	inspResult := inspResp.Result.(map[string]interface{})
	if inspResult["count"].(int) != 2 {
		t.Errorf("expected 2 placeholders, got %d", inspResult["count"])
	}

	// 3. Render template
	renderResp := s.dispatch(makeRequest(3, "template.render", map[string]interface{}{
		"documentId": docID,
		"data":       map[string]interface{}{"customer": "Acme Corp", "amount": "$1,234"},
	}))
	if renderResp.Error != nil {
		t.Fatalf("render failed: %+v", renderResp.Error)
	}

	// 4. Verify merged content
	docInspResp := s.dispatch(makeRequest(4, "document.inspect", map[string]interface{}{
		"documentId": docID,
	}))
	texts := docInspResp.Result.(map[string]interface{})["text"].([]string)
	foundCustomer := false
	foundAmount := false
	for _, ts := range texts {
		if strings.Contains(ts, "Acme Corp") {
			foundCustomer = true
		}
		if strings.Contains(ts, "$1,234") {
			foundAmount = true
		}
	}
	if !foundCustomer {
		t.Error("expected merged customer name in document")
	}
	if !foundAmount {
		t.Error("expected merged amount in document")
	}

	// 5. Save to file
	tmpDir := t.TempDir()
	saveResp := s.dispatch(makeRequest(5, "document.save", map[string]interface{}{
		"documentId": docID,
		"output":     "file",
		"filePath":   tmpDir + "/invoice.docx",
	}))
	if saveResp.Error != nil {
		t.Fatalf("save failed: %+v", saveResp.Error)
	}

	info, err := os.Stat(tmpDir + "/invoice.docx")
	if err != nil {
		t.Fatalf("output file not found: %v", err)
	}
	if info.Size() < 100 {
		t.Errorf("output file too small: %d bytes", info.Size())
	}

	// 6. Close
	s.dispatch(makeRequest(6, "document.close", map[string]interface{}{"documentId": docID}))
}

// ─── Integration: applyPatch + batch workflow ────────────────────────────────

func TestIntegration_ApplyPatchBatch(t *testing.T) {
	s := newServer()

	// Use batch to create, patch, and save
	batchResp := s.dispatch(makeRequest(1, "system.batch", map[string]interface{}{
		"requests": []map[string]interface{}{
			{
				"method": "document.create",
				"params": map[string]interface{}{"output": "buffer"},
			},
		},
	}))
	if batchResp.Error != nil {
		t.Fatalf("batch create failed: %+v", batchResp.Error)
	}
	responses := batchResp.Result.(map[string]interface{})["responses"].([]interface{})
	createResult := responses[0].(map[string]interface{})["result"].(map[string]interface{})
	docID := createResult["documentId"].(string)

	// Apply patch
	patchResp := s.dispatch(makeRequest(2, "document.applyPatch", map[string]interface{}{
		"documentId": docID,
		"operations": []map[string]interface{}{
			{"op": "appendParagraph", "runs": []map[string]interface{}{{"text": "Hello from patch"}}, "style": "Heading1"},
			{"op": "appendParagraph", "runs": []map[string]interface{}{{"text": "Body text"}}},
			{"op": "appendTable", "rows": []map[string]interface{}{
				{"cells": []map[string]interface{}{
					{"paragraphs": []map[string]interface{}{{"runs": []map[string]interface{}{{"text": "Col1"}}}}},
					{"paragraphs": []map[string]interface{}{{"runs": []map[string]interface{}{{"text": "Col2"}}}}},
				}},
			}},
			{"op": "setMetadata", "title": "Patched Doc"},
		},
	}))
	if patchResp.Error != nil {
		t.Fatalf("applyPatch failed: %+v", patchResp.Error)
	}
	if patchResp.Result.(map[string]interface{})["applied"] != 4 {
		t.Errorf("expected 4 applied, got %v", patchResp.Result.(map[string]interface{})["applied"])
	}

	// Save
	tmpDir := t.TempDir()
	saveResp := s.dispatch(makeRequest(3, "document.save", map[string]interface{}{
		"documentId": docID,
		"output":     "file",
		"filePath":   tmpDir + "/patched.docx",
	}))
	if saveResp.Error != nil {
		t.Fatalf("save failed: %+v", saveResp.Error)
	}

	// Close
	s.dispatch(makeRequest(4, "document.close", map[string]interface{}{"documentId": docID}))
}

func TestHandleCreate_ListContent(t *testing.T) {
	s := newServer()
	resp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
		"content": []interface{}{
			map[string]interface{}{
				"type": "list",
				"kind": "decimal",
				"items": []interface{}{
					map[string]interface{}{"text": "first"},
					map[string]interface{}{"text": "nested", "level": 1},
				},
			},
			map[string]interface{}{
				"type":  "list",
				"items": []interface{}{map[string]interface{}{"runs": []interface{}{map[string]interface{}{"text": "bullet", "bold": true}}}},
			},
		},
		"output": "buffer",
	}))
	if resp.Error != nil {
		t.Fatalf("unexpected error: %+v", resp.Error)
	}
	docID := resp.Result.(map[string]interface{})["documentId"].(string)
	doc, ok := s.getDoc(docID)
	if !ok {
		t.Fatal("document not stored")
	}

	paras := doc.Paragraphs()
	if len(paras) != 3 {
		t.Fatalf("got %d paragraphs, want 3", len(paras))
	}
	first, _ := paras[0].Numbering()
	nested, _ := paras[1].Numbering()
	bullet, ok := paras[2].Numbering()
	if !ok || nested.ID != first.ID || nested.Level != 1 || bullet.ID == first.ID {
		t.Errorf("numbering = %+v, %+v, %+v", first, nested, bullet)
	}
	if paras[2].Text() != "bullet" {
		t.Errorf("third item text = %q", paras[2].Text())
	}
}

func TestHandleParagraphList_ReportsListItems(t *testing.T) {
	s := newServer()
	resp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{
		"content": []interface{}{
			map[string]interface{}{"type": "paragraph", "text": "intro"},
			map[string]interface{}{
				"type": "list",
				"kind": "decimal",
				"items": []interface{}{
					map[string]interface{}{"text": "first"},
					map[string]interface{}{"text": "nested", "level": 1},
					map[string]interface{}{"text": "second"},
				},
			},
		},
		"output": "buffer",
	}))
	if resp.Error != nil {
		t.Fatalf("unexpected error: %+v", resp.Error)
	}
	docID := resp.Result.(map[string]interface{})["documentId"].(string)

	listResp := s.dispatch(makeRequest(2, "paragraph.list", map[string]interface{}{"documentId": docID}))
	if listResp.Error != nil {
		t.Fatalf("paragraph.list: %+v", listResp.Error)
	}
	paras := listResp.Result.(map[string]interface{})["paragraphs"].([]map[string]interface{})
	if len(paras) != 4 {
		t.Fatalf("got %d paragraphs, want 4", len(paras))
	}
	if _, ok := paras[0]["list"]; ok {
		t.Error("plain paragraph reported as a list item")
	}
	wantLabels := []string{"1.", "a.", "2."}
	for i, want := range wantLabels {
		info, ok := paras[i+1]["list"].(map[string]interface{})
		if !ok {
			t.Fatalf("paragraph %d has no list info: %+v", i+1, paras[i+1])
		}
		if info["label"] != want {
			t.Errorf("paragraph %d label = %v, want %q", i+1, info["label"], want)
		}
		if info["fromStyle"] != false {
			t.Errorf("paragraph %d fromStyle = %v", i+1, info["fromStyle"])
		}
	}
	nested := paras[2]["list"].(map[string]interface{})
	if nested["level"] != 1 || nested["format"] != "lowerLetter" {
		t.Errorf("nested item = %+v", nested)
	}
}

func TestHandleAddContent_InvalidListIsRejected(t *testing.T) {
	cases := map[string]map[string]interface{}{
		"unknown kind": {"type": "list", "kind": "roman", "items": []interface{}{map[string]interface{}{"text": "x"}}},
		"no items":     {"type": "list", "kind": "bullet"},
		"level 9":      {"type": "list", "items": []interface{}{map[string]interface{}{"text": "x", "level": 9}}},
	}
	for name, item := range cases {
		t.Run(name, func(t *testing.T) {
			s := newServer()
			createResp := s.dispatch(makeRequest(1, "document.create", map[string]interface{}{"output": "buffer"}))
			docID := createResp.Result.(map[string]interface{})["documentId"].(string)

			resp := s.dispatch(makeRequest(2, "document.addContent", map[string]interface{}{
				"documentId": docID,
				"content": []interface{}{
					map[string]interface{}{"type": "paragraph", "text": "valid"},
					item,
				},
			}))
			if resp.Error == nil || resp.Error.Code != "VALIDATION_ERROR" {
				t.Fatalf("expected VALIDATION_ERROR, got %+v", resp.Error)
			}
			doc, _ := s.getDoc(docID)
			if n := len(doc.Paragraphs()); n != 0 {
				t.Errorf("rejected batch left %d paragraphs", n)
			}
		})
	}
}
