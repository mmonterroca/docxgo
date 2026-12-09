// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package reader

import (
	"archive/zip"
	"math"

	"github.com/mmonterroca/docxgo/v2/pkg/errors"
)

// Default resource limits applied when opening a DOCX archive. They bound the
// memory a crafted archive (a "zip bomb") can make the reader allocate.
const (
	DefaultMaxEntries     = 10000
	DefaultMaxPartSize    = 64 << 20  // 64 MiB decompressed, per part
	DefaultMaxTotalSize   = 512 << 20 // 512 MiB decompressed, all parts
	DefaultMaxPackageSize = 512 << 20 // 512 MiB compressed archive
	DefaultMaxElements    = 1000000   // XML elements, all parsed parts
	DefaultMaxAttributes  = 4000000   // XML attributes, all parsed parts
)

// MaxXMLDepth caps how deeply XML elements may nest in a parsed part. The
// parser recurses once per level, so without a cap a small, deeply nested
// part exhausts the goroutine stack, which is fatal. Unlike Limits it cannot
// be disabled; WordprocessingML documents nest a few dozen levels deep.
const MaxXMLDepth = 10000

// Limits bounds the resources spent loading a DOCX archive. A field value of
// zero or less disables that limit.
type Limits struct {
	// MaxEntries caps the number of entries in the ZIP central directory.
	MaxEntries int
	// MaxPartSize caps the decompressed size of a single part.
	MaxPartSize int64
	// MaxTotalSize caps the decompressed size of all parts combined.
	MaxTotalSize int64
	// MaxPackageSize caps the size of the compressed archive itself.
	MaxPackageSize int64
	// MaxElements caps the number of XML elements parsed across the
	// document, styles, headers, footers, properties and relationships
	// parts. Each element costs far more memory than its markup, so this
	// bounds what a small, highly compressible part can expand to.
	MaxElements int
	// MaxAttributes caps the number of XML attributes, namespace
	// declarations included, parsed into those same trees. It bounds a part
	// made of few elements with very many attributes each. An element that
	// declares a namespace is also charged one attribute per declaration in
	// scope, because saving an edited document copies them for it.
	MaxAttributes int
}

// DefaultLimits returns the limits used by the LoadPackage* functions and
// ParsePackage.
func DefaultLimits() Limits {
	return Limits{
		MaxEntries:     DefaultMaxEntries,
		MaxPartSize:    DefaultMaxPartSize,
		MaxTotalSize:   DefaultMaxTotalSize,
		MaxPackageSize: DefaultMaxPackageSize,
		MaxElements:    DefaultMaxElements,
		MaxAttributes:  DefaultMaxAttributes,
	}
}

func limitExceeded(op, format string, args ...interface{}) error {
	return errors.Errorf(errors.ErrCodeLimitExceeded, op, format, args...)
}

func (l Limits) checkPackageSize(op string, size int64) error {
	if l.MaxPackageSize > 0 && size > l.MaxPackageSize {
		return limitExceeded(op, "archive size %d bytes exceeds limit of %d bytes", size, l.MaxPackageSize)
	}
	return nil
}

// checkDeclared rejects an archive whose central directory alone already
// breaks a limit, before any entry is decompressed. Declared sizes are
// attacker-controlled, so readBudget still enforces the limits on the bytes
// actually read.
func (l Limits) checkDeclared(files []*zip.File) error {
	if l.MaxEntries > 0 && len(files) > l.MaxEntries {
		return limitExceeded(opLoadFromZip, "archive contains %d entries, exceeds limit of %d", len(files), l.MaxEntries)
	}

	var total uint64
	for _, file := range files {
		if !shouldLoad(file) {
			continue
		}
		size := file.UncompressedSize64
		if l.MaxPartSize > 0 && size > uint64(l.MaxPartSize) {
			return limitExceeded(opLoadFromZip, "part %q declares %d bytes, exceeds limit of %d bytes", file.Name, size, l.MaxPartSize)
		}
		if size > math.MaxUint64-total {
			total = math.MaxUint64
		} else {
			total += size
		}
	}
	if l.MaxTotalSize > 0 && total > uint64(l.MaxTotalSize) {
		return limitExceeded(opLoadFromZip, "archive declares %d decompressed bytes, exceeds limit of %d bytes", total, l.MaxTotalSize)
	}
	return nil
}

// readBudget tracks the decompressed bytes still allowed while reading parts.
type readBudget struct {
	limits Limits
	used   int64
}

// next returns the most bytes the next part may decompress to, or -1 when no
// limit applies.
func (b *readBudget) next() int64 {
	limit := int64(-1)
	if b.limits.MaxPartSize > 0 {
		limit = b.limits.MaxPartSize
	}
	if b.limits.MaxTotalSize > 0 {
		remaining := b.limits.MaxTotalSize - b.used
		if remaining < 0 {
			remaining = 0
		}
		if limit < 0 || remaining < limit {
			limit = remaining
		}
	}
	return limit
}

// consume records n bytes read for part name, failing when they exceed what
// next allowed.
func (b *readBudget) consume(name string, n int64) error {
	if b.limits.MaxPartSize > 0 && n > b.limits.MaxPartSize {
		return limitExceeded(opLoadFromZip, "part %q exceeds decompressed size limit of %d bytes", name, b.limits.MaxPartSize)
	}
	b.used += n
	if b.limits.MaxTotalSize > 0 && b.used > b.limits.MaxTotalSize {
		return limitExceeded(opLoadFromZip, "archive exceeds total decompressed size limit of %d bytes", b.limits.MaxTotalSize)
	}
	return nil
}

// elementBudget counts the XML elements and attributes parsed for one
// document, across all of its parts.
type elementBudget struct {
	maxElements   int
	maxAttributes int
	elements      int
	attributes    int
}

func newElementBudget(limits Limits) *elementBudget {
	return &elementBudget{maxElements: limits.MaxElements, maxAttributes: limits.MaxAttributes}
}

// add records one more element with attrs attributes at the given nesting
// depth (1 for a root). A nil budget enforces only MaxXMLDepth.
func (b *elementBudget) add(depth, attrs int) error {
	if depth > MaxXMLDepth {
		return limitExceeded(opParsePackage, "XML nesting depth exceeds limit of %d", MaxXMLDepth)
	}
	if b == nil {
		return nil
	}
	b.elements++
	if b.maxElements > 0 && b.elements > b.maxElements {
		return limitExceeded(opParsePackage, "document exceeds limit of %d XML elements", b.maxElements)
	}
	b.attributes += attrs
	if b.maxAttributes > 0 && b.attributes > b.maxAttributes {
		return limitExceeded(opParsePackage, "document exceeds limit of %d XML attributes", b.maxAttributes)
	}
	return nil
}
