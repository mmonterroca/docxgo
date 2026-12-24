// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package docx

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"github.com/mmonterroca/docxgo/v2/domain"
)

var lineNumbersRe = regexp.MustCompile(`<w:lnNumType[^>]*>`)

func saveAndReopen(t *testing.T, doc domain.Document) (string, domain.Document) {
	t.Helper()
	var buf bytes.Buffer
	if _, err := doc.WriteTo(&buf); err != nil {
		t.Fatalf("WriteTo: %v", err)
	}
	reopened, err := OpenDocumentFromBytes(buf.Bytes())
	if err != nil {
		t.Fatalf("OpenDocumentFromBytes: %v", err)
	}
	return documentXML(t, doc), reopened
}

func TestLineNumbering_WriteAndRead(t *testing.T) {
	for _, tt := range []struct {
		name    string
		set     domain.LineNumbering
		wantXML string
		want    domain.LineNumbering
	}{
		{"off", domain.LineNumbering{}, "", domain.LineNumbering{}},
		{
			"every fifth line", domain.LineNumbering{CountBy: 5},
			`<w:lnNumType w:countBy="5" w:restart="newPage">`,
			domain.LineNumbering{CountBy: 5, Start: 1},
		},
		{
			// The file stores one less than the first number shown.
			"all settings",
			domain.LineNumbering{CountBy: 1, Start: 5, Distance: 360, Restart: domain.LineNumberRestartContinuous},
			`<w:lnNumType w:countBy="1" w:start="4" w:distance="360" w:restart="continuous">`,
			domain.LineNumbering{CountBy: 1, Start: 5, Distance: 360, Restart: domain.LineNumberRestartContinuous},
		},
		{
			"restart on each section",
			domain.LineNumbering{CountBy: 2, Restart: domain.LineNumberRestartNewSection},
			`<w:lnNumType w:countBy="2" w:restart="newSection">`,
			domain.LineNumbering{CountBy: 2, Start: 1, Restart: domain.LineNumberRestartNewSection},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			builder := NewDocumentBuilder()
			builder.DefaultSection().Columns(2).LineNumbering(tt.set).End().
				AddParagraph().Text("text").End()
			doc, err := builder.Build()
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			written, reopened := saveAndReopen(t, doc)
			if got := lineNumbersRe.FindString(written); got != tt.wantXML {
				t.Errorf("w:lnNumType = %q, want %q", got, tt.wantXML)
			}
			if tt.wantXML != "" {
				at := strings.Index(written, "<w:lnNumType")
				if at < strings.Index(written, "<w:pgMar") || at > strings.Index(written, "<w:cols") {
					t.Errorf("w:lnNumType is not between w:pgMar and w:cols:\n%s", written)
				}
			}
			if got := reopened.Sections()[0].LineNumbering(); got != tt.want {
				t.Errorf("reopened LineNumbering = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestSetLineNumbering_RejectsInvalid(t *testing.T) {
	section, err := NewDocument().DefaultSection()
	if err != nil {
		t.Fatalf("DefaultSection: %v", err)
	}
	valid := domain.LineNumbering{CountBy: 5, Start: 1}
	if err := section.SetLineNumbering(valid); err != nil {
		t.Fatalf("SetLineNumbering: %v", err)
	}
	for _, bad := range []domain.LineNumbering{
		{Start: 3},
		{CountBy: -1},
		{CountBy: 101},
		{CountBy: 1, Start: -1},
		{CountBy: 1, Start: 32768},
		{CountBy: 1, Distance: -1},
		{CountBy: 1, Distance: 31681},
		{CountBy: 1, Restart: 3},
	} {
		if err := section.SetLineNumbering(bad); err == nil {
			t.Errorf("SetLineNumbering(%+v) was accepted", bad)
		}
	}
	if got := section.LineNumbering(); got != valid {
		t.Errorf("a rejected value changed the section: %+v", got)
	}
	if err := section.SetLineNumbering(domain.LineNumbering{}); err != nil {
		t.Fatalf("turning numbering off: %v", err)
	}
	if got := section.LineNumbering(); got != (domain.LineNumbering{}) {
		t.Errorf("LineNumbering after turning it off = %+v", got)
	}
}
