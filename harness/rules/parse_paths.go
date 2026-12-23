package rules

import (
	"errors"
	"fmt"
	"strings"
)

func parsePathsField(val string, lines []string, start int) ([]string, int, error) {
	var (
		raw []string
		idx = start
		err error
	)
	if val != "" {
		raw, err = parseFlowList(val)
	} else {
		raw, idx, err = parseBlockList(lines, start)
	}
	if err != nil {
		return nil, idx, fmt.Errorf("%w: paths: %w", ErrInvalid, err)
	}
	out, err := validatePathGlobs(raw)
	if err != nil {
		return nil, idx, err
	}
	return out, idx, nil
}

func parseBlockList(lines []string, start int) ([]string, int, error) {
	var raw []string
	idx := start
	for j := start + 1; j < len(lines); j++ {
		trimmed := strings.TrimSpace(lines[j])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			idx = j
			continue
		}
		if !strings.HasPrefix(trimmed, "-") {
			break
		}
		item, err := parseBlockListItem(trimmed, j+1)
		if err != nil {
			return nil, j, err
		}
		raw = append(raw, item)
		idx = j
	}
	if len(raw) == 0 {
		return nil, idx, errors.New("expected at least one path glob item (use paths: [] for always-on)")
	}
	return raw, idx, nil
}

func parseBlockListItem(trimmed string, lineNo int) (string, error) {
	rest := strings.TrimPrefix(trimmed, "-")
	if rest != "" && rest[0] != ' ' && rest[0] != '\t' {
		return "", fmt.Errorf("item at frontmatter line %d must follow '- '", lineNo)
	}
	return parseScalarString(stripInlineComment(strings.TrimSpace(rest)))
}

func validatePathGlobs(raw []string) ([]string, error) {
	// [CONTRACT] invalid or empty-element path globs never degrade into an unconditional always-on rule.
	out := make([]string, 0, len(raw))
	for _, pat := range raw {
		if err := ValidateGlob(pat); err != nil {
			return nil, fmt.Errorf("%w: paths: %w", ErrInvalid, err)
		}
		out = append(out, pat)
	}
	return out, nil
}

func parseFlowList(val string) ([]string, error) {
	if !strings.HasPrefix(val, "[") || !strings.HasSuffix(val, "]") {
		return nil, errors.New("must be a YAML list")
	}
	inner := strings.TrimSpace(val[1 : len(val)-1])
	if inner == "" {
		return nil, nil
	}
	tokens, err := splitFlowItems(inner)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		s, err := parseScalarString(tok)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func splitFlowItems(inner string) ([]string, error) {
	var (
		out []string
		cur strings.Builder
		qs  quoteState
	)
	for i := range len(inner) {
		ch := inner[i]
		if qs.quote == 0 && ch == ',' {
			tok := strings.TrimSpace(cur.String())
			if tok == "" {
				return nil, errors.New("empty item in paths list")
			}
			out = append(out, tok)
			cur.Reset()
			continue
		}
		qs.step(ch)
		cur.WriteByte(ch)
	}
	if qs.quote != 0 {
		return nil, errors.New("unterminated quote in paths list")
	}
	last := strings.TrimSpace(cur.String())
	if last == "" {
		return nil, errors.New("empty item in paths list")
	}
	return append(out, last), nil
}
