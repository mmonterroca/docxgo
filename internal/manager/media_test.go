// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package manager

import (
	"math"
	"strconv"
	"testing"
)

func TestMediaManager_AddAfterHighNumbers(t *testing.T) {
	for _, tt := range []struct {
		existing []int
		want     []string
	}{
		{nil, []string{"image1.png", "image2.png"}},
		{[]int{7, 3}, []string{"image8.png", "image9.png"}},
		{[]int{math.MaxInt}, []string{"image1.png", "image2.png"}},
		{[]int{math.MaxInt, 4, math.MaxInt - 1}, []string{"image5.png", "image6.png"}},
		{[]int{maxMediaCounter, maxMediaCounter + 1, maxMediaCounter + 3}, []string{"image1073741826.png", "image1073741828.png"}},
	} {
		mm := NewMediaManager(NewIDGenerator())
		for _, n := range tt.existing {
			mm.Reserve("word/media/image" + strconv.Itoa(n) + ".png")
		}
		for _, want := range tt.want {
			_, path, err := mm.Add([]byte("x"), "photo.png")
			if err != nil {
				t.Fatal(err)
			}
			if path != "word/media/"+want {
				t.Errorf("after %v the new image is %s, want %s", tt.existing, path, want)
			}
		}
	}
}
