// SPDX-FileCopyrightText: The halogenOS Project
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"reflect"
	"testing"
)

// TestCache checks that a cache gives back what was written to it, and that a cache that does not
// exist or cannot be decoded gives the zero value, so that the run does all of its work.
func TestCache(t *testing.T) {
	file := t.TempDir() + "/cache"
	if got := readCache[map[string]cacheEntry](file); got != nil {
		t.Errorf("a missing cache gave %v", got)
	}

	written := map[string]cacheEntry{"/a": {fileStat{sizeAndTimes{Size: 1, Mtime: 3, Ctime: 4}, 2}, "hash"}}
	writeCache(file, written)
	if got := readCache[map[string]cacheEntry](file); !reflect.DeepEqual(got, written) {
		t.Errorf("got %v, want %v", got, written)
	}

	if err := os.WriteFile(file, []byte(`{"/a": {"stat": {"size": 1}}, "/b"`), 0666); err != nil {
		t.Fatal(err)
	}
	if got := readCache[map[string]cacheEntry](file); got != nil {
		t.Errorf("a damaged cache gave %v", got)
	}
}
