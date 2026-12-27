// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package core

import (
	"bytes"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/mmonterroca/docxgo/v2/domain"
	"github.com/mmonterroca/docxgo/v2/internal/manager"
	"github.com/mmonterroca/docxgo/v2/internal/serializer"
	"github.com/mmonterroca/docxgo/v2/internal/writer"
	xmlstructs "github.com/mmonterroca/docxgo/v2/internal/xml"
	"github.com/mmonterroca/docxgo/v2/pkg/constants"
	"github.com/mmonterroca/docxgo/v2/pkg/errors"
)

const (
	opAddFootnote          = "Paragraph.AddFootnote"
	opAddFootnoteReference = "Paragraph.AddFootnoteReference"
	opFootnoteParagraph    = "Footnote.AddParagraph"

	relTypeFootnotesStrict = "http://purl.oclc.org/ooxml/officeDocument/relationships/footnotes"
)

// story is the part of the document a paragraph belongs to. Only the body,
// table cells included, may hold footnotes.
type story struct {
	footnotes *footnoteStore
	name      string // for the error when footnotes is nil
}

var (
	headerStory   = &story{name: "a header"}
	footerStory   = &story{name: "a footer"}
	footnoteStory = &story{name: "another footnote"}
)

// setStory records where a paragraph or table was added. The cells of a table
// take it from the table.
func setStory(element interface{}, s *story) {
	switch e := element.(type) {
	case *paragraph:
		e.story = s
	case *table:
		e.story = s
	}
}

// noteMark is what a run holds instead of text when it is a note mark. note is
// set for marks added through the API and source for those read from a file.
type noteMark struct {
	note   *footnote
	repeat bool // added with AddFootnoteReference
	source *NoteReference
}

// NoteReference describes a note mark read from a file.
type NoteReference = serializer.NoteReference

// NoteSymbol is a w:sym of a custom mark.
type NoteSymbol = serializer.NoteSymbol

// NoteBookmark is a bookmark around a note mark.
type NoteBookmark = serializer.NoteBookmark

// NoteReferenceField is the NOTEREF field of a repeated mark.
type NoteReferenceField = serializer.NoteReferenceField

func errNoteMarkContent(op string) error {
	return errors.InvalidState(op, "the run holds a note mark; add the content to another run")
}

// HoldsNoteMark reports whether the run is a footnote or endnote mark.
// This is an internal method used by the template package.
func (r *run) HoldsNoteMark() bool {
	return r.note != nil
}

// NoteReference returns the note mark the run holds, or nil.
// This is an internal method used by the serializer.
func (r *run) NoteReference() *NoteReference {
	if r.note == nil {
		return nil
	}
	if r.note.note == nil {
		return r.note.source
	}
	return r.note.note.reference(r)
}

// AddNoteReference adds a note mark read from a file.
// This is an internal method used by the reader.
func (p *paragraph) AddNoteReference(ref *NoteReference) domain.Run {
	return p.addNoteMark(&noteMark{source: ref})
}

func (p *paragraph) addNoteMark(mark *noteMark) domain.Run {
	r := NewRun(p.idGen.NextRunID(), p.relManager)
	if core, ok := r.(*run); ok {
		core.note = mark
	}
	p.runs = append(p.runs, r)
	return r
}

func (p *paragraph) footnoteStore(op string) (*footnoteStore, error) {
	switch {
	case p.story == nil:
		return nil, errors.InvalidState(op, "the paragraph does not belong to a document")
	case p.story.footnotes == nil:
		return nil, errors.Unsupported(op, "a footnote in "+p.story.name)
	}
	return p.story.footnotes, nil
}

// AddFootnote adds a footnote mark and returns its note, empty.
func (p *paragraph) AddFootnote() (domain.Footnote, error) {
	store, err := p.footnoteStore(opAddFootnote)
	if err != nil {
		return nil, err
	}
	note, err := store.add()
	if err != nil {
		return nil, errors.Wrap(err, opAddFootnote)
	}
	p.addNoteMark(&noteMark{note: note})
	return note, nil
}

