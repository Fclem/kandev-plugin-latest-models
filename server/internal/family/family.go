// Package family reads the model family and version from a model's ID and name.
// It never guesses: a model without a recognizable version has no family.
package family

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Model is one entry of an agent's model list.
type Model struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Parsed is a model's family and its position within that family.
type Parsed struct {
	// Key is equal for two models only if they differ in version or snapshot.
	Key string
	// Label is the family name for people, without the version.
	Label    string
	version  []int
	snapshot string
}

var (
	variantSuffix = regexp.MustCompile(`^(.+?)(\[[^\]]*\])$`)
	versionToken  = regexp.MustCompile(`^([a-z]*)(\d{1,2})((?:\.\d{1,3})*)$`)
	yearToken     = regexp.MustCompile(`^20\d\d$`)
	monthToken    = regexp.MustCompile(`^(?:0[1-9]|1[0-2])$`)
	dayToken      = regexp.MustCompile(`^(?:0[1-9]|[12]\d|3[01])$`)
	compactDate   = regexp.MustCompile(`^20\d\d(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])$`)
	shortNumber   = regexp.MustCompile(`^\d{1,2}$`)
)

// tiers has the words that make another product of the same version. The speed words
// mean the same. "Preview" is not here: names lose it when the model is released.
var tiers = map[string]string{
	"fast": "fast", "highspeed": "fast", "turbo": "fast",
	"flash": "flash", "lite": "lite", "max": "max", "mini": "mini", "nano": "nano",
	"plus": "plus", "pro": "pro", "ultra": "ultra",
}

// maxVersionParts bounds how many separate tokens form a version such as 5-6.
const maxVersionParts = 3

// Parse returns the family of a model. ok is false when the model has no
// recognizable version or is a provider's own moving alias.
func Parse(m Model) (parsed Parsed, ok bool) {
	provider, base, variant := split(m.ID)
	id := scan(base)
	var name scanned
	if Named(m) {
		name = scan(m.Name)
	}
	if id.moving || name.moving || claudeAlias(provider+base) {
		return Parsed{}, false
	}
	version := combine(id.version, name.version)
	if strings.Contains(strings.ToLower(base), "grok") && slices.Equal(version, []int{4, 20}) {
		version = []int{4, 2} // xAI released Grok 4.20 between 4.1 and 4.3
	}
	if version == nil || len(id.rest) == 0 {
		return Parsed{}, false
	}
	label := name.rest
	if len(label) == 0 {
		label = id.rest
	}
	return Parsed{
		Key:      provider + strings.ToLower(strings.Join(id.rest, " ")) + variant + extraTiers(id.rest, name.rest),
		Label:    strings.Join(label, " "),
		version:  version,
		snapshot: id.snapshot,
	}, true
}

// Named reports whether a model has a name of its own. Some lists repeat the ID, or the
// end of it, as the name.
func Named(m Model) bool {
	_, base, _ := split(m.ID)
	id, name := strings.ToLower(m.ID), strings.ToLower(m.Name)
	return name != "" && name != strings.ToLower(base) && !strings.HasSuffix("/"+id, "/"+name)
}

// extraTiers returns the tiers that a name has and its ID leaves out.
func extraTiers(id, name []string) string {
	in := func(words []string) (out []string) {
		for _, word := range words {
			if tier := tiers[strings.ToLower(strings.Trim(word, "()[],"))]; tier != "" {
				out = append(out, tier)
			}
		}
		return out
	}
	known := in(id)
	extra := slices.DeleteFunc(in(name), func(tier string) bool { return slices.Contains(known, tier) })
	if len(extra) == 0 {
		return ""
	}
	slices.Sort(extra)
	return " +" + strings.Join(slices.Compact(extra), "+")
}

// NameMatters reports whether the family or version of a model cannot be told from its
// ID alone.
func NameMatters(m Model) bool {
	named, ok := Parse(m)
	bare, bareOK := Parse(Model{ID: m.ID})
	return ok != bareOK || named.Key != bare.Key || named.Newer(bare) || bare.Newer(named)
}

// combine returns the version that an ID and a display name give together, or nil
// when they leave it open. The ID counts, except where the name is more exact: an ID
// can shorten 4.1 to 4, or write 5.6 as 56. A lone two-digit number is therefore a
// version only if the name explains it.
func combine(id, name []int) []int {
	switch {
	case id == nil:
		return name
	case len(id) == 1 && id[0] >= 10:
		if slices.Equal(name, id) || slices.Equal(name, []int{id[0] / 10, id[0] % 10}) {
			return name
		}
		return nil
	case len(name) > len(id) && slices.Equal(name[:len(id)], id):
		return name
	}
	return id
}

