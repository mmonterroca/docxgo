// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

// Example 17: footnotes.
//
// Builds a two-page document with footnotes in paragraphs and in a table cell,
// a second mark for one of them, and a note added out of order. Then it
// reopens the saved file and adds one more.
package main

import (
	"fmt"
	"log"

	docx "github.com/mmonterroca/docxgo/v2"
	"github.com/mmonterroca/docxgo/v2/domain"
)

const (
	outputFile   = "17_footnotes.docx"
	modifiedFile = "17_footnotes_modified.docx"
)

func main() {
	doc := docx.NewDocument()

	heading := addParagraph(doc, "Annual report")
	check(heading.SetStyle(domain.StyleIDHeading1))

	// The mark goes at the end of the paragraph as it is when AddFootnote is
	// called, so text added afterwards follows it.
	para := addParagraph(doc, "Sales grew 12% over the year")
	growth := addFootnote(para)
	addText(para, ", and the growth came from two regions.")

	// A note is made of regular paragraphs: formatting and links work.
	first := addNoteParagraph(growth, "Unaudited figures. ")
	source, err := first.AddRun()
	check(err)
	check(source.SetText("Source: "))
	check(source.SetItalic(true))
	_, err = first.AddHyperlink("https://example.com/report", "sales report")
	check(err)
	addNoteParagraph(growth, "A note can have more than one paragraph.")

	// Footnotes also work in table cells.
	table, err := doc.AddTable(2, 2)
	check(err)
	check(table.SetStyle(domain.TableStyleGrid))
	for i, text := range []string{"Region", "Growth", "North", "18%"} {
		row, err := table.Row(i / 2)
		check(err)
		cell, err := row.Cell(i % 2)
		check(err)
		cellPara, err := cell.AddParagraph()
		check(err)
		addText(cellPara, text)
		if text == "18%" {
			addNoteParagraph(addFootnote(cellPara), "Includes the stores opened in March.")
		}
	}

	check(doc.AddPageBreak())
	second := addParagraph(doc, "The forecast for next year is on the second page")
	addNoteParagraph(addFootnote(second), "The forecast assumes a stable exchange rate.")
	addText(second, ". It starts from the same unaudited figures")
	// Another mark with the number of the first note.
	check(second.AddFootnoteReference(growth))
	addText(second, ".")

	// Numbers follow the position in the document, not the order of the
	// calls: this note is created last and gets number 1.
	addNoteParagraph(addFootnote(heading), "Prepared by the finance team.")

	check(doc.SaveAs(outputFile))
	fmt.Println("Created", outputFile)

	// A document that already has footnotes keeps them, and new ones are
	// numbered together with them.
	opened, err := docx.OpenDocument(outputFile)
	check(err)
	last, err := opened.AddParagraph()
	check(err)
	addText(last, "This paragraph was added after reopening the file")
	addNoteParagraph(addFootnote(last), "And so was this note.")
	check(opened.SaveAs(modifiedFile))
	fmt.Println("Created", modifiedFile)
}

func addParagraph(doc domain.Document, text string) domain.Paragraph {
	para, err := doc.AddParagraph()
	check(err)
	addText(para, text)
	return para
}

func addText(para domain.Paragraph, text string) {
	run, err := para.AddRun()
	check(err)
	check(run.SetText(text))
}

func addFootnote(para domain.Paragraph) domain.Footnote {
	note, err := para.AddFootnote()
	check(err)
	return note
}

func addNoteParagraph(note domain.Footnote, text string) domain.Paragraph {
	para, err := note.AddParagraph()
	check(err)
	addText(para, text)
	return para
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
