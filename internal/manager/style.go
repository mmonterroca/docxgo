// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package manager

import (
	"sort"
	"sync"

	"github.com/mmonterroca/docxgo/v2/domain"
	"github.com/mmonterroca/docxgo/v2/pkg/constants"
	"github.com/mmonterroca/docxgo/v2/pkg/errors"
)

// styleManager implements domain.StyleManager.
type styleManager struct {
	mu              sync.RWMutex
	styles          map[string]domain.Style
	defaultStyles   map[domain.StyleType]string
	builtInStyleIDs map[string]bool
}

// NewStyleManager creates a new StyleManager with built-in styles.
func NewStyleManager() domain.StyleManager {
	sm := &styleManager{
		styles:          make(map[string]domain.Style),
		defaultStyles:   make(map[domain.StyleType]string),
		builtInStyleIDs: make(map[string]bool),
	}

	// Initialize built-in styles
	sm.initializeBuiltInStyles()

	return sm
}

// initializeBuiltInStyles creates all built-in OOXML styles.
func (sm *styleManager) initializeBuiltInStyles() {
	// Mark built-in paragraph style IDs
	builtInParagraphStyles := []string{
		domain.StyleIDNormal,
		domain.StyleIDHeading1, domain.StyleIDHeading2, domain.StyleIDHeading3,
		domain.StyleIDHeading4, domain.StyleIDHeading5, domain.StyleIDHeading6,
		domain.StyleIDHeading7, domain.StyleIDHeading8, domain.StyleIDHeading9,
		domain.StyleIDTitle, domain.StyleIDSubtitle,
		domain.StyleIDQuote, domain.StyleIDIntenseQuote,
		domain.StyleIDListParagraph, domain.StyleIDCaption,
		domain.StyleIDTOC1, domain.StyleIDTOC2, domain.StyleIDTOC3,
		domain.StyleIDTOC4, domain.StyleIDTOC5, domain.StyleIDTOC6,
		domain.StyleIDTOC7, domain.StyleIDTOC8, domain.StyleIDTOC9,
		domain.StyleIDHeader, domain.StyleIDFooter,
		domain.StyleIDFootnoteText, domain.StyleIDEndnoteText,
		domain.StyleIDBodyText, domain.StyleIDBodyTextIndent,
		domain.StyleIDNoSpacing,
	}

	for _, id := range builtInParagraphStyles {
		sm.builtInStyleIDs[id] = true
	}

	// Mark built-in character style IDs
	builtInCharacterStyles := []string{
		domain.StyleIDDefaultParagraphFont,
		domain.StyleIDHeaderChar,
		domain.StyleIDEmphasis, domain.StyleIDStrong, domain.StyleIDSubtle,
		domain.StyleIDIntenseEmphasis, domain.StyleIDIntenseReference,
		domain.StyleIDBookTitle,
		domain.StyleIDHyperlink, domain.StyleIDFollowedHyperlink,
	}

	for _, id := range builtInCharacterStyles {
		sm.builtInStyleIDs[id] = true
	}

	// Mark built-in table style IDs
	builtInTableStyles := []string{
		domain.StyleIDTableNormal,
		domain.StyleIDTableGrid,
		domain.StyleIDTablePlain,
		domain.StyleIDTableMediumShading,
		domain.StyleIDTableLightShading,
		domain.StyleIDTableColorful,
		domain.StyleIDTableAccent1,
		domain.StyleIDTableAccent2,
	}

	for _, id := range builtInTableStyles {
		sm.builtInStyleIDs[id] = true
	}

	// Create and add built-in styles
	sm.createBuiltInParagraphStyles()
	sm.createBuiltInCharacterStyles()
	sm.createBuiltInTableStyles()

	// Set default styles
	sm.defaultStyles[domain.StyleTypeParagraph] = domain.StyleIDNormal
	sm.defaultStyles[domain.StyleTypeCharacter] = domain.StyleIDDefaultParagraphFont
	sm.defaultStyles[domain.StyleTypeTable] = domain.StyleIDTableNormal
}

