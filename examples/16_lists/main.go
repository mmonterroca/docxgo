// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

// Example 16: bulleted and numbered lists.
//
// Builds a document with lists using the builder, adds one more with the
// direct API, then reopens the saved file and appends a list to it.
package main

import (
	"fmt"
	"log"
	"strings"

	docx "github.com/mmonterroca/docxgo/v2"
	"github.com/mmonterroca/docxgo/v2/domain"
)

const (
	outputFile   = "16_lists.docx"
	modifiedFile = "16_lists_modified.docx"
)

func main() {
	builder := docx.NewDocumentBuilder(docx.WithTitle("Lists Demo"))

	builder.AddParagraph().Text("Shopping list").Bold().FontSize(14).End()
	shopping := builder.NewList(docx.ListBullet)
	builder.AddParagraph().Text("Fruit").ListItem(shopping, 0).End()
	builder.AddParagraph().Text("Apples").ListItem(shopping, 1).End()
	builder.AddParagraph().Text("Oranges").ListItem(shopping, 1).End()
	builder.AddParagraph().Text("Bread").ListItem(shopping, 0).End()

	builder.AddParagraph().Text("Release steps").Bold().FontSize(14).End()
	steps := builder.NewList(docx.ListDecimal)
	builder.AddParagraph().Text("Bump the version").ListItem(steps, 0).End()
	builder.AddParagraph().Text("Update the changelog").ListItem(steps, 0).End()
	builder.AddParagraph().Text("Rename Unreleased").ListItem(steps, 1).End()
	builder.AddParagraph().Text("Add the date").ListItem(steps, 1).End()
	builder.AddParagraph().Text("Tag the merge commit").ListItem(steps, 0).End()

	doc, err := builder.Build()
	if err != nil {
		log.Fatalf("build: %v", err)
	}

	// The same thing without the builder. A new list starts again at 1.
	heading, _ := doc.AddParagraph()
	run, _ := heading.AddRun()
	run.SetText("Second numbered list")
	run.SetBold(true)

	checks, err := doc.NewList(domain.ListDecimal)
	if err != nil {
		log.Fatalf("new list: %v", err)
	}
	for _, text := range []string{"Starts at 1 again", "Then 2"} {
		addItem(doc, checks, text)
	}

	if err := doc.SaveAs(outputFile); err != nil {
		log.Fatalf("save: %v", err)
	}
	fmt.Printf("✅ Created %s\n", outputFile)

	// Lists can also be added to a document opened from a file. The new
	// definition is appended to its numbering part.
	opened, err := docx.OpenDocument(outputFile)
	if err != nil {
		log.Fatalf("open: %v", err)
	}
	more, err := opened.NewList(domain.ListBullet)
	if err != nil {
		log.Fatalf("new list on opened document: %v", err)
	}
	addItem(opened, more, "Added after reopening the file")
	if err := opened.SaveAs(modifiedFile); err != nil {
		log.Fatalf("save modified: %v", err)
	}
	fmt.Printf("✅ Created %s\n", modifiedFile)

	// ListItems reads the lists back with the label Word shows for each
	// item. It works the same on documents written by Word.
	fmt.Println("\nList items in", modifiedFile)
	for _, item := range opened.ListItems() {
		indent := strings.Repeat("  ", item.Numbering.Level)
		fmt.Printf("  %s%s %s\n", indent, item.Label, item.Paragraph.Text())
	}
}

func addItem(doc domain.Document, list domain.NumberingReference, text string) {
	para, err := doc.AddParagraph()
	if err != nil {
		log.Fatalf("add paragraph: %v", err)
	}
	if err := para.SetNumbering(list); err != nil {
		log.Fatalf("set numbering: %v", err)
	}
	run, err := para.AddRun()
	if err != nil {
		log.Fatalf("add run: %v", err)
	}
	run.SetText(text)
}
