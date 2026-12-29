package mcppool

import (
	"cmp"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/jinhuang712/gotato/harness/contract"
)

// hidden stands in an error text for the value of an env or a header.
const hidden = "[hidden]"

// Bounds for stderr capture and inherited env scrubbing.
const (
	minInheritedSecretLen = 4
	stderrCaptureBytes    = 16 << 10
	stderrSummaryBytes    = 512
)

// stderrTail keeps trailing raw bytes written to a stdio server's stderr so
// connect failures report the child's diagnostic without leaking secrets.
type stderrTail struct {
	mu        sync.Mutex
	buf       []byte
	limit     int
	truncated bool
}

func (t *stderrTail) reset() {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.buf = t.buf[:0]
	t.truncated = false
	t.mu.Unlock()
}

func (t *stderrTail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(p) >= t.limit {
		t.buf = append(t.buf[:0], p[len(p)-t.limit:]...)
		t.truncated = true
		return len(p), nil
	}
	t.buf = append(t.buf, p...)
	if extra := len(t.buf) - t.limit; extra > 0 {
		t.buf = append(t.buf[:0], t.buf[extra:]...)
		t.truncated = true
	}
	return len(p), nil
}

// summary scrubs raw stderr BEFORE normalizing whitespace or slicing the tail.
// [SECURITY] scrubbing raw text before cutting catches multi-line and long secrets without leaking fragments.
func (t *stderrTail) summary(scrub func(string) string) string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	raw, truncated := string(t.buf), t.truncated
	t.mu.Unlock()
	if raw == "" {
		return ""
	}
	cleaned := scrub(raw)
	if truncated {
		_, after, hasNL := strings.Cut(cleaned, "\n")
		if !hasNL {
			return ""
		}
		cleaned = after
	}
	flat := strings.Join(strings.Fields(cleaned), " ")
	if len(flat) > stderrSummaryBytes {
		flat = flat[len(flat)-stderrSummaryBytes:]
	}
	return flat
}

