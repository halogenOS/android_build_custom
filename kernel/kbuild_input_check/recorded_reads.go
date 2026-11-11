// SPDX-FileCopyrightText: The halogenOS Project
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"os"
)

// recordedReadPatterns are the make patterns that match the variables in which kbuild records the
// files read to build an object: source_ for its source file, deps_ for the files it included.
const recordedReadPatterns = "source_% deps_%"

// recordedReadsFormat is the version of the entries in recordedReadsCache. Increase it with every
// change to cachedCmdFile or to the way readCmdValues reads the variables, so that make reads every
// .cmd file again after such a change.
const recordedReadsFormat = 1

// recordedReadsCache is the cache used by the check mode: the format and the patterns with which
// its entries were read, and the entry for each .cmd file, keyed by the path of the file.
type recordedReadsCache struct {
	Format   int                      `json:"format"`
	Patterns string                   `json:"patterns"`
	Files    map[string]cachedCmdFile `json:"files"`
}

// cachedCmdFile is the entry for one .cmd file: the size and times of the file taken before make
// read it, and the variables read by make from it.
type cachedCmdFile struct {
	Stat      sizeAndTimes  `json:"stat"`
	Variables []cmdVariable `json:"variables"`
}

// readRecordedReads returns the variables matching recordedReadPatterns in files, in the order of
// files. It hands read only the files that are new or whose size or times differ from the entry
// for them in cacheFile, and stores the entries for files in cacheFile.
//
// The values contain the words to which make expanded the `$(wildcard include/config/...)` entries
// written by fixdep. A config file that appears later makes kbuild build the object again and
// rewrite its .cmd file. A word stored for a config file that disappeared is a path in the -objdir
// directory, so the check gives the same result while -objdir is allowed and lies in no -toolchain
// directory.
func readRecordedReads(cacheFile string, files []string, read func(files []string, patterns string) ([]cmdValue, error)) ([]cmdValue, error) {
	cache := readCache[recordedReadsCache](cacheFile)
	if cache.Format != recordedReadsFormat || cache.Patterns != recordedReadPatterns {
		cache.Files = nil
	}
	entries := make(map[string]cachedCmdFile, len(files))
	var changed []string
	for _, f := range files {
		info, err := os.Stat(f)
		if err != nil {
			return nil, fmt.Errorf("could not check whether the .cmd file changed: %w", err)
		}
		st := statOf(info).sizeAndTimes
		if c, ok := cache.Files[f]; ok && c.Stat == st {
			entries[f] = c
			continue
		}
		entries[f] = cachedCmdFile{Stat: st}
		changed = append(changed, f)
	}

	fresh, err := read(changed, recordedReadPatterns)
	if err != nil {
		return nil, err
	}
	for _, v := range fresh {
		e := entries[v.file]
		e.Variables = append(e.Variables, v.cmdVariable)
		entries[v.file] = e
	}

	var values []cmdValue
	for _, f := range files {
		for _, v := range entries[f].Variables {
			values = append(values, cmdValue{f, v})
		}
	}
	// With no file read, every entry came from the cache, so equal counts mean that no entry was
	// dropped either and the cache in cacheFile is still up to date.
	if len(changed) > 0 || len(entries) != len(cache.Files) {
		writeCache(cacheFile, recordedReadsCache{Format: recordedReadsFormat, Patterns: recordedReadPatterns, Files: entries})
	}
	return values, nil
}
