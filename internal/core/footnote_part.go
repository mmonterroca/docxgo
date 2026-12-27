// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package core

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"maps"
	"path"
	"strconv"
	"strings"

	"github.com/mmonterroca/docxgo/v2/internal/ooxmlmerge"
	"github.com/mmonterroca/docxgo/v2/internal/writer"
	xmlstructs "github.com/mmonterroca/docxgo/v2/internal/xml"
)

const (
	xmlHeader = xml.Header

	namespaceMarkupCompatibility = "http://schemas.openxmlformats.org/markup-compatibility/2006"

	// footnoteIDLimit is the highest footnote ID the Open XML SDK accepts.
	footnoteIDLimit = 32767
)

func isWordNode(node *ooxmlmerge.Node, local string) bool {
	return node != nil && node.Name.Local == local && isWordprocessingNamespace(node.Name.Namespace)
}

func wordAttr(node *ooxmlmerge.Node, local string) string {
	value, _ := node.Attr(wordName(local))
	return value
}

func maxNoteID(current int, node *ooxmlmerge.Node, local string) int {
	if isWordNode(node, local) {
		if id, err := strconv.Atoi(strings.TrimSpace(wordAttr(node, "id"))); err == nil && id > current {
			return id
		}
	}
	return current
}

// charData returns the text directly inside node, with its entities resolved.
func charData(node *ooxmlmerge.Node) string {
	var text strings.Builder
	decoder := xml.NewDecoder(bytes.NewReader(node.Raw[node.ContentStart:node.ContentEnd]))
	for {
		token, err := decoder.Token()
		if err != nil {
			return text.String()
		}
		if data, ok := token.(xml.CharData); ok {
			text.Write(data)
		}
	}
}

// maxDrawingID returns the highest wp:docPr ID in node, or current if it is
// higher.
func maxDrawingID(current int, node *ooxmlmerge.Node) int {
	if node.Name.Local == "docPr" {
		value, _ := node.Attr(ooxmlmerge.Name("", "id"))
		if id, err := strconv.Atoi(value); err == nil && id > current {
			current = id
		}
	}
	for _, child := range node.Children {
		current = maxDrawingID(current, child)
	}
	return current
}

func parseFootnotesPart(data []byte) (*ooxmlmerge.Node, error) {
	root, err := ooxmlmerge.Parse(data, nil)
	if err != nil {
		return nil, fmt.Errorf("parse footnotes part: %w", err)
	}
	if !isWordNode(root, "footnotes") {
		return nil, fmt.Errorf("parse footnotes part: unexpected root element %q", root.Name.Local)
	}
	return root, nil
}

// insertFootnotes adds notes to an existing part, each one before the first
// existing note that comes after it in order, the note IDs in document order.
// Then it changes the IDs in newIDs. Every other byte is left as it was.
func insertFootnotes(data []byte, notes []*xmlstructs.Footnote, order []string, newIDs map[string]string) ([]byte, error) {
	if len(notes) == 0 {
		return data, nil
	}
	root, err := parseFootnotesPart(data)
	if err != nil {
		return nil, err
	}
	existing := make(map[string]*ooxmlmerge.Node, len(root.Children))
	for _, child := range root.Children {
		if isWordNode(child, "footnote") {
			existing[wordAttr(child, "id")] = child
		}
	}
	// next[id] is the existing note that follows note id in the document.
	next := make(map[string]*ooxmlmerge.Node, len(order))
	var following *ooxmlmerge.Node
	for i := len(order) - 1; i >= 0; i-- {
		if node, ok := existing[order[i]]; ok {
			following = node
		} else {
			next[order[i]] = following
		}
	}

	namespaces := rootNamespaces(root)
	var edits []ooxmlmerge.Edit
	var last []byte
	for _, note := range notes {
		raw, err := marshalXML(note)
		if err != nil {
			return nil, err
		}
		raw, err = renderGeneratedFragment(raw, namespaces, root.Name.Namespace)
		if err != nil {
			return nil, err
		}
		if node := next[strconv.Itoa(note.ID)]; node != nil {
			edits = append(edits, ooxmlmerge.Edit{Start: node.Start, End: node.Start, Replacement: raw})
		} else {
			last = append(last, raw...)
		}
	}
	switch {
	case len(last) == 0:
	case root.SelfClosing:
		extended, err := ooxmlmerge.AppendChild(root, last)
		if err != nil {
			return nil, err
		}
		edits = append(edits, ooxmlmerge.Edit{Start: root.Start, End: root.End, Replacement: extended})
	default:
		edits = append(edits, ooxmlmerge.Edit{Start: root.ContentEnd, End: root.ContentEnd, Replacement: last})
	}
	out, err := ooxmlmerge.ApplyEdits(data, edits)
	if err != nil {
		return nil, err
	}
	out = ensureRequiredDocumentNamespaces(out)
	if len(newIDs) == 0 {
		return out, nil
	}

	if root, err = parseFootnotesPart(out); err != nil {
		return nil, err
	}
	edits = nil
	for _, child := range root.Children {
		if isWordNode(child, "footnote") {
			edits = appendIDEdit(edits, child, newIDs)
		}
	}
	return ooxmlmerge.ApplyEdits(out, edits)
}

