// SPDX-FileCopyrightText: The halogenOS Project
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"syscall"
)

// sizeAndTimes is the size of a file and its modification and change times in nanoseconds. Every
// write to the file sets its change time.
type sizeAndTimes struct {
	Size  int64 `json:"size"`
	Mtime int64 `json:"mtime"`
	Ctime int64 `json:"ctime"`
}

// fileStat is the size, the times and the inode of a file. The inode also changes when another
// file is renamed over the path within one tick of the clock used for the times.
type fileStat struct {
	sizeAndTimes
	Inode int64 `json:"inode"`
}

func statOf(info fs.FileInfo) fileStat {
	s := fileStat{sizeAndTimes: sizeAndTimes{Size: info.Size()}}
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		s.Inode = int64(st.Ino)
		s.Mtime = st.Mtim.Sec*1e9 + st.Mtim.Nsec
		s.Ctime = st.Ctim.Sec*1e9 + st.Ctim.Nsec
	}
	return s
}

// readCache decodes the JSON cache stored in file. A cache only saves work, so a file that does
// not exist gives the zero T. A file that cannot be read or decoded gives the zero T too, after a
// line on standard error, since every run that follows does all of its work again until the cause
// is fixed.
func readCache[T any](file string) T {
	var cache T
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return cache
	}
	if err == nil {
		err = json.Unmarshal(data, &cache)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "kbuild_input_check: could not use the cache %s, so this run does all of its work: %v\n", file, err)
		var empty T
		return empty
	}
	return cache
}

// writeCache stores v as JSON in file. A failure gives a line on standard error and does not fail
// the run, since the result of the run does not depend on the cache.
func writeCache(file string, v any) {
	data, err := json.Marshal(v)
	if err == nil {
		err = writeFileAtomically(file, data)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "kbuild_input_check: could not write the cache %s, so the next run does more work: %v\n", file, err)
	}
}
