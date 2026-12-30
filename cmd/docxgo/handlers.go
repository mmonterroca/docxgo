// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	docx "github.com/mmonterroca/docxgo/v2"
	"github.com/mmonterroca/docxgo/v2/domain"
	"github.com/mmonterroca/docxgo/v2/pkg/errors"
	"github.com/mmonterroca/docxgo/v2/pkg/template"
	"github.com/mmonterroca/docxgo/v2/themes"
)

// server holds document sessions for RPC mode.
type server struct {
	mu   sync.Mutex
	docs map[string]domain.Document
	seq  int
}

func newServer() *server {
	return &server{
		docs: make(map[string]domain.Document),
	}
}

// nextID generates a monotonically increasing session ID.
func (s *server) nextID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	return fmt.Sprintf("doc-%d", s.seq)
}

// storeDoc stores a document under a new session ID and returns that ID.
func (s *server) storeDoc(doc domain.Document) string {
	id := s.nextID()
	s.mu.Lock()
	s.docs[id] = doc
	s.mu.Unlock()
	return id
}

// getDoc retrieves a document by session ID.
func (s *server) getDoc(id string) (domain.Document, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.docs[id]
	return d, ok
}

// removeDoc removes a document from the session map.
func (s *server) removeDoc(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.docs[id]
	if ok {
		delete(s.docs, id)
	}
	return ok
}

// dispatch routes a request to the appropriate handler.
func (s *server) dispatch(req *Request) Response {
	switch req.Method {
	// system.*
	case "system.ping":
		return s.handleSystemPing(req)
	case "system.version":
		return s.handleSystemVersion(req)
	case "system.capabilities":
		return s.handleSystemCapabilities(req)
	case "system.batch":
		return s.handleSystemBatch(req)
	// document.*
	case "document.create":
		return s.handleCreate(req)
	case "document.open":
		return s.handleOpen(req)
	case "document.save":
		return s.handleSave(req)
	case "document.validate":
		return s.handleValidate(req)
	case "document.inspect":
		return s.handleInspect(req)
	case "document.setMetadata":
		return s.handleSetMetadata(req)
	case "document.setLanguage":
		return s.handleSetLanguage(req)
	case "document.setBackgroundColor":
		return s.handleSetBackgroundColor(req)
	case "document.addContent":
		return s.handleAddContent(req)
	case "document.addPageBreak":
		return s.handleAddPageBreak(req)
	case "document.applyPatch":
		return s.handleApplyPatch(req)
	case "document.replaceText":
		return s.handleReplaceText(req)
	case "document.close":
		return s.handleClose(req)
	// paragraph.*
	case "paragraph.add":
		return s.handleParagraphAdd(req)
	case "paragraph.list":
		return s.handleParagraphList(req)
	case "paragraph.setText":
		return s.handleParagraphSetText(req)
	case "paragraph.remove":
		return s.handleParagraphRemove(req)
	// table.*
	case "table.add":
		return s.handleTableAdd(req)
	case "table.list":
		return s.handleTableList(req)
	case "table.getCell":
		return s.handleTableGetCell(req)
	case "table.setCell":
		return s.handleTableSetCell(req)
	case "table.remove":
		return s.handleTableRemove(req)
	// section.*
	case "section.add":
		return s.handleSectionAdd(req)
	// template.*
	case "template.inspect":
		return s.handleTemplateInspect(req)
	case "template.render":
		return s.handleTemplateRender(req)
	default:
		return errorResponse(req.ID, "METHOD_NOT_FOUND",
			fmt.Sprintf("unknown method: %s", req.Method), req.Method)
	}
}

// ─── Param types ─────────────────────────────────────────────────────────────

// createParams are the parameters for document.create.
type createParams struct {
	Options  *docOptions       `json:"options,omitempty"`
	Content  []json.RawMessage `json:"content,omitempty"`
	Output   string            `json:"output"` // "buffer" | "file"
	FilePath string            `json:"filePath,omitempty"`
}

// docOptions configures the document.
type docOptions struct {
	Title    string      `json:"title,omitempty"`
	Author   string      `json:"author,omitempty"`
	Subject  string      `json:"subject,omitempty"`
	PageSize interface{} `json:"pageSize,omitempty"` // string or object
	Margins  interface{} `json:"margins,omitempty"`  // string or object
	Theme    string      `json:"theme,omitempty"`

	LineNumbering *lineNumberingDef `json:"lineNumbering,omitempty"`
}

// lineNumberingDef defines a section's line numbering.
type lineNumberingDef struct {
	CountBy  int    `json:"countBy"`
	Start    *int   `json:"start,omitempty"`    // number of the first line, default 1
	Distance int    `json:"distance,omitempty"` // in twips; 0 is automatic
	Restart  string `json:"restart,omitempty"`  // "newPage", "newSection", "continuous"
}

// openParams are the parameters for document.open.
type openParams struct {
	FilePath string            `json:"filePath,omitempty"`
	Base64   string            `json:"base64,omitempty"`
	Limits   *openLimitsParams `json:"limits,omitempty"`
}

// openLimitsParams overrides the reader's resource limits for document.open.
// An omitted field keeps its default; a value <= 0 removes that limit.
type openLimitsParams struct {
	MaxEntries     *int   `json:"maxEntries,omitempty"`
	MaxPartSize    *int64 `json:"maxPartSize,omitempty"`
	MaxTotalSize   *int64 `json:"maxTotalSize,omitempty"`
	MaxPackageSize *int64 `json:"maxPackageSize,omitempty"`
	MaxElements    *int   `json:"maxElements,omitempty"`
	MaxAttributes  *int   `json:"maxAttributes,omitempty"`
}

func (l *openLimitsParams) options() []docx.OpenOption {
	if l == nil {
		return nil
	}
	var opts []docx.OpenOption
	if l.MaxEntries != nil {
		opts = append(opts, docx.WithMaxEntries(*l.MaxEntries))
	}
	if l.MaxPartSize != nil {
		opts = append(opts, docx.WithMaxPartSize(*l.MaxPartSize))
	}
	if l.MaxTotalSize != nil {
		opts = append(opts, docx.WithMaxTotalSize(*l.MaxTotalSize))
	}
	if l.MaxPackageSize != nil {
		opts = append(opts, docx.WithMaxPackageSize(*l.MaxPackageSize))
	}
	if l.MaxElements != nil {
		opts = append(opts, docx.WithMaxElements(*l.MaxElements))
	}
	if l.MaxAttributes != nil {
		opts = append(opts, docx.WithMaxAttributes(*l.MaxAttributes))
	}
	return opts
}

// saveParams are the parameters for document.save.
type saveParams struct {
	DocumentID string `json:"documentId"`
	Output     string `json:"output"` // "buffer" | "file"
	FilePath   string `json:"filePath,omitempty"`
}

// validateParams are the parameters for document.validate.
type validateParams struct {
	DocumentID string `json:"documentId"`
}

// inspectParams are the parameters for document.inspect.
type inspectParams struct {
	DocumentID string `json:"documentId"`
}

// setMetadataParams are the parameters for document.setMetadata.
type setMetadataParams struct {
	DocumentID string `json:"documentId"`
	metadataFields
}

// metadataFields are the document.setMetadata fields, shared with the
// setMetadata operation in document.applyPatch.
type metadataFields struct {
	Title       string   `json:"title,omitempty"`
	Subject     string   `json:"subject,omitempty"`
	Creator     string   `json:"creator,omitempty"`
	Description string   `json:"description,omitempty"`
	Keywords    []string `json:"keywords,omitempty"`
	Created     string   `json:"created,omitempty"`
	Modified    string   `json:"modified,omitempty"`
}

// metadataFromFields builds a domain.Metadata from the wire fields.
func metadataFromFields(f metadataFields) *domain.Metadata {
	return &domain.Metadata{
		Title:       f.Title,
		Subject:     f.Subject,
		Creator:     f.Creator,
		Description: f.Description,
		Keywords:    f.Keywords,
		Created:     f.Created,
		Modified:    f.Modified,
	}
}

// setLanguageParams are the parameters for document.setLanguage. Val,
// EastAsia, and Bidi are BCP 47 language tags (e.g. "es-MX", "en-US"); at
// least one must be set.
type setLanguageParams struct {
	DocumentID string `json:"documentId"`
	languageFields
}

// languageFields are the document.setLanguage fields, shared with the
// setLanguage operation in document.applyPatch.
type languageFields struct {
	Val      string `json:"val,omitempty"`
	EastAsia string `json:"eastAsia,omitempty"`
	Bidi     string `json:"bidi,omitempty"`
}

// languageFromFields builds a domain.Language from the wire fields.
func languageFromFields(f languageFields) *domain.Language {
	return &domain.Language{Val: f.Val, EastAsia: f.EastAsia, Bidi: f.Bidi}
}

// setBackgroundColorParams are the parameters for document.setBackgroundColor.
type setBackgroundColorParams struct {
	DocumentID string `json:"documentId"`
	Color      string `json:"color"` // hex string e.g. "#FF0000"
}

// applyBackgroundColor parses colorHex and sets it as doc's background color,
// shared between document.setBackgroundColor and the setBackgroundColor
// operation in document.applyPatch.
func applyBackgroundColor(doc domain.Document, colorHex string) error {
	color, err := parseHexColor(colorHex)
	if err != nil {
		return fmt.Errorf("invalid color: %w", err)
	}
	return doc.SetBackgroundColor(color)
}

// closeParams are the parameters for document.close.
type closeParams struct {
	DocumentID string `json:"documentId"`
}

// addContentParams are the parameters for document.addContent.
type addContentParams struct {
	DocumentID string            `json:"documentId"`
	Content    []json.RawMessage `json:"content"`
}

// addPageBreakParams are the parameters for document.addPageBreak.
type addPageBreakParams struct {
	DocumentID string `json:"documentId"`
}

// paragraphAddParams are the parameters for paragraph.add.
type paragraphAddParams struct {
	DocumentID string `json:"documentId"`
	paragraphItem
}

// paragraphListParams are the parameters for paragraph.list.
type paragraphListParams struct {
	DocumentID string `json:"documentId"`
}

// tableAddParams are the parameters for table.add.
type tableAddParams struct {
	DocumentID string `json:"documentId"`
	tableItem
}

// tableListParams are the parameters for table.list.
type tableListParams struct {
	DocumentID string `json:"documentId"`
	// IncludeText adds each table's cell texts to the listing, row by row.
	// Rows report their actual cells, so ragged tables (merged cells) are
	// represented faithfully rather than padded to columnCount.
	IncludeText bool `json:"includeText,omitempty"`
}

// sectionAddParams are the parameters for section.add.
type sectionAddParams struct {
	DocumentID string `json:"documentId"`
	sectionItem
}

// replaceTextParams are the parameters for document.replaceText.
type replaceTextParams struct {
	DocumentID string `json:"documentId"`
	Find       string `json:"find"`
	Replace    string `json:"replace"`
}

// paragraphSetTextParams are the parameters for paragraph.setText. Index is
// the body-paragraph index as reported by paragraph.list; the embedded
// paragraphItem carries the new content (text or runs) and any style fields
// to apply.
//
// Index is a pointer so an omitted field is distinguishable from an
// explicit 0: this method replaces the paragraph's content, so a client
// that forgets index must not have its request silently resolve to the
// first paragraph.
type paragraphSetTextParams struct {
	DocumentID string `json:"documentId"`
	Index      *int   `json:"index"`
	paragraphItem
}

// paragraphRemoveParams are the parameters for paragraph.remove. Index is
// the body-paragraph index as reported by paragraph.list, not a position in
// Blocks() — the handler maps one to the other internally.
//
// Index is a pointer for the same reason as paragraphSetTextParams.Index: an
// omitted field must be rejected rather than defaulting to 0 and silently
// removing the first paragraph.
type paragraphRemoveParams struct {
	DocumentID string `json:"documentId"`
	Index      *int   `json:"index"`
}

