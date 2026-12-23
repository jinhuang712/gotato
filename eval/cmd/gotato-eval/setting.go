package main

import (
	"debug/buildinfo"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"

	"github.com/jinhuang712/gotato/eval/trace"
	"github.com/jinhuang712/gotato/models/catalog"
)

// baseEnv is the setting every trial of a run records: the machine, the
// commit gotato was built from, the variant the run tries, the model and its
// rates.
func baseEnv(binary, variant, model string, rates catalog.Rates) trace.Env {
	return trace.Env{
		OS: runtime.GOOS, Arch: runtime.GOARCH, Commit: binaryCommit(binary),
		Variant: variant, Model: model, Rates: &rates,
	}
}

// binaryCommit is the commit the Go binary at path was built from, as its
// build stamped it, or empty when it has no stamp.
func binaryCommit(path string) string {
	info, err := buildinfo.ReadFile(path)
	if err != nil {
		return ""
	}
	return commitOfSettings(info.Settings)
}

// dirtySuffix marks a commit built with changes not yet committed.
const dirtySuffix = "+dirty"

// commitOfSettings is the vcs.revision of a build's settings, with
// dirtySuffix when vcs.modified is true, or empty when there is none.
func commitOfSettings(settings []debug.BuildSetting) string {
	var revision string
	modified := false
	for _, s := range settings {
		switch s.Key {
		case "vcs.revision":
			revision = s.Value
		case "vcs.modified":
			modified = s.Value == "true"
		}
	}
	if revision != "" && modified {
		revision += dirtySuffix
	}
	return revision
}

// shortCommitLength is how many characters of a commit the head of a
// comparison shows.
const shortCommitLength = 12

// shortCommit is a commit's first characters, keeping dirtySuffix.
func shortCommit(commit string) string {
	base, dirty := strings.CutSuffix(commit, dirtySuffix)
	if len(base) > shortCommitLength {
		base = base[:shortCommitLength]
	}
	if dirty {
		base += dirtySuffix
	}
	return base
}

// settingField is a part of its setting the head of a comparison names, and
// how it is written for a run: empty when no trial states it.
type settingField struct {
	name string
	of   func(*run) string
}

// settingFields are the parts of the setting the head names, in order.
var settingFields = []settingField{
	{"variant", variantOf},
	{"commit", func(r *run) string {
		return strings.Join(r.values(func(e trace.Env) string { return shortCommit(e.Commit) }), ",")
	}},
	{"model", func(r *run) string { return strings.Join(r.models(), ",") }},
	{"effort", func(r *run) string { return strings.Join(r.values(func(e trace.Env) string { return e.Effort }), ",") }},
	{"parallel", mostAtOnce},
}

// values is what of reads in the settings of the run's trials, each once in the
// order first seen.
func (r *run) values(of func(trace.Env) string) []string {
	var values []string
	for _, t := range r.trials {
		if v := of(t.Trace.Env); v != "" {
			values = addOnce(values, v)
		}
	}
	return values
}

// variantOf is the variants a run tries.
func variantOf(r *run) string {
	return strings.Join(r.values(func(e trace.Env) string { return e.Variant }), ",")
}

// models is the models the run's trials played on.
func (r *run) models() []string { return r.values(func(e trace.Env) string { return e.Model }) }

// mostAtOnce is the most trials the run played at once, which moves the time a
// trial takes and no other reading.
func mostAtOnce(r *run) string {
	most := 0
	for _, t := range r.trials {
		most = max(most, t.Trace.Env.Parallel)
	}
	if most == 0 {
		return ""
	}
	return strconv.Itoa(most)
}