// createBuiltInTableStyles creates all built-in table styles.
// Note: Error returns are intentionally ignored for built-in styles as they
// use only valid, hardcoded values that cannot fail under normal circumstances.
//
//nolint:errcheck // Built-in styles use hardcoded valid values
func (sm *styleManager) createBuiltInTableStyles() {
	// Single border: 4 eighths-of-a-point (standard 0.5pt line)
	singleBorder := domain.BorderStyle{
		Style: domain.BorderSingle,
		Width: 4,
	}

	// All-around + inside grid borders (used by TableGrid)
	gridBorders := domain.TableLevelBorders{
		Top:     singleBorder,
		Left:    singleBorder,
		Bottom:  singleBorder,
		Right:   singleBorder,
		InsideH: singleBorder,
		InsideV: singleBorder,
	}

	styles := []struct {
		id      string
		name    string
		borders *domain.TableLevelBorders
	}{
		{domain.StyleIDTableNormal, "Table Normal", nil},
		{domain.StyleIDTableGrid, "Table Grid", &gridBorders},
		{domain.StyleIDTablePlain, "Plain Table 1", &gridBorders},
		{domain.StyleIDTableMediumShading, "Medium Shading 1", nil},
		{domain.StyleIDTableLightShading, "Light Shading", nil},
		{domain.StyleIDTableColorful, "Colorful List", nil},
		{domain.StyleIDTableAccent1, "Medium Shading 1 Accent 1", nil},
		{domain.StyleIDTableAccent2, "Medium Shading 1 Accent 2", nil},
	}

	for idx, def := range styles {
		style := newTableStyle(def.id, def.name, true)
		if def.id != domain.StyleIDTableNormal {
			style.SetBasedOn(domain.StyleIDTableNormal)
		}
		if idx == 0 { // Table Normal is the default
			style.SetDefault(true)
		}
		if def.borders != nil {
			style.SetTableBorders(*def.borders)
		}
		sm.styles[def.id] = style
	}
}