// tableRemoveParams are the parameters for table.remove. Index is the table
// index as reported by table.list, not a position in Blocks().
type tableRemoveParams struct {
	DocumentID string `json:"documentId"`
	Index      *int   `json:"index"`
}

// tableCellRef addresses a single cell, shared by table.getCell and
// table.setCell. Indices follow table.list ordering.
//
// The indices are pointers for the same reason as paragraphSetTextParams.Index:
// an omitted coordinate must be rejected rather than defaulting to 0 and
// silently addressing the first table/row/column.
type tableCellRef struct {
	DocumentID  string `json:"documentId"`
	TableIndex  *int   `json:"tableIndex"`
	RowIndex    *int   `json:"rowIndex"`
	ColumnIndex *int   `json:"columnIndex"`
}

// tableSetCellParams are the parameters for table.setCell. Text is a shortcut
// for a single plain paragraph; Paragraphs carries rich content items.
//
// Both are pointers/slices rather than plain values so that "provided but
// empty" stays distinguishable from "omitted": setCell replaces the cell's
// content, so `"text": ""` and `"paragraphs": []` are meaningful requests to
// empty it, while omitting both is a request with no content at all and is
// rejected rather than silently wiping the cell.
type tableSetCellParams struct {
	tableCellRef
	Text       *string           `json:"text,omitempty"`
	Paragraphs []json.RawMessage `json:"paragraphs,omitempty"`
}

// applyPatchParams are the parameters for document.applyPatch.
type applyPatchParams struct {
	DocumentID string            `json:"documentId"`
	Operations []json.RawMessage `json:"operations"`
}

// patchOperation represents a single operation within document.applyPatch.
type patchOperation struct {
	Op string `json:"op"`
}

// templateInspectParams are the parameters for template.inspect.
type templateInspectParams struct {
	DocumentID     string `json:"documentId"`
	OpenDelimiter  string `json:"openDelimiter,omitempty"`
	CloseDelimiter string `json:"closeDelimiter,omitempty"`
}

// templateRenderParams are the parameters for template.render.
type templateRenderParams struct {
	DocumentID     string            `json:"documentId"`
	Data           map[string]string `json:"data"`
	StrictMode     bool              `json:"strictMode,omitempty"`
	OpenDelimiter  string            `json:"openDelimiter,omitempty"`
	CloseDelimiter string            `json:"closeDelimiter,omitempty"`
}

// batchRequest is a single request inside a system.batch call.
type batchRequest struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

// batchParams are the parameters for system.batch.
type batchParams struct {
	Requests []batchRequest `json:"requests"`
}

// ─── Content item types ──────────────────────────────────────────────────────

// contentItem is a generic content item with a type discriminator.
type contentItem struct {
	Type string `json:"type"`
}

// paragraphItem represents a paragraph content item.
type paragraphItem struct {
	Type          string          `json:"type"`
	Text          string          `json:"text,omitempty"`
	Runs          []runItem       `json:"runs,omitempty"`
	Style         string          `json:"style,omitempty"`
	Alignment     string          `json:"alignment,omitempty"`
	SpacingBefore *int            `json:"spacingBefore,omitempty"`
	SpacingAfter  *int            `json:"spacingAfter,omitempty"`
	LineSpacing   *lineSpacingDef `json:"lineSpacing,omitempty"`
	Indent        *indentDef      `json:"indent,omitempty"`
	Numbering     *numberingDef   `json:"numbering,omitempty"`
	Borders       *paraBodersDef  `json:"borders,omitempty"`
}

// runItem represents a text run within a paragraph.
type runItem struct {
	Text      string        `json:"text,omitempty"`
	Bold      bool          `json:"bold,omitempty"`
	Italic    bool          `json:"italic,omitempty"`
	Underline string        `json:"underline,omitempty"`
	Strike    bool          `json:"strike,omitempty"`
	Color     string        `json:"color,omitempty"`    // hex string
	FontSize  int           `json:"fontSize,omitempty"` // in points
	Font      string        `json:"font,omitempty"`
	Highlight string        `json:"highlight,omitempty"`
	VertAlign string        `json:"vertAlign,omitempty"` // "superscript", "subscript", "baseline"
	Hyperlink *hyperlinkDef `json:"hyperlink,omitempty"`
	Field     *fieldDef     `json:"field,omitempty"`
	Image     *imageDef     `json:"image,omitempty"`
	Break     string        `json:"break,omitempty"` // "page", "column", "line"
}

// hyperlinkDef defines a hyperlink.
type hyperlinkDef struct {
	URL         string `json:"url"`
	DisplayText string `json:"displayText,omitempty"`
}

// fieldDef defines a document field.
type fieldDef struct {
	Type    string            `json:"type"`              // "pageNumber", "pageCount", "toc", "hyperlink", "styleRef"
	URL     string            `json:"url,omitempty"`     // for hyperlink fields
	Display string            `json:"display,omitempty"` // for hyperlink fields
	Style   string            `json:"style,omitempty"`   // for styleRef fields
	Options map[string]string `json:"options,omitempty"` // for TOC fields
}

// imageDef defines an image in a run.
type imageDef struct {
	Path     string `json:"path,omitempty"`
	Base64   string `json:"base64,omitempty"`
	Format   string `json:"format,omitempty"` // "png", "jpeg", etc.
	WidthPx  int    `json:"widthPx,omitempty"`
	HeightPx int    `json:"heightPx,omitempty"`
}

// tableItem represents a table content item.
type tableItem struct {
	Type      string         `json:"type"`
	Rows      []tableRowDef  `json:"rows,omitempty"`
	Alignment string         `json:"alignment,omitempty"`
	Style     string         `json:"style,omitempty"`
	Width     *tableWidthDef `json:"width,omitempty"`
}

// tableRowDef represents a table row.
type tableRowDef struct {
	Height int            `json:"height,omitempty"` // in twips
	Cells  []tableCellDef `json:"cells,omitempty"`
}

// tableCellDef represents a table cell.
type tableCellDef struct {
	Paragraphs        []json.RawMessage `json:"paragraphs,omitempty"`
	Width             int               `json:"width,omitempty"`
	VerticalAlignment string            `json:"verticalAlignment,omitempty"`
	Borders           *tableBordersDef  `json:"borders,omitempty"`
	Shading           string            `json:"shading,omitempty"` // hex color
	GridSpan          int               `json:"gridSpan,omitempty"`
}

// tableWidthDef represents table width.
type tableWidthDef struct {
	Type  string `json:"type,omitempty"` // "auto", "dxa", "pct"
	Value int    `json:"value,omitempty"`
}

// tableBordersDef represents table cell borders.
type tableBordersDef struct {
	Top    *borderStyleDef `json:"top,omitempty"`
	Left   *borderStyleDef `json:"left,omitempty"`
	Bottom *borderStyleDef `json:"bottom,omitempty"`
	Right  *borderStyleDef `json:"right,omitempty"`
}

// borderStyleDef represents a border style.
type borderStyleDef struct {
	Style string `json:"style,omitempty"` // "none", "single", "dotted", etc.
	Width int    `json:"width,omitempty"` // in eighths of a point
	Color string `json:"color,omitempty"` // hex string
}

// sectionItem represents a section content item.
type sectionItem struct {
	Type        string                       `json:"type"`
	PageSize    interface{}                  `json:"pageSize,omitempty"`    // string or object
	Margins     interface{}                  `json:"margins,omitempty"`     // string or object
	Orientation string                       `json:"orientation,omitempty"` // "portrait" | "landscape"
	Columns     int                          `json:"columns,omitempty"`
	BreakType   string                       `json:"breakType,omitempty"` // "nextPage", "continuous", "evenPage", "oddPage"
	Headers     map[string][]json.RawMessage `json:"headers,omitempty"`
	Footers     map[string][]json.RawMessage `json:"footers,omitempty"`

	LineNumbering *lineNumberingDef `json:"lineNumbering,omitempty"`
}

// lineSpacingDef defines line spacing.
type lineSpacingDef struct {
	Rule  string `json:"rule,omitempty"`  // "auto", "exact", "atLeast"
	Value int    `json:"value,omitempty"` // in twips
}

// indentDef defines paragraph indentation. Each field is a pointer so a
// caller can set one side explicitly (including to 0, overriding a style's
// own value on just that side) without touching the other three — see
// domain.Paragraph.SetIndentLeft/Right/FirstLine/Hanging.
type indentDef struct {
	Left      *int `json:"left,omitempty"`
	Right     *int `json:"right,omitempty"`
	FirstLine *int `json:"firstLine,omitempty"`
	Hanging   *int `json:"hanging,omitempty"`
}

// listItem represents a bulleted or numbered list content item. Each list
// item starts a new list, so a decimal list starts at 1.
type listItem struct {
	Type  string          `json:"type"`
	Kind  string          `json:"kind,omitempty"` // "bullet" (default) or "decimal"
	Items []listEntryItem `json:"items"`
}

// listEntryItem is one item of a list: a paragraph plus its nesting level.
type listEntryItem struct {
	paragraphItem
	Level int `json:"level,omitempty"`
}

// numberingDef defines a numbering reference.
type numberingDef struct {
	ID    int `json:"id"`
	Level int `json:"level"`
}

// paraBodersDef defines paragraph borders.
type paraBodersDef struct {
	Top    *borderStyleDef `json:"top,omitempty"`
	Bottom *borderStyleDef `json:"bottom,omitempty"`
	Left   *borderStyleDef `json:"left,omitempty"`
	Right  *borderStyleDef `json:"right,omitempty"`
}

// ─── Handlers ────────────────────────────────────────────────────────────────

func (s *server) handleCreate(req *Request) Response {
	const op = "document.create"

	var params createParams
	raw := req.Params
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		raw = []byte("{}")
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, "invalid params: "+err.Error(), op)
	}

	doc := docx.NewDocument()

	// Apply options
	if params.Options != nil {
		if rpcErr := applyDocOptions(doc, params.Options); rpcErr != nil {
			rpcErr.Operation = op
			return Response{ID: req.ID, Error: rpcErr}
		}
	}

	// Apply content
	if err := applyContent(doc, params.Content); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, err.Error(), op)
	}

	docID := s.storeDoc(doc)
	result, rpcErr := serializeOutput(doc, params.Output, params.FilePath, docID)
	if rpcErr != nil {
		rpcErr.Operation = op
		return Response{ID: req.ID, Error: rpcErr}
	}
	return Response{ID: req.ID, Result: result}
}

func (s *server) handleOpen(req *Request) Response {
	const op = "document.open"

	var params openParams
	raw := req.Params
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		raw = []byte("{}")
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, "invalid params: "+err.Error(), op)
	}

	var doc domain.Document
	var err error
	openOpts := params.Limits.options()

	switch {
	case params.FilePath != "":
		doc, err = docx.OpenDocument(params.FilePath, openOpts...)
	case params.Base64 != "":
		data, decErr := base64.StdEncoding.DecodeString(params.Base64)
		if decErr != nil {
			return errorResponse(req.ID, errors.ErrCodeValidation, "invalid base64: "+decErr.Error(), op)
		}
		doc, err = docx.OpenDocumentFromBytes(data, openOpts...)
	default:
		return errorResponse(req.ID, errors.ErrCodeValidation, "filePath or base64 is required", op)
	}

	if err != nil {
		code := errors.ErrCodeIO
		if stderrors.Is(err, &errors.DocxError{Code: errors.ErrCodeLimitExceeded}) {
			code = errors.ErrCodeLimitExceeded
		}
		return errorResponse(req.ID, code, err.Error(), op)
	}

	docID := s.storeDoc(doc)
	return Response{ID: req.ID, Result: map[string]interface{}{
		"documentId": docID,
	}}
}

