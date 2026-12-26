// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package manager

// StyleProps is a set of style properties. Styles use it to record which
// properties were set, since a value equal to the default does not tell.
type StyleProps uint16

// Properties a new document can leave out when they hold the default value.
const (
	StyleFont StyleProps = 1 << iota
	StyleSize
	StyleColor
	StyleAlignment
	StyleSpacingBefore
	StyleSpacingAfter
	StyleLineSpacing
	StyleBold
	StyleItalic
)

// Has reports whether p includes prop.
func (p StyleProps) Has(prop StyleProps) bool {
	return p&prop != 0
}
