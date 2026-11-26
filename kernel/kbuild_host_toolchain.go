// SPDX-FileCopyrightText: The halogenOS Project
// SPDX-License-Identifier: Apache-2.0

package kernel

import (
	"android/soong/android"
	"android/soong/cc"
	"android/soong/cc/config"

	"github.com/google/blueprint"
)

// muslSysroot is the sysroot that the host programs of the kernel build compile and link against.
// It holds the same musl as external/musl, which the musl variants of kbuild_host_libraries are
// compiled against: both are musl 1.2.5 (external/musl/VERSION and the version string of the
// sysroot's libc.a, checked 2026-11-28).
const muslSysroot = buildTools + "/sysroots/x86_64-unknown-linux-musl"

// pkgConfigWithoutPackages is the pkg-config that the kernel build finds first on its PATH: it
// knows no package. The tree has no false program that runs under another name.
const pkgConfigWithoutPackages = "build/custom/kernel/tools/pkg-config"

// kbuildHostLibraries is the host static library of build/custom/kernel that links the libraries
// of external/boringssl and external/elfutils for the host programs of the kernel build. Every
// kernel_build module depends on it, so that external/elfutils grants its visibility to that one
// package.
const kbuildHostLibraries = "kbuild_host_libraries"

var hostLibrariesTag = dependencyTag{name: kbuildHostLibraries}

// addHostLibrariesDep adds the dependency on the musl static variant of kbuild_host_libraries.
func addHostLibrariesDep(ctx android.BottomUpMutatorContext) {
	variations := append(ctx.Config().CompileTargets().HostMuslTarget.Variations(),
		blueprint.Variation{Mutator: "link", Variation: "static"})
	ctx.AddFarVariationDependencies(variations, hostLibrariesTag, kbuildHostLibraries)
}

// hostLibraries is what kbuild_host_libraries gives the host programs of the kernel build, such as
// libcrypto for extract-cert, libelf for objtool and libdw for gendwarfksyms, as cc gives it to a
// module that links the library.
type hostLibraries struct {
	// archives are the archive of kbuild_host_libraries and those of the static libraries it
	// links, in link order.
	archives android.Paths
	// includeDirs and systemIncludeDirs are the include directories that it exports, for -I and
	// -isystem.
	includeDirs, systemIncludeDirs android.Paths
}

// cflags are the compiler flags of the include directories, -I and -isystem as cc writes them, in
// bash words.
func (l hostLibraries) cflags() []string {
	var flags []string
	for _, d := range l.includeDirs {
		flags = append(flags, "-I"+treeWord(d.String()))
	}
	for _, d := range l.systemIncludeDirs {
		flags = append(flags, "-isystem", treeWord(d.String()))
	}
	return flags
}

// readHostLibraries reads the hostLibraries from the cc providers of kbuild_host_libraries, and
// reports an error and false when Soong builds no archive of it.
func readHostLibraries(ctx android.ModuleContext) (hostLibraries, bool) {
	var libs hostLibraries
	ctx.VisitDirectDepsProxy(func(m android.ModuleProxy) {
		if ctx.OtherModuleDependencyTag(m) != hostLibrariesTag {
			return
		}
		if info, ok := android.OtherModuleProvider(ctx, m, cc.StaticLibraryInfoProvider); ok {
			libs.archives = info.TransitiveStaticLibrariesForOrdering.ToList()
		}
		if info, ok := android.OtherModuleProvider(ctx, m, cc.FlagExporterInfoProvider); ok {
			libs.includeDirs, libs.systemIncludeDirs = info.IncludeDirs, info.SystemIncludeDirs
		}
	})
	if len(libs.archives) == 0 {
		ctx.ModuleErrorf("Soong does not build an archive of %s. Sync external/boringssl and external/elfutils, which define the libraries that %s links.",
			kbuildHostLibraries, kbuildHostLibraries)
		return hostLibraries{}, false
	}
	return libs, true
}

// muslTriple is the clang target of the host programs: that of the musl variants of
// kbuild_host_libraries.
func muslTriple(ctx android.ModuleContext) string {
	target := ctx.Config().CompileTargets().HostMuslTarget
	return config.FindToolchain(target.Os, target.Arch, false).ClangTriple()
}

// hostMakeVars gives the make variables of the host programs, which the kbuild rule and the header
// rule share: they are compiled for the triple against the sysroot $SYSROOT, with the further
// cflags, bash words inside double quotes, and linked statically.
func hostMakeVars(triple string, cflags ...string) string {
	target := "--target=" + triple + " --sysroot=$SYSROOT"
	return `"HOSTCFLAGS=` + words(append([]string{target}, cflags...)...) +
		`" "HOSTLDFLAGS=` + target + ` -fuse-ld=lld --rtlib=compiler-rt -static"`
}
