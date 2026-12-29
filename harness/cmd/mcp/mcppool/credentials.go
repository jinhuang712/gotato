package mcppool

import (
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The fields of a definition a warning names, as the person writes them.
const (
	fieldArgs    = "args"
	fieldEnv     = "env"
	fieldURL     = "url"
	fieldHeaders = "headers"
)

var (
	envPlaceholder  = regexp.MustCompile(`^\$(?:[A-Za-z_][A-Za-z0-9_]*|\{[A-Za-z_][A-Za-z0-9_]*\})$`)
	credentialLabel = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
)

// credentialWarnings points out likely credentials in the fields a route
// returns verbatim.
func credentialWarnings(label string, server contract.MCPServer) []string {
	var warnings []string
	warn := func(where, field, moveTo string) {
		// [SECURITY] format only the location of a possible credential, never its value.
		message := fmt.Sprintf("%s may have credentials in %s. Routes show %s as written. Move credentials to %s.", label, where, field, moveTo)
		if !slices.Contains(warnings, message) {
			warnings = append(warnings, message)
		}
	}
	for _, where := range urlCredentialLocations(server.URL) {
		warn("url "+where, fieldURL, fieldHeaders)
	}
	for _, where := range argCredentialLocations(server.Args) {
		warn(where, fieldArgs, fieldEnv)
	}
	return warnings
}

// argCredentialLocations returns the locations of likely credentials in
// command arguments in argument order.
func argCredentialLocations(args []string) []string {
	var locations []string
	for i := 0; i < len(args); i++ {
		found, skipNext := argLocationsAt(args[i:])
		locations = append(locations, found...)
		if skipNext {
			i++
		}
	}
	return locations
}

func argLocationsAt(args []string) (locations []string, skipNext bool) {
	arg := args[0]
	if isHTTPURL(arg) {
		for _, where := range urlCredentialLocations(arg) {
			locations = append(locations, "args url "+where)
		}
		return locations, false
	}
	if strings.HasPrefix(arg, "-") {
		where, consumedNext := flagCredentialLocation(args)
		if where == "" {
			return nil, false
		}
		return []string{where}, consumedNext && !isHTTPURL(args[1])
	}
	if hasCredentialPrefix(arg) {
		return []string{fieldArgs}, false
	}
	return nil, false
}

func isHTTPURL(arg string) bool {
	return strings.HasPrefix(arg, "http://") || strings.HasPrefix(arg, "https://")
}

// flagCredentialLocation checks a flag's assigned value or its next argument.
func flagCredentialLocation(args []string) (where string, consumedNext bool) {
	flag, value, assigned := strings.Cut(args[0], "=")
	if !assigned && len(args) > 1 && !strings.HasPrefix(args[1], "-") {
		value = args[1]
		consumedNext = true
	}
	value = strings.TrimSpace(value)
	if (credentialName(strings.TrimLeft(flag, "-")) && literalValue(value)) || credentialHeader(flag, value) {
		return credentialLocation("args flag", flag, value), consumedNext
	}
	if assigned && hasCredentialPrefix(value) {
		return fieldArgs, false
	}
	return "", false
}

// urlCredentialLocations returns userinfo and the names of suspect query
// parameters, in a stable order.
func urlCredentialLocations(raw string) []string {
	u, err := url.Parse(raw)
	// [SECURITY] a URL parsing error may include the raw URL and its credentials.
	if err != nil {
		return nil
	}
	var locations []string
	if u.User != nil {
		locations = append(locations, "userinfo")
	}
	query := u.Query()
	for _, key := range slices.Sorted(maps.Keys(query)) {
		named := credentialName(key)
		for _, value := range query[key] {
			value = strings.TrimSpace(value)
			if literalValue(value) && (named || hasCredentialPrefix(value)) {
				locations = append(locations, credentialLocation("query parameter", key, value))
				break
			}
		}
	}
	return locations
}

func credentialLocation(where, label, value string) string {
	// [SECURITY] a malformed label, token-like label or a label containing the value may expose a credential.
	if !credentialLabel.MatchString(label) || hasCredentialPrefix(strings.TrimLeft(label, "-")) || strings.Contains(label, value) {
		return where
	}
	return fmt.Sprintf("%s %q", where, label)
}

func credentialName(name string) bool {
	name = strings.ToLower(strings.ReplaceAll(name, "-", "_"))
	switch name {
	case "key", "apikey", "api_key", "token", "access_token", "auth", "auth_token", "secret",
		"api_secret", "client_secret", "password", "passwd", "pwd", "bearer", "credential", "pat", "private_key":
		return true
	}
	for _, suffix := range []string{"_api_key", "_token", "_secret", "_password"} {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	return false
}

func literalValue(value string) bool {
	return value != "" && !envPlaceholder.MatchString(value)
}

func credentialHeader(flag, value string) bool {
	if flag != "-H" && flag != "--header" {
		return false
	}
	name, value, _ := strings.Cut(value, ":")
	switch strings.ToLower(name) {
	case "authorization", "x-api-key", "api-key", "x-auth-token":
		value = strings.TrimSpace(value)
		if credential, ok := bearerValue(value); ok {
			value = credential
		}
		return literalValue(value)
	}
	return false
}

func bearerValue(value string) (string, bool) {
	scheme, credential, found := strings.Cut(value, " ")
	return strings.TrimSpace(credential), found && strings.EqualFold(scheme, "Bearer")
}

// argCredentialValues returns literal credential values embedded in command
// arguments so stderr scrubbing hides them if the server echoes its flags.
func argCredentialValues(args []string) []string {
	var values []string
	for i := 0; i < len(args); i++ {
		found, skipNext := argCredentialValuesAt(args[i:])
		values = append(values, found...)
		if skipNext {
			i++
		}
	}
	return values
}

func argCredentialValuesAt(args []string) (values []string, skipNext bool) {
	arg := args[0]
	if isHTTPURL(arg) {
		return urlCredentialValues(arg), false
	}
	if !strings.HasPrefix(arg, "-") {
		if hasCredentialPrefix(arg) {
			return []string{arg}, false
		}
		return nil, false
	}
	flag, val, assigned := strings.Cut(arg, "=")
	if !assigned && len(args) > 1 && !strings.HasPrefix(args[1], "-") {
		val = args[1]
		skipNext = true
	}
	val = strings.TrimSpace(val)
	if extracted := flagCredentialSecret(flag, val); extracted != "" {
		return []string{extracted}, skipNext
	}
	if assigned && hasCredentialPrefix(val) {
		return []string{val}, false
	}
	if isHTTPURL(val) {
		return urlCredentialValues(val), skipNext
	}
	return nil, false
}

func flagCredentialSecret(flag, val string) string {
	if flag == "-e" || flag == "--env" {
		return envAssignmentSecret(val)
	}
	if flag == "-H" || flag == "--header" {
		return headerArgSecret(val)
	}
	if credentialName(strings.TrimLeft(flag, "-")) && literalValue(val) {
		return val
	}
	return ""
}

func envAssignmentSecret(pair string) string {
	key, val, ok := strings.Cut(pair, "=")
	val = strings.TrimSpace(val)
	if !ok || !literalValue(val) {
		return ""
	}
	if scrubEnvKey(key) || hasCredentialPrefix(val) {
		return val
	}
	return ""
}

func headerArgSecret(val string) string {
	name, rest, ok := strings.Cut(val, ":")
	if !ok {
		return ""
	}
	rest = strings.TrimSpace(rest)
	if cred, isBearer := bearerValue(rest); isBearer {
		rest = cred
	}
	if !literalValue(rest) {
		return ""
	}
	if credentialHeader("-H", val) || scrubEnvKey(strings.TrimSpace(name)) || hasCredentialPrefix(rest) {
		return rest
	}
	return ""
}

// urlCredentialValues returns raw and decoded userinfo credentials and secret
// query parameter values from raw URLs so echoed URLs in stderr are scrubbed.
func urlCredentialValues(raw string) []string {
	u, err := url.Parse(raw)
	if err != nil {
		return nil
	}
	var values []string
	values = append(values, userinfoCredentialValues(u.User)...)
	return append(values, queryCredentialValues(u.RawQuery)...)
}

func userinfoCredentialValues(user *url.Userinfo) []string {
	if user == nil {
		return nil
	}
	var values []string
	if name := user.Username(); literalValue(name) {
		values = append(values, name)
	}
	if pass, ok := user.Password(); ok && literalValue(pass) {
		values = append(values, pass)
	}
	if raw := user.String(); literalValue(raw) {
		values = append(values, raw)
	}
	return values
}

func queryCredentialValues(rawQuery string) []string {
	var values []string
	for pair := range strings.SplitSeq(rawQuery, "&") {
		values = append(values, queryPairSecrets(pair)...)
	}
	return values
}

func queryPairSecrets(pair string) []string {
	rawKey, rawVal, ok := strings.Cut(pair, "=")
	if !ok || rawVal == "" {
		return nil
	}
	key := unescapeOrRaw(rawKey)
	decoded := strings.TrimSpace(unescapeOrRaw(rawVal))
	if !literalValue(decoded) || (!scrubEnvKey(key) && !hasCredentialPrefix(decoded)) {
		return nil
	}
	if rawVal != decoded {
		return []string{decoded, rawVal}
	}
	return []string{decoded}
}

func unescapeOrRaw(s string) string {
	if out, err := url.QueryUnescape(s); err == nil {
		return out
	}
	return s
}

func hasCredentialPrefix(value string) bool {
	if credential, ok := bearerValue(value); ok {
		return literalValue(credential)
	}
	for _, prefix := range []string{
		"sk-", "sk_", "ghp_", "gho_", "ghu_", "ghs_", "github_pat_",
		"xoxb-", "xoxp-", "xoxa-", "xoxr-", "xoxs-", "AIza", "AKIA", "glpat-", "npm_", "pypi-",
	} {
		if strings.HasPrefix(value, prefix) {
			return true
		}
	}
	return false
}
