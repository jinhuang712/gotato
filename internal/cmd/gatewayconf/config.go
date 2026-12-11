// Package gatewayconf reads the gateway YAML file that Gotato's own command
// line tools take (gotato --gateway-config, gotato-workload -gateway-config).
// It is the one place a wire API's name maps to a wire.API value: the
// model package keeps no names, no table of providers and no file format,
// so a service builds its Client in Go, and only these tools read a file.
//
// gateway.example.yaml, next to this file, is the commented file to copy.
package gatewayconf

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wire"
)

// The wire APIs a file can name, in the key `api`.
const (
	APIChatCompletions   = "openai-chat-completions"
	APIResponses         = "openai-responses"
	APIAnthropicMessages = "anthropic-messages"
	APIGemini            = "google-gemini"
)

// The timeouts a file that sets one of connect_timeout and
// response_header_timeout gets for the other.
const (
	defaultConnectTimeout        = 10 * time.Second
	defaultResponseHeaderTimeout = 60 * time.Second
)

// Config is what a gateway file stands for, in the arguments of wire.New.
type Config struct {
	Wire       wire.API
	Connection wire.Connection
	Model      models.ModelConfig
	Options    []wire.Option
}

// New builds the Client the file describes.
func (c Config) New() (*wire.Client, error) {
	return wire.New(c.Wire, c.Connection, c.Model, c.Options...)
}

// file is the on-disk format. Environment variables may be referenced as
// ${NAME}; this is useful for keeping API keys out of a file committed to
// source control.
type file struct {
	// API is the wire protocol: openai-chat-completions (the default),
	// openai-responses, anthropic-messages, or google-gemini.
	API      string            `yaml:"api"`
	Endpoint string            `yaml:"endpoint"`
	APIKey   string            `yaml:"api_key"`
	Headers  map[string]string `yaml:"headers"`

	// CacheKeyHeader is Connection's field of the same name; CacheKeyField,
	// AnthropicVersion and DeferredTools are the wire's own options.
	CacheKeyHeader   string            `yaml:"cache_key_header"`
	CacheKeyField    string            `yaml:"cache_key_field"`
	AnthropicVersion string            `yaml:"anthropic_version"`
	DeferredTools    wire.DeferredForm `yaml:"deferred_tools"`

	// Model is the model's name, and the rest is what the model is: its
	// facts (Window is a number or "unknown", and must be stated) and its
	// default sampling.
	Model           string        `yaml:"model"`
	Window          models.Window `yaml:"window"`
	CacheRetention  string        `yaml:"cache_retention"`
	RoundReasoning  bool          `yaml:"round_reasoning"`
	ThinkingBinding bool          `yaml:"thinking_binding"`

	Temperature      *float64 `yaml:"temperature"`
	MaxTokens        uint32   `yaml:"max_tokens"`
	ReasoningEffort  string   `yaml:"reasoning_effort"`
	ReasoningSummary string   `yaml:"reasoning_summary"`

	// MaxRetries, RetryBackoff and MaxRetryWait are a Retry. A file that sets
	// none keeps wire.DefaultRetry, and max_retries: 0 turns retries off.
	MaxRetries   *int   `yaml:"max_retries"`
	RetryBackoff string `yaml:"retry_backoff"`
	MaxRetryWait string `yaml:"max_retry_wait"`

	// ConnectTimeout and ResponseHeaderTimeout are the arguments of
	// wire.NewHTTPClient, Go durations.
	ConnectTimeout        string `yaml:"connect_timeout"`
	ResponseHeaderTimeout string `yaml:"response_header_timeout"`

	// OverflowPhrases adds a team's own wording for "the request was too
	// long" to wire.DefaultClassifier.
	OverflowPhrases []string `yaml:"overflow_phrases"`
}

// Load reads a gateway file and checks it with wire.New. Write ${NAME} in a
// value to read it from the environment, and a key the format does not know is
// an error. gateway.example.yaml, next to this file, lists every key with its
// default; copy it as a starting point.
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("gateway: read config %q: %w", path, err)
	}
	config, err := Parse(data)
	if err != nil {
		return Config{}, fmt.Errorf("gateway: parse config %q: %w", path, err)
	}
	return config, nil
}

// Parse reads a gateway file's bytes, as Load does.
func Parse(data []byte) (Config, error) {
	// Expand after decoding: a substituted value is then a plain scalar and
	// can never change the document structure, and only the documented
	// ${NAME} form is recognized.
	expanded := expandBraceEnvDocument(data)
	var in file
	decoder := yaml.NewDecoder(bytes.NewReader(expanded))
	decoder.KnownFields(true)
	if err := decoder.Decode(&in); err != nil {
		return Config{}, err
	}
	config, err := in.config()
	if err != nil {
		return Config{}, err
	}
	if _, err := config.New(); err != nil {
		return Config{}, err
	}
	return config, nil
}

