// SPDX-FileCopyrightText: The halogenOS Project
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"reflect"
	"testing"
)

// fakeCmdReader stands in for the make run that reads .cmd files. It gives the variables set for
// each file handed to it and records which files it was handed.
type fakeCmdReader struct {
	variables map[string][]cmdVariable
	handed    []string
}

func (r *fakeCmdReader) read(files []string, _ string) ([]cmdValue, error) {
	r.handed = append(r.handed, files...)
	var values []cmdValue
	for _, f := range files {
		for _, v := range r.variables[f] {
			values = append(values, cmdValue{f, v})
		}
	}
	return values, nil
}

// readThroughCache runs readRecordedReads with the cache in cacheFile and returns the values and
// the files handed to r.
func (r *fakeCmdReader) readThroughCache(t *testing.T, cacheFile string, files ...string) ([]cmdValue, []string) {
	t.Helper()
	r.handed = nil
	values, err := readRecordedReads(cacheFile, files, r.read)
	if err != nil {
		t.Fatal(err)
	}
	return values, r.handed
}

// rewriteKeepingSizeAndMtime writes data, which has the size of the old content, to file and sets
// the modification time back until the change time of the file has moved.
func rewriteKeepingSizeAndMtime(t *testing.T, file, data string) {
	t.Helper()
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	before := statOf(info)
	if err := os.WriteFile(file, []byte(data), 0666); err != nil {
		t.Fatal(err)
	}
	for {
		if err := os.Chtimes(file, info.ModTime(), info.ModTime()); err != nil {
			t.Fatal(err)
		}
		after, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		if st := statOf(after); st.Ctime != before.Ctime {
			if st.Size != before.Size || st.Mtime != before.Mtime {
				t.Fatalf("the rewrite changed more than the change time: %+v, then %+v", before, st)
			}
			return
		}
	}
}

// TestRecordedReads checks that make reads only the .cmd files that are new or whose size or times
// changed, that the values come in the order of the files, that the cache contains only the
// current files, and that the cache is written only when an entry changed.
func TestRecordedReads(t *testing.T) {
	o := tree(t, map[string]string{".a.o.cmd": "a", ".b.o.cmd": "b"})
	a, b, c := o+"/.a.o.cmd", o+"/.b.o.cmd", o+"/.c.o.cmd"
	cache := o + "/recorded_reads.json"
	r := &fakeCmdReader{variables: map[string][]cmdVariable{
		a: {{"source_a.o", []string{"a.c"}}, {"deps_a.o", []string{"a.h"}}},
		b: {{"source_b.o", []string{"b.c"}}},
	}}
	want := []cmdValue{
		{a, cmdVariable{"source_a.o", []string{"a.c"}}},
		{a, cmdVariable{"deps_a.o", []string{"a.h"}}},
		{b, cmdVariable{"source_b.o", []string{"b.c"}}},
	}
	if got, handed := r.readThroughCache(t, cache, a, b); !reflect.DeepEqual(got, want) || !reflect.DeepEqual(handed, []string{a, b}) {
		t.Errorf("first run: got %q after reading %q, want %q after reading both files", got, handed, want)
	}
	written, err := os.Stat(cache)
	if err != nil {
		t.Fatal(err)
	}
	if got, handed := r.readThroughCache(t, cache, a, b); !reflect.DeepEqual(got, want) || handed != nil {
		t.Errorf("unchanged files: got %q after reading %q, want %q from the cache", got, handed, want)
	}
	if after, err := os.Stat(cache); err != nil || statOf(after) != statOf(written) {
		t.Errorf("the cache was written again although no file changed")
	}

	// A file whose change time alone moved is read again, a new one is read, and a removed one
	// leaves the cache.
	rewriteKeepingSizeAndMtime(t, a, "A")
	if err := os.WriteFile(c, []byte("c"), 0666); err != nil {
		t.Fatal(err)
	}
	r.variables[a] = []cmdVariable{{"source_a.o", []string{"a2.c"}}}
	r.variables[c] = []cmdVariable{{"source_c.o", []string{"c.c"}}}
	want = []cmdValue{{a, cmdVariable{"source_a.o", []string{"a2.c"}}}, {c, cmdVariable{"source_c.o", []string{"c.c"}}}}
	if got, handed := r.readThroughCache(t, cache, a, c); !reflect.DeepEqual(got, want) || !reflect.DeepEqual(handed, []string{a, c}) {
		t.Errorf("after the changes: got %q after reading %q, want %q after reading both files", got, handed, want)
	}
	files := readCache[recordedReadsCache](cache).Files
	if _, kept := files[b]; kept || len(files) != 2 {
		t.Errorf("the cache does not contain exactly the current files: %v", files)
	}
}