// createBuiltInParagraphStyles creates all built-in paragraph styles.
// Note: Error returns are intentionally ignored for built-in styles as they
// use only valid, hardcoded values that cannot fail under normal circumstances.
//
//nolint:errcheck // Built-in styles use hardcoded valid values
func (sm *styleManager) createBuiltInParagraphStyles() {
	// Normal style (base for all paragraphs)
	normal := newParagraphStyle(domain.StyleIDNormal, "Normal", true)
	normal.SetAlignment(domain.AlignmentLeft)
	normal.SetDefault(true)
	sm.styles[domain.StyleIDNormal] = normal

	// Heading styles
	// Note: outlineLevel is 0-based (0 for Heading 1, 1 for Heading 2, etc.)
	// This is required for TOC functionality - Word uses outline levels to build TOC
	headings := []struct {
		id           string
		name         string
		outlineLevel int
		size         int // in half-points
		bold         bool
	}{
		{domain.StyleIDHeading1, "Heading 1", 0, 32, true},  // 16pt, outline level 0
		{domain.StyleIDHeading2, "Heading 2", 1, 26, true},  // 13pt, outline level 1
		{domain.StyleIDHeading3, "Heading 3", 2, 24, true},  // 12pt, outline level 2
		{domain.StyleIDHeading4, "Heading 4", 3, 24, true},  // 12pt, outline level 3
		{domain.StyleIDHeading5, "Heading 5", 4, 22, true},  // 11pt, outline level 4
		{domain.StyleIDHeading6, "Heading 6", 5, 22, false}, // 11pt, outline level 5
		{domain.StyleIDHeading7, "Heading 7", 6, 22, false}, // 11pt, outline level 6
		{domain.StyleIDHeading8, "Heading 8", 7, 22, false}, // 11pt, outline level 7
		{domain.StyleIDHeading9, "Heading 9", 8, 22, false}, // 11pt, outline level 8
	}

	for _, h := range headings {
		style := newParagraphStyle(h.id, h.name, true)
		style.SetBasedOn(domain.StyleIDNormal)
		style.SetOutlineLevel(h.outlineLevel)
		style.SetSpacingBefore(240) // 240 twips = 12pt
		style.SetSpacingAfter(120)  // 120 twips = 6pt
		style.SetKeepNext(true)
		style.SetKeepLines(true)

		font := domain.Font{Name: "Calibri Light"}
		style.SetFont(font)
		style.SetSize(h.size)
		style.SetBold(h.bold)

		sm.styles[h.id] = style
	}

	// Title and Subtitle
	title := newParagraphStyle(domain.StyleIDTitle, "Title", true)
	title.SetBasedOn(domain.StyleIDNormal)
	title.SetAlignment(domain.AlignmentCenter)
	title.SetSpacingAfter(180)
	title.SetFont(domain.Font{Name: "Calibri Light"})
	title.SetSize(52) // 26pt
	title.SetBold(true)
	sm.styles[domain.StyleIDTitle] = title

	subtitle := newParagraphStyle(domain.StyleIDSubtitle, "Subtitle", true)
	subtitle.SetBasedOn(domain.StyleIDNormal)
	subtitle.SetAlignment(domain.AlignmentCenter)
	subtitle.SetFont(domain.Font{Name: "Calibri"})
	subtitle.SetSize(28) // 14pt
	subtitle.SetItalic(true)
	subtitle.SetColor(domain.Color{R: 90, G: 90, B: 90})
	sm.styles[domain.StyleIDSubtitle] = subtitle

	// Quote styles
	quote := newParagraphStyle(domain.StyleIDQuote, "Quote", true)
	quote.SetBasedOn(domain.StyleIDNormal)
	quote.SetIndentation(domain.Indentation{Left: 720, Right: 720}) // 0.5 inch
	quote.SetItalic(true)
	quote.SetColor(domain.Color{R: 89, G: 89, B: 89})
	sm.styles[domain.StyleIDQuote] = quote

	intenseQuote := newParagraphStyle(domain.StyleIDIntenseQuote, "Intense Quote", true)
	intenseQuote.SetBasedOn(domain.StyleIDNormal)
	intenseQuote.SetIndentation(domain.Indentation{Left: 720, Right: 720})
	intenseQuote.SetSpacingBefore(120)
	intenseQuote.SetSpacingAfter(120)
	intenseQuote.SetAlignment(domain.AlignmentCenter)
	intenseQuote.SetItalic(true)
	intenseQuote.SetBold(true)
	intenseQuote.SetColor(domain.Color{R: 79, G: 129, B: 189})
	intenseQuote.SetSize(28) // 14pt
	sm.styles[domain.StyleIDIntenseQuote] = intenseQuote

	// List Paragraph
	listPara := newParagraphStyle(domain.StyleIDListParagraph, "List Paragraph", true)
	listPara.SetBasedOn(domain.StyleIDNormal)
	listPara.SetIndentation(domain.Indentation{Left: 720})
	listPara.SetSpacingAfter(80)
	sm.styles[domain.StyleIDListParagraph] = listPara

	// Caption style (used for figure/table captions)
	caption := newParagraphStyle(domain.StyleIDCaption, "caption", true)
	caption.SetBasedOn(domain.StyleIDNormal)
	caption.SetNext(domain.StyleIDNormal)
	caption.SetSpacingAfter(200)
	caption.SetItalic(true)
	sm.styles[domain.StyleIDCaption] = caption

	// TOC styles
	// Note: TOC styles format the table of contents entries after generation
	// outlineLevel matches the TOC level (0-based: TOC1=0, TOC2=1, etc.)
	for i := 1; i <= 9; i++ {
		id := ""
		name := ""
		switch i {
		case 1:
			id, name = domain.StyleIDTOC1, "TOC 1"
		case 2:
			id, name = domain.StyleIDTOC2, "TOC 2"
		case 3:
			id, name = domain.StyleIDTOC3, "TOC 3"
		case 4:
			id, name = domain.StyleIDTOC4, "TOC 4"
		case 5:
			id, name = domain.StyleIDTOC5, "TOC 5"
		case 6:
			id, name = domain.StyleIDTOC6, "TOC 6"
		case 7:
			id, name = domain.StyleIDTOC7, "TOC 7"
		case 8:
			id, name = domain.StyleIDTOC8, "TOC 8"
		case 9:
			id, name = domain.StyleIDTOC9, "TOC 9"
		}
		tocStyle := newParagraphStyle(id, name, true)
		tocStyle.SetBasedOn(domain.StyleIDNormal)
		tocStyle.SetOutlineLevel(i - 1) // 0-based: TOC 1 = level 0, TOC 2 = level 1, etc.
		tocStyle.SetIndentation(domain.Indentation{Left: (i - 1) * 220})
		sm.styles[id] = tocStyle
	}

	// Header and Footer
	header := newParagraphStyle(domain.StyleIDHeader, "Header", true)
	header.SetBasedOn(domain.StyleIDNormal)
	header.SetLink(domain.StyleIDHeaderChar)
	header.SetSize(20) // 10pt
	sm.styles[domain.StyleIDHeader] = header

	footer := newParagraphStyle(domain.StyleIDFooter, "Footer", true)
	footer.SetBasedOn(domain.StyleIDNormal)
	footer.SetSize(20)
	sm.styles[domain.StyleIDFooter] = footer

	// Body Text variants
	bodyText := newParagraphStyle(domain.StyleIDBodyText, "Body Text", true)
	bodyText.SetBasedOn(domain.StyleIDNormal)
	sm.styles[domain.StyleIDBodyText] = bodyText

	noSpacing := newParagraphStyle(domain.StyleIDNoSpacing, "No Spacing", true)
	noSpacing.SetBasedOn(domain.StyleIDNormal)
	noSpacing.SetSpacingBefore(0)
	noSpacing.SetSpacingAfter(0)
	noSpacing.SetLineSpacing(constants.DefaultLineSpacing)
	sm.styles[domain.StyleIDNoSpacing] = noSpacing
}