func (in file) config() (Config, error) {
	wireAPI, err := in.wire()
	if err != nil {
		return Config{}, err
	}
	config := Config{
		Wire: wireAPI,
		Connection: wire.Connection{
			Endpoint:       strings.TrimSpace(in.Endpoint),
			APIKey:         in.APIKey,
			CacheKeyHeader: strings.TrimSpace(in.CacheKeyHeader),
			Headers:        in.Headers,
		},
		Model: models.ModelConfig{
			Name: in.Model,
			Facts: models.ModelFacts{
				Window:          in.Window,
				RoundReasoning:  in.RoundReasoning,
				ThinkingBinding: in.ThinkingBinding,
			},
			Sampling: models.Sampling{
				Temperature:      in.Temperature,
				MaxTokens:        in.MaxTokens,
				ReasoningEffort:  in.ReasoningEffort,
				ReasoningSummary: in.ReasoningSummary,
			},
		},
	}
	durations, err := in.durations()
	if err != nil {
		return Config{}, err
	}
	config.Model.Facts.CacheRetention = durations.retention
	if err := in.addOptions(&config, durations); err != nil {
		return Config{}, err
	}
	return config, nil
}

// fileDurations holds the duration keys of a file, parsed.
type fileDurations struct {
	retention, backoff, maxWait, connect, header time.Duration
}

// durations parses the keys of a file that hold a Go duration.
func (in file) durations() (fileDurations, error) {
	var d fileDurations
	for _, field := range []struct {
		key   string
		value string
		into  *time.Duration
	}{
		{"cache_retention", in.CacheRetention, &d.retention},
		{"retry_backoff", in.RetryBackoff, &d.backoff},
		{"max_retry_wait", in.MaxRetryWait, &d.maxWait},
		{"connect_timeout", in.ConnectTimeout, &d.connect},
		{"response_header_timeout", in.ResponseHeaderTimeout, &d.header},
	} {
		if field.value == "" {
			continue
		}
		duration, err := time.ParseDuration(strings.TrimSpace(field.value))
		if err != nil {
			return fileDurations{}, fmt.Errorf("invalid %s %q: %w", field.key, field.value, err)
		}
		*field.into = duration
	}
	return d, nil
}

// addOptions sets the HTTP client and appends the wire.Options that the
// retry, timeout and overflow keys of a file stand for.
func (in file) addOptions(config *Config, d fileDurations) error {
	if in.MaxRetries != nil || d.backoff != 0 || d.maxWait != 0 {
		config.Options = append(config.Options, wire.WithRetry(in.retry(d)))
	}
	if d.connect != 0 || d.header != 0 {
		if d.connect < 0 || d.header < 0 {
			return fmt.Errorf("connect_timeout and response_header_timeout cannot be negative")
		}
		config.Connection.HTTPClient = wire.NewHTTPClient(withDefault(d.connect, defaultConnectTimeout), withDefault(d.header, defaultResponseHeaderTimeout))
	}
	if phrases := cleanPhrases(in.OverflowPhrases); len(phrases) > 0 {
		config.Options = append(config.Options, wire.WithClassifier(withOverflowPhrases(wire.DefaultClassifier, phrases)))
	}
	return nil
}

// retry is wire.DefaultRetry with the retry keys the file sets.
func (in file) retry(d fileDurations) wire.Retry {
	retry := wire.DefaultRetry
	if in.MaxRetries != nil {
		retry.Max = *in.MaxRetries
	}
	if d.backoff != 0 {
		retry.Backoff = d.backoff
	}
	if d.maxWait != 0 {
		retry.MaxWait = d.maxWait
	}
	return retry
}

// wire maps the name of a wire API to its value, with the wire's own options.
func (in file) wire() (wire.API, error) {
	switch strings.TrimSpace(in.API) {
	case "", APIChatCompletions:
		return in.chatWire()
	case APIResponses:
		return in.responsesWire()
	case APIAnthropicMessages:
		return in.anthropicWire()
	case APIGemini:
		return in.geminiWire()
	}
	return nil, fmt.Errorf("unsupported api %q (use %s, %s, %s, or %s)", in.API, APIChatCompletions, APIResponses, APIAnthropicMessages, APIGemini)
}

func (in file) chatWire() (wire.API, error) {
	if in.AnthropicVersion != "" {
		return nil, fmt.Errorf("anthropic_version applies to %s only", APIAnthropicMessages)
	}
	if in.DeferredTools != "" && in.DeferredTools != wire.DeferredFormList {
		return nil, fmt.Errorf("deferred_tools %q: %s has only the list form", in.DeferredTools, APIChatCompletions)
	}
	return wire.ChatCompletions{CacheKeyField: in.CacheKeyField}, nil
}

func (in file) responsesWire() (wire.API, error) {
	if in.AnthropicVersion != "" {
		return nil, fmt.Errorf("anthropic_version applies to %s only", APIAnthropicMessages)
	}
	return wire.Responses{CacheKeyField: in.CacheKeyField, Deferred: in.DeferredTools}, nil
}

