// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package listnum

import "testing"

func intPtr(v int) *int { return &v }

func TestFormatNumber(t *testing.T) {
	cases := []struct {
		format string
		n      int
		want   string
	}{
		{"decimal", 7, "7"},
		{"decimalZero", 7, "07"},
		{"decimalZero", 12, "12"},
		{"upperRoman", 14, "XIV"},
		{"lowerRoman", 1999, "mcmxcix"},
		{"lowerRoman", 0, "0"},
		{"upperRoman", 4000, "4000"},
		{"upperLetter", 1, "A"},
		{"lowerLetter", 26, "z"},
		{"lowerLetter", 27, "aa"},
		{"upperLetter", 53, "AAA"},
		{"lowerLetter", 0, "0"},
		{"ordinal", 1, "1st"},
		{"ordinal", 12, "12th"},
		{"ordinal", 23, "23rd"},
		{"none", 3, ""},
		{"chineseCounting", 3, "3"},
	}
	for _, tc := range cases {
		if got := FormatNumber(tc.format, tc.n); got != tc.want {
			t.Errorf("FormatNumber(%q, %d) = %q, want %q", tc.format, tc.n, got, tc.want)
		}
	}
}

func TestBulletText(t *testing.T) {
	if got := BulletText(""); got != "•" {
		t.Errorf("Symbol bullet = %q", got)
	}
	if got := BulletText("o"); got != "o" {
		t.Errorf("plain bullet = %q", got)
	}
}

// labels advances the counter for each (numID, level) pair.
func labels(t *testing.T, m *Model, steps [][2]int) []string {
	t.Helper()
	c := NewCounter(m)
	out := make([]string, 0, len(steps))
	for _, s := range steps {
		label, _, ok := c.Next(s[0], s[1])
		if !ok {
			label = "<none>"
		}
		out = append(out, label)
	}
	return out
}

func assertLabels(t *testing.T, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("labels = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("labels = %q, want %q", got, want)
		}
	}
}

func outline() *Abstract {
	abs := &Abstract{}
	abs.Levels[0] = &Level{Format: "decimal", Text: "%1.", Start: 1}
	abs.Levels[1] = &Level{Format: "lowerLetter", Text: "%1.%2)", Start: 1}
	abs.Levels[2] = &Level{Format: "lowerRoman", Text: "%3.", Start: 1}
	return abs
}

func TestCounter_NestedLevelsResetWhenParentAdvances(t *testing.T) {
	m := NewModel()
	m.Abstracts[0] = outline()
	m.Nums[1] = &Num{AbstractID: 0}
	got := labels(t, m, [][2]int{{1, 0}, {1, 1}, {1, 1}, {1, 2}, {1, 0}, {1, 1}, {1, 2}})
	assertLabels(t, got, "1.", "1.a)", "1.b)", "i.", "2.", "2.a)", "i.")
}

func TestCounter_SkippedLevelUsesStart(t *testing.T) {
	m := NewModel()
	abs := outline()
	abs.Levels[0].Start = 4
	m.Abstracts[0] = abs
	m.Nums[1] = &Num{AbstractID: 0}
	assertLabels(t, labels(t, m, [][2]int{{1, 1}}), "4.a)")
}

func TestCounter_NumsShareAbstractSequence(t *testing.T) {
	m := NewModel()
	m.Abstracts[0] = outline()
	m.Nums[1] = &Num{AbstractID: 0}
	m.Nums[2] = &Num{AbstractID: 0}
	m.Nums[3] = &Num{AbstractID: 0, Overrides: map[int]Override{0: {Start: intPtr(1)}}}
	got := labels(t, m, [][2]int{{1, 0}, {2, 0}, {3, 0}, {3, 0}, {1, 0}})
	assertLabels(t, got, "1.", "2.", "1.", "2.", "3.")
}

func TestCounter_StartOverrideSetsValue(t *testing.T) {
	m := NewModel()
	m.Abstracts[0] = outline()
	m.Nums[1] = &Num{AbstractID: 0, Overrides: map[int]Override{0: {Start: intPtr(10)}}}
	assertLabels(t, labels(t, m, [][2]int{{1, 0}, {1, 0}}), "10.", "11.")
	if lvl, ok := m.LevelOf(1, 0); !ok || lvl.Start != 10 {
		t.Errorf("LevelOf start = %d, %v", lvl.Start, ok)
	}
}

func TestCounter_LevelOverrideReplacesLevel(t *testing.T) {
	m := NewModel()
	m.Abstracts[0] = outline()
	m.Nums[1] = &Num{AbstractID: 0, Overrides: map[int]Override{
		0: {Level: &Level{Format: "upperLetter", Text: "(%1)", Start: 1}},
	}}
	assertLabels(t, labels(t, m, [][2]int{{1, 0}, {1, 0}}), "(A)", "(B)")
}

func TestCounter_LvlRestart(t *testing.T) {
	m := NewModel()
	abs := outline()
	abs.Levels[2].Restart = intPtr(0) // never restarts
	m.Abstracts[0] = abs
	m.Nums[1] = &Num{AbstractID: 0}
	got := labels(t, m, [][2]int{{1, 2}, {1, 0}, {1, 2}})
	assertLabels(t, got, "i.", "1.", "ii.")

	abs2 := outline()
	abs2.Levels[2].Restart = intPtr(1) // restarts only after level 0
	m.Abstracts[0] = abs2
	got = labels(t, m, [][2]int{{1, 0}, {1, 2}, {1, 1}, {1, 2}, {1, 0}, {1, 2}})
	assertLabels(t, got, "1.", "i.", "1.a)", "ii.", "2.", "i.")
}