func (s *server) handleSave(req *Request) Response {
	const op = "document.save"

	var params saveParams
	raw := req.Params
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		raw = []byte("{}")
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, "invalid params: "+err.Error(), op)
	}

	doc, ok := s.getDoc(params.DocumentID)
	if !ok {
		return errorResponse(req.ID, errors.ErrCodeNotFound,
			fmt.Sprintf("document %q not found", params.DocumentID), op)
	}

	result, rpcErr := serializeOutput(doc, params.Output, params.FilePath, params.DocumentID)
	if rpcErr != nil {
		rpcErr.Operation = op
		return Response{ID: req.ID, Error: rpcErr}
	}
	return Response{ID: req.ID, Result: result}
}

func (s *server) handleValidate(req *Request) Response {
	const op = "document.validate"

	var params validateParams
	raw := req.Params
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		raw = []byte("{}")
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, "invalid params: "+err.Error(), op)
	}

	doc, ok := s.getDoc(params.DocumentID)
	if !ok {
		return errorResponse(req.ID, errors.ErrCodeNotFound,
			fmt.Sprintf("document %q not found", params.DocumentID), op)
	}

	if err := doc.Validate(); err != nil {
		return Response{ID: req.ID, Result: map[string]interface{}{
			"valid":   false,
			"message": err.Error(),
		}}
	}
	return Response{ID: req.ID, Result: map[string]interface{}{
		"valid": true,
	}}
}

func (s *server) handleInspect(req *Request) Response {
	const op = "document.inspect"

	var params inspectParams
	raw := req.Params
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		raw = []byte("{}")
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, "invalid params: "+err.Error(), op)
	}

	doc, ok := s.getDoc(params.DocumentID)
	if !ok {
		return errorResponse(req.ID, errors.ErrCodeNotFound,
			fmt.Sprintf("document %q not found", params.DocumentID), op)
	}

	paragraphs := doc.Paragraphs()
	tables := doc.Tables()

	texts := make([]string, 0, len(paragraphs))
	for _, p := range paragraphs {
		if t := p.Text(); t != "" {
			texts = append(texts, t)
		}
	}

	result := map[string]interface{}{
		"paragraphCount": len(paragraphs),
		"tableCount":     len(tables),
		"text":           texts,
	}

	if meta := doc.Metadata(); meta != nil {
		result["metadata"] = map[string]interface{}{
			"title":       meta.Title,
			"subject":     meta.Subject,
			"creator":     meta.Creator,
			"description": meta.Description,
			"keywords":    meta.Keywords,
			"created":     meta.Created,
			"modified":    meta.Modified,
		}
	}

	if bgColor, hasBg := doc.BackgroundColor(); hasBg {
		result["backgroundColor"] = fmt.Sprintf("#%02X%02X%02X", bgColor.R, bgColor.G, bgColor.B)
	}

	if lang := doc.Language(); lang != nil {
		result["language"] = map[string]interface{}{
			"val":      lang.Val,
			"eastAsia": lang.EastAsia,
			"bidi":     lang.Bidi,
		}
	}

	return Response{ID: req.ID, Result: result}
}

func (s *server) handleSetMetadata(req *Request) Response {
	const op = "document.setMetadata"

	var params setMetadataParams
	raw := req.Params
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		raw = []byte("{}")
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, "invalid params: "+err.Error(), op)
	}

	doc, ok := s.getDoc(params.DocumentID)
	if !ok {
		return errorResponse(req.ID, errors.ErrCodeNotFound,
			fmt.Sprintf("document %q not found", params.DocumentID), op)
	}

	if err := doc.SetMetadata(metadataFromFields(params.metadataFields)); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, err.Error(), op)
	}

	return Response{ID: req.ID, Result: map[string]interface{}{"ok": true}}
}

// handleSetLanguage sets the document's default proofing language. Note:
// SetLanguage rejects documents opened via document.open (round-trip guard —
// see domain.Document.SetLanguage), so this only works on documents created
// via document.create. document.inspect reports the language of an opened
// document regardless, since the reader hydrates it separately.
func (s *server) handleSetLanguage(req *Request) Response {
	const op = "document.setLanguage"

	var params setLanguageParams
	raw := req.Params
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		raw = []byte("{}")
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, "invalid params: "+err.Error(), op)
	}

	doc, ok := s.getDoc(params.DocumentID)
	if !ok {
		return errorResponse(req.ID, errors.ErrCodeNotFound,
			fmt.Sprintf("document %q not found", params.DocumentID), op)
	}

	if err := doc.SetLanguage(languageFromFields(params.languageFields)); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, err.Error(), op)
	}

	return Response{ID: req.ID, Result: map[string]interface{}{"ok": true}}
}

func (s *server) handleSetBackgroundColor(req *Request) Response {
	const op = "document.setBackgroundColor"

	var params setBackgroundColorParams
	raw := req.Params
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		raw = []byte("{}")
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, "invalid params: "+err.Error(), op)
	}

	doc, ok := s.getDoc(params.DocumentID)
	if !ok {
		return errorResponse(req.ID, errors.ErrCodeNotFound,
			fmt.Sprintf("document %q not found", params.DocumentID), op)
	}

	if err := applyBackgroundColor(doc, params.Color); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, err.Error(), op)
	}

	return Response{ID: req.ID, Result: map[string]interface{}{"ok": true}}
}

// ─── Mutation handlers ────────────────────────────────────────────────────────

func (s *server) handleAddContent(req *Request) Response {
	const op = "document.addContent"

	var params addContentParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, "invalid params: "+err.Error(), op)
	}

	doc, ok := s.getDoc(params.DocumentID)
	if !ok {
		return errorResponse(req.ID, errors.ErrCodeNotFound,
			fmt.Sprintf("document %q not found", params.DocumentID), op)
	}

	if len(params.Content) == 0 {
		return errorResponse(req.ID, errors.ErrCodeValidation, "content array is required and must not be empty", op)
	}

	if err := applyContent(doc, params.Content); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, err.Error(), op)
	}

	return Response{ID: req.ID, Result: map[string]interface{}{"ok": true}}
}

func (s *server) handleAddPageBreak(req *Request) Response {
	const op = "document.addPageBreak"

	var params addPageBreakParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, "invalid params: "+err.Error(), op)
	}

	doc, ok := s.getDoc(params.DocumentID)
	if !ok {
		return errorResponse(req.ID, errors.ErrCodeNotFound,
			fmt.Sprintf("document %q not found", params.DocumentID), op)
	}

	if err := doc.AddPageBreak(); err != nil {
		return errorResponse(req.ID, errors.ErrCodeInternal, err.Error(), op)
	}

	return Response{ID: req.ID, Result: map[string]interface{}{"ok": true}}
}

func (s *server) handleParagraphAdd(req *Request) Response {
	const op = "paragraph.add"

	var params paragraphAddParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, "invalid params: "+err.Error(), op)
	}

	doc, ok := s.getDoc(params.DocumentID)
	if !ok {
		return errorResponse(req.ID, errors.ErrCodeNotFound,
			fmt.Sprintf("document %q not found", params.DocumentID), op)
	}

	// Validate before touching the document: applyParagraph can fail partway
	// through (e.g. a field constructor rejecting a quote), which would
	// otherwise leave a stray, half-populated paragraph appended to doc.
	if err := validateParagraphItem(params.paragraphItem); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, err.Error(), op)
	}

	para, err := doc.AddParagraph()
	if err != nil {
		return errorResponse(req.ID, errors.ErrCodeInternal, "failed to add paragraph: "+err.Error(), op)
	}

	if err := applyParagraph(para, params.paragraphItem); err != nil {
		return errorResponse(req.ID, errors.ErrCodeInternal,
			"applying validated paragraph: "+err.Error(), op)
	}

	index := len(doc.Paragraphs()) - 1
	return Response{ID: req.ID, Result: map[string]interface{}{
		"ok":    true,
		"index": index,
	}}
}

func (s *server) handleParagraphList(req *Request) Response {
	const op = "paragraph.list"

	var params paragraphListParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, "invalid params: "+err.Error(), op)
	}

	doc, ok := s.getDoc(params.DocumentID)
	if !ok {
		return errorResponse(req.ID, errors.ErrCodeNotFound,
			fmt.Sprintf("document %q not found", params.DocumentID), op)
	}

	paragraphs := doc.Paragraphs()
	listItems := make(map[domain.Paragraph]domain.ListItem)
	for _, li := range doc.ListItems() {
		listItems[li.Paragraph] = li
	}
	items := make([]map[string]interface{}, 0, len(paragraphs))
	for i, p := range paragraphs {
		item := map[string]interface{}{
			"index": i,
			"text":  p.Text(),
		}
		if s := p.Style(); s != nil && s.Name() != "" {
			item["style"] = s.Name()
		}
		if li, ok := listItems[p]; ok {
			item["list"] = map[string]interface{}{
				"numId":     li.Numbering.ID,
				"level":     li.Numbering.Level,
				"format":    li.Level.Format,
				"label":     li.Label,
				"fromStyle": li.FromStyle,
			}
		}
		items = append(items, item)
	}

	return Response{ID: req.ID, Result: map[string]interface{}{
		"paragraphs": items,
		"count":      len(items),
	}}
}

func (s *server) handleTableAdd(req *Request) Response {
	const op = "table.add"

	var params tableAddParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, "invalid params: "+err.Error(), op)
	}

	doc, ok := s.getDoc(params.DocumentID)
	if !ok {
		return errorResponse(req.ID, errors.ErrCodeNotFound,
			fmt.Sprintf("document %q not found", params.DocumentID), op)
	}

	// applyTable adds nothing for a table without rows or without cells, and
	// the index reported below is that of the last table in the document, so
	// such a request would be answered with ok=true and the index of a
	// different table (or -1). Reject it instead.
	if !tableItemHasCells(params.tableItem) {
		return errorResponse(req.ID, errors.ErrCodeValidation,
			"rows must contain at least one row with at least one cell", op)
	}

	// Validate against a scratch document before touching doc: applyTable
	// can fail partway through a multi-row, multi-cell table (e.g. a field
	// constructor rejecting a quote in some cell), which would otherwise
	// leave a stray, half-populated table appended to doc.
	if err := applyTable(docx.NewDocument(), params.tableItem); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, err.Error(), op)
	}

	if err := applyTable(doc, params.tableItem); err != nil {
		return errorResponse(req.ID, errors.ErrCodeInternal,
			"applying validated table: "+err.Error(), op)
	}

	index := len(doc.Tables()) - 1
	return Response{ID: req.ID, Result: map[string]interface{}{
		"ok":    true,
		"index": index,
	}}
}

func (s *server) handleTableList(req *Request) Response {
	const op = "table.list"

	var params tableListParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, "invalid params: "+err.Error(), op)
	}

	doc, ok := s.getDoc(params.DocumentID)
	if !ok {
		return errorResponse(req.ID, errors.ErrCodeNotFound,
			fmt.Sprintf("document %q not found", params.DocumentID), op)
	}

	tables := doc.Tables()
	items := make([]map[string]interface{}, 0, len(tables))
	for i, t := range tables {
		item := map[string]interface{}{
			"index":   i,
			"rows":    t.RowCount(),
			"columns": t.ColumnCount(),
		}
		if params.IncludeText {
			rows := t.Rows()
			cellRows := make([][]string, 0, len(rows))
			for _, row := range rows {
				cells := row.Cells()
				texts := make([]string, 0, len(cells))
				for _, cell := range cells {
					paragraphs := cell.Paragraphs()
					pTexts := make([]string, 0, len(paragraphs))
					for _, p := range paragraphs {
						pTexts = append(pTexts, p.Text())
					}
					texts = append(texts, strings.Join(pTexts, "\n"))
				}
				cellRows = append(cellRows, texts)
			}
			item["cells"] = cellRows
		}
		items = append(items, item)
	}

	return Response{ID: req.ID, Result: map[string]interface{}{
		"tables": items,
		"count":  len(items),
	}}
}

