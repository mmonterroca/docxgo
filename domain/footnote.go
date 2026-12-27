// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package domain

// Footnote is a note at the foot of the page where its mark appears. Create
// one with Paragraph.AddFootnote.
type Footnote interface {
	// AddParagraph adds a paragraph to the note, with the FootnoteText style.
	// It is a regular paragraph: runs, formatting, hyperlinks and images work
	// as they do in the body. The number at the start of the note is written
	// by the library, before the first paragraph's text.
	AddParagraph() (Paragraph, error)

	// Paragraphs returns the paragraphs of the note.
	Paragraphs() []Paragraph
}
