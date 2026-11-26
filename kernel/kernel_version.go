// SPDX-FileCopyrightText: The halogenOS Project
// SPDX-License-Identifier: Apache-2.0

package kernel

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	mkparser "android/soong/androidmk/parser"

	"github.com/google/blueprint/pathtools"
)

// kernelVersion is the version of a kernel source: VERSION and PATCHLEVEL of its Makefile.
type kernelVersion struct{ version, patchLevel int }

func (v kernelVersion) atLeast(o kernelVersion) bool {
	return v.version > o.version || v.version == o.version && v.patchLevel >= o.patchLevel
}

func (v kernelVersion) String() string { return fmt.Sprintf("%d.%d", v.version, v.patchLevel) }

// sourceFileSystem is the file system of the source tree, which a module context has through
// blueprint, although android.ModuleContext does not declare it.
type sourceFileSystem interface{ Fs() pathtools.FileSystem }

// readSourceKernelVersion reads the version of a kernel source from its Makefile in the source tree,
// which Soong then reads again when it changes.
func readSourceKernelVersion(ctx interface{ AddNinjaFileDeps(deps ...string) }, makefile string) (kernelVersion, error) {
	ctx.AddNinjaFileDeps(makefile)
	r, err := ctx.(sourceFileSystem).Fs().Open(makefile)
	if err != nil {
		return kernelVersion{}, fmt.Errorf("reading %s: %w", makefile, err)
	}
	defer r.Close()
	return readKernelVersion(makefile, r)
}

// readKernelVersion reads the version of a kernel source from its Makefile: the values of the first
// assignments of VERSION and PATCHLEVEL, which have to be numbers.
func readKernelVersion(file string, r io.Reader) (kernelVersion, error) {
	nodes, errs := mkparser.NewParser(file, r).Parse()
	if len(errs) > 0 {
		return kernelVersion{}, fmt.Errorf("the Makefile cannot be parsed: %w", errs[0])
	}
	values := make(map[string]*mkparser.MakeString)
	for _, n := range nodes {
		if a, ok := n.(*mkparser.Assignment); ok && a.Target == nil && a.Name.Const() {
			if variable := strings.TrimSpace(a.Name.Value(nil)); values[variable] == nil {
				values[variable] = a.Value
			}
		}
	}
	number := func(variable string) (int, error) {
		v := values[variable]
		if v != nil && v.Const() {
			if n, err := strconv.Atoi(strings.TrimSpace(v.Value(nil))); err == nil {
				return n, nil
			}
		}
		return 0, fmt.Errorf("the Makefile assigns no number to %s", variable)
	}
	version, err := number("VERSION")
	if err != nil {
		return kernelVersion{}, err
	}
	patchLevel, err := number("PATCHLEVEL")
	if err != nil {
		return kernelVersion{}, err
	}
	return kernelVersion{version, patchLevel}, nil
}