// AddFootnoteReference adds another mark for note.
func (p *paragraph) AddFootnoteReference(note domain.Footnote) error {
	store, err := p.footnoteStore(opAddFootnoteReference)
	if err != nil {
		return err
	}
	n, ok := note.(*footnote)
	if !ok || n == nil || n.store != store {
		return errors.InvalidArgument(opAddFootnoteReference, "note", note,
			"the note must come from AddFootnote on the same document")
	}
	p.addNoteMark(&noteMark{note: n, repeat: true})
	return nil
}

// footnote implements domain.Footnote.
type footnote struct {
	store      *footnoteStore
	paragraphs []domain.Paragraph

	// Worked out by footnoteStore.resolve on every save.
	id       int
	mark     *run // the run written as w:footnoteReference, nil if none is left
	bookmark *NoteBookmark
	number   int
}

// AddParagraph adds a paragraph to the note.
func (n *footnote) AddParagraph() (domain.Paragraph, error) {
	d := n.store.doc
	para := NewParagraph(d.idGen.NextParagraphID(), d.idGen, n.store.relManager, d.mediaManager)
	setStory(para, footnoteStory)
	if err := para.SetStyle(domain.StyleIDFootnoteText); err != nil {
		return nil, errors.Wrap(err, opFootnoteParagraph)
	}
	n.paragraphs = append(n.paragraphs, para)
	return para, nil
}

// Paragraphs returns the paragraphs of the note.
func (n *footnote) Paragraphs() []domain.Paragraph {
	return append([]domain.Paragraph(nil), n.paragraphs...)
}

func (n *footnote) reference(r *run) *NoteReference {
	ref := &NoteReference{ID: strconv.Itoa(n.id), Style: n.store.markStyle}
	if r == n.mark || (n.mark == nil && !r.note.repeat) {
		if n.bookmark != nil {
			ref.Bookmarks = []NoteBookmark{*n.bookmark}
		}
		return ref
	}
	ref.Field = &NoteReferenceField{Result: strconv.Itoa(n.number), Dirty: n.store.customNumbering}
	if n.bookmark != nil {
		ref.Field.Code = `NOTEREF ` + n.bookmark.Name + ` \f \h`
	}
	return ref
}

// footnoteStore holds the footnotes added to a document, and what it needs
// from the footnotes part of the file it was opened from.
type footnoteStore struct {
	doc        *document
	notes      []*footnote
	relManager *manager.RelationshipManager

	ready           bool
	maxID           int            // highest footnote ID the source file uses
	target          string         // relationship target of the part
	source          []byte         // the part as read, nil when there was none
	sourceRels      int            // relationships it already had
	customNumbering bool           // the file changes how footnotes are numbered
	sourceNumbers   map[string]int // bookmark -> number of its note, in the source file
	registered      bool           // the part is ours and its relationship is in the package

	// Set by updateDocument for insertFootnotes: the IDs of the composed
	// document.xml in the order their marks appear, and the ones to change.
	order  []string
	newIDs map[string]string

	drawingID int // highest wp:docPr ID in the document, set by updateDocument

	// Set by updateDocument for the NOTEREF fields.
	numbers map[string]int  // bookmark -> number of its note, in the composed document.xml
	added   map[string]bool // bookmarks of the notes added here

	markStyle string // rebound to the source file's IDs by bindStyles
	textStyle string
}

func newFootnoteStore(doc *document) *footnoteStore {
	return &footnoteStore{
		doc:        doc,
		relManager: newPartRelationshipManager(),
		target:     "footnotes.xml",
		markStyle:  domain.StyleIDFootnoteReference,
		textStyle:  domain.StyleIDFootnoteText,
	}
}

func (s *footnoteStore) add() (*footnote, error) {
	if err := s.prepare(); err != nil {
		return nil, err
	}
	manager.EnsureFootnoteStyles(s.doc.styleManager)
	note := &footnote{store: s}
	s.notes = append(s.notes, note)
	return note, nil
}

