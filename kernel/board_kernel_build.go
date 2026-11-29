// SPDX-FileCopyrightText: The halogenOS Project
// SPDX-License-Identifier: Apache-2.0

package kernel

import (
	"fmt"
	"path"
	"strconv"
	"strings"

	"android/soong/android"

	"github.com/google/blueprint/proptools"
)

// boardKernelBuild is the kernel_build module that the board variables give: its properties, and
// the names and the next steps that its messages use for them.
type boardKernelBuild struct {
	properties     *kernelBuildProperties
	names          settingNames
	sourceDirSteps sourceDirSteps
}

// boardKernelBuildProperties converts the namespace into the kernel_build module. kernel_build
// checks the values, so a problem that it finds is reported with the board variable. A value that
// does not convert is reported here.
func boardKernelBuildProperties(ctx android.LoadHookContext, vars boardVars) boardKernelBuild {
	kernelDir := vars.value(targetKernelSource)
	arch := kernelArch(vars.value(targetKernelArch), ctx.Config().DevicePrimaryArchType())
	dtsDir := path.Join("arch", arch, "boot", "dts")
	dtImagesVars := fmt.Sprintf("BOARD_INCLUDE_DTB_IN_BOOTIMG, %s or %s", targetNeedsDtboimage, boardKernelSeparatedDtbo)
	steps := sourceDirSteps{
		add:    fmt.Sprintf("Add a link to the directory that contains these files directly inside %s of %s.", dtsDir, targetKernelSource),
		remove: fmt.Sprintf("Remove the link to it from %s of %s.", dtsDir, targetKernelSource),
	}
	names := settingNames{
		propKernelDir:           targetKernelSource.name,
		propExtraSourceDirs:     fmt.Sprintf("the links directly inside %s of %s", dtsDir, targetKernelSource),
		propKernelArch:          targetKernelArch.name,
		propImage:               boardKernelImageName.name,
		propDefconfig:           targetKernelConfig.name,
		propConfigFragments:     targetKernelConfig.name,
		propExternalModules:     targetKernelExtModules.name,
		propExternalModulesRoot: targetKernelExtModuleRoot.name,
		propExternalModulesDirs: targetKernelExtModules.name,
		propExternalKbuildDirs:  targetKernelExtModules.name,
		propModuleRenames:       targetModuleAliases.name,
		propDtImages:            dtImagesVars,
		propDtImagesMerge:       boardUsesQcomMergeDtbsScript.name,
		propDtboPageSize:        boardKernelPagesize.name,
	}

	p := &kernelBuildProperties{
		Kernel_dir:        proptools.StringPtr(kernelDir),
		Extra_source_dirs: linkedSourceDirs(ctx, kernelDir, dtsDir),
		Kernel_arch:       proptools.StringPtr(arch),
		Image:             vars.optional(boardKernelImageName),
		Module_renames:    vars.words(targetModuleAliases),
	}
	if config := vars.words(targetKernelConfig); len(config) > 0 {
		p.Defconfig = proptools.StringPtr(config[0])
		p.Config_fragments = config[1:]
	}
	// TARGET_KERNEL_CLANG_PATH wins over TARGET_KERNEL_CLANG_VERSION.
	if v := vars.value(targetKernelClangPath); v != "" {
		p.Clang_dir = proptools.StringPtr(v)
		names[propClangDir] = targetKernelClangPath.name
	} else if v := vars.value(targetKernelClangVersion); v != "" {
		p.Clang_dir = proptools.StringPtr(path.Join(clangBase, "clang-"+v))
		names[propClangDir] = targetKernelClangVersion.name
	}
	if vars.isSet(targetKernelExtModules) {
		var dirs, kbuildDirs []string
		for _, word := range vars.words(targetKernelExtModules) {
			if dir, kbuildOnly := strings.CutSuffix(word, kbuildDirSuffix); kbuildOnly {
				kbuildDirs = append(kbuildDirs, dir)
			} else {
				dirs = append(dirs, word)
			}
		}
		p.External_modules = []externalModuleTreeProperties{{
			Root:        vars.optional(targetKernelExtModuleRoot),
			Dirs:        proptools.NewSimpleConfigurable(dirs),
			Kbuild_dirs: proptools.NewSimpleConfigurable(kbuildDirs),
		}}
	}

	partitionVars := ctx.Config().PartitionVariables()
	if partitionVars.BoardIncludeDtbInBootimg || vars.isTrue(targetNeedsDtboimage) || vars.isTrue(boardKernelSeparatedDtbo) {
		p.Dt_images.Merge = proptools.StringPtr(mergeNone)
		if vars.isTrue(boardUsesQcomMergeDtbsScript) {
			p.Dt_images.Merge = proptools.StringPtr(mergeQcom)
		}
		if pageSize := vars.optional(boardKernelPagesize); pageSize != nil {
			if n, err := strconv.ParseInt(*pageSize, 10, 64); err != nil {
				ctx.ModuleErrorf("%s is %q, which is not a number. Set %s to the page size of the device in bytes, such as 4096.",
					boardKernelPagesize, *pageSize, boardKernelPagesize)
			} else {
				p.Dt_images.Dtbo_page_size = proptools.Int64Ptr(n)
			}
		}
	}
	return boardKernelBuild{properties: p, names: names, sourceDirSteps: steps}
}

