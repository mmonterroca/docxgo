// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package listnum

import (
	"strconv"
	"strings"
)

// counterState holds the current value of each level of one abstractNum.
type counterState struct {
	values [MaxLevel + 1]int
	set    [MaxLevel + 1]bool
}

// Counter computes labels for list items visited in document order.
type Counter struct {
	model  *Model
	states map[int]*counterState
	seen   map[int]bool
}

// NewCounter returns a counter over the definitions in m.
func NewCounter(m *Model) *Counter {
	return &Counter{model: m, states: map[int]*counterState{}, seen: map[int]bool{}}
}

// Next advances the list numID at level and returns the label of that item
// and the level's effective definition. ok is false when the num or level is
// not defined, in which case Word does not number the paragraph either.
func (c *Counter) Next(numID, level int) (label string, def Level, ok bool) {
	def, ok = c.model.LevelOf(numID, level)
	if !ok {
		return "", Level{}, false
	}
	abstractID, _, _ := c.model.abstractFor(numID)
	state := c.states[abstractID]
	if state == nil {
		state = &counterState{}
		c.states[abstractID] = state
	}

	// A num with startOverride restarts the shared sequence the first time
	// it is used.
	if !c.seen[numID] {
		c.seen[numID] = true
		for lvl, ov := range c.model.Nums[numID].Overrides {
			if lvl >= 0 && lvl <= MaxLevel && ov.Start != nil {
				state.set[lvl] = false
			}
		}
	}

	if state.set[level] {
		state.values[level]++
	} else {
		state.values[level] = def.Start
		state.set[level] = true
	}

	for deeper := level + 1; deeper <= MaxLevel; deeper++ {
		deeperDef, found := c.model.LevelOf(numID, deeper)
		if found && deeperDef.Restart != nil {
			if *deeperDef.Restart == 0 || level >= *deeperDef.Restart {
				continue
			}
		}
		state.set[deeper] = false
	}

	return c.render(numID, def, state), def, true
}

func (c *Counter) render(numID int, def Level, state *counterState) string {
	if def.Format == "bullet" {
		return BulletText(def.Text)
	}
	var b strings.Builder
	text := def.Text
	for i := 0; i < len(text); i++ {
		if text[i] == '%' && i+1 < len(text) && text[i+1] >= '1' && text[i+1] <= '9' {
			ref := int(text[i+1] - '1')
			i++
			refDef, ok := c.model.LevelOf(numID, ref)
			if !ok {
				continue
			}
			value := refDef.Start
			if state.set[ref] {
				value = state.values[ref]
			}
			format := refDef.Format
			if def.Legal {
				format = "decimal"
			}
			b.WriteString(FormatNumber(format, value))
			continue
		}
		b.WriteByte(text[i])
	}
	return b.String()
}

// FormatNumber renders n in a w:numFmt. Formats it does not know, and values
// a format cannot represent, fall back to decimal.
func FormatNumber(format string, n int) string {
	switch format {
	case "none", "bullet":
		return ""
	case "decimalZero":
		if n >= 0 && n < 10 {
			return "0" + strconv.Itoa(n)
		}
	case "upperRoman":
		if s := roman(n); s != "" {
			return s
		}
	case "lowerRoman":
		if s := roman(n); s != "" {
			return strings.ToLower(s)
		}
	case "upperLetter":
		if s := letters(n); s != "" {
			return s
		}
	case "lowerLetter":
		if s := letters(n); s != "" {
			return strings.ToLower(s)
		}
	case "ordinal":
		return strconv.Itoa(n) + ordinalSuffix(n)
	}
	return strconv.Itoa(n)
}

func roman(n int) string {
	if n <= 0 || n >= 4000 {
		return ""
	}
	values := []int{1000, 900, 500, 400, 100, 90, 50, 40, 10, 9, 5, 4, 1}
	symbols := []string{"M", "CM", "D", "CD", "C", "XC", "L", "XL", "X", "IX", "V", "IV", "I"}
	var b strings.Builder
	for i, v := range values {
		for n >= v {
			b.WriteString(symbols[i])
			n -= v
		}
	}
	return b.String()
}

// letters renders n the way Word does: A..Z, then AA..ZZ, then AAA and so on.
func letters(n int) string {
	if n <= 0 || n > 26*780 {
		return ""
	}
	letter := byte('A' + (n-1)%26)
	return strings.Repeat(string(letter), (n-1)/26+1)
}

func ordinalSuffix(n int) string {
	if n < 0 {
		n = -n
	}
	switch {
	case n%100 >= 11 && n%100 <= 13:
		return "th"
	case n%10 == 1:
		return "st"
	case n%10 == 2:
		return "nd"
	case n%10 == 3:
		return "rd"
	}
	return "th"
}

// symbolBullets maps the private-use code points Word writes for bullets in
// the Symbol and Wingdings fonts to the character they display.
var symbolBullets = map[rune]rune{
	'': '•', // Symbol bullet
	'': '▪', // Wingdings square
	'': '➢', // Wingdings arrowhead
	'': '✓', // Wingdings check mark
	'': '❖', // Wingdings diamond
}

// BulletText returns a bullet's lvlText with Symbol and Wingdings glyphs
// replaced by the characters they display.
func BulletText(text string) string {
	return strings.Map(func(r rune) rune {
		if mapped, ok := symbolBullets[r]; ok {
			return mapped
		}
		return r
	}, text)
}
