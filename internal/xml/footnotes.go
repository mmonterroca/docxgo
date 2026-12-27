// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package xml

import (
	"encoding/xml"
	"fmt"

	"github.com/mmonterroca/docxgo/v2/pkg/constants"
)

// Ids of the two separator notes of a new footnotes part, as Word writes them.
const (
	FootnoteSeparatorID             = -1
	FootnoteContinuationSeparatorID = 0
)

// FootnoteProperties is the w:footnotePr of settings.xml that names them.
var FootnoteProperties = fmt.Sprintf(`<w:footnotePr><w:footnote w:id="%d"/><w:footnote w:id="%d"/></w:footnotePr>`,
	FootnoteSeparatorID, FootnoteContinuationSeparatorID)

// Footnotes represents the w:footnotes root of word/footnotes.xml.
type Footnotes struct {
	XMLName xml.Name    `xml:"w:footnotes"`
	Xmlns   string      `xml:"xmlns:w,attr"`
	XmlnsR  string      `xml:"xmlns:r,attr"`
	XmlnsWP string      `xml:"xmlns:wp,attr"`
	Notes   []*Footnote `xml:"w:footnote"`
}

// Footnote represents one w:footnote. Content holds paragraphs.
type Footnote struct {
	XMLName xml.Name      `xml:"w:footnote"`
	Type    string        `xml:"w:type,attr,omitempty"`
	ID      int           `xml:"w:id,attr"`
	Content []interface{} `xml:",any"`
}

// NoteReference represents w:footnoteReference and w:endnoteReference.
type NoteReference struct {
	CustomMarkFollows string `xml:"w:customMarkFollows,attr,omitempty"`
	ID                string `xml:"w:id,attr"`
}

// NewFootnotes creates a footnotes part with the line Word draws above the
// notes of a page and the one above a note that continues from the page
// before.
func NewFootnotes() *Footnotes {
	return &Footnotes{
		Xmlns:   constants.NamespaceMain,
		XmlnsR:  constants.NamespaceRelationships,
		XmlnsWP: constants.NamespaceWordprocessingDrawing,
		Notes: []*Footnote{
			newSeparatorNote("separator", FootnoteSeparatorID, &Run{Separator: &struct{}{}}),
			newSeparatorNote("continuationSeparator", FootnoteContinuationSeparatorID, &Run{ContinuationSeparator: &struct{}{}}),
		},
	}
}

func newSeparatorNote(noteType string, id int, run *Run) *Footnote {
	after, line, rule := 0, constants.DefaultLineSpacing, "auto"
	return &Footnote{
		Type: noteType,
		ID:   id,
		Content: []interface{}{&Paragraph{
			Properties: &ParagraphProperties{Spacing: &Spacing{After: &after, Line: &line, LineRule: &rule}},
			Elements:   []interface{}{run},
		}},
	}
}
