package timeline

import (
	"html"
	"regexp"
	"slices"
	"strings"
)

var (
	// blockOpen is the line a rule or a file of instructions starts with. A
	// text of one line ends on it too.
	blockOpen = regexp.MustCompile(`^<(instructions|rule)((?: [a-z]+="[^"]*")+)>(.*)$`)
	blockAttr = regexp.MustCompile(` ([a-z]+)="([^"]*)"`)
	// fileRemoved is the line of a file of instructions that was removed, alone
	// in its notice or in a list.
	fileRemoved = regexp.MustCompile(`^(?:The rules in (.+) were removed during this conversation\..*|- The rules in (.+) were removed and no longer apply\.)$`)
)

// rulesIn returns the rules a notice gives, in its order.
func rulesIn(text string) []Rule {
	var rules []Rule
	eachBlock(text, func(r Rule) { rules = append(rules, r) }, func(string) {})
	return rules
}

// filesRemoved returns the files of instructions a notice says were removed.
func filesRemoved(text string) []string {
	var paths []string
	eachBlock(text, func(Rule) {}, func(line string) {
		if m := fileRemoved.FindStringSubmatch(line); m != nil {
			paths = append(paths, m[1]+m[2])
		}
	})
	return paths
}

// eachBlock calls rule for every rule and file of instructions in text, and
// other for every line outside them.
func eachBlock(text string, rule func(Rule), other func(line string)) {
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		m := blockOpen.FindStringSubmatch(lines[i])
		if m == nil {
			other(lines[i])
			continue
		}
		end := "</" + m[1] + ">"
		body, whole := strings.CutSuffix(m[3], end)
		if !whole {
			n := slices.Index(lines[i+1:], end)
			if m[3] != "" || n < 0 {
				other(lines[i])
				continue
			}
			body = strings.Join(lines[i+1:i+1+n], "\n")
			i += n + 1
		}
		rule(ruleOf(m[2], body))
	}
}

// ruleOf is the Rule of a block's attributes and its text.
func ruleOf(attrs, body string) Rule {
	r := Rule{Text: strings.TrimSpace(body)}
	for _, m := range blockAttr.FindAllStringSubmatch(attrs, -1) {
		switch value := html.UnescapeString(m[2]); m[1] {
		case "id":
			r.Slug = value
		case "layer":
			r.Layer = value
		case "path":
			r.Path = value
		case "paths":
			r.Paths = strings.Split(value, ",")
		}
	}
	return r
}

// placeIn is the place a notice of the workspace context names, or nil when it
// names none.
func placeIn(text string) *Place {
	text = strings.TrimPrefix(text, "<workspace_delta>\n")
	text, ok := strings.CutPrefix(text, "<workspace>\n")
	if !ok {
		return nil
	}
	text, _, _ = strings.Cut(text, "\n</workspace>")
	first, rest, _ := strings.Cut(html.UnescapeString(text), "\n")
	name, named := strings.CutPrefix(first, "Workspace: ")
	switch {
	case named:
		_, dir, _ := strings.Cut(rest, "Commands start in ")
		dir, _, _ = strings.Cut(dir, ", so name files")
		return &Place{Folder: dir, Name: name}
	case strings.HasPrefix(first, "Unbound conversation"):
		return &Place{}
	}
	return &Place{Folder: first}
}
