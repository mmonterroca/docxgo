// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package reader

import (
	"strings"

	"github.com/mmonterroca/docxgo/v2/domain"
	"github.com/mmonterroca/docxgo/v2/internal/core"
	"github.com/mmonterroca/docxgo/v2/pkg/errors"
)

const opHydrateNoteReference = "reader.hydrateNoteReference"

// The notes themselves are not read into the model: footnotes.xml and
// endnotes.xml go back as they were. Their marks are, as runs that keep the
// w:id, so that rewriting a paragraph does not leave its notes without a mark.

type noteReferenceAdder interface {
	AddNoteReference(*core.NoteReference) domain.Run
}

func isNoteReference(elem *Element) bool {
	return isWordElement(elem, "footnoteReference") || isWordElement(elem, "endnoteReference")
}

func addNoteReference(para domain.Paragraph, ref *core.NoteReference, props *Element) error {
	adder, ok := para.(noteReferenceAdder)
	if !ok {
		return nil
	}
	if style := findWordChild(props, "rStyle"); style != nil {
		ref.Style, _ = getWordAttr(style, "val")
	}
	run := adder.AddNoteReference(ref)
	if err := applyRunProperties(run, props); err != nil {
		return errors.Wrap(err, opHydrateNoteReference)
	}
	return nil
}

// splitAtNoteReferences divides a w:r that holds note references into one
// element per reference and per stretch of other content, each with the run's
// properties. It returns nil when the run has none. The symbols and text
// after a reference with a custom mark are that mark, so they stay with it.
func splitAtNoteReferences(elem *Element) []*Element {
	found := false
	for _, child := range elem.Children {
		if isNoteReference(child) {
			found = true
			break
		}
	}
	if !found {
		return nil
	}

	props := findWordChild(elem, "rPr")
	newPart := func(children ...*Element) *Element {
		part := *elem
		part.Children = nil
		if props != nil {
			part.Children = append(part.Children, props)
		}
		part.Children = append(part.Children, children...)
		return &part
	}

	var parts []*Element
	var other []*Element
	flush := func() {
		if len(other) > 0 {
			parts = append(parts, newPart(other...))
			other = nil
		}
	}
	for i := 0; i < len(elem.Children); i++ {
		child := elem.Children[i]
		switch {
		case child == nil || child == props:
		case isNoteReference(child):
			flush()
			part := newPart(child)
			if hasCustomMark(child) {
				for i+1 < len(elem.Children) && isWordElement(elem.Children[i+1], "sym") {
					i++
					part.Children = append(part.Children, elem.Children[i])
				}
				for i+1 < len(elem.Children) && isWordElement(elem.Children[i+1], "t") {
					i++
					part.Children = append(part.Children, elem.Children[i])
				}
			}
			parts = append(parts, part)
		default:
			other = append(other, child)
		}
	}
	flush()
	return parts
}

func hasCustomMark(reference *Element) bool {
	value, ok := getWordAttr(reference, "customMarkFollows")
	return ok && parseBoolAttr(value)
}

// hydrateNoteRun reads the parts of a run split by splitAtNoteReferences.
func hydrateNoteRun(para domain.Paragraph, parts []*Element, ctx *reconstructContext, state *fieldState, extraFields []domain.Field) error {
	for _, part := range parts {
		var reference *Element
		var mark strings.Builder
		var symbols []core.NoteSymbol
		for _, child := range part.Children {
			switch {
			case isNoteReference(child):
				reference = child
			case isWordElement(child, "t"):
				mark.WriteString(child.Text)
			case isWordElement(child, "sym"):
				font, _ := getWordAttr(child, "font")
				char, _ := getWordAttr(child, "char")
				symbols = append(symbols, core.NoteSymbol{Font: font, Char: char})
			}
		}
		if reference == nil {
			if err := hydrateRun(para, part, ctx, state, extraFields); err != nil {
				return err
			}
			continue
		}

		id, _ := getWordAttr(reference, "id")
		ref := &core.NoteReference{
			Endnote:           isWordElement(reference, "endnoteReference"),
			ID:                id,
			CustomMarkFollows: hasCustomMark(reference),
		}
		if ref.CustomMarkFollows {
			ref.CustomMark = mark.String()
			ref.CustomSymbols = symbols
		}
		if state != nil {
			ref.Bookmarks = state.markBookmarks
			state.markBookmarks = nil
		}
		if err := addNoteReference(para, ref, findWordChild(part, "rPr")); err != nil {
			return err
		}
	}
	return nil
}