// kbuildDirSuffix ends a word of TARGET_KERNEL_EXT_MODULES that names a directory of
// external_modules.kbuild_dirs.
const kbuildDirSuffix = ":kbuild"

// kernelArch gives the kernel architecture for a value of TARGET_KERNEL_ARCH: for the name of a
// device architecture, such as x86_64, its kernel architecture, such as x86, and any other value as
// it is. Without a value it is the kernel architecture of the device's primary architecture.
func kernelArch(value string, device android.ArchType) string {
	arch := device
	if value != "" && arch.UnmarshalText([]byte(value)) != nil {
		return value
	}
	if arches, ok := kernelArches[arch]; ok {
		return arches[0]
	}
	return value
}

// linkedSourceDirs gives the directories outside kernelDir that the links directly inside dtsDir of
// the kernel source lead to, such as the device tree sources that a Qualcomm kernel takes from
// another repository, each once and in byte order. A link that the build cannot use is reported.
func linkedSourceDirs(ctx android.LoadHookContext, kernelDir, dtsDir string) []string {
	dts := path.Join(kernelDir, dtsDir)
	entries, err := ctx.GlobWithDeps(dts+"/*", nil)
	if err != nil {
		ctx.ModuleErrorf("glob of %s: %s", dts, err)
		return nil
	}
	if len(entries) > 0 {
		// The glob makes Soong analyse again when a link appears or disappears, or when its target
		// becomes a directory. A link that is pointed at another directory is replaced in dts,
		// which changes the modification time of dts.
		ctx.AddNinjaFileDeps(dts)
	}
	links := make(map[string]dtsLink)
	for _, e := range entries {
		// The glob marks a directory, and a link to one, with a trailing slash.
		if link := android.PathForSource(ctx, strings.TrimSuffix(e, "/")); ctx.IsSymlink(link) {
			links[link.String()] = dtsLink{target: ctx.Readlink(link), toDir: strings.HasSuffix(e, "/")}
		}
	}
	exists := func(p string) bool { return android.ExistentPathForSource(ctx, p).Valid() }
	dirs, problems := linkTargetsOutside(kernelDir, links, exists)
	for _, problem := range problems {
		ctx.ModuleErrorf("%s", problem)
	}
	return dirs
}

// dtsLink is a link directly inside the dts directory: the target that it contains, and whether it
// leads to a directory.
type dtsLink struct {
	target string
	toDir  bool
}

// linkTargetsOutside gives the directories outside kernelDir that links lead to, each once and in
// byte order, and a message with the next step for each link to an absolute path, out of the source
// tree or to a target that does not exist. links maps the path of each link from the tree top to
// the link. exists reports whether a path from the tree top exists; it tells a link to a file, which
// is no source directory, from a link to nothing.
func linkTargetsOutside(kernelDir string, links map[string]dtsLink, exists func(string) bool) (dirs, problems []string) {
	for _, linkPath := range android.SortedKeys(links) {
		link := links[linkPath]
		if path.IsAbs(link.target) {
			problems = append(problems, fmt.Sprintf("The link %s leads to the absolute path %s. "+
				"Replace it with a link relative to its own directory.", linkPath, link.target))
			continue
		}
		dir := path.Join(path.Dir(linkPath), link.target)
		switch {
		case dir == ".." || strings.HasPrefix(dir, "../"):
			problems = append(problems, fmt.Sprintf("The link %s leads to %s, outside the source tree. "+
				"Move the directory into the source tree, and link to it there.", linkPath, link.target))
		case !link.toDir && !exists(dir):
			problems = append(problems, fmt.Sprintf("The link %s leads to %s, which does not exist. "+
				"Sync the repository to %s.", linkPath, link.target, dir))
		case link.toDir && dir != kernelDir && !strings.HasPrefix(dir, kernelDir+"/"):
			dirs = append(dirs, dir)
		}
	}
	return android.SortedUniqueStrings(dirs), problems
}
