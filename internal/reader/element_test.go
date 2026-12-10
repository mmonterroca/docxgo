// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package reader

import (
	"strings"
	"testing"
	"time"
)

func TestParseXMLTree_MixedContentText(t *testing.T) {
	// Nodes that are not entirely whitespace are kept whole and joined;
	// whitespace-only nodes between children are dropped.
	tree, err := parseXMLTree([]byte(`<x>a<!-- c -->b <y/>  <z/> c</x>`), nil)
	if err != nil {
		t.Fatalf("parseXMLTree: %v", err)
	}
	if want := "ab  c"; tree.Text != want {
		t.Fatalf("Text = %q, want %q", tree.Text, want)
	}
}

// Comments split character data into one node per segment. Accumulating
// them must stay linear.
func TestParseXMLTree_ManyTextNodesIsLinear(t *testing.T) {
	const n = 400000
	data := []byte("<x><y/>" + strings.Repeat("a<!---->", n) + "</x>")

	start := time.Now()
	tree, err := parseXMLTree(data, nil)
	if err != nil {
		t.Fatalf("parseXMLTree: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("parsing %d text nodes took %v", n, elapsed)
	}
	if tree.Text != strings.Repeat("a", n) {
		t.Fatalf("len(Text) = %d, want %d", len(tree.Text), n)
	}
}
