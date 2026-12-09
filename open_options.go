// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package docx

import "github.com/mmonterroca/docxgo/v2/internal/reader"

// Default resource limits applied by OpenDocument, OpenDocumentFromBytes and
// OpenDocumentFromReader. They bound the memory a crafted archive (a "zip
// bomb") can make the reader allocate. A document that exceeds one fails to
// open with an error that wraps one coded errors.ErrCodeLimitExceeded; the
// outermost wrapper has a different code, so detect it with:
//
//	stderrors.Is(err, &errors.DocxError{Code: errors.ErrCodeLimitExceeded})
const (
	DefaultMaxEntries     = reader.DefaultMaxEntries     // ZIP entries
	DefaultMaxPartSize    = reader.DefaultMaxPartSize    // decompressed bytes per part
	DefaultMaxTotalSize   = reader.DefaultMaxTotalSize   // decompressed bytes, all parts
	DefaultMaxPackageSize = reader.DefaultMaxPackageSize // compressed archive bytes
	DefaultMaxElements    = reader.DefaultMaxElements    // XML elements, all parsed parts
	DefaultMaxAttributes  = reader.DefaultMaxAttributes  // XML attributes, all parsed parts
)

// MaxXMLDepth caps how deeply XML elements may nest in a parsed part. It
// guards against stack exhaustion and, unlike the other limits, cannot be
// changed or removed.
const MaxXMLDepth = reader.MaxXMLDepth

// OpenOption configures how a document is opened.
type OpenOption func(*openConfig)

type openConfig struct {
	limits reader.Limits
}

func newOpenConfig(opts []OpenOption) openConfig {
	cfg := openConfig{limits: reader.DefaultLimits()}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return cfg
}

// WithMaxEntries caps the number of entries in the archive. n <= 0 removes
// the limit.
func WithMaxEntries(n int) OpenOption {
	return func(c *openConfig) { c.limits.MaxEntries = n }
}

// WithMaxPartSize caps the decompressed size of any single part, such as
// word/document.xml or an embedded image. n <= 0 removes the limit.
func WithMaxPartSize(n int64) OpenOption {
	return func(c *openConfig) { c.limits.MaxPartSize = n }
}

// WithMaxTotalSize caps the decompressed size of all parts combined. n <= 0
// removes the limit.
func WithMaxTotalSize(n int64) OpenOption {
	return func(c *openConfig) { c.limits.MaxTotalSize = n }
}

// WithMaxPackageSize caps the size of the compressed .docx itself, and so
// how much OpenDocumentFromReader buffers. n <= 0 removes the limit.
func WithMaxPackageSize(n int64) OpenOption {
	return func(c *openConfig) { c.limits.MaxPackageSize = n }
}

// WithMaxElements caps the number of XML elements parsed across the
// document, styles, headers, footers, properties and relationships parts.
// In memory each element costs far more than its markup, so this is what
// bounds a small, highly compressible document. n <= 0 removes the limit.
func WithMaxElements(n int) OpenOption {
	return func(c *openConfig) { c.limits.MaxElements = n }
}

// WithMaxAttributes caps the number of XML attributes, namespace declarations
// included, parsed across the same parts as WithMaxElements. An element that
// declares a namespace also counts every declaration in its scope, since
// saving an edited document copies them for it. n <= 0 removes the limit.
func WithMaxAttributes(n int) OpenOption {
	return func(c *openConfig) { c.limits.MaxAttributes = n }
}

// WithoutOpenLimits removes every configurable resource limit; MaxXMLDepth
// still applies. Use it only for documents from a trusted source.
func WithoutOpenLimits() OpenOption {
	return func(c *openConfig) { c.limits = reader.Limits{} }
}
