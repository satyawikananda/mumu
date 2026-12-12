package linpackage

import (
	"fmt"

	"mumu/internal/mpvmanifest"
)

// readRuntimeManifest parses libmpv/runtime.json and checks the identity of a
// Linux runtime. The files it names are verified by checkRuntime.
func (s stage) readRuntimeManifest() (mpvmanifest.Manifest, Check) {
	dir, err := s.join(RuntimeDir)
	if err != nil {
		return mpvmanifest.Manifest{}, failed("runtime-manifest", err)
	}
	manifest, err := mpvmanifest.Read(dir)
	if err != nil {
		return manifest, failed("runtime-manifest", err)
	}

	switch {
	case manifest.Schema != 1:
		return manifest, errorf("runtime-manifest", "schema %d, want 1", manifest.Schema)
	case manifest.Target != "linux/amd64":
		return manifest, errorf("runtime-manifest", "target %q, want linux/amd64", manifest.Target)
	case manifest.Features.GPL:
		return manifest, errorf("runtime-manifest", "the runtime is a GPL build; releases require LGPL")
	case manifest.Features.Video != "software":
		return manifest, errorf("runtime-manifest", "video %q, want software", manifest.Features.Video)
	case manifest.Features.GLIBC == "":
		return manifest, errorf("runtime-manifest", "the manifest declares no glibc baseline")
	case len(manifest.Files) == 0:
		return manifest, errorf("runtime-manifest", "the manifest pins no files")
	}

	return manifest, ok("runtime-manifest",
		fmt.Sprintf("schema 1, linux/amd64, %d files, glibc %s", len(manifest.Files), manifest.Features.GLIBC))
}