// TestRecordedReadsOfOtherReader checks that make reads every file again when the cache was
// written with another format or other patterns.
func TestRecordedReadsOfOtherReader(t *testing.T) {
	o := tree(t, map[string]string{".a.o.cmd": "a"})
	a, cache := o+"/.a.o.cmd", o+"/recorded_reads.json"
	r := &fakeCmdReader{variables: map[string][]cmdVariable{a: {{"source_a.o", []string{"a.c"}}}}}
	r.readThroughCache(t, cache, a)
	current := readCache[recordedReadsCache](cache)
	for _, other := range []recordedReadsCache{
		{Format: recordedReadsFormat + 1, Patterns: recordedReadPatterns, Files: current.Files},
		{Format: recordedReadsFormat, Patterns: recordedReadPatterns + " savedcmd_%", Files: current.Files},
	} {
		writeCache(cache, other)
		if _, handed := r.readThroughCache(t, cache, a); len(handed) != 1 {
			t.Errorf("format %d and patterns %q: read %q, want the file read again", other.Format, other.Patterns, handed)
		}
	}
}

// TestStaleWildcardWord checks a known limitation and why it leaves the result of the check as it
// is: the entry for an unchanged .cmd file still contains the word to which make expanded
// `$(wildcard include/config/X)` after that file is deleted. The word is a path in the object
// directory, which is allowed and lies in no toolchain directory, so the check finds the same
// reads as with the values make would read now.
func TestStaleWildcardWord(t *testing.T) {
	root := tree(t, map[string]string{"o/.a.o.cmd": "a", "o/include/config/X": "", "clang/lib/stddef.h": ""})
	o := root + "/o"
	a := o + "/.a.o.cmd"
	r := &fakeCmdReader{variables: map[string][]cmdVariable{a: {{"deps_a.o", []string{"include/config/X"}}}}}
	r.readThroughCache(t, o+"/recorded_reads.json", a)
	if err := os.Remove(o + "/include/config/X"); err != nil {
		t.Fatal(err)
	}
	cached, _ := r.readThroughCache(t, o+"/recorded_reads.json", a)
	if !reflect.DeepEqual(cached, []cmdValue{{a, cmdVariable{"deps_a.o", []string{"include/config/X"}}}}) {
		t.Fatalf("the cached entry does not contain the expanded word: %q", cached)
	}

	readNow := []cmdValue{{a, cmdVariable{"deps_a.o", []string{}}}}
	bases := readBases{objDir: o, autoConf: o + "/include/config/auto.conf.cmd", srcTree: root + "/k"}
	allowed, toolchains := mustAllow(t, o, root+"/clang"), mustAllow(t, root+"/clang")
	badCached, listCached := checkValues(cached, bases, root, allowed, toolchains)
	badNow, listNow := checkValues(readNow, bases, root, allowed, toolchains)
	if !reflect.DeepEqual(badCached, badNow) || !reflect.DeepEqual(listCached, listNow) {
		t.Errorf("the stale word changed the result: %q, %q, want %q, %q", badCached, listCached, badNow, listNow)
	}
}

// TestCheckNeedsCache checks that the check mode fails without -cache.
func TestCheckNeedsCache(t *testing.T) {
	err := runCheck([]string{"-make", "make", "-objdir", "/o", "-srctree", "/k", "-scan", "/o", "-reads", "/r", "-next-step", "x"})
	if err == nil {
		t.Errorf("the check mode ran without -cache")
	}
}