func (in file) anthropicWire() (wire.API, error) {
	if in.CacheKeyField != "" {
		return nil, fmt.Errorf("cache_key_field is not supported by %s, which caches by cache_control", APIAnthropicMessages)
	}
	return wire.AnthropicMessages{Version: in.AnthropicVersion, Deferred: in.DeferredTools}, nil
}

func (in file) geminiWire() (wire.API, error) {
	if in.AnthropicVersion != "" {
		return nil, fmt.Errorf("anthropic_version applies to %s only", APIAnthropicMessages)
	}
	if in.CacheKeyField != "" {
		return nil, fmt.Errorf("cache_key_field is not supported by %s", APIGemini)
	}
	if in.DeferredTools != "" && in.DeferredTools != wire.DeferredFormList {
		return nil, fmt.Errorf("deferred_tools %q: %s has only the list form", in.DeferredTools, APIGemini)
	}
	return wire.Gemini{}, nil
}

func withDefault(value, fallback time.Duration) time.Duration {
	if value == 0 {
		return fallback
	}
	return value
}

// cleanPhrases trims and lower-cases the phrases and drops an empty one.
func cleanPhrases(phrases []string) []string {
	var out []string
	for _, phrase := range phrases {
		if phrase = strings.ToLower(strings.TrimSpace(phrase)); phrase != "" {
			out = append(out, phrase)
		}
	}
	return out
}

// withOverflowPhrases wraps a Classifier so that a refusal whose message, code
// or type holds one of the phrases, matched without regard to case, is an
// overflow too: a 400 or 413, or an error told in a 2xx response.
func withOverflowPhrases(base wire.Classifier, phrases []string) wire.Classifier {
	return func(f wire.Failure) wire.Verdict {
		v := base(f)
		if v.Overflow || (f.Status != 0 && f.Status != http.StatusBadRequest && f.Status != http.StatusRequestEntityTooLarge) {
			return v
		}
		if !holdsPhrase(f, phrases) {
			return v
		}
		// The limit the message names, if its wording is one the default reads.
		limit := wire.DefaultClassifier(wire.Failure{Status: http.StatusBadRequest, Message: f.Message, Type: "context_length_exceeded"}).Limit
		return wire.Verdict{Overflow: true, Limit: limit}
	}
}

// holdsPhrase reports whether the message, code or type of a Failure holds
// one of the phrases, matched without regard to case.
func holdsPhrase(f wire.Failure, phrases []string) bool {
	for _, text := range []string{f.Message, f.Code, f.Type} {
		lower := strings.ToLower(text)
		for _, phrase := range phrases {
			if strings.Contains(lower, phrase) {
				return true
			}
		}
	}
	return false
}

// expandBraceEnvDocument resolves ${NAME} references in every string scalar of
// a YAML document and leaves every other byte, including a bare $ and $NAME,
// literal.
//
// Expansion happens on the decoded document rather than on the raw text, so an
// environment value that contains YAML metacharacters stays a single string and
// cannot add keys, change nesting, or retag a scalar. Only scalars are visited:
// keys, comments, and anchors keep whatever they contained.
//
// A document that does not parse is returned as it is: the decoder that
// follows reports the error.
func expandBraceEnvDocument(data []byte) []byte {
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		return data
	}
	expandEnvScalars(&document)
	expanded, err := yaml.Marshal(&document)
	if err != nil {
		return data
	}
	return expanded
}

func expandEnvScalars(node *yaml.Node) {
	switch node.Kind {
	case yaml.DocumentNode, yaml.SequenceNode:
		for _, child := range node.Content {
			expandEnvScalars(child)
		}
	case yaml.MappingNode:
		expandEnvMappingValues(node)
	case yaml.ScalarNode:
		if node.Tag == "!!str" && strings.Contains(node.Value, "${") {
			node.Value = expandBraceEnv(node.Value)
		}
	}
}

// expandEnvMappingValues expands the values of a mapping node and leaves its
// keys literal.
func expandEnvMappingValues(node *yaml.Node) {
	for index, child := range node.Content {
		// Odd indices are values; keys (even) stay literal.
		if index%2 == 1 {
			expandEnvScalars(child)
		}
	}
}

// expandBraceEnv replaces ${NAME} with the value of environment variable NAME.
// Unlike os.ExpandEnv it does not expand a bare $NAME or a lone $, so a literal
// $ in an API key or header value survives.
func expandBraceEnv(value string) string {
	var b strings.Builder
	b.Grow(len(value))
	for {
		before, rest, found := strings.Cut(value, "${")
		name, after, closed := strings.Cut(rest, "}")
		if !found || !closed {
			b.WriteString(value)
			return b.String()
		}
		b.WriteString(before)
		b.WriteString(os.Getenv(name))
		value = after
	}
}