// createBuiltInCharacterStyles creates all built-in character styles.
// Note: Error returns are intentionally ignored for built-in styles as they
// use only valid, hardcoded values that cannot fail under normal circumstances.
//
//nolint:errcheck // Built-in styles use hardcoded valid values
func (sm *styleManager) createBuiltInCharacterStyles() {
	// Default Paragraph Font (base for all character styles)
	defaultFont := newCharacterStyle(domain.StyleIDDefaultParagraphFont, "Default Paragraph Font", true)
	defaultFont.SetDefault(true)
	sm.styles[domain.StyleIDDefaultParagraphFont] = defaultFont

	// Header Char
	headerChar := newCharacterStyle(domain.StyleIDHeaderChar, "Header Char", true)
	headerChar.SetBasedOn(domain.StyleIDDefaultParagraphFont)
	sm.styles[domain.StyleIDHeaderChar] = headerChar

	// Emphasis (italic)
	emphasis := newCharacterStyle(domain.StyleIDEmphasis, "Emphasis", true)
	emphasis.SetBasedOn(domain.StyleIDDefaultParagraphFont)
	emphasis.SetItalic(true)
	sm.styles[domain.StyleIDEmphasis] = emphasis

	// Strong (bold)
	strong := newCharacterStyle(domain.StyleIDStrong, "Strong", true)
	strong.SetBasedOn(domain.StyleIDDefaultParagraphFont)
	strong.SetBold(true)
	sm.styles[domain.StyleIDStrong] = strong

	// Hyperlink (blue, underlined)
	hyperlink := newCharacterStyle(domain.StyleIDHyperlink, "Hyperlink", true)
	hyperlink.SetBasedOn(domain.StyleIDDefaultParagraphFont)
	hyperlink.SetColor(domain.Color{R: 0, G: 0, B: 255}) // Blue
	hyperlink.SetUnderline(domain.UnderlineSingle)
	sm.styles[domain.StyleIDHyperlink] = hyperlink

	// Followed Hyperlink (purple, underlined)
	followedHyperlink := newCharacterStyle(domain.StyleIDFollowedHyperlink, "Followed Hyperlink", true)
	followedHyperlink.SetBasedOn(domain.StyleIDDefaultParagraphFont)
	followedHyperlink.SetColor(domain.Color{R: 128, G: 0, B: 128}) // Purple
	followedHyperlink.SetUnderline(domain.UnderlineSingle)
	sm.styles[domain.StyleIDFollowedHyperlink] = followedHyperlink
}

// GetStyle retrieves a style by ID.
func (sm *styleManager) GetStyle(styleID string) (domain.Style, error) {
	sm.mu.RLock()
	defer sm.mu.RUnlock()

	style, exists := sm.styles[styleID]
	if !exists {
		return nil, errors.NewNotFoundError(
			"StyleManager.GetStyle",
			"style",
			styleID,
			"style not found",
		)
	}

	return style, nil
}

// AddStyle adds a new custom style.
func (sm *styleManager) AddStyle(style domain.Style) error {
	if style == nil {
		return errors.NewValidationError(
			"StyleManager.AddStyle",
			"style",
			nil,
			"style cannot be nil",
		)
	}

	styleID := style.ID()
	if styleID == "" {
		return errors.NewValidationError(
			"StyleManager.AddStyle",
			"style.ID",
			"",
			"style ID cannot be empty",
		)
	}

	sm.mu.Lock()
	defer sm.mu.Unlock()

	// Check if it's a built-in style
	if sm.builtInStyleIDs[styleID] {
		return errors.NewValidationError(
			"StyleManager.AddStyle",
			"styleID",
			styleID,
			"cannot override built-in style",
		)
	}

	// Check if already exists
	if _, exists := sm.styles[styleID]; exists {
		return errors.NewValidationError(
			"StyleManager.AddStyle",
			"styleID",
			styleID,
			"style already exists",
		)
	}

	sm.styles[styleID] = style
	return nil
}