// markBookmarks holds, for each run that is a note mark, the bookmarks around
// it and nothing else. They are what a NOTEREF field points at.
type markBookmarks map[*Element][]core.NoteBookmark

func (m markBookmarks) contains(id string) bool {
	for _, bookmarks := range m {
		for _, bookmark := range bookmarks {
			if bookmark.ID == id {
				return true
			}
		}
	}
	return false
}

func noteMarkBookmarks(para *Element) markBookmarks {
	var found markBookmarks
	for i, child := range para.Children {
		if !isWordElement(child, "r") || !isOnlyNoteReference(child) {
			continue
		}
		ends := make(map[string]bool)
		for j := i + 1; j < len(para.Children) && isWordElement(para.Children[j], "bookmarkEnd"); j++ {
			if id, ok := getWordAttr(para.Children[j], "id"); ok {
				ends[id] = true
			}
		}
		var bookmarks []core.NoteBookmark
		for j := i - 1; j >= 0 && isWordElement(para.Children[j], "bookmarkStart"); j-- {
			id, _ := getWordAttr(para.Children[j], "id")
			if !ends[id] {
				continue
			}
			name, _ := getWordAttr(para.Children[j], "name")
			bookmarks = append([]core.NoteBookmark{{ID: id, Name: name}}, bookmarks...)
		}
		if len(bookmarks) > 0 {
			if found == nil {
				found = make(markBookmarks)
			}
			found[child] = bookmarks
		}
	}
	return found
}

func isOnlyNoteReference(run *Element) bool {
	references := 0
	for _, child := range run.Children {
		switch {
		case isNoteReference(child):
			references++
		case isWordElement(child, "rPr"):
		default:
			return false
		}
	}
	return references == 1
}

// noteReferenceField is a NOTEREF field being read: another mark for a note.
type noteReferenceField struct {
	code   string
	dirty  bool
	result strings.Builder
	props  *Element
}

func isNoteReferenceInstruction(instr string) bool {
	words := strings.Fields(instr)
	return len(words) > 1 && strings.EqualFold(words[0], "NOTEREF")
}

func (f *noteReferenceField) addTo(para domain.Paragraph) error {
	return addNoteReference(para, &core.NoteReference{
		Field: &core.NoteReferenceField{Code: f.code, Result: f.result.String(), Dirty: f.dirty},
	}, f.props)
}

func (s *fieldState) inNoteReference() bool {
	return s != nil && s.noteReference != nil
}

func (s *fieldState) addNoteReferenceResult(text string, props *Element) {
	s.noteReference.result.WriteString(text)
	if s.noteReference.props == nil {
		s.noteReference.props = props
	}
}

// flushNoteReferences adds the NOTEREF fields that have ended to the paragraph.
func (s *fieldState) flushNoteReferences(para domain.Paragraph) error {
	if s == nil {
		return nil
	}
	for _, field := range s.noteReferences {
		if err := field.addTo(para); err != nil {
			return err
		}
	}
	s.noteReferences = nil
	return nil
}

// hydrateSimpleNoteReference reads a NOTEREF written as w:fldSimple.
func hydrateSimpleNoteReference(para domain.Paragraph, elem *Element, instr string) error {
	dirty, _ := getWordAttr(elem, "dirty")
	field := &noteReferenceField{code: strings.TrimSpace(instr), dirty: parseBoolAttr(dirty)}
	for _, child := range elem.Children {
		if !isWordElement(child, "r") {
			continue
		}
		if field.props == nil {
			field.props = findWordChild(child, "rPr")
		}
		for _, item := range child.Children {
			if isWordElement(item, "t") {
				field.result.WriteString(item.Text)
			}
		}
	}
	return field.addTo(para)
}