func TestCounter_LegalRendersDecimal(t *testing.T) {
	m := NewModel()
	abs := &Abstract{}
	abs.Levels[0] = &Level{Format: "upperRoman", Text: "%1.", Start: 1}
	abs.Levels[1] = &Level{Format: "decimal", Text: "%1.%2", Start: 1, Legal: true}
	m.Abstracts[0] = abs
	m.Nums[1] = &Num{AbstractID: 0}
	assertLabels(t, labels(t, m, [][2]int{{1, 0}, {1, 1}, {1, 0}, {1, 1}}), "I.", "1.1", "II.", "2.1")
}

func TestCounter_BulletAndNone(t *testing.T) {
	m := NewModel()
	abs := &Abstract{}
	abs.Levels[0] = &Level{Format: "bullet", Text: "", Start: 1}
	abs.Levels[1] = &Level{Format: "none", Text: "Step %2", Start: 1}
	m.Abstracts[0] = abs
	m.Nums[1] = &Num{AbstractID: 0}
	assertLabels(t, labels(t, m, [][2]int{{1, 0}, {1, 1}}), "•", "Step ")
}

func TestCounter_UndefinedNumOrLevel(t *testing.T) {
	m := NewModel()
	m.Abstracts[0] = outline()
	m.Nums[1] = &Num{AbstractID: 0}
	m.Nums[2] = &Num{AbstractID: 9}
	got := labels(t, m, [][2]int{{7, 0}, {1, 5}, {2, 0}, {1, -1}, {1, 9}})
	assertLabels(t, got, "<none>", "<none>", "<none>", "<none>", "<none>")
}

func TestNumStyleLink(t *testing.T) {
	m := NewModel()
	m.Abstracts[0] = outline()
	m.Abstracts[1] = &Abstract{NumStyleLink: "OutlineList"}
	m.Nums[1] = &Num{AbstractID: 0}
	m.Nums[2] = &Num{AbstractID: 1}
	m.Styles["OutlineList"] = &Style{NumID: 1, HasNum: true}
	got := labels(t, m, [][2]int{{1, 0}, {2, 0}, {2, 1}})
	assertLabels(t, got, "1.", "2.", "2.a)")
}

func TestNumStyleLinkCycle(t *testing.T) {
	m := NewModel()
	m.Abstracts[0] = &Abstract{NumStyleLink: "A"}
	m.Abstracts[1] = &Abstract{NumStyleLink: "B"}
	m.Nums[1] = &Num{AbstractID: 0}
	m.Nums[2] = &Num{AbstractID: 1}
	m.Styles["A"] = &Style{NumID: 2, HasNum: true}
	m.Styles["B"] = &Style{NumID: 1, HasNum: true}
	if _, ok := m.LevelOf(1, 0); ok {
		t.Fatal("cyclic numStyleLink resolved to a level")
	}
}

func TestStyleNumbering(t *testing.T) {
	m := NewModel()
	abs := outline()
	abs.Levels[1].PStyle = "Heading2"
	m.Abstracts[0] = abs
	m.Nums[4] = &Num{AbstractID: 0}
	m.DefaultParagraphStyle = "Normal"
	m.Styles["Normal"] = &Style{}
	m.Styles["ListNumber"] = &Style{BasedOn: "Normal", NumID: 4, HasNum: true}
	m.Styles["ListNumber2"] = &Style{BasedOn: "ListNumber", NumID: 4, HasNum: true, Level: 1, HasLevel: true}
	m.Styles["Inherits"] = &Style{BasedOn: "ListNumber"}
	m.Styles["Heading2"] = &Style{NumID: 4, HasNum: true}
	m.Styles["Heading2Level0"] = &Style{NumID: 4, HasNum: true, HasLevel: true}
	m.Styles["Heading2Child"] = &Style{BasedOn: "Heading2"}
	m.Styles["Off"] = &Style{BasedOn: "ListNumber", HasNum: true, NumID: 0}
	m.Styles["LoopA"] = &Style{BasedOn: "LoopB"}
	m.Styles["LoopB"] = &Style{BasedOn: "LoopA"}

	cases := []struct {
		style      string
		num, level int
		ok         bool
	}{
		{"ListNumber", 4, 0, true},
		{"ListNumber2", 4, 1, true},
		{"Inherits", 4, 0, true},
		{"Heading2", 4, 1, true},
		{"Heading2Child", 4, 1, true},
		{"Heading2Level0", 4, 0, true},
		{"Off", 0, 0, false},
		{"", 0, 0, false},
		{"Missing", 0, 0, false},
		{"LoopA", 0, 0, false},
	}
	for _, tc := range cases {
		num, level, ok := m.StyleNumbering(tc.style)
		if num != tc.num || level != tc.level || ok != tc.ok {
			t.Errorf("StyleNumbering(%q) = %d, %d, %v; want %d, %d, %v", tc.style, num, level, ok, tc.num, tc.level, tc.ok)
		}
	}
}

func TestModelWithDoesNotModifyBase(t *testing.T) {
	base := NewModel()
	base.Abstracts[0] = outline()
	base.Nums[1] = &Num{AbstractID: 0}
	merged := base.With(map[int]*Abstract{5: outline()}, map[int]*Num{6: {AbstractID: 5}})
	if _, ok := merged.LevelOf(6, 0); !ok {
		t.Fatal("merged model lacks the added list")
	}
	if _, ok := merged.LevelOf(1, 0); !ok {
		t.Fatal("merged model lacks the base list")
	}
	if _, ok := base.LevelOf(6, 0); ok {
		t.Fatal("With modified the base model")
	}
	var nilModel *Model
	if _, ok := nilModel.With(nil, map[int]*Num{1: {AbstractID: 0}}).LevelOf(1, 0); ok {
		t.Fatal("num without abstract resolved")
	}
}