// appendIDEdit adds the edit that changes the w:id of node, if it has to.
func appendIDEdit(edits []ooxmlmerge.Edit, node *ooxmlmerge.Node, newIDs map[string]string) []ooxmlmerge.Edit {
	for _, attr := range node.Attributes {
		if attr.Name.Local != "id" || !isWordprocessingNamespace(attr.Name.Namespace) {
			continue
		}
		if id, ok := newIDs[attr.Value]; ok && id != attr.Value {
			edits = append(edits, ooxmlmerge.Edit{Start: attr.ValueStart, End: attr.ValueEnd, Replacement: []byte(id)})
		}
	}
	return edits
}

// ascendingIDs returns the IDs to change so that they grow in document order
// without going over footnoteIDLimit, or nil when they already do. order holds
// the notes with a mark; the rest of the notes in the source part, which show
// nowhere, go after them. Separators keep theirs.
func ascendingIDs(source *ooxmlmerge.Node, order []string) map[string]string {
	first := 1
	var unmarked []string
	marked := make(map[string]bool, len(order))
	var ids []string
	for _, id := range order {
		if !marked[id] {
			marked[id] = true
			ids = append(ids, id)
		}
	}
	for _, note := range source.Children {
		if !isWordNode(note, "footnote") {
			continue
		}
		id := wordAttr(note, "id")
		if kind := wordAttr(note, "type"); kind != "" && kind != "normal" {
			if n, err := strconv.Atoi(id); err == nil && n >= first {
				first = n + 1
			}
			continue
		}
		if !marked[id] {
			unmarked = append(unmarked, id)
		}
	}

	newIDs := make(map[string]string, len(ids)+len(unmarked))
	last, sorted := first-1, true
	for i, id := range append(ids, unmarked...) {
		n, err := strconv.Atoi(id)
		sorted = sorted && err == nil && n > last
		last = n
		newIDs[id] = strconv.Itoa(first + i)
	}
	if sorted && last <= footnoteIDLimit {
		return nil
	}
	return newIDs
}

// rootNamespaces returns the prefixes a part's root element declares.
func rootNamespaces(root *ooxmlmerge.Node) map[string]string {
	namespaces := make(map[string]string)
	for _, attr := range root.Attributes {
		switch {
		case attr.Name.Prefix == "xmlns":
			namespaces[attr.Name.Local] = attr.Value
		case attr.Name.Prefix == "" && attr.Name.Local == "xmlns":
			namespaces[""] = attr.Value
		}
	}
	return namespaces
}

func parseRelationships(data []byte) []*xmlstructs.Relationship {
	var rels xmlstructs.Relationships
	if err := xml.Unmarshal(data, &rels); err != nil {
		return nil
	}
	return rels.Relationships
}

func parseSettings(data []byte) (*ooxmlmerge.Node, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("no settings part")
	}
	root, err := ooxmlmerge.Parse(data, nil)
	if err != nil {
		return nil, err
	}
	if !isWordNode(root, "settings") {
		return nil, fmt.Errorf("unexpected root element %q", root.Name.Local)
	}
	return root, nil
}

// changesNumbering reports whether a w:settings or w:sectPr sets a footnote
// number format, start or restart other than the default 1, 2, 3... for the
// whole document.
func changesNumbering(parent *ooxmlmerge.Node) bool {
	for _, props := range parent.Children {
		if !isWordNode(props, "footnotePr") {
			continue
		}
		for _, child := range props.Children {
			value := wordAttr(child, "val")
			switch {
			case isWordNode(child, "numFmt") && value != "decimal",
				isWordNode(child, "numStart") && value != "1",
				isWordNode(child, "numRestart") && value != "continuous":
				return true
			}
		}
	}
	return false
}