func (s *server) handleReplaceText(req *Request) Response {
	const op = "document.replaceText"

	var params replaceTextParams
	if err := decodeStrict(req.Params, &params); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, "invalid params: "+err.Error(), op)
	}

	doc, ok := s.getDoc(params.DocumentID)
	if !ok {
		return errorResponse(req.ID, errors.ErrCodeNotFound,
			fmt.Sprintf("document %q not found", params.DocumentID), op)
	}

	if params.Find == "" {
		return errorResponse(req.ID, errors.ErrCodeValidation, "find is required and must not be empty", op)
	}

	result, err := template.ReplaceText(doc, params.Find, params.Replace)
	if err != nil {
		return errorResponse(req.ID, errors.ErrCodeInternal, "replace failed: "+err.Error(), op)
	}

	return Response{ID: req.ID, Result: map[string]interface{}{
		"replaced": result.Replaced,
		"skipped":  result.Skipped,
	}}
}

func (s *server) handleParagraphSetText(req *Request) Response {
	const op = "paragraph.setText"

	var params paragraphSetTextParams
	if err := decodeStrict(req.Params, &params); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, "invalid params: "+err.Error(), op)
	}
	if params.Index == nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, "index is required", op)
	}

	doc, ok := s.getDoc(params.DocumentID)
	if !ok {
		return errorResponse(req.ID, errors.ErrCodeNotFound,
			fmt.Sprintf("document %q not found", params.DocumentID), op)
	}

	paragraphs := doc.Paragraphs()
	index := *params.Index
	if index < 0 || index >= len(paragraphs) {
		return errorResponse(req.ID, errors.ErrCodeValidation,
			fmt.Sprintf("paragraph index %d out of range (document has %d paragraphs)",
				index, len(paragraphs)), op)
	}

	// Validate before clearing: this method replaces the paragraph's content,
	// so rejecting the request after ClearRuns would leave the caller with an
	// error response and an emptied paragraph.
	if err := validateParagraphItem(params.paragraphItem); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, err.Error(), op)
	}

	para := paragraphs[index]
	para.ClearRuns()
	if err := applyParagraph(para, params.paragraphItem); err != nil {
		return errorResponse(req.ID, errors.ErrCodeInternal,
			"applying validated paragraph: "+err.Error(), op)
	}

	return Response{ID: req.ID, Result: map[string]interface{}{
		"ok":    true,
		"index": index,
	}}
}

func (s *server) handleParagraphRemove(req *Request) Response {
	const op = "paragraph.remove"

	var params paragraphRemoveParams
	if err := decodeStrict(req.Params, &params); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, "invalid params: "+err.Error(), op)
	}
	if params.Index == nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, "index is required", op)
	}

	doc, ok := s.getDoc(params.DocumentID)
	if !ok {
		return errorResponse(req.ID, errors.ErrCodeNotFound,
			fmt.Sprintf("document %q not found", params.DocumentID), op)
	}

	paragraphs := doc.Paragraphs()
	index := *params.Index
	if index < 0 || index >= len(paragraphs) {
		return errorResponse(req.ID, errors.ErrCodeValidation,
			fmt.Sprintf("paragraph index %d out of range (document has %d paragraphs)",
				index, len(paragraphs)), op)
	}

	// paragraph.list (and this method's index) address doc.Paragraphs(), but
	// RemoveBlock addresses doc.Blocks(), a different slice that also
	// includes tables and section breaks. Resolve the target paragraph to
	// its position in Blocks() by identity before removing it.
	blockIndex, found := blockIndexForParagraph(doc, paragraphs[index])
	if !found {
		return errorResponse(req.ID, errors.ErrCodeInternal,
			fmt.Sprintf("paragraph %d is not a removable top-level block", index), op)
	}

	if err := doc.RemoveBlock(blockIndex); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, err.Error(), op)
	}

	return Response{ID: req.ID, Result: map[string]interface{}{
		"ok":    true,
		"index": index,
	}}
}

// blockIndexForParagraph returns the index into doc.Blocks() of the block
// wrapping p, matched by identity — the same comparison RemoveBlock itself
// uses internally. paragraph.list and paragraph.remove address
// doc.Paragraphs(), a different slice from doc.Blocks(), so the two must be
// reconciled before calling RemoveBlock. The second result is false if p is
// not found among the top-level blocks (not currently reachable through the
// public API, since every paragraph in Paragraphs() is also a block, but
// checked defensively rather than assumed).
func blockIndexForParagraph(doc domain.Document, p domain.Paragraph) (int, bool) {
	for i, b := range doc.Blocks() {
		if b.Paragraph == p {
			return i, true
		}
	}
	return -1, false
}

// blockIndexForTable returns the index into doc.Blocks() of the block
// wrapping t, matched by identity. See blockIndexForParagraph.
func blockIndexForTable(doc domain.Document, t domain.Table) (int, bool) {
	for i, b := range doc.Blocks() {
		if b.Table == t {
			return i, true
		}
	}
	return -1, false
}

// decodeStrict decodes data into v, rejecting a literal null and any field v
// does not declare. Plain json.Unmarshal accepts both silently: a misspelled
// field name or a null array element would otherwise decode to a zero value
// indistinguishable from a deliberately minimal request, which for
// paragraph.setText and table.setCell means content gets silently cleared
// instead of the request being rejected.
func decodeStrict(data []byte, v interface{}) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return fmt.Errorf("must not be null")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

// validateParagraphItem reports whether applyParagraph would accept item,
// without touching the caller's document: it applies the item to a scratch
// paragraph in a throwaway document and reports the outcome.
//
// paragraph.setText and table.setCell both clear existing content before
// writing, so an item that turns out to be invalid has to be caught before
// anything is destroyed. applyParagraph ignores failures from styling setters
// (SetStyle, SetAlignment and friends are all discarded with _), so the only
// errors this can surface come from AddRun/SetText and from hyperlink, field,
// and image items — none of which depend on the target document's own styles,
// so a scratch document gives the same verdict as the real one.
func validateParagraphItem(item paragraphItem) error {
	scratch := docx.NewDocument()
	para, err := scratch.AddParagraph()
	if err != nil {
		return err
	}
	return applyParagraph(para, item)
}

// resolveCell resolves a tableCellRef to a cell, with range-checked indices.
func resolveCell(doc domain.Document, ref tableCellRef) (domain.TableCell, error) {
	if ref.TableIndex == nil || ref.RowIndex == nil || ref.ColumnIndex == nil {
		return nil, fmt.Errorf("tableIndex, rowIndex, and columnIndex are all required")
	}
	tableIndex, rowIndex, columnIndex := *ref.TableIndex, *ref.RowIndex, *ref.ColumnIndex

	tables := doc.Tables()
	if tableIndex < 0 || tableIndex >= len(tables) {
		return nil, fmt.Errorf("table index %d out of range (document has %d tables)",
			tableIndex, len(tables))
	}
	row, err := tables[tableIndex].Row(rowIndex)
	if err != nil {
		return nil, fmt.Errorf("row %d: %w", rowIndex, err)
	}
	cell, err := row.Cell(columnIndex)
	if err != nil {
		return nil, fmt.Errorf("column %d: %w", columnIndex, err)
	}
	return cell, nil
}

func (s *server) handleTableGetCell(req *Request) Response {
	const op = "table.getCell"

	var params tableCellRef
	if err := decodeStrict(req.Params, &params); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, "invalid params: "+err.Error(), op)
	}

	doc, ok := s.getDoc(params.DocumentID)
	if !ok {
		return errorResponse(req.ID, errors.ErrCodeNotFound,
			fmt.Sprintf("document %q not found", params.DocumentID), op)
	}

	cell, err := resolveCell(doc, params)
	if err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, err.Error(), op)
	}

	paragraphs := cell.Paragraphs()
	texts := make([]string, 0, len(paragraphs))
	for _, p := range paragraphs {
		texts = append(texts, p.Text())
	}

	return Response{ID: req.ID, Result: map[string]interface{}{
		"text":           strings.Join(texts, "\n"),
		"paragraphs":     texts,
		"paragraphCount": len(paragraphs),
	}}
}

func (s *server) handleTableSetCell(req *Request) Response {
	const op = "table.setCell"

	var params tableSetCellParams
	if err := decodeStrict(req.Params, &params); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, "invalid params: "+err.Error(), op)
	}

	doc, ok := s.getDoc(params.DocumentID)
	if !ok {
		return errorResponse(req.ID, errors.ErrCodeNotFound,
			fmt.Sprintf("document %q not found", params.DocumentID), op)
	}

	if params.Text != nil && params.Paragraphs != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation,
			"provide either text or paragraphs, not both", op)
	}
	if params.Text == nil && params.Paragraphs == nil {
		return errorResponse(req.ID, errors.ErrCodeValidation,
			"provide either text or paragraphs; to empty the cell pass an empty paragraphs array", op)
	}

	cell, err := resolveCell(doc, params.tableCellRef)
	if err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, err.Error(), op)
	}

	// A cell swallowed by a horizontal merge is never serialized, so writing
	// to it would report success and then silently drop the content on save.
	// Point the caller at the leading cell of the merged region instead.
	if cell.IsHorizontallyMergedContinuation() {
		return errorResponse(req.ID, errors.ErrCodeValidation,
			fmt.Sprintf("cell (%d,%d) is covered by a horizontal merge and is not written to the document; "+
				"target the leading cell of the merged region instead",
				*params.RowIndex, *params.ColumnIndex), op)
	}

	// A vertical-merge continuation cell is serialized, but Word ignores its
	// content and renders the vMerge-restart cell above it instead — writing
	// here would report success while remaining invisible.
	if cell.VMerge() == domain.VMergeContinue {
		return errorResponse(req.ID, errors.ErrCodeValidation,
			fmt.Sprintf("cell (%d,%d) is a continuation of a vertical merge and its content is not displayed; "+
				"target the topmost cell of the merged region instead",
				*params.RowIndex, *params.ColumnIndex), op)
	}

	rawItems := params.Paragraphs
	if params.Text != nil {
		item, err := json.Marshal(paragraphItem{Text: *params.Text})
		if err != nil {
			return errorResponse(req.ID, errors.ErrCodeInternal, "encoding text item: "+err.Error(), op)
		}
		rawItems = []json.RawMessage{item}
	}

	// Decode and validate every item before touching the cell. Writing the
	// content clears what is already there, so a request that turns out to
	// be invalid halfway through would otherwise destroy the cell's original
	// content and still return an error.
	items := make([]paragraphItem, 0, len(rawItems))
	for i, raw := range rawItems {
		var pItem paragraphItem
		if err := decodeStrict(raw, &pItem); err != nil {
			return errorResponse(req.ID, errors.ErrCodeValidation,
				fmt.Sprintf("invalid paragraph at index %d: %v", i, err), op)
		}
		if err := validateParagraphItem(pItem); err != nil {
			return errorResponse(req.ID, errors.ErrCodeValidation,
				fmt.Sprintf("invalid paragraph at index %d: %v", i, err), op)
		}
		items = append(items, pItem)
	}

	// Replace the cell's content: reuse existing paragraph slots for as many
	// items as there are, remove any trailing paragraphs the new content
	// doesn't need, and append new paragraphs for any overflow.
	// paragraphCount in the result always matches len(items).
	existing := cell.Paragraphs()
	for i := len(existing); i > len(items); i-- {
		if err := cell.RemoveParagraph(i - 1); err != nil {
			return errorResponse(req.ID, errors.ErrCodeInternal, "failed to remove paragraph: "+err.Error(), op)
		}
	}
	if len(items) < len(existing) {
		existing = existing[:len(items)]
	}
	for _, p := range existing {
		p.ClearRuns()
	}
	for i, pItem := range items {
		var para domain.Paragraph
		if i < len(existing) {
			para = existing[i]
		} else {
			para, err = cell.AddParagraph()
			if err != nil {
				return errorResponse(req.ID, errors.ErrCodeInternal, "failed to add paragraph: "+err.Error(), op)
			}
		}
		if err := applyParagraph(para, pItem); err != nil {
			return errorResponse(req.ID, errors.ErrCodeInternal,
				fmt.Sprintf("applying validated paragraph %d: %v", i, err), op)
		}
	}

	return Response{ID: req.ID, Result: map[string]interface{}{
		"ok":             true,
		"paragraphCount": len(cell.Paragraphs()),
	}}
}