// prepare reads what the source file says about footnotes, once. A part that
// cannot be extended is an error here, before anything is added, rather than
// when the document is saved.
func (s *footnoteStore) prepare() error {
	if s.ready {
		return nil
	}
	target, source, rels := s.doc.sourceFootnotes()
	maxID := 0 // the separators of a new part use -1 and 0
	if source != nil {
		root, err := parseFootnotesPart(source)
		if err != nil {
			return err
		}
		for _, note := range root.Children {
			maxID = maxNoteID(maxID, note, "footnote")
		}
	}
	if s.doc.roundTripMain != nil {
		body, err := scanNotes(s.doc.roundTripMain.original)
		if err != nil {
			return err
		}
		maxID = max(maxID, body.maxFootnoteID)
		s.customNumbering = body.customNumbering
		s.sourceNumbers = body.bookmarks
	}
	if root, err := parseSettings(s.doc.preservedSettings); err == nil && changesNumbering(root) {
		s.customNumbering = true
	}
	for _, rel := range rels {
		if err := s.relManager.RegisterExisting(rel.ID, rel.Type, rel.Target, rel.TargetMode); err != nil {
			return err
		}
	}

	if target != "" {
		s.target = target
	}
	s.source = source
	s.sourceRels = s.relManager.Count()
	s.maxID = maxID
	s.ready = true
	return nil
}

// used returns the notes that some mark in the document points to, as of the
// last resolve, in document order.
func (s *footnoteStore) used() []*footnote {
	if s == nil {
		return nil
	}
	var used []*footnote
	for _, note := range s.notes {
		if note.mark != nil {
			used = append(used, note)
		}
	}
	sort.SliceStable(used, func(i, j int) bool { return used[i].number < used[j].number })
	return used
}

// resolve decides, for the document as it is now, which mark of each note is
// the reference, which ones repeat its number, and that number. When the
// original mark was removed, the first repeated one takes its place.
//
// IDs follow the order of the marks too, as in a file saved by Word. Word
// looks a note up by its ID, but LibreOffice sorts the notes by ID and pairs
// them with the marks one by one, and would show the wrong text for a note
// created out of order.
func (s *footnoteStore) resolve(nextBookmarkID int) {
	if s == nil || len(s.notes) == 0 {
		return
	}

	marks := make(map[*footnote][]*run, len(s.notes))
	var order []*run
	s.doc.eachBodyParagraph(func(p *paragraph) {
		if id, err := strconv.Atoi(p.bookmarkID); err == nil && id >= nextBookmarkID {
			nextBookmarkID = id + 1
		}
		for _, item := range p.runs {
			if r, ok := item.(*run); ok && r.note != nil && r.note.note != nil {
				marks[r.note.note] = append(marks[r.note.note], r)
				order = append(order, r)
			}
		}
	})

	for _, note := range s.notes {
		note.mark, note.bookmark, note.number, note.id = nil, nil, 0, 0
		for _, r := range marks[note] {
			if note.mark == nil || !r.note.repeat {
				note.mark = r
			}
		}
	}

	number := 0
	for _, r := range order {
		note := r.note.note
		if note.mark != r {
			continue
		}
		number++
		note.number = number
		note.id = s.maxID + number
		if len(marks[note]) > 1 {
			note.bookmark = &NoteBookmark{ID: strconv.Itoa(nextBookmarkID), Name: s.bookmarkName(note.id)}
			nextBookmarkID++
		}
	}

	if number > 0 {
		s.ensureRelationship()
	}
}

// bookmarkName returns a name the source file does not use. Word hides
// bookmarks that start with an underscore.
func (s *footnoteStore) bookmarkName(id int) string {
	name := fmt.Sprintf("_RefFootnote%d", id)
	if s.doc.roundTripMain == nil {
		return name
	}
	for suffix := 2; bytes.Contains(s.doc.roundTripMain.original, []byte(`"`+name+`"`)); suffix++ {
		name = fmt.Sprintf("_RefFootnote%d_%d", id, suffix)
	}
	return name
}

func (s *footnoteStore) ensureRelationship() {
	if s.registered || s.doc.footnotesRelationship() != nil {
		return
	}
	if _, err := s.doc.relManager.Add(constants.RelTypeFootnotes, s.target, "Internal"); err == nil {
		s.registered = true
	}
}

