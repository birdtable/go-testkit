// Package homevars is testkit's list of the variables each system reads for the person's home,
// configuration, cache, state and temp folders: Isolate points a test's at a folder of its own from
// this list alone. go-proc keeps the same list for proc.HomeEnv, and a go-proc test, which runs under
// testkit's isolation, fails when the two differ. It imports the
// standard library only.
package homevars

import (
	"path/filepath"
	"slices"
	"strings"
)

// Folders is each variable a program on goos reads for the person's home, configuration, cache,
// state or temp folder, each naming one folder, in a fixed order. On every system: HOME, the five
// XDG_ folders, which git reads on every system, and TMPDIR, TMP and TEMP, which a portable runtime
// such as Python's reads on every system. On windows also USERPROFILE, APPDATA and LOCALAPPDATA,
// from which Windows and os read the home, the configuration and the cache.
func Folders(goos string) []string {
	names := []string{"HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR", "TMPDIR", "TMP", "TEMP"}
	if goos == "windows" {
		names = append(names, "USERPROFILE", "APPDATA", "LOCALAPPDATA")
	}
	return names
}

// Halves is each variable a program on goos reads that names USERPROFILE's folder in two parts,
// none on any system but windows: HOMEDRIVE, its volume, and HOMEPATH, the rest.
func Halves(goos string) []string {
	if goos == "windows" {
		return []string{"HOMEDRIVE", "HOMEPATH"}
	}
	return nil
}

// Under is NAME=value for each of Folders on this system, each a folder of its own beneath root
// named for the variable in lower case, then each of Halves, naming USERPROFILE's. Root is taken as
// given, so a relative one gives relative values; it makes no folder.
func Under(root string) []string {
	var env []string
	profile := ""
	for _, k := range Folders(Here) {
		v := filepath.Join(root, strings.ToLower(k))
		if k == "USERPROFILE" {
			profile = v
		}
		env = append(env, k+"="+v)
	}
	return append(env, HalvesOf(Here, profile)...)
}

// HalvesOf is NAME=value for each of Halves on goos, the two naming the folder profile.
func HalvesOf(goos, profile string) []string {
	halves := Halves(goos)
	if len(halves) != 2 {
		return nil
	}
	vol := filepath.VolumeName(profile)
	return []string{halves[0] + "=" + vol, halves[1] + "=" + profile[len(vol):]}
}

// Role is one of the folders a program looks for by what it keeps there.
type Role struct {
	Name string   // what the folder is for, in one word
	Vars []string // each of Folders a program finds it by; two roles that hold one name are one folder
	At   string   // its place beneath the home, by slashes; empty for a folder that is not beneath it
}

// Roles is each role on goos, the home first and the temp folder last, holding between them every
// name of Folders. On windows the five between those two each hold LOCALAPPDATA, which a program
// there reads for all five, so they are one folder. On every other system no two hold one name.
func Roles(goos string) []Role {
	home, config, local := []string{"HOME"}, []string{"XDG_CONFIG_HOME"}, []string(nil)
	at := []string{".config", ".local/state", ".local/share", ".cache", ""}
	if goos == "windows" {
		home, config, local = append(home, "USERPROFILE"), append(config, "APPDATA"), []string{"LOCALAPPDATA"}
		at = slices.Repeat([]string{"AppData/Local"}, len(at))
	}
	return []Role{
		{"home", home, "."},
		{"config", slices.Concat(config, local), at[0]},
		{"state", slices.Concat([]string{"XDG_STATE_HOME"}, local), at[1]},
		{"data", slices.Concat([]string{"XDG_DATA_HOME"}, local), at[2]},
		{"cache", slices.Concat([]string{"XDG_CACHE_HOME"}, local), at[3]},
		{"runtime", slices.Concat([]string{"XDG_RUNTIME_DIR"}, local), at[4]},
		{"temp", []string{"TMPDIR", "TMP", "TEMP"}, ""},
	}
}