func (s *server) handleTableRemove(req *Request) Response {
	const op = "table.remove"

	var params tableRemoveParams
	if err := decodeStrict(req.Params, &params); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, "invalid params: "+err.Error(), op)
	}
	if params.Index == nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, "index is required", op)
	}

	doc, ok := s.getDoc(params.DocumentID)
	if !ok {
		return errorResponse(req.ID, errors.ErrCodeNotFound,
			fmt.Sprintf("document %q not found", params.DocumentID), op)
	}

	tables := doc.Tables()
	index := *params.Index
	if index < 0 || index >= len(tables) {
		return errorResponse(req.ID, errors.ErrCodeValidation,
			fmt.Sprintf("table index %d out of range (document has %d tables)",
				index, len(tables)), op)
	}

	blockIndex, found := blockIndexForTable(doc, tables[index])
	if !found {
		return errorResponse(req.ID, errors.ErrCodeInternal,
			fmt.Sprintf("table %d is not a removable top-level block", index), op)
	}

	if err := doc.RemoveBlock(blockIndex); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, err.Error(), op)
	}

	return Response{ID: req.ID, Result: map[string]interface{}{
		"ok":    true,
		"index": index,
	}}
}

func (s *server) handleSectionAdd(req *Request) Response {
	const op = "section.add"

	var params sectionAddParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, "invalid params: "+err.Error(), op)
	}

	doc, ok := s.getDoc(params.DocumentID)
	if !ok {
		return errorResponse(req.ID, errors.ErrCodeNotFound,
			fmt.Sprintf("document %q not found", params.DocumentID), op)
	}

	if err := applySection(doc, params.sectionItem); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, err.Error(), op)
	}

	index := len(doc.Sections()) - 1
	return Response{ID: req.ID, Result: map[string]interface{}{
		"ok":    true,
		"index": index,
	}}
}

func (s *server) handleClose(req *Request) Response {
	const op = "document.close"

	var params closeParams
	raw := req.Params
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		raw = []byte("{}")
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, "invalid params: "+err.Error(), op)
	}

	if params.DocumentID == "" {
		return errorResponse(req.ID, errors.ErrCodeValidation, "documentId is required", op)
	}

	if !s.removeDoc(params.DocumentID) {
		return errorResponse(req.ID, errors.ErrCodeNotFound,
			fmt.Sprintf("document %q not found", params.DocumentID), op)
	}

	return Response{ID: req.ID, Result: map[string]interface{}{"ok": true}}
}

// ─── System handlers ──────────────────────────────────────────────────────────

func (s *server) handleSystemPing(req *Request) Response {
	return Response{ID: req.ID, Result: map[string]interface{}{
		"status": "ok",
	}}
}

func (s *server) handleSystemVersion(req *Request) Response {
	return Response{ID: req.ID, Result: map[string]interface{}{
		"name":            "docxgo",
		"version":         docx.Version,
		"protocolVersion": ProtocolVersion,
		"goVersion":       runtime.Version(),
		"platform":        runtime.GOOS,
		"arch":            runtime.GOARCH,
	}}
}

func (s *server) handleSystemCapabilities(req *Request) Response {
	return Response{ID: req.ID, Result: capabilitiesMap()}
}

func (s *server) handleSystemBatch(req *Request) Response {
	const op = "system.batch"

	var params batchParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, "invalid params: "+err.Error(), op)
	}

	if len(params.Requests) == 0 {
		return errorResponse(req.ID, errors.ErrCodeValidation, "requests array is required and must not be empty", op)
	}

	results := make([]interface{}, 0, len(params.Requests))
	for i, br := range params.Requests {
		if br.Method == "system.batch" {
			results = append(results, map[string]interface{}{
				"error": map[string]interface{}{
					"code":    errors.ErrCodeValidation,
					"message": "system.batch cannot be nested",
				},
			})
			continue
		}

		subReq := &Request{
			ID:     i + 1,
			Method: br.Method,
			Params: br.Params,
		}
		resp := s.dispatch(subReq)

		if resp.Error != nil {
			results = append(results, map[string]interface{}{
				"error": resp.Error,
			})
		} else {
			results = append(results, map[string]interface{}{
				"result": resp.Result,
			})
		}
	}

	return Response{ID: req.ID, Result: map[string]interface{}{
		"responses": results,
	}}
}

// ─── Template handlers ───────────────────────────────────────────────────────

func (s *server) handleTemplateInspect(req *Request) Response {
	const op = "template.inspect"

	var params templateInspectParams
	raw := req.Params
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		raw = []byte("{}")
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, "invalid params: "+err.Error(), op)
	}

	doc, ok := s.getDoc(params.DocumentID)
	if !ok {
		return errorResponse(req.ID, errors.ErrCodeNotFound,
			fmt.Sprintf("document %q not found", params.DocumentID), op)
	}

	opts := template.DefaultMergeOptions()
	if params.OpenDelimiter != "" {
		opts.OpenDelimiter = params.OpenDelimiter
	}
	if params.CloseDelimiter != "" {
		opts.CloseDelimiter = params.CloseDelimiter
	}
	pattern := template.BuildPattern(opts)
	placeholders := template.FindPlaceholdersCustom(doc, pattern)

	// Build unique names list (preserving first-seen order)
	seen := make(map[string]struct{})
	var names []string
	for _, p := range placeholders {
		if _, ok := seen[p.Name]; !ok {
			seen[p.Name] = struct{}{}
			names = append(names, p.Name)
		}
	}

	// Build detailed locations
	locations := make([]map[string]interface{}, 0, len(placeholders))
	for _, p := range placeholders {
		loc := map[string]interface{}{
			"name":      p.Name,
			"fullMatch": p.FullMatch,
			"location":  locationTypeName(p.Location.Type),
			"paragraph": p.Location.ParagraphIndex,
			"run":       p.Location.RunIndex,
		}
		// TableIndex/RowIndex/CellIndex are only meaningful for table-cell
		// placeholders; for a top-level paragraph, or a plain header/footer
		// paragraph, they're left at their zero value. Gate on
		// Location.InTableCell rather than Location.Type == LocationTableCell:
		// a header/footer table-cell match keeps Type == LocationHeader/
		// LocationFooter (see walkHeaderFooterTables), so checking Type alone
		// would silently drop table/row/cell coordinates for every
		// placeholder found inside a header or footer table.
		if p.Location.InTableCell {
			loc["table"] = p.Location.TableIndex
			loc["row"] = p.Location.RowIndex
			loc["cell"] = p.Location.CellIndex
		}
		locations = append(locations, loc)
	}

	return Response{ID: req.ID, Result: map[string]interface{}{
		"placeholders": names,
		"count":        len(names),
		"occurrences":  len(placeholders),
		"details":      locations,
	}}
}

func (s *server) handleTemplateRender(req *Request) Response {
	const op = "template.render"

	var params templateRenderParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, "invalid params: "+err.Error(), op)
	}

	doc, ok := s.getDoc(params.DocumentID)
	if !ok {
		return errorResponse(req.ID, errors.ErrCodeNotFound,
			fmt.Sprintf("document %q not found", params.DocumentID), op)
	}

	if len(params.Data) == 0 {
		return errorResponse(req.ID, errors.ErrCodeValidation, "data map is required and must not be empty", op)
	}

	opts := template.DefaultMergeOptions()
	opts.StrictMode = params.StrictMode
	if params.OpenDelimiter != "" {
		opts.OpenDelimiter = params.OpenDelimiter
	}
	if params.CloseDelimiter != "" {
		opts.CloseDelimiter = params.CloseDelimiter
	}

	// Validate first. Note: in strict mode, MergeTemplate below already fails
	// hard (TEMPLATE_ERROR) on missing keys before this response is built, so
	// any issue that reaches a successful response here is by construction
	// non-fatal — report all of them as "warning", not their raw
	// ValidationSeverity, to avoid an ok=true response listing "error"
	// severities.
	validationErrors := template.ValidateTemplate(doc, template.MergeData(params.Data), opts)
	var warnings []map[string]interface{}
	for _, ve := range validationErrors {
		warnings = append(warnings, map[string]interface{}{
			"severity": "warning",
			"key":      ve.Key,
			"message":  ve.Message,
		})
	}

	// Perform the merge
	if err := template.MergeTemplate(doc, template.MergeData(params.Data), opts); err != nil {
		return errorResponseWithData(req.ID, "TEMPLATE_ERROR", err.Error(), op, map[string]interface{}{
			"category":  "merge",
			"retryable": false,
		})
	}

	result := map[string]interface{}{
		"ok": true,
	}
	if len(warnings) > 0 {
		result["warnings"] = warnings
	}

	return Response{ID: req.ID, Result: result}
}

// ─── ApplyPatch handler ──────────────────────────────────────────────────────

