package manager

import (
	"cmp"
	"runtime/debug"
)

// Versions returns the version of the application and that of the goisam that it
// uses. Go writes them in the program when it builds it: from the tag, or from the
// commit if there is none.
func Versions() (mine, lib string) {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		info = &debug.BuildInfo{}
	}
	return versionsIn(info)
}

func versionsIn(info *debug.BuildInfo) (mine, lib string) {
	lib = "?"
	mine = cmp.Or(info.Main.Version, "(devel)")
	for _, d := range info.Deps {
		if d.Path == "github.com/jncss/goisam" {
			if d.Replace != nil { // a copy in this machine
				d = d.Replace
			}
			lib = cmp.Or(d.Version, d.Path)
		}
	}
	return mine, lib
}