// Followable reports whether a model ID can have versions: it is set and is not a
// moving alias. The version itself can be missing, because only a model list has
// the display name.
func Followable(id string) bool {
	provider, base, _ := split(id)
	return base != "" && !scan(base).moving && !claudeAlias(provider+base)
}

// claudeAlias reports whether Kandev treats an ID as one of Claude's moving aliases.
func claudeAlias(id string) bool {
	switch strings.ToLower(id) {
	case "sonnet", "opus", "haiku", "fable":
		return true
	}
	return false
}

// Newer reports whether p has a higher version than other. Snapshots of the
// same version are not newer.
func (p Parsed) Newer(other Parsed) bool {
	return slices.Compare(trimZeros(p.version), trimZeros(other.version)) > 0
}

// Newest returns the best member of a family: the highest version, then the
// undated model, then the latest snapshot.
func Newest(models []Model, key string) (best Model, parsed Parsed, ok bool) {
	for _, m := range models {
		p, valid := Parse(m)
		if !valid || p.Key != key {
			continue
		}
		if !ok || rank(p, parsed) > 0 {
			best, parsed, ok = m, p, true
		}
	}
	return best, parsed, ok
}

func rank(a, b Parsed) int {
	if c := slices.Compare(trimZeros(a.version), trimZeros(b.version)); c != 0 {
		return c
	}
	if a.snapshot == "" || b.snapshot == "" {
		return cmp.Compare(len(b.snapshot), len(a.snapshot))
	}
	return strings.Compare(a.snapshot, b.snapshot)
}

func trimZeros(version []int) []int {
	for len(version) > 0 && version[len(version)-1] == 0 {
		version = version[:len(version)-1]
	}
	return version
}

// split separates the provider path and a trailing bracket such as [1m].
func split(id string) (provider, base, variant string) {
	i := strings.LastIndex(id, "/")
	provider, base = id[:i+1], id[i+1:]
	if match := variantSuffix.FindStringSubmatch(base); match != nil {
		base, variant = match[1], strings.ToLower(match[2])
	}
	return provider, base, variant
}

type scanned struct {
	rest     []string // tokens without version and snapshot, in original case
	version  []int
	snapshot string
	moving   bool
}

func scan(text string) scanned {
	tokens := strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune("-_:@ ", r) })
	var out scanned
	for i := 0; i < len(tokens); {
		token := strings.ToLower(tokens[i])
		switch strings.Trim(token, "()[]") {
		case "latest", "default", "auto":
			out.moving = true
		}
		if snapshot, size := date(tokens[i:]); size > 0 {
			out.snapshot = snapshot
			i += size
			continue
		}
		match := versionToken.FindStringSubmatch(token)
		if out.version != nil || match == nil {
			out.rest = append(out.rest, tokens[i])
			i++
			continue
		}
		if match[1] != "" && match[1] != "v" {
			out.rest = append(out.rest, tokens[i][:len(match[1])])
		}
		out.version = numbers(match[2] + match[3])
		i++
		for match[3] == "" && len(out.version) < maxVersionParts && i < len(tokens) && shortNumber.MatchString(tokens[i]) {
			if _, size := date(tokens[i:]); size > 0 {
				break
			}
			out.version = append(out.version, numbers(tokens[i])...)
			i++
		}
	}
	return out
}

// date recognizes a snapshot at the start of tokens and returns it as
// YYYYMMDD or YYYYMM with the number of tokens it takes.
func date(tokens []string) (snapshot string, size int) {
	at := func(i int, pattern *regexp.Regexp) bool { return i < len(tokens) && pattern.MatchString(tokens[i]) }
	switch {
	case at(0, compactDate):
		return tokens[0], 1
	case at(0, yearToken) && at(1, monthToken) && at(2, dayToken):
		return tokens[0] + tokens[1] + tokens[2], 3
	case at(0, yearToken) && at(1, monthToken):
		return tokens[0] + tokens[1], 2
	case at(0, monthToken) && at(1, yearToken):
		return tokens[1] + tokens[0], 2
	}
	return "", 0
}

func numbers(dotted string) []int {
	parts := strings.Split(dotted, ".")
	out := make([]int, len(parts))
	for i, part := range parts {
		out[i], _ = strconv.Atoi(part) // the patterns admit at most three digits
	}
	return out
}