func (s *server) handleApplyPatch(req *Request) Response {
	const op = "document.applyPatch"

	var params applyPatchParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return errorResponse(req.ID, errors.ErrCodeValidation, "invalid params: "+err.Error(), op)
	}

	doc, ok := s.getDoc(params.DocumentID)
	if !ok {
		return errorResponse(req.ID, errors.ErrCodeNotFound,
			fmt.Sprintf("document %q not found", params.DocumentID), op)
	}

	if len(params.Operations) == 0 {
		return errorResponse(req.ID, errors.ErrCodeValidation, "operations array is required and must not be empty", op)
	}

	applied := 0
	for i, raw := range params.Operations {
		var pOp patchOperation
		if err := json.Unmarshal(raw, &pOp); err != nil {
			return errorResponseWithData(req.ID, errors.ErrCodeValidation,
				fmt.Sprintf("invalid operation at index %d: %v", i, err), op,
				map[string]interface{}{"index": i, "applied": applied})
		}

		switch pOp.Op {
		case "appendParagraph":
			var pItem paragraphItem
			if err := json.Unmarshal(raw, &pItem); err != nil {
				return errorResponseWithData(req.ID, errors.ErrCodeValidation,
					fmt.Sprintf("invalid appendParagraph at index %d: %v", i, err), op,
					map[string]interface{}{"index": i, "applied": applied})
			}
			// Validate first: a failed operation must not leave part of its
			// content in the document.
			if err := validateParagraphItem(pItem); err != nil {
				return errorResponseWithData(req.ID, errors.ErrCodeValidation,
					fmt.Sprintf("failed to apply paragraph at index %d: %v", i, err), op,
					map[string]interface{}{"index": i, "applied": applied})
			}
			para, err := doc.AddParagraph()
			if err != nil {
				return errorResponseWithData(req.ID, errors.ErrCodeInternal,
					fmt.Sprintf("failed to add paragraph at index %d: %v", i, err), op,
					map[string]interface{}{"index": i, "applied": applied})
			}
			if err := applyParagraph(para, pItem); err != nil {
				return errorResponseWithData(req.ID, errors.ErrCodeValidation,
					fmt.Sprintf("failed to apply paragraph at index %d: %v", i, err), op,
					map[string]interface{}{"index": i, "applied": applied})
			}

		case "appendTable":
			var tItem tableItem
			if err := json.Unmarshal(raw, &tItem); err != nil {
				return errorResponseWithData(req.ID, errors.ErrCodeValidation,
					fmt.Sprintf("invalid appendTable at index %d: %v", i, err), op,
					map[string]interface{}{"index": i, "applied": applied})
			}
			if err := applyTable(docx.NewDocument(), tItem); err != nil {
				return errorResponseWithData(req.ID, errors.ErrCodeValidation,
					fmt.Sprintf("failed to apply table at index %d: %v", i, err), op,
					map[string]interface{}{"index": i, "applied": applied})
			}
			if err := applyTable(doc, tItem); err != nil {
				return errorResponseWithData(req.ID, errors.ErrCodeValidation,
					fmt.Sprintf("failed to apply table at index %d: %v", i, err), op,
					map[string]interface{}{"index": i, "applied": applied})
			}

		case "appendSection":
			var sItem sectionItem
			if err := json.Unmarshal(raw, &sItem); err != nil {
				return errorResponseWithData(req.ID, errors.ErrCodeValidation,
					fmt.Sprintf("invalid appendSection at index %d: %v", i, err), op,
					map[string]interface{}{"index": i, "applied": applied})
			}
			if err := applySection(doc, sItem); err != nil {
				return errorResponseWithData(req.ID, errors.ErrCodeValidation,
					fmt.Sprintf("failed to apply section at index %d: %v", i, err), op,
					map[string]interface{}{"index": i, "applied": applied})
			}

		case "appendPageBreak":
			if err := doc.AddPageBreak(); err != nil {
				return errorResponseWithData(req.ID, errors.ErrCodeInternal,
					fmt.Sprintf("failed to add page break at index %d: %v", i, err), op,
					map[string]interface{}{"index": i, "applied": applied})
			}

		case "setMetadata":
			var mp struct {
				Op string `json:"op"`
				metadataFields
			}
			if err := json.Unmarshal(raw, &mp); err != nil {
				return errorResponseWithData(req.ID, errors.ErrCodeValidation,
					fmt.Sprintf("invalid setMetadata at index %d: %v", i, err), op,
					map[string]interface{}{"index": i, "applied": applied})
			}
			if err := doc.SetMetadata(metadataFromFields(mp.metadataFields)); err != nil {
				return errorResponseWithData(req.ID, errors.ErrCodeValidation,
					fmt.Sprintf("failed to set metadata at index %d: %v", i, err), op,
					map[string]interface{}{"index": i, "applied": applied})
			}

		case "setBackgroundColor":
			var bcp struct {
				Op    string `json:"op"`
				Color string `json:"color"`
			}
			if err := json.Unmarshal(raw, &bcp); err != nil {
				return errorResponseWithData(req.ID, errors.ErrCodeValidation,
					fmt.Sprintf("invalid setBackgroundColor at index %d: %v", i, err), op,
					map[string]interface{}{"index": i, "applied": applied})
			}
			if err := applyBackgroundColor(doc, bcp.Color); err != nil {
				return errorResponseWithData(req.ID, errors.ErrCodeValidation,
					fmt.Sprintf("failed to set background color at index %d: %v", i, err), op,
					map[string]interface{}{"index": i, "applied": applied})
			}

		case "setLanguage":
			var lp struct {
				Op string `json:"op"`
				languageFields
			}
			if err := json.Unmarshal(raw, &lp); err != nil {
				return errorResponseWithData(req.ID, errors.ErrCodeValidation,
					fmt.Sprintf("invalid setLanguage at index %d: %v", i, err), op,
					map[string]interface{}{"index": i, "applied": applied})
			}
			if err := doc.SetLanguage(languageFromFields(lp.languageFields)); err != nil {
				return errorResponseWithData(req.ID, errors.ErrCodeValidation,
					fmt.Sprintf("failed to set language at index %d: %v", i, err), op,
					map[string]interface{}{"index": i, "applied": applied})
			}

		default:
			return errorResponseWithData(req.ID, errors.ErrCodeValidation,
				fmt.Sprintf("unknown operation %q at index %d", pOp.Op, i), op,
				map[string]interface{}{"index": i, "op": pOp.Op, "applied": applied})
		}

		applied++
	}

	return Response{ID: req.ID, Result: map[string]interface{}{
		"ok":      true,
		"applied": applied,
	}}
}

// ─── Options application ──────────────────────────────────────────────────────

// applyDocOptions applies document options to a newly created document.
func applyDocOptions(doc domain.Document, opts *docOptions) *RPCError {
	// Metadata
	meta := &domain.Metadata{}
	if opts.Title != "" {
		meta.Title = opts.Title
	}
	if opts.Author != "" {
		meta.Creator = opts.Author
	}
	if opts.Subject != "" {
		meta.Subject = opts.Subject
	}
	if err := doc.SetMetadata(meta); err != nil {
		return &RPCError{Code: errors.ErrCodeValidation, Message: err.Error()}
	}

	// Page size, margins and line numbering on the default section
	if opts.PageSize != nil || opts.Margins != nil || opts.LineNumbering != nil {
		sec, err := doc.DefaultSection()
		if err != nil {
			return &RPCError{Code: errors.ErrCodeInternal, Message: "failed to get default section: " + err.Error()}
		}
		if opts.PageSize != nil {
			if err := sec.SetPageSize(parsePageSize(opts.PageSize)); err != nil {
				return &RPCError{Code: errors.ErrCodeValidation, Message: "failed to set page size: " + err.Error()}
			}
		}
		if opts.Margins != nil {
			if err := sec.SetMargins(parseMargins(opts.Margins)); err != nil {
				return &RPCError{Code: errors.ErrCodeValidation, Message: "failed to set margins: " + err.Error()}
			}
		}
		if opts.LineNumbering != nil {
			if err := applyLineNumbering(sec, opts.LineNumbering); err != nil {
				return &RPCError{Code: errors.ErrCodeValidation, Message: "failed to set line numbering: " + err.Error()}
			}
		}
	}

	// Theme
	if opts.Theme != "" {
		theme := lookupTheme(opts.Theme)
		if theme == nil {
			return &RPCError{
				Code:    errors.ErrCodeValidation,
				Message: fmt.Sprintf("unknown theme: %s", opts.Theme),
			}
		}
		if err := theme.ApplyTo(doc); err != nil {
			return &RPCError{Code: errors.ErrCodeValidation, Message: "theme error: " + err.Error()}
		}
	}

	return nil
}

// lookupTheme returns a themes.Theme by name.
func lookupTheme(name string) themes.Theme {
	switch strings.ToLower(name) {
	case "corporate":
		return themes.Corporate
	case "startup":
		return themes.Startup
	case "modern":
		return themes.Modern
	case "fintech":
		return themes.Fintech
	case "academic":
		return themes.Academic
	case "tech-presentation", "techpresentation":
		return themes.TechPresentation
	case "tech-darkmode", "techdarkmode":
		return themes.TechDarkMode
	}
	return nil
}

// ─── Content application ──────────────────────────────────────────────────────

// applyContent applies every content item to doc. Each item is validated
// against a scratch document first: content items are independent additive
// mutations (each adds a new paragraph, table, or section), so a scratch
// document gives the same verdict as the real one, and validating the whole
// batch up front means a request that turns out to be invalid halfway
// through never leaves the real document with a stray partial item — the
// same failure this guards against as validateParagraphItem does for a
// single paragraph.
func applyContent(doc domain.Document, content []json.RawMessage) error {
	// One shared scratch document for the whole validation pass, not one per
	// item: items are independent additive mutations, so validating item N
	// against a scratch document that already holds items 1..N-1 gives the
	// same verdict as a fresh one would, at roughly half the construction
	// cost for a large batch.
	scratch := docx.NewDocument()
	for _, raw := range content {
		if err := applyContentItem(scratch, raw); err != nil {
			return err
		}
	}
	for _, raw := range content {
		if err := applyContentItem(doc, raw); err != nil {
			return err
		}
	}
	return nil
}

// applyContentItem applies a single content item to doc.
func applyContentItem(doc domain.Document, raw json.RawMessage) error {
	var item contentItem
	if err := json.Unmarshal(raw, &item); err != nil {
		return fmt.Errorf("invalid content item: %w", err)
	}

	switch item.Type {
	case "paragraph":
		var pItem paragraphItem
		if err := json.Unmarshal(raw, &pItem); err != nil {
			return fmt.Errorf("invalid paragraph: %w", err)
		}
		para, err := doc.AddParagraph()
		if err != nil {
			return fmt.Errorf("failed to add paragraph: %w", err)
		}
		if err := applyParagraph(para, pItem); err != nil {
			return err
		}
	case "table":
		var tItem tableItem
		if err := json.Unmarshal(raw, &tItem); err != nil {
			return fmt.Errorf("invalid table: %w", err)
		}
		if err := applyTable(doc, tItem); err != nil {
			return err
		}
	case "list":
		var lItem listItem
		if err := json.Unmarshal(raw, &lItem); err != nil {
			return fmt.Errorf("invalid list: %w", err)
		}
		if err := applyList(doc, lItem); err != nil {
			return err
		}
	case "section":
		var sItem sectionItem
		if err := json.Unmarshal(raw, &sItem); err != nil {
			return fmt.Errorf("invalid section: %w", err)
		}
		if err := applySection(doc, sItem); err != nil {
			return err
		}
	case "pageBreak":
		if err := doc.AddPageBreak(); err != nil {
			return fmt.Errorf("failed to add page break: %w", err)
		}
	default:
		return fmt.Errorf("unknown content type: %s", item.Type)
	}
	return nil
}

// applyList adds a list and one paragraph per item.
func applyList(doc domain.Document, item listItem) error {
	var kind domain.ListKind
	switch item.Kind {
	case "", "bullet":
		kind = domain.ListBullet
	case "decimal":
		kind = domain.ListDecimal
	default:
		return fmt.Errorf("invalid list kind %q: must be \"bullet\" or \"decimal\"", item.Kind)
	}
	if len(item.Items) == 0 {
		return fmt.Errorf("list must have at least one item")
	}
	for i, entry := range item.Items {
		if entry.Level < domain.NumberingLevelMin || entry.Level > domain.NumberingLevelMax {
			return fmt.Errorf("list item %d: level must be between %d and %d", i, domain.NumberingLevelMin, domain.NumberingLevelMax)
		}
	}

	ref, err := doc.NewList(kind)
	if err != nil {
		return fmt.Errorf("failed to create list: %w", err)
	}
	for i, entry := range item.Items {
		para, err := doc.AddParagraph()
		if err != nil {
			return fmt.Errorf("failed to add list item %d: %w", i, err)
		}
		pItem := entry.paragraphItem
		pItem.Numbering = nil
		if err := applyParagraph(para, pItem); err != nil {
			return fmt.Errorf("list item %d: %w", i, err)
		}
		if err := para.SetNumbering(ref.AtLevel(entry.Level)); err != nil {
			return fmt.Errorf("list item %d: %w", i, err)
		}
	}
	return nil
}

// applyParagraph applies paragraph formatting and runs to a domain.Paragraph.
func applyParagraph(para domain.Paragraph, item paragraphItem) error {
	if item.Style != "" {
		_ = para.SetStyle(item.Style)
	}
	if item.Alignment != "" {
		if align, ok := parseAlignment(item.Alignment); ok {
			_ = para.SetAlignment(align)
		}
	}
	if item.SpacingBefore != nil {
		_ = para.SetSpacingBefore(*item.SpacingBefore)
	}
	if item.SpacingAfter != nil {
		_ = para.SetSpacingAfter(*item.SpacingAfter)
	}
	if item.LineSpacing != nil {
		_ = para.SetLineSpacing(parseLineSpacing(item.LineSpacing))
	}
	if item.Indent != nil {
		if item.Indent.Left != nil {
			_ = para.SetIndentLeft(*item.Indent.Left)
		}
		if item.Indent.Right != nil {
			_ = para.SetIndentRight(*item.Indent.Right)
		}
		if item.Indent.FirstLine != nil {
			_ = para.SetIndentFirstLine(*item.Indent.FirstLine)
		}
		if item.Indent.Hanging != nil {
			_ = para.SetIndentHanging(*item.Indent.Hanging)
		}
	}
	if item.Numbering != nil {
		_ = para.SetNumbering(domain.NumberingReference{
			ID:    item.Numbering.ID,
			Level: item.Numbering.Level,
		})
	}
	if item.Borders != nil {
		_ = para.SetBorders(parseParagraphBorders(item.Borders))
	}

	// If top-level "text" shortcut is provided and no explicit runs,
	// create a single run with that text.
	if item.Text != "" && len(item.Runs) == 0 {
		run, err := para.AddRun()
		if err != nil {
			return err
		}
		if err := run.SetText(item.Text); err != nil {
			return err
		}
	}

	for _, r := range item.Runs {
		if err := applyRun(para, r); err != nil {
			return err
		}
	}
	return nil
}