// collectServerSecrets builds the longest-first deduplicated list of secret
// strings to redact from a server's error and stderr output.
// [SECURITY] every configured env value, header value, and credential arg is always scrubbed regardless of length.
func collectServerSecrets(def contract.MCPServer) []string {
	var secrets []string
	for _, value := range def.Headers {
		secrets = appendSecretVariants(secrets, value)
	}
	for _, value := range def.Env {
		secrets = appendSecretVariants(secrets, value)
	}
	for _, value := range argCredentialValues(def.Args) {
		secrets = appendSecretVariants(secrets, value)
	}
	for _, value := range urlCredentialValues(def.URL) {
		secrets = appendSecretVariants(secrets, value)
	}
	slices.SortFunc(secrets, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
	return slices.Compact(secrets)
}

// appendSecretVariants adds raw, its trimmed form, and trimmed non-trivial
// lines of multi-line values (such as PEM keys) so partial echoes are redacted.
func appendSecretVariants(dst []string, raw string) []string {
	if raw == "" {
		return dst
	}
	dst = append(dst, raw)
	if trimmed := strings.TrimSpace(raw); trimmed != "" && trimmed != raw {
		dst = append(dst, trimmed)
	}
	if !strings.Contains(raw, "\n") {
		return dst
	}
	for line := range strings.SplitSeq(raw, "\n") {
		if piece := strings.TrimSpace(line); len(piece) >= minInheritedSecretLen {
			dst = append(dst, piece)
		}
	}
	return dst
}

// inheritedSecrets collects credential-like values from the Daemon's process
// environment so a stdio child printing inherited secrets never leaks them.
func inheritedSecrets() []string {
	var secrets []string
	for _, entry := range os.Environ() {
		key, value, ok := strings.Cut(entry, "=")
		if !ok || !shouldScrubInheritedEnv(key, value) {
			continue
		}
		secrets = appendSecretVariants(secrets, value)
	}
	slices.SortFunc(secrets, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
	return slices.Compact(secrets)
}

func shouldScrubInheritedEnv(key, value string) bool {
	if key == "PWD" || key == "OLDPWD" {
		return false
	}
	trimmed := strings.TrimSpace(value)
	if len(trimmed) < minInheritedSecretLen {
		return false
	}
	if hasCredentialPrefix(trimmed) {
		return true
	}
	low := strings.ToLower(strings.ReplaceAll(key, "-", "_"))
	for _, suffix := range []string{"_sock", "_path", "_dir", "_file", "_home"} {
		if strings.HasSuffix(low, suffix) {
			return false
		}
	}
	return scrubEnvKey(key)
}

// scrubEnvKey uses a broader secret-name heuristic than CLI argument warnings
// so password/cookie/token env vars are scrubbed without false warnings on flags like --max-tokens.
func scrubEnvKey(name string) bool {
	if credentialName(name) {
		return true
	}
	low := strings.ToLower(strings.ReplaceAll(name, "-", "_"))
	for _, part := range []string{"pass", "pwd", "secret", "token", "auth", "cookie", "private", "cert", "key", "cred", "jwt"} {
		if strings.Contains(low, part) {
			return true
		}
	}
	return false
}

// knownSecretPattern redacts common bearer/provider token formats even if
// printed from args or inherited parent environment variables, requiring a
// non-identifier boundary so normal words like task-scheduler stay intact.
// Group 1 is the leading boundary; group 2 is the secret token span.
var knownSecretPattern = regexp.MustCompile(`(?i)(^|[^A-Za-z0-9_-])((?:bearer|basic)\s+\S+|(?:sk|pk|ghp|gho|ghu|ghs|glpat|xox[baprs]|npm|pypi)[-_][A-Za-z0-9._-]{8,}|github_pat_[A-Za-z0-9_]{8,}|AIza[0-9A-Za-z_-]{20,}|AKIA[0-9A-Z]{16}|eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,})`)

type textSpan struct{ start, end int }

// scrub replaces every value of the entry's env, headers, credential args,
// inherited credential env values, and common token formats in text.
// [SECURITY] match all secret sources against the original text and merge overlapping spans so redacting a short secret cannot split a longer secret and expose its suffix.
func (s *server) scrub(text string) string {
	var spans []textSpan
	spans = appendLiteralSpans(spans, text, s.secrets)
	spans = appendLiteralSpans(spans, text, inheritedSecrets())
	for _, m := range knownSecretPattern.FindAllStringSubmatchIndex(text, -1) {
		if len(m) >= 6 && m[4] >= 0 && m[5] > m[4] {
			spans = append(spans, textSpan{start: m[4], end: m[5]})
		}
	}
	return replaceSpans(text, spans, hidden)
}

func appendLiteralSpans(dst []textSpan, text string, needles []string) []textSpan {
	for _, needle := range needles {
		if needle == "" {
			continue
		}
		for off := 0; off < len(text); {
			idx := strings.Index(text[off:], needle)
			if idx < 0 {
				break
			}
			start := off + idx
			dst = append(dst, textSpan{start: start, end: start + len(needle)})
			off = start + 1
		}
	}
	return dst
}

func replaceSpans(text string, spans []textSpan, replacement string) string {
	if len(spans) == 0 {
		return text
	}
	slices.SortFunc(spans, func(a, b textSpan) int {
		if c := cmp.Compare(a.start, b.start); c != 0 {
			return c
		}
		return cmp.Compare(a.end, b.end)
	})
	var b strings.Builder
	curStart, curEnd, pos := spans[0].start, spans[0].end, 0
	for _, sp := range spans[1:] {
		if sp.start <= curEnd {
			curEnd = max(curEnd, sp.end)
			continue
		}
		b.WriteString(text[pos:curStart])
		b.WriteString(replacement)
		pos, curStart, curEnd = curEnd, sp.start, sp.end
	}
	b.WriteString(text[pos:curStart])
	b.WriteString(replacement)
	b.WriteString(text[curEnd:])
	return b.String()
}