// settingsAfterFootnotes are the w:settings children CT_Settings puts after
// w:footnotePr. The ones in other namespaces all go after it too.
var settingsAfterFootnotes = map[string]bool{
	"endnotePr": true, "compat": true, "docVars": true, "rsids": true,
	"attachedSchema": true, "themeFontLang": true, "clrSchemeMapping": true,
	"doNotIncludeSubdocsInStats": true, "doNotAutoCompressPictures": true,
	"forceUpgrade": true, "captions": true, "readModeInkLockDown": true,
	"smartTagType": true, "shapeDefaults": true, "doNotEmbedSmartTags": true,
	"decimalSymbol": true, "listSeparator": true,
}

// addFootnoteProperties names the separator notes in a settings part that does
// not have a w:footnotePr. A part it cannot read is returned as it is: Word
// draws the default separators without it.
func addFootnoteProperties(settings []byte) []byte {
	root, err := parseSettings(settings)
	if err != nil {
		return settings
	}
	var next *ooxmlmerge.Node
	for _, child := range root.Children {
		if isWordNode(child, "footnotePr") {
			return settings
		}
		if child.Name.Namespace == namespaceMarkupCompatibility {
			continue
		}
		if next == nil && (!isWordprocessingNamespace(child.Name.Namespace) || settingsAfterFootnotes[child.Name.Local]) {
			next = child
		}
	}
	props, err := renderGeneratedFragment([]byte(xmlstructs.FootnoteProperties), rootNamespaces(root), root.Name.Namespace)
	if err != nil {
		return settings
	}

	edit := ooxmlmerge.Edit{Start: root.Start, End: root.End}
	if next != nil {
		edit = ooxmlmerge.Edit{Start: next.Start, End: next.Start, Replacement: props}
	} else if edit.Replacement, err = ooxmlmerge.AppendChild(root, props); err != nil {
		return settings
	}
	out, err := ooxmlmerge.ApplyEdits(settings, []ooxmlmerge.Edit{edit})
	if err != nil {
		return settings
	}
	return out
}

// noteScan is what a pass over document.xml finds out about its notes.
type noteScan struct {
	maxFootnoteID   int
	customNumbering bool

	order      []string // footnote IDs, in document order
	references []*ooxmlmerge.Node
	drawingID  int  // highest wp:docPr ID
	fallback   bool // inside mc:Fallback, the same content as the Choice before it

	number    int            // footnotes numbered so far
	bookmarks map[string]int // bookmark name -> number of the footnote it covers
	open      map[string]string
	fields    []*scannedField
	repeats   []*scannedField
}

// scannedField is a field and the text of its result.
type scannedField struct {
	start       *ooxmlmerge.Node // the w:fldSimple or the opening w:fldChar
	instruction strings.Builder
	inResult    bool
	result      []*ooxmlmerge.Node

	// Set by parse, for a NOTEREF field.
	target string // bookmark it points to
	plain  bool   // it shows the number of the note and nothing else
}

func scanNotes(data []byte) (*noteScan, error) {
	root, err := ooxmlmerge.Parse(data, nil)
	if err != nil {
		return nil, fmt.Errorf("parse main document: %w", err)
	}
	scan := &noteScan{bookmarks: make(map[string]int), open: make(map[string]string)}
	scan.visit(root)
	scan.drawingID = maxDrawingID(0, root)
	return scan, nil
}

func (s *noteScan) visit(node *ooxmlmerge.Node) {
	if node.Name.Namespace == namespaceMarkupCompatibility && node.Name.Local == "Fallback" && !s.fallback {
		s.fallback = true
		s.visitChildren(node)
		s.fallback = false
		return
	}
	if isWordNode(node, "footnoteReference") {
		s.references = append(s.references, node)
	}

	if !s.fallback && isWordprocessingNamespace(node.Name.Namespace) {
		switch node.Name.Local {
		case "footnoteReference":
			s.maxFootnoteID = maxNoteID(s.maxFootnoteID, node, "footnoteReference")
			s.order = append(s.order, wordAttr(node, "id"))
			s.addReference(node)
		case "bookmarkStart":
			s.open[wordAttr(node, "id")] = wordAttr(node, "name")
		case "bookmarkEnd":
			delete(s.open, wordAttr(node, "id"))
		case "sectPr":
			s.customNumbering = s.customNumbering || changesNumbering(node)
		case "fldChar":
			s.fieldChar(node, wordAttr(node, "fldCharType"))
		case "instrText":
			if n := len(s.fields); n > 0 && !s.fields[n-1].inResult {
				s.fields[n-1].instruction.WriteString(charData(node))
			}
		case "t":
			if n := len(s.fields); n > 0 && s.fields[n-1].inResult {
				s.fields[n-1].result = append(s.fields[n-1].result, node)
			}
		case "fldSimple":
			field := &scannedField{start: node, inResult: true}
			field.instruction.WriteString(wordAttr(node, "instr"))
			s.fields = append(s.fields, field)
			s.visitChildren(node)
			s.fieldChar(node, "end")
			return
		}
	}
	s.visitChildren(node)
}

