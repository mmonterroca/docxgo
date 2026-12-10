// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca

package ooxmlmerge

import (
	"reflect"
	"testing"
)

func mapPointer(m map[string]string) uintptr {
	return reflect.ValueOf(m).Pointer()
}

// A node that declares no prefix shares its parent's scope instead of
// copying it; only a declaring node gets a scope of its own.
func TestParseSharesScopeUntilDeclaration(t *testing.T) {
	root, err := Parse([]byte(`<w:document xmlns:w="`+wordNS+`"><w:body><w:p/><a:x xmlns:a="`+drawingNS+`"/></w:body></w:document>`), nil)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	body := root.Children[0]
	para, declaring := body.Children[0], body.Children[1]

	if mapPointer(body.namespaces) != mapPointer(root.namespaces) || mapPointer(para.namespaces) != mapPointer(root.namespaces) {
		t.Fatal("non-declaring descendants should share the root scope")
	}
	if mapPointer(declaring.namespaces) == mapPointer(root.namespaces) {
		t.Fatal("a declaring node should get its own scope")
	}
	if _, ok := root.namespaces["a"]; ok {
		t.Fatal("a child's declaration leaked into its parent's scope")
	}
	if declaring.Name.Namespace != drawingNS || para.Name.Namespace != wordNS {
		t.Fatalf("names resolved to %q and %q", declaring.Name.Namespace, para.Name.Namespace)
	}
}

func TestParseDoesNotModifyInheritedScope(t *testing.T) {
	inherited := map[string]string{"w": wordNS}
	if _, err := Parse([]byte(`<w:p xmlns:a="`+drawingNS+`"><a:x/></w:p>`), inherited); err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(inherited) != 1 {
		t.Fatalf("inherited scope was modified: %v", inherited)
	}
}

func TestParseResolvesXMLPrefixWithoutBinding(t *testing.T) {
	root, err := Parse([]byte(`<w:t xmlns:w="`+wordNS+`" xml:space="preserve">a</w:t>`), nil)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if _, ok := root.Attr(QName{Namespace: xmlNamespace, Local: "space"}); !ok {
		t.Fatalf("xml:space did not resolve to %q: %+v", xmlNamespace, root.Attributes)
	}
}

// Rendering declares missing prefixes on the output without writing them
// into the caller's scope.
func TestRenderDoesNotModifyContext(t *testing.T) {
	node, err := Parse([]byte(`<a:x xmlns:a="`+drawingNS+`"/>`), nil)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	context := map[string]string{"w": wordNS}
	if _, err := RenderInContext(node, context); err != nil {
		t.Fatalf("RenderInContext: %v", err)
	}
	if len(context) != 1 {
		t.Fatalf("context was modified: %v", context)
	}
}
