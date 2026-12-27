// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package serializer

import (
	"github.com/mmonterroca/docxgo/v2/domain"
	"github.com/mmonterroca/docxgo/v2/internal/xml"
)

// NoteReference describes the footnote or endnote mark a run holds.
type NoteReference struct {
	Endnote bool
	ID      string // w:id of the note
	Style   string // character style of the mark, may be empty

	// CustomSymbols and CustomMark, in that order, replace the automatic
	// number when CustomMarkFollows is set.
	CustomSymbols     []NoteSymbol
	CustomMark        string
	CustomMarkFollows bool

	Bookmarks []NoteBookmark // bookmarks around the mark

	// Field, when set, makes this a repeated mark: a NOTEREF field that shows
	// the number of a note referenced elsewhere. ID is not written then.
	Field *NoteReferenceField
}

// NoteSymbol is a character of a symbol font used as a mark.
type NoteSymbol struct {
	Font string
	Char string // hexadecimal code
}

// NoteBookmark is a bookmark that covers a note mark and nothing else.
type NoteBookmark struct {
	ID   string
	Name string
}

// NoteReferenceField is the NOTEREF field of a repeated mark.
type NoteReferenceField struct {
	Code   string
	Result string
	Dirty  bool // the application has to work out the number on opening
}

type noteReferenceHolder interface {
	NoteReference() *NoteReference
}

func noteReferenceOf(run domain.Run) *NoteReference {
	if holder, ok := run.(noteReferenceHolder); ok {
		return holder.NoteReference()
	}
	return nil
}

func (s *ParagraphSerializer) serializeNoteReference(run domain.Run, ref *NoteReference) []interface{} {
	newRun := func() *xml.Run {
		props := s.runSerializer.serializeProperties(run)
		if ref.Style != "" {
			props.Style = &xml.RunStyle{Val: ref.Style}
		}
		return &xml.Run{Properties: props}
	}

	if ref.Field != nil {
		begin := &xml.Run{FieldChar: xml.NewFieldBegin()}
		if ref.Field.Dirty {
			begin.FieldChar.Dirty = boolPtr(true)
		}
		result := newRun()
		result.Text = s.runSerializer.serializeTextContent(ref.Field.Result)
		return []interface{}{
			begin,
			&xml.Run{InstrText: xml.NewInstrText(ref.Field.Code)},
			&xml.Run{FieldChar: xml.NewFieldSeparate()},
			result,
			&xml.Run{FieldChar: xml.NewFieldEnd()},
		}
	}

	mark := newRun()
	target := &xml.NoteReference{ID: ref.ID}
	if ref.CustomMarkFollows {
		target.CustomMarkFollows = "1"
		for _, symbol := range ref.CustomSymbols {
			mark.Symbols = append(mark.Symbols, &xml.Symbol{Font: symbol.Font, Char: symbol.Char})
		}
		if ref.CustomMark != "" || len(ref.CustomSymbols) == 0 {
			mark.Text = s.runSerializer.serializeTextContent(ref.CustomMark)
		}
	}
	if ref.Endnote {
		mark.EndnoteReference = target
	} else {
		mark.FootnoteReference = target
	}

	elements := make([]interface{}, 0, 2*len(ref.Bookmarks)+1)
	for _, bookmark := range ref.Bookmarks {
		elements = append(elements, &xml.BookmarkStart{ID: bookmark.ID, Name: bookmark.Name})
	}
	elements = append(elements, mark)
	for i := len(ref.Bookmarks) - 1; i >= 0; i-- {
		elements = append(elements, &xml.BookmarkEnd{ID: ref.Bookmarks[i].ID})
	}
	return elements
}

// SerializeFootnote converts one footnote. The number goes at the start of the
// first paragraph; a note without paragraphs gets an empty one to hold it.
func (s *DocumentSerializer) SerializeFootnote(id int, paragraphs []domain.Paragraph, markStyle, textStyle string) *xml.Footnote {
	note := &xml.Footnote{ID: id, Content: make([]interface{}, 0, len(paragraphs)+1)}
	number := []interface{}{
		&xml.Run{Properties: &xml.RunProperties{Style: &xml.RunStyle{Val: markStyle}}, FootnoteRef: &struct{}{}},
		&xml.Run{Text: &xml.Text{Space: "preserve", Content: " "}},
	}

	for i, para := range paragraphs {
		xmlPara := s.paraSerializer.Serialize(para)
		if i == 0 {
			xmlPara.Elements = append(number, xmlPara.Elements...)
		}
		note.Content = append(note.Content, xmlPara)
	}
	if len(paragraphs) == 0 {
		note.Content = append(note.Content, &xml.Paragraph{
			Properties: &xml.ParagraphProperties{Style: &xml.ParagraphStyleRef{Val: textStyle}},
			Elements:   number,
		})
	}
	return note
}