// applyRun applies a run item to a paragraph.
func applyRun(para domain.Paragraph, r runItem) error {
	if r.Hyperlink != nil {
		_, err := para.AddHyperlink(r.Hyperlink.URL, r.Hyperlink.DisplayText)
		return err
	}

	if r.Field != nil {
		return applyField(para, r.Field)
	}

	if r.Image != nil {
		return applyImage(para, r.Image)
	}

	if r.Break != "" {
		run, err := para.AddRun()
		if err != nil {
			return err
		}
		bt := parseBreakType(r.Break)
		return run.AddBreak(bt)
	}

	vertAlign, err := parseVertAlign(r.VertAlign)
	if err != nil {
		return err
	}

	run, err := para.AddRun()
	if err != nil {
		return err
	}

	if r.Text != "" {
		if err := run.SetText(r.Text); err != nil {
			return err
		}
	}
	if r.Bold {
		_ = run.SetBold(true)
	}
	if r.Italic {
		_ = run.SetItalic(true)
	}
	if r.Strike {
		_ = run.SetStrike(true)
	}
	if r.Underline != "" {
		if u, ok := parseUnderline(r.Underline); ok {
			_ = run.SetUnderline(u)
		}
	}
	if r.Color != "" {
		if c, err := parseHexColor(r.Color); err == nil {
			_ = run.SetColor(c)
		}
	}
	if r.FontSize > 0 {
		_ = run.SetSize(r.FontSize * 2) // points → half-points
	}
	if r.Font != "" {
		_ = run.SetFont(domain.Font{Name: r.Font})
	}
	if r.Highlight != "" {
		if h, ok := parseHighlight(r.Highlight); ok {
			_ = run.SetHighlight(h)
		}
	}
	return run.SetVertAlign(vertAlign)
}

// applyField adds a field to a paragraph.
func applyField(para domain.Paragraph, f *fieldDef) error {
	run, err := para.AddRun()
	if err != nil {
		return err
	}
	switch strings.ToLower(f.Type) {
	case "pagenumber":
		return run.AddField(docx.NewPageNumberField())
	case "pagecount", "numpages":
		return run.AddField(docx.NewPageCountField())
	case "toc":
		return run.AddField(docx.NewTOCField(f.Options))
	case "hyperlink":
		return run.AddField(docx.NewHyperlinkField(f.URL, f.Display))
	case "styleref":
		return run.AddField(docx.NewStyleRefField(f.Style))
	default:
		return fmt.Errorf("unknown field type: %s", f.Type)
	}
}

// applyImage adds an image to a paragraph.
func applyImage(para domain.Paragraph, img *imageDef) error {
	// If base64 data is provided, use AddImageFromBytes directly (no temp file needed).
	if img.Base64 != "" {
		data, err := base64.StdEncoding.DecodeString(img.Base64)
		if err != nil {
			return fmt.Errorf("invalid image base64: %w", err)
		}
		format := domain.ImageFormat(img.Format)
		if format == "" {
			format = domain.ImageFormatPNG
		}
		if img.WidthPx > 0 || img.HeightPx > 0 {
			size := domain.NewImageSize(img.WidthPx, img.HeightPx)
			_, err = para.AddImageFromBytesWithSize(data, format, size)
			return err
		}
		_, err = para.AddImageFromBytes(data, format)
		return err
	}

	path := img.Path
	if path == "" {
		return fmt.Errorf("image requires path or base64")
	}

	if img.WidthPx > 0 || img.HeightPx > 0 {
		size := domain.NewImageSize(img.WidthPx, img.HeightPx)
		_, err := para.AddImageWithSize(path, size)
		return err
	}
	_, err := para.AddImage(path)
	return err
}

// tableTarget is the subset of domain.Document/domain.Header/domain.Footer
// that applyTable needs to add a table, letting it target the document body
// or a header/footer part from the same code path.
type tableTarget interface {
	AddTable(rows, cols int) (domain.Table, error)
}

// tableItemHasCells reports whether the table has at least one row with a
// cell. applyTable adds no table when it has none.
func tableItemHasCells(item tableItem) bool {
	for _, row := range item.Rows {
		if len(row.Cells) > 0 {
			return true
		}
	}
	return false
}