// RemoveStyle removes a custom style.
func (sm *styleManager) RemoveStyle(styleID string) error {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	// Cannot remove built-in styles
	if sm.builtInStyleIDs[styleID] {
		return errors.NewValidationError(
			"StyleManager.RemoveStyle",
			"styleID",
			styleID,
			"cannot remove built-in style",
		)
	}

	if _, exists := sm.styles[styleID]; !exists {
		return errors.NewNotFoundError(
			"StyleManager.RemoveStyle",
			"style",
			styleID,
			"style not found",
		)
	}

	delete(sm.styles, styleID)
	return nil
}

// ListStyles returns all available styles, ordered by ID.
func (sm *styleManager) ListStyles() []domain.Style {
	sm.mu.RLock()
	defer sm.mu.RUnlock()

	styles := make([]domain.Style, 0, len(sm.styles))
	for _, style := range sm.styles {
		styles = append(styles, style)
	}

	return sortStyles(styles)
}

// sortStyles orders styles by ID, so that saving a document twice writes the
// same styles.xml.
func sortStyles(styles []domain.Style) []domain.Style {
	sort.Slice(styles, func(i, j int) bool { return styles[i].ID() < styles[j].ID() })
	return styles
}

// ListStylesByType returns all styles of a specific type, ordered by ID.
func (sm *styleManager) ListStylesByType(styleType domain.StyleType) []domain.Style {
	sm.mu.RLock()
	defer sm.mu.RUnlock()

	styles := make([]domain.Style, 0)
	for _, style := range sm.styles {
		if style.Type() == styleType {
			styles = append(styles, style)
		}
	}

	return sortStyles(styles)
}

// DefaultStyle returns the default style for a type.
func (sm *styleManager) DefaultStyle(styleType domain.StyleType) (domain.Style, error) {
	sm.mu.RLock()
	defer sm.mu.RUnlock()

	styleID, exists := sm.defaultStyles[styleType]
	if !exists {
		return nil, errors.NewNotFoundError(
			"StyleManager.DefaultStyle",
			"default style",
			styleType,
			"no default style set for type",
		)
	}

	return sm.styles[styleID], nil
}

// SetDefaultStyle sets the default style for a type.
func (sm *styleManager) SetDefaultStyle(styleType domain.StyleType, styleID string) error {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	// Verify style exists
	style, exists := sm.styles[styleID]
	if !exists {
		return errors.NewNotFoundError(
			"StyleManager.SetDefaultStyle",
			"style",
			styleID,
			"style not found",
		)
	}

	// Verify style type matches
	if style.Type() != styleType {
		return errors.NewValidationError(
			"StyleManager.SetDefaultStyle",
			"styleType",
			styleType,
			"style type mismatch",
		)
	}

	sm.defaultStyles[styleType] = styleID
	return nil
}

// HasStyle checks if a style exists.
func (sm *styleManager) HasStyle(styleID string) bool {
	sm.mu.RLock()
	defer sm.mu.RUnlock()

	_, exists := sm.styles[styleID]
	return exists
}

// IsBuiltIn checks if a style is built-in (not custom).
func (sm *styleManager) IsBuiltIn(styleID string) bool {
	sm.mu.RLock()
	defer sm.mu.RUnlock()

	return sm.builtInStyleIDs[styleID]
}

// EnsureFootnoteStyles adds the footnote styles sm does not have yet. They are
// not part of the initial set so that the styles.xml of a document without
// footnotes stays as it was. A FootnoteReference style the caller added first
// is kept.
func EnsureFootnoteStyles(manager domain.StyleManager) {
	sm, ok := manager.(*styleManager)
	if !ok {
		return
	}
	sm.mu.Lock()
	defer sm.mu.Unlock()

	if _, exists := sm.styles[domain.StyleIDFootnoteText]; !exists {
		text := newParagraphStyle(domain.StyleIDFootnoteText, "footnote text", true)
		_ = text.SetBasedOn(domain.StyleIDNormal)
		_ = text.SetSize(constants.DefaultFootnoteFontSize)
		_ = text.SetSpacingAfter(0)
		_ = text.SetLineSpacing(constants.DefaultLineSpacing)
		sm.styles[domain.StyleIDFootnoteText] = text
	}
	if _, exists := sm.styles[domain.StyleIDFootnoteReference]; !exists {
		mark := newCharacterStyle(domain.StyleIDFootnoteReference, "footnote reference", true)
		_ = mark.SetBasedOn(domain.StyleIDDefaultParagraphFont)
		mark.vertAlign = domain.VertAlignSuperscript
		sm.styles[domain.StyleIDFootnoteReference] = mark
	}
}
