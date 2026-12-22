package domain

// StyleProp is a bit set of style properties that were set explicitly.
type StyleProp uint

// Style properties whose explicit value may equal a library default.
const (
	StylePropFont StyleProp = 1 << iota
	StylePropSize
	StylePropColor
	StylePropBold
	StylePropItalic
	StylePropSpacingBefore
	StylePropSpacingAfter
)