// applyTable adds a table to target (the document body, or a header/footer).
func applyTable(target tableTarget, item tableItem) error {
	if len(item.Rows) == 0 {
		return nil
	}

	cols := 0
	for _, row := range item.Rows {
		if len(row.Cells) > cols {
			cols = len(row.Cells)
		}
	}
	if cols == 0 {
		return nil
	}

	table, err := target.AddTable(len(item.Rows), cols)
	if err != nil {
		return fmt.Errorf("failed to add table: %w", err)
	}

	if item.Style != "" {
		_ = table.SetStyle(domain.TableStyle{Name: item.Style})
	}
	if item.Alignment != "" {
		if align, ok := parseAlignment(item.Alignment); ok {
			_ = table.SetAlignment(align)
		}
	}
	if item.Width != nil {
		_ = table.SetWidth(parseTableWidth(item.Width))
	}

	for rowIdx, rowDef := range item.Rows {
		row, err := table.Row(rowIdx)
		if err != nil {
			return fmt.Errorf("failed to get row %d: %w", rowIdx, err)
		}
		if rowDef.Height > 0 {
			_ = row.SetHeight(rowDef.Height)
		}
		for colIdx, cellDef := range rowDef.Cells {
			cell, err := row.Cell(colIdx)
			if err != nil {
				return fmt.Errorf("failed to get cell [%d,%d]: %w", rowIdx, colIdx, err)
			}
			if cellDef.Width > 0 {
				_ = cell.SetWidth(cellDef.Width)
			}
			if cellDef.VerticalAlignment != "" {
				if va, ok := parseVerticalAlignment(cellDef.VerticalAlignment); ok {
					_ = cell.SetVerticalAlignment(va)
				}
			}
			if cellDef.Borders != nil {
				_ = cell.SetBorders(parseTableBorders(cellDef.Borders))
			}
			if cellDef.Shading != "" {
				if c, err := parseHexColor(cellDef.Shading); err == nil {
					_ = cell.SetShading(c)
				}
			}
			if cellDef.GridSpan > 1 {
				_ = cell.SetGridSpan(cellDef.GridSpan)
			}
			for _, paraRaw := range cellDef.Paragraphs {
				var pItem paragraphItem
				if err := json.Unmarshal(paraRaw, &pItem); err != nil {
					return fmt.Errorf("invalid cell paragraph: %w", err)
				}
				para, err := cell.AddParagraph()
				if err != nil {
					return fmt.Errorf("failed to add cell paragraph: %w", err)
				}
				if err := applyParagraph(para, pItem); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// sectionRemover is implemented by the concrete document type in
// internal/core, exposing the undo half of AddSectionWithBreak for
// applySection's rollback-on-error path below.
type sectionRemover interface {
	RemoveLastSection(domain.Section) bool
}

// applySection adds a new section to the document.
//
// AddSectionWithBreak attaches the new section to doc immediately, before
// any of this function's own validation (page size, margins, headers,
// footers, ...) runs. doc is not a scratch value here -- it's the same
// document instance the CLI/RPC server keeps in its document store across
// calls, keyed by documentId -- so a validation failure partway through must
// undo the attach, or the store is left holding a permanently
// half-configured extra section that every later operation on that
// documentId (including a plain section.list or document.save) would see,
// despite this call having reported failure. See sectionRemover.
func applySection(doc domain.Document, item sectionItem) (err error) {
	bt := parseSectionBreakType(item.BreakType)
	sec, err := doc.AddSectionWithBreak(bt)
	if err != nil {
		return fmt.Errorf("failed to add section: %w", err)
	}
	defer func() {
		if err != nil {
			if remover, ok := doc.(sectionRemover); ok {
				remover.RemoveLastSection(sec)
			}
		}
	}()

	if item.PageSize != nil {
		if err := sec.SetPageSize(parsePageSize(item.PageSize)); err != nil {
			return fmt.Errorf("failed to set page size: %w", err)
		}
	}
	if item.Margins != nil {
		if err := sec.SetMargins(parseMargins(item.Margins)); err != nil {
			return fmt.Errorf("failed to set margins: %w", err)
		}
	}
	switch item.Orientation {
	case "landscape":
		if err := sec.SetOrientation(domain.OrientationLandscape); err != nil {
			return fmt.Errorf("failed to set orientation: %w", err)
		}
	case "portrait":
		if err := sec.SetOrientation(domain.OrientationPortrait); err != nil {
			return fmt.Errorf("failed to set orientation: %w", err)
		}
	}
	if item.Columns > 0 {
		if err := sec.SetColumns(item.Columns); err != nil {
			return fmt.Errorf("failed to set columns: %w", err)
		}
	}
	if item.LineNumbering != nil {
		if err := applyLineNumbering(sec, item.LineNumbering); err != nil {
			return fmt.Errorf("failed to set line numbering: %w", err)
		}
	}

	for hType, content := range item.Headers {
		header, err := sec.Header(parseHeaderType(hType))
		if err != nil {
			return fmt.Errorf("failed to get header %q: %w", hType, err)
		}
		if err := applyHeaderFooterContent(header, content); err != nil {
			return fmt.Errorf("failed to apply header content: %w", err)
		}
	}

	for fType, content := range item.Footers {
		footer, err := sec.Footer(parseFooterType(fType))
		if err != nil {
			return fmt.Errorf("failed to get footer %q: %w", fType, err)
		}
		if err := applyHeaderFooterContent(footer, content); err != nil {
			return fmt.Errorf("failed to apply footer content: %w", err)
		}
	}

	return nil
}

// headerFooterTarget is the subset of domain.Header/domain.Footer that
// applyHeaderFooterContent needs to add paragraphs and tables.
type headerFooterTarget interface {
	AddParagraph() (domain.Paragraph, error)
	tableTarget
}

// applyHeaderFooterContent applies a header's or footer's content items to
// target, mirroring applyContentItem's discriminated dispatch on the body
// path: each item's "type" field decides whether it's decoded as a
// paragraph or a table, instead of always decoding to a (possibly empty)
// paragraph the way this used to.
func applyHeaderFooterContent(target headerFooterTarget, content []json.RawMessage) error {
	for _, raw := range content {
		var item contentItem
		if err := json.Unmarshal(raw, &item); err != nil {
			return fmt.Errorf("invalid content item: %w", err)
		}

		switch item.Type {
		case "table":
			var tItem tableItem
			if err := json.Unmarshal(raw, &tItem); err != nil {
				return fmt.Errorf("invalid table: %w", err)
			}
			if err := applyTable(target, tItem); err != nil {
				return err
			}
		case "", "paragraph":
			// An absent "type" defaults to paragraph, matching every request
			// sent before this method distinguished item types at all.
			var pItem paragraphItem
			if err := json.Unmarshal(raw, &pItem); err != nil {
				return fmt.Errorf("invalid paragraph: %w", err)
			}
			para, err := target.AddParagraph()
			if err != nil {
				return fmt.Errorf("failed to add paragraph: %w", err)
			}
			if err := applyParagraph(para, pItem); err != nil {
				return fmt.Errorf("failed to apply paragraph: %w", err)
			}
		default:
			return fmt.Errorf("unknown header/footer content type: %s", item.Type)
		}
	}
	return nil
}

// ─── Serialization ───────────────────────────────────────────────────────────

// serializeOutput serializes a document to the requested output format.
func serializeOutput(doc domain.Document, output, filePath, docID string) (interface{}, *RPCError) {
	switch output {
	case "file":
		if filePath == "" {
			return nil, &RPCError{Code: errors.ErrCodeValidation, Message: "filePath is required for output=file"}
		}
		if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
			return nil, &RPCError{Code: errors.ErrCodeIO, Message: "failed to create directory: " + err.Error()}
		}
		if err := doc.SaveAs(filePath); err != nil {
			return nil, &RPCError{Code: errors.ErrCodeIO, Message: err.Error()}
		}
		return map[string]interface{}{
			"filePath":   filePath,
			"documentId": docID,
		}, nil
	case "buffer", "":
		var buf bytes.Buffer
		if _, err := doc.WriteTo(&buf); err != nil {
			return nil, &RPCError{Code: errors.ErrCodeIO, Message: err.Error()}
		}
		return map[string]interface{}{
			"data":       base64.StdEncoding.EncodeToString(buf.Bytes()),
			"documentId": docID,
		}, nil
	default:
		return nil, &RPCError{
			Code:    errors.ErrCodeValidation,
			Message: fmt.Sprintf("unsupported output format: %q (use \"buffer\" or \"file\")", output),
		}
	}
}

// ─── Parse helpers ────────────────────────────────────────────────────────────

func parseHexColor(s string) (domain.Color, error) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 {
		return domain.Color{}, fmt.Errorf("invalid hex color: %q", s)
	}
	val, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return domain.Color{}, fmt.Errorf("invalid hex color: %w", err)
	}
	return domain.Color{
		R: uint8((val >> 16) & 0xFF),
		G: uint8((val >> 8) & 0xFF),
		B: uint8(val & 0xFF),
	}, nil
}

func parseAlignment(s string) (domain.Alignment, bool) {
	switch strings.ToLower(s) {
	case "left":
		return domain.AlignmentLeft, true
	case "center":
		return domain.AlignmentCenter, true
	case "right":
		return domain.AlignmentRight, true
	case "justify":
		return domain.AlignmentJustify, true
	case "distribute":
		return domain.AlignmentDistribute, true
	}
	return domain.AlignmentLeft, false
}

func parseUnderline(s string) (domain.UnderlineStyle, bool) {
	switch strings.ToLower(s) {
	case "none":
		return domain.UnderlineNone, true
	case "single":
		return domain.UnderlineSingle, true
	case "double":
		return domain.UnderlineDouble, true
	case "thick":
		return domain.UnderlineThick, true
	case "dotted":
		return domain.UnderlineDotted, true
	case "dashed":
		return domain.UnderlineDashed, true
	case "wave":
		return domain.UnderlineWave, true
	}
	return domain.UnderlineNone, false
}

func applyLineNumbering(sec domain.Section, def *lineNumberingDef) error {
	if def.CountBy < 1 {
		return fmt.Errorf("countBy is required and must be at least 1")
	}
	numbering := domain.LineNumbering{CountBy: def.CountBy, Distance: def.Distance}
	if def.Start != nil {
		if *def.Start < 1 {
			return fmt.Errorf("start must be at least 1")
		}
		numbering.Start = *def.Start
	}
	switch strings.ToLower(def.Restart) {
	case "", "newpage":
		numbering.Restart = domain.LineNumberRestartNewPage
	case "newsection":
		numbering.Restart = domain.LineNumberRestartNewSection
	case "continuous":
		numbering.Restart = domain.LineNumberRestartContinuous
	default:
		return fmt.Errorf("unknown restart %q: use newPage, newSection or continuous", def.Restart)
	}
	return sec.SetLineNumbering(numbering)
}

func parseVertAlign(s string) (domain.VertAlign, error) {
	switch strings.ToLower(s) {
	case "":
		return domain.VertAlignInherit, nil
	case "baseline":
		return domain.VertAlignBaseline, nil
	case "superscript":
		return domain.VertAlignSuperscript, nil
	case "subscript":
		return domain.VertAlignSubscript, nil
	default:
		return domain.VertAlignInherit, fmt.Errorf("unknown vertAlign %q: use superscript, subscript or baseline", s)
	}
}

func parseHighlight(s string) (domain.HighlightColor, bool) {
	switch strings.ToLower(s) {
	case "none":
		return domain.HighlightNone, true
	case "yellow":
		return domain.HighlightYellow, true
	case "green":
		return domain.HighlightGreen, true
	case "cyan":
		return domain.HighlightCyan, true
	case "magenta":
		return domain.HighlightMagenta, true
	case "blue":
		return domain.HighlightBlue, true
	case "red":
		return domain.HighlightRed, true
	case "darkblue":
		return domain.HighlightDarkBlue, true
	case "darkcyan":
		return domain.HighlightDarkCyan, true
	case "darkgreen":
		return domain.HighlightDarkGreen, true
	case "darkmagenta":
		return domain.HighlightDarkMagenta, true
	case "darkred":
		return domain.HighlightDarkRed, true
	case "darkyellow":
		return domain.HighlightDarkYellow, true
	case "darkgray":
		return domain.HighlightDarkGray, true
	case "lightgray":
		return domain.HighlightLightGray, true
	}
	return domain.HighlightNone, false
}

func parseBreakType(s string) domain.BreakType {
	switch strings.ToLower(s) {
	case "column":
		return domain.BreakTypeColumn
	case "line":
		return domain.BreakTypeLine
	default:
		return domain.BreakTypePage
	}
}

func parseLineSpacing(ls *lineSpacingDef) domain.LineSpacing {
	if ls == nil {
		return domain.LineSpacing{}
	}
	rule := domain.LineSpacingAuto
	switch strings.ToLower(ls.Rule) {
	case "exact":
		rule = domain.LineSpacingExact
	case "atleast":
		rule = domain.LineSpacingAtLeast
	}
	return domain.LineSpacing{Rule: rule, Value: ls.Value}
}

func parseParagraphBorders(b *paraBodersDef) domain.ParagraphBorders {
	if b == nil {
		return domain.ParagraphBorders{}
	}
	return domain.ParagraphBorders{
		Top:    parseBorderStyle(b.Top),
		Bottom: parseBorderStyle(b.Bottom),
		Left:   parseBorderStyle(b.Left),
		Right:  parseBorderStyle(b.Right),
	}
}

func parseTableBorders(b *tableBordersDef) domain.TableBorders {
	if b == nil {
		return domain.TableBorders{}
	}
	return domain.TableBorders{
		Top:    parseBorderStyle(b.Top),
		Left:   parseBorderStyle(b.Left),
		Bottom: parseBorderStyle(b.Bottom),
		Right:  parseBorderStyle(b.Right),
	}
}

func parseBorderStyle(b *borderStyleDef) domain.BorderStyle {
	if b == nil {
		return domain.BorderStyle{}
	}
	bs := domain.BorderStyle{Width: b.Width}
	if c, err := parseHexColor(b.Color); err == nil {
		bs.Color = c
	}
	switch strings.ToLower(b.Style) {
	case "single":
		bs.Style = domain.BorderSingle
	case "dotted":
		bs.Style = domain.BorderDotted
	case "dashed":
		bs.Style = domain.BorderDashed
	case "double":
		bs.Style = domain.BorderDouble
	case "triple":
		bs.Style = domain.BorderTriple
	case "thick":
		bs.Style = domain.BorderThick
	default:
		bs.Style = domain.BorderNone
	}
	return bs
}

func parseSectionBreakType(s string) domain.SectionBreakType {
	switch strings.ToLower(s) {
	case "continuous":
		return domain.SectionBreakTypeContinuous
	case "evenpage":
		return domain.SectionBreakTypeEvenPage
	case "oddpage":
		return domain.SectionBreakTypeOddPage
	default:
		return domain.SectionBreakTypeNextPage
	}
}

func parseHeaderType(s string) domain.HeaderType {
	switch strings.ToLower(s) {
	case "first":
		return domain.HeaderFirst
	case "even":
		return domain.HeaderEven
	default:
		return domain.HeaderDefault
	}
}

func parseFooterType(s string) domain.FooterType {
	switch strings.ToLower(s) {
	case "first":
		return domain.FooterFirst
	case "even":
		return domain.FooterEven
	default:
		return domain.FooterDefault
	}
}

func parseVerticalAlignment(s string) (domain.VerticalAlignment, bool) {
	switch strings.ToLower(s) {
	case "top":
		return domain.VerticalAlignTop, true
	case "center":
		return domain.VerticalAlignCenter, true
	case "bottom":
		return domain.VerticalAlignBottom, true
	}
	return domain.VerticalAlignTop, false
}

func parseTableWidth(w *tableWidthDef) domain.TableWidth {
	if w == nil {
		return domain.TableWidth{Type: domain.WidthAuto}
	}
	tw := domain.TableWidth{Value: w.Value}
	switch strings.ToLower(w.Type) {
	case "dxa":
		tw.Type = domain.WidthDXA
	case "pct":
		tw.Type = domain.WidthPct
	default:
		tw.Type = domain.WidthAuto
	}
	return tw
}

// parsePageSize parses a page size from a string preset or {width,height} object.
func parsePageSize(v interface{}) domain.PageSize {
	if v == nil {
		return domain.PageSizeLetter
	}
	switch t := v.(type) {
	case string:
		switch strings.ToUpper(t) {
		case "A4":
			return domain.PageSizeA4
		case "LETTER":
			return domain.PageSizeLetter
		case "LEGAL":
			return domain.PageSizeLegal
		case "A3":
			return domain.PageSizeA3
		case "TABLOID":
			return domain.PageSizeTableid
		}
	case map[string]interface{}:
		ps := domain.PageSize{}
		if w, ok := toInt(t["width"]); ok {
			ps.Width = w
		}
		if h, ok := toInt(t["height"]); ok {
			ps.Height = h
		}
		return ps
	}
	return domain.PageSizeLetter
}

// parseMargins parses margins from a string preset or {top,bottom,left,right} object.
func parseMargins(v interface{}) domain.Margins {
	if v == nil {
		return domain.DefaultMargins
	}
	switch t := v.(type) {
	case string:
		switch strings.ToLower(t) {
		case "normal":
			return domain.DefaultMargins
		case "narrow":
			return domain.Margins{Top: 720, Bottom: 720, Left: 720, Right: 720, Header: 360, Footer: 360}
		case "wide":
			return domain.Margins{Top: 1440, Bottom: 1440, Left: 2880, Right: 2880, Header: 720, Footer: 720}
		}
	case map[string]interface{}:
		m := domain.DefaultMargins
		if top, ok := toInt(t["top"]); ok {
			m.Top = top
		}
		if bottom, ok := toInt(t["bottom"]); ok {
			m.Bottom = bottom
		}
		if left, ok := toInt(t["left"]); ok {
			m.Left = left
		}
		if right, ok := toInt(t["right"]); ok {
			m.Right = right
		}
		if header, ok := toInt(t["header"]); ok {
			m.Header = header
		}
		if footer, ok := toInt(t["footer"]); ok {
			m.Footer = footer
		}
		return m
	}
	return domain.DefaultMargins
}

// toInt converts various JSON numeric types to int.
func toInt(v interface{}) (int, bool) {
	switch n := v.(type) {
	case float64:
		return int(n), true
	case int:
		return n, true
	case int64:
		return int(n), true
	case json.Number:
		i, err := strconv.Atoi(string(n))
		return i, err == nil
	}
	return 0, false
}

// locationTypeName returns a human-readable name for a template.LocationType.
func locationTypeName(lt template.LocationType) string {
	switch lt {
	case template.LocationParagraph:
		return "paragraph"
	case template.LocationTableCell:
		return "tableCell"
	case template.LocationHeader:
		return "header"
	case template.LocationFooter:
		return "footer"
	default:
		return "unknown"
	}
}