func (s *noteScan) visitChildren(node *ooxmlmerge.Node) {
	for _, child := range node.Children {
		s.visit(child)
	}
}

func (s *noteScan) addReference(node *ooxmlmerge.Node) {
	switch wordAttr(node, "customMarkFollows") {
	case "1", "true", "on":
		return // shows its own mark and takes no number
	}
	s.number++
	for _, name := range s.open {
		if _, seen := s.bookmarks[name]; !seen {
			s.bookmarks[name] = s.number
		}
	}
}

func (s *noteScan) fieldChar(node *ooxmlmerge.Node, kind string) {
	switch kind {
	case "begin":
		s.fields = append(s.fields, &scannedField{start: node})
	case "separate":
		if n := len(s.fields); n > 0 {
			s.fields[n-1].inResult = true
		}
	case "end":
		if n := len(s.fields); n > 0 {
			if field := s.fields[n-1]; field.parse() {
				s.repeats = append(s.repeats, field)
			}
			s.fields = s.fields[:n-1]
		}
	}
}

// parse reads the instruction, and reports whether it is a NOTEREF field.
func (f *scannedField) parse() bool {
	words := strings.Fields(f.instruction.String())
	if len(words) < 2 || !strings.EqualFold(words[0], "NOTEREF") {
		return false
	}
	f.plain = true
	for i := 1; i < len(words); i++ {
		word := words[i]
		switch {
		case strings.HasPrefix(word, `\*`):
			format := word[2:]
			if format == "" && i+1 < len(words) {
				i++
				format = words[i]
			}
			f.plain = f.plain && strings.EqualFold(format, "MERGEFORMAT")
		case strings.EqualFold(word, `\f`), strings.EqualFold(word, `\h`):
		case strings.HasPrefix(word, `\`):
			f.plain = false // \p adds "above" or "below"
		case f.target == "":
			f.target = strings.Trim(word, `"`)
		}
	}

	var result strings.Builder
	for _, node := range f.result {
		result.WriteString(charData(node))
	}
	if _, err := strconv.Atoi(strings.TrimSpace(result.String())); err != nil {
		f.plain = false
	}
	return f.target != ""
}

// setResult adds the edits that make the field show text.
func (f *scannedField) setResult(edits []ooxmlmerge.Edit, text string) []ooxmlmerge.Edit {
	for _, node := range f.result {
		if node.SelfClosing {
			continue
		}
		edits = append(edits, ooxmlmerge.Edit{Start: node.ContentStart, End: node.ContentEnd, Replacement: []byte(text)})
		text = ""
	}
	return edits
}

// markDirty adds the edit that makes the application work out the field when
// it opens the document.
func (f *scannedField) markDirty(edits []ooxmlmerge.Edit) []ooxmlmerge.Edit {
	var known ooxmlmerge.Attribute
	for _, attr := range f.start.Attributes {
		if !isWordprocessingNamespace(attr.Name.Namespace) {
			continue
		}
		switch attr.Name.Local {
		case "dirty":
			return append(edits, ooxmlmerge.Edit{Start: attr.ValueStart, End: attr.ValueEnd, Replacement: []byte("true")})
		case "fldCharType", "instr":
			known = attr
		}
	}
	if known.Name.Prefix == "" {
		return edits
	}
	return append(edits, ooxmlmerge.Edit{Start: known.End, End: known.End, Replacement: []byte(` ` + known.Name.Prefix + `:dirty="true"`)})
}

// updateDocument brings the note numbers of a composed document.xml up to
// date. A new note shifts the ones after it, and only here are the notes that
// came with the file and the new ones in one sequence: it updates the results
// of the NOTEREF fields, and the IDs when they no longer follow the order of
// the marks. A field that came with the file is left alone while its number is
// the same. When it is not, and the field or the file shows numbers in another
// way than 1, 2, 3..., the field is marked for the application to update.
func (s *footnoteStore) updateDocument(data []byte) ([]byte, error) {
	if s == nil || len(s.used()) == 0 {
		return data, nil
	}
	scan, err := scanNotes(data)
	if err != nil {
		return nil, err
	}

	var edits []ooxmlmerge.Edit
	s.order, s.newIDs, s.drawingID = scan.order, nil, scan.drawingID
	if s.source != nil {
		source, err := parseFootnotesPart(s.source)
		if err != nil {
			return nil, err
		}
		s.drawingID = maxDrawingID(s.drawingID, source)
		s.newIDs = ascendingIDs(source, scan.order)
		for _, reference := range scan.references {
			edits = appendIDEdit(edits, reference, s.newIDs)
		}
	}

	s.numbers, s.added = scan.bookmarks, make(map[string]bool)
	for _, note := range s.used() {
		if note.bookmark != nil {
			s.added[note.bookmark.Name] = true
		}
	}
	return ooxmlmerge.ApplyEdits(data, s.updateFields(edits, scan.repeats))
}

// updateFields adds the edits that bring NOTEREF fields up to date with the
// numbers found by updateDocument.
func (s *footnoteStore) updateFields(edits []ooxmlmerge.Edit, fields []*scannedField) []ooxmlmerge.Edit {
	for _, field := range fields {
		number, ok := s.numbers[field.target]
		switch {
		case !ok: // an endnote, or a bookmark that is gone
		case s.added[field.target]:
			edits = field.setResult(edits, strconv.Itoa(number))
		case number == s.sourceNumbers[field.target]:
		case field.plain && !s.customNumbering:
			edits = field.setResult(edits, strconv.Itoa(number))
		default:
			edits = field.markDirty(edits)
		}
	}
	return edits
}

// updatePart brings the NOTEREF fields of a part other than document.xml up to
// date. The notes they point to are in document.xml, so updateDocument goes
// first. A part that cannot be read is returned as it is.
func (s *footnoteStore) updatePart(data []byte) []byte {
	if len(s.used()) == 0 || !bytes.Contains(data, []byte("instr")) {
		return data // no w:instrText and no w:instr
	}
	scan, err := scanNotes(data)
	if err != nil {
		return data
	}
	updated, err := ooxmlmerge.ApplyEdits(data, s.updateFields(nil, scan.repeats))
	if err != nil {
		return data
	}
	return updated
}

// updatePreserved does the same for the parts of the source file that are
// written back as they were: headers, footers, endnotes and comments. The maps
// belong to the document, so the ones with changes are replaced by a copy.
func (s *footnoteStore) updatePreserved(preserved *writer.PreservedParts) {
	if preserved == nil || len(s.used()) == 0 {
		return
	}
	update := func(parts *map[string][]byte, target string) {
		for name, data := range *parts {
			if !strings.EqualFold(name, target) {
				continue
			}
			if updated := s.updatePart(data); !bytes.Equal(updated, data) {
				*parts = maps.Clone(*parts)
				(*parts)[name] = updated
			}
			return
		}
	}
	for _, rel := range s.doc.relManager.All() {
		switch path.Base(rel.Type) {
		case "header", "footer", "endnotes", "comments":
			// A header in a directory of its own can be among the additional parts.
			target := writer.PartArchivePath(rel.Target)
			update(&preserved.Headers, target)
			update(&preserved.Footers, target)
			update(&preserved.Additional, target)
		}
	}
}

// updateGenerated does the same for the headers and footers that are written
// again because their content changed. They still have the fields they came
// with, and those show the old numbers.
func (s *footnoteStore) updateGenerated(headers map[string]*xmlstructs.Header, footers map[string]*xmlstructs.Footer, generated map[string]bool) error {
	if len(s.used()) == 0 {
		return nil
	}
	update := func(target string, part interface{}, raw *[]byte) error {
		if !generated[writer.PartArchivePath(target)] {
			return nil
		}
		data, err := marshalXML(part)
		if err != nil {
			return err
		}
		if updated := s.updatePart(data); !bytes.Equal(updated, data) {
			*raw = append([]byte(xmlHeader), updated...)
		}
		return nil
	}
	for target, header := range headers {
		if err := update(target, header, &header.Raw); err != nil {
			return err
		}
	}
	for target, footer := range footers {
		if err := update(target, footer, &footer.Raw); err != nil {
			return err
		}
	}
	return nil
}