// compose returns the footnotes part to write, or nil to leave the package as
// it was. Notes read from the file keep their bytes, except for the ID when a
// new note goes before them.
func (s *footnoteStore) compose(ser *serializer.DocumentSerializer) (*writer.FootnotesPart, error) {
	if s == nil {
		return nil, nil
	}
	used := s.used()
	if len(used) == 0 && !s.registered {
		return nil, nil
	}

	ser.EnsureDrawingIDAtLeast(s.drawingID)
	part := xmlstructs.NewFootnotes()
	if s.source != nil {
		part.Notes = nil
	}
	for _, note := range used {
		part.Notes = append(part.Notes, ser.SerializeFootnote(note.id, note.paragraphs, s.markStyle, s.textStyle))
	}

	if s.source != nil {
		data, err := insertFootnotes(s.source, part.Notes, s.order, s.newIDs)
		if err != nil {
			return nil, err
		}
		return &writer.FootnotesPart{Data: s.updatePart(data), Target: s.target}, nil
	}
	data, err := marshalXML(part)
	if err != nil {
		return nil, err
	}
	return &writer.FootnotesPart{Data: append([]byte(xmlHeader), data...), Target: s.target, New: true}, nil
}

// relationships returns the archive path and content of the footnotes part's
// own relationships, or nil when they are the ones the file had.
func (s *footnoteStore) relationships() (string, *xmlstructs.Relationships) {
	if s == nil || len(s.used()) == 0 || s.relManager.Count() == s.sourceRels {
		return "", nil
	}
	return writer.PartRelsPath(s.target), s.relManager.ToXML()
}

// eachBodyParagraph visits the paragraphs of the body, table cells included,
// in the order they are written.
func (d *document) eachBodyParagraph(visit func(*paragraph)) {
	var visitTable func(domain.Table)
	visitTable = func(tbl domain.Table) {
		for _, row := range tbl.Rows() {
			for _, cell := range row.Cells() {
				if cell.IsHorizontallyMergedContinuation() {
					continue
				}
				for _, para := range cell.Paragraphs() {
					if p, ok := para.(*paragraph); ok {
						visit(p)
					}
				}
				for _, nested := range cell.Tables() {
					visitTable(nested)
				}
			}
		}
	}
	for _, block := range d.blocks {
		if p, ok := block.Paragraph.(*paragraph); ok {
			visit(p)
		}
		if block.Table != nil {
			visitTable(block.Table)
		}
	}
}

func (d *document) footnotesRelationship() *manager.Relationship {
	for _, rel := range d.relManager.All() {
		if rel != nil && (rel.Type == constants.RelTypeFootnotes || rel.Type == relTypeFootnotesStrict) {
			return rel
		}
	}
	return nil
}

// sourceFootnotes returns the footnotes part of the file the document was
// opened from, with its relationship target and its own relationships.
func (d *document) sourceFootnotes() (target string, data []byte, rels []*xmlstructs.Relationship) {
	rel := d.footnotesRelationship()
	if rel == nil {
		return "", nil, nil
	}
	data = d.preservedPart(writer.PartArchivePath(rel.Target))
	if raw := d.preservedPart(writer.PartRelsPath(rel.Target)); raw != nil {
		rels = parseRelationships(raw)
	}
	return rel.Target, data, rels
}

// sourceFootnotesDrawingID returns the highest wp:docPr ID in the footnotes of
// the source file.
func (d *document) sourceFootnotesDrawingID() int {
	_, data, _ := d.sourceFootnotes()
	if !bytes.Contains(data, []byte("docPr")) {
		return 0
	}
	root, err := parseFootnotesPart(data)
	if err != nil {
		return 0
	}
	return maxDrawingID(0, root)
}

// preservedPart looks up a part docxgo keeps without reading. Part names are
// compared without case, as OPC does.
func (d *document) preservedPart(name string) []byte {
	if data, ok := d.preservedAdditional[name]; ok {
		return data
	}
	for key, data := range d.preservedAdditional {
		if strings.EqualFold(key, name) {
			return data
		}
	}
	return nil
}
